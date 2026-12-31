import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import unittest
import uuid

from ops_mobile_cutover import candidate_android_worker, candidate_policies, switch_mobile_upstream


ROUTES = Path(__file__).with_name('mobile-public-routes.conf')
IMAGE = 'nginx@sha256:583b7f2fce1cdb8da5ad5c39ebd3c33b98b87d493190e548bdee1fa8c619c311'
APP = '10000000-0000-4000-8000-000000000001'
IOS = '1:123:ios:ab12'
HOST = 'hello-api-staging.koperasi-astra.com'


class CandidatePolicyTest(unittest.TestCase):
    def test_android_worker_upgrade_preserves_policy_except_login_and_image(self):
        old_dsn = 'postgres://android_old:fixture@postgres:5432/hello?sslmode=verify-full'
        candidate_dsn = old_dsn.replace('android_old', 'android_candidate')
        old_image = 'hello/delivery@sha256:' + 'a' * 64
        new_image = 'hello/delivery@sha256:' + 'b' * 64
        worker = {'database_url': old_dsn, 'mode': 'delivery_only', 'log_source_id': 'fixture',
                  'delivery': {'application_id': APP, 'environment': 'staging',
                               'routes': [{'platform': 'ANDROID', 'key': 'android'}]}}
        profile = {'environment': 'staging', 'revision': 2, 'delivery_image': old_image,
                   'max_overlap': 1, 'max_database_connections': 4}
        sources = (json.dumps(worker), json.dumps(profile))
        worker_bytes, profile_bytes = candidate_android_worker(*sources, candidate_dsn, new_image)
        self.assertEqual(json.loads(worker_bytes), dict(worker, database_url=candidate_dsn))
        self.assertEqual(json.loads(profile_bytes), dict(profile, revision=3, delivery_image=new_image))
        for dsn, image in ((old_dsn, new_image), (candidate_dsn, old_image),
                           (old_dsn.replace('android_old', '%61ndroid_old'), new_image),
                           (candidate_dsn.replace('@postgres', '@another'), new_image),
                           (candidate_dsn.replace('verify-full', 'disable'), new_image)):
            with self.subTest(dsn=dsn, image=image):
                with self.assertRaises(ValueError):
                    candidate_android_worker(*sources, dsn, image)

    def test_candidate_preserves_existing_project_and_android_route(self):
        server = {'ingress': {'endpoint': {'listen': '127.0.0.1:8080'}},
                  'monitoring': {'listen': '127.0.0.1:19101'}, 'api_key': 'fixture'}
        route = {'platform': 'ANDROID', 'address_type': 'FCM_REGISTRATION_TOKEN',
                 'provider_namespace': 'firebase', 'provider_route_key': 'android'}
        other_project = {'app_id': '10000000-0000-4000-8000-000000000002'}
        mobile = {'projects': [other_project, {
            'app_id': APP, 'kaiapps_wjx': True, 'issuer': 'fixture',
            'app_check': {'project_number': '123', 'android_app_id': '1:123:android:abcd'},
            'routes': [route]}]}
        source = (json.dumps(server), json.dumps(mobile))
        rendered_server, rendered_mobile, digest = candidate_policies(*source, APP, IOS, 'ios', 8081, 19111)
        server['ingress']['endpoint']['listen'] = '127.0.0.1:8081'
        server['monitoring']['listen'] = '127.0.0.1:19111'
        mobile['projects'][1]['app_check']['ios_app_id'] = IOS
        mobile['projects'][1]['routes'].append({**route, 'platform': 'IOS', 'provider_route_key': 'ios'})
        self.assertEqual(server, json.loads(rendered_server))
        self.assertEqual(mobile, json.loads(rendered_mobile))
        self.assertEqual(digest, hashlib.sha256(b''.join(
            hashlib.sha256(data).digest() for data in (rendered_server, rendered_mobile))).hexdigest())
        for app, firebase, route_key, public, monitoring in [
            (APP, '1:124:ios:ab12', 'ios', 8081, 19111),
            (APP, IOS, 'android', 8081, 19111),
            (APP, IOS, 'ios', 8080, 19111),
            (APP, IOS, 'ios', 8081, 19101),
        ]:
            with self.subTest(firebase=firebase, route=route_key, public=public, monitoring=monitoring):
                with self.assertRaises(ValueError):
                    candidate_policies(*source, app, firebase, route_key, public, monitoring)


class IngressFileTest(unittest.TestCase):
    def test_failed_candidate_probe_preserves_mount_and_restores_active_backend(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'routes.conf'
            original = ROUTES.read_bytes()
            path.write_bytes(original)
            observed = []
            with path.open('rb') as mounted:
                def reload():
                    mounted.seek(0)
                    observed.append(mounted.read())

                def verify(port):
                    if port == 8081:
                        raise RuntimeError('candidate probe failed')

                with self.assertRaisesRegex(RuntimeError, 'candidate probe failed'):
                    switch_mobile_upstream(path, 8080, 8081, require_candidate=lambda _: None,
                                           validate=lambda: None, reload=reload, verify=verify)
                self.assertEqual(path.stat().st_ino, os.fstat(mounted.fileno()).st_ino)
            self.assertEqual(observed, [original.replace(b':8080;', b':8081;'), original])
            self.assertEqual(path.read_bytes(), original)

    def test_unapproved_candidate_does_not_write_or_reload(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'routes.conf'
            original = ROUTES.read_bytes()
            path.write_bytes(original)

            def reject(_):
                raise RuntimeError('candidate unapproved')

            def unexpected(*_):
                self.fail('unexpected gateway operation')

            with self.assertRaisesRegex(RuntimeError, 'candidate unapproved'):
                switch_mobile_upstream(path, 8080, 8081, require_candidate=reject,
                                       validate=unexpected, reload=unexpected, verify=unexpected)
            self.assertEqual(path.read_bytes(), original)


@unittest.skipUnless(os.environ.get('HELLO_TEST_MOBILE_INGRESS') == '1', 'requires isolated Docker')
class NginxIngressTest(unittest.TestCase):
    def test_forward_cutover_and_rollback_with_mobile_traffic(self):
        def run(*args):
            return subprocess.run(args, check=True, capture_output=True, timeout=25, text=True).stdout.strip()

        def docker(*args):
            return run('docker', *args)

        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            routes = root / 'routes.conf'
            original = ROUTES.read_bytes()
            routes.write_bytes(original)
            run('openssl', 'req', '-x509', '-nodes', '-newkey', 'rsa:2048', '-days', '1',
                '-subj', '/CN=Fixture CA', '-keyout', str(root/'ca.key'), '-out', str(root/'ca.crt'))
            for name, subject in [('server', 'localhost'), ('gateway-client', 'fixture-gateway')]:
                run('openssl', 'req', '-nodes', '-newkey', 'rsa:2048', '-subj', f'/CN={subject}',
                    '-keyout', str(root/f'{name}.key'), '-out', str(root/f'{name}.csr'))
                run('openssl', 'x509', '-req', '-days', '1', '-CA', str(root/'ca.crt'),
                    '-CAkey', str(root/'ca.key'), '-CAcreateserial', '-in', str(root/f'{name}.csr'),
                    '-out', str(root/f'{name}.crt'))
            (root/'server-ca.crt').write_bytes((root/'ca.crt').read_bytes())
            (root/'nginx.conf').write_text('''
pid /tmp/nginx.pid;
events { worker_connections 128; }
http {
    server { listen 127.0.0.1:8090; include /mobile-routes.conf; }
    server { listen 127.0.0.1:18181; return 200 issuer; }
    ssl_certificate /gateway/server.crt;
    ssl_certificate_key /gateway/server.key;
    ssl_client_certificate /gateway/server-ca.crt;
    ssl_verify_client on;
    server { listen 127.0.0.1:8080 ssl; return 200 active; }
    server { listen 127.0.0.1:8081 ssl; return 200 candidate; }
}
''')
            name = f'hello-mobile-ingress-test-{uuid.uuid4().hex[:10]}'
            docker('run', '-d', '--pull=never', '--network', 'none', '--name', name,
                   '--mount', f'type=bind,src={root},dst=/gateway,readonly',
                   '--mount', f'type=bind,src={routes},dst=/mobile-routes.conf,readonly',
                   '--entrypoint', 'nginx', IMAGE, '-c', '/gateway/nginx.conf', '-g', 'daemon off;')
            try:
                self.assertEqual(docker('inspect', '--format', '{{.HostConfig.NetworkMode}}', name), 'none')
                base = 'http://127.0.0.1:8090'
                mobile = f'{base}/api/v1/apps/{APP}/mobile/installations'
                wget = ['wget', '-T', '2', '-qO-', '--header', f'Host: {HOST}', '--post-data=probe']

                def verify(port):
                    backend = {8080: 'active', 8081: 'candidate'}[port]
                    for _ in range(20):
                        if docker('exec', name, *wget, mobile) == backend:
                            return
                        time.sleep(.05)
                    self.fail('candidate backend was not observed through the gateway')

                verify(8080)
                traffic_script = '''
while [ ! -e /tmp/traffic-stop ]; do
    if response=$("$@"); then
        printf '%s\n' "$response" >> /tmp/traffic
    else
        printf 'failed\n' >> /tmp/traffic
    fi
    sleep 0.03
done
'''
                traffic = subprocess.Popen(['docker', 'exec', name, 'sh', '-c',
                                            traffic_script, 'traffic', *wget, mobile])
                try:
                    def validate():
                        docker('exec', name, 'nginx', '-c', '/gateway/nginx.conf', '-t')

                    def reload():
                        docker('exec', name, 'nginx', '-c', '/gateway/nginx.conf', '-s', 'reload')

                    def switch(old, new, probe):
                        switch_mobile_upstream(routes, old, new, require_candidate=lambda _: None,
                                               validate=validate, reload=reload, verify=probe)

                    switch(8080, 8081, verify)
                    self.assertEqual(docker('exec', name, *wget, f'{base}/v1/session'), 'issuer')
                    with self.assertRaises(subprocess.CalledProcessError):
                        docker('exec', name, *wget, f'{base}/dashboard')
                    switch(8081, 8080, verify)

                    def reject_candidate(port):
                        verify(port)
                        if port == 8081:
                            raise RuntimeError('post-reload probe rejected candidate')

                    with self.assertRaisesRegex(RuntimeError, 'post-reload probe rejected candidate'):
                        switch(8080, 8081, reject_candidate)
                    verify(8080)
                finally:
                    docker('exec', name, 'touch', '/tmp/traffic-stop')
                    self.assertEqual(traffic.wait(timeout=8), 0)
                responses = docker('exec', name, 'cat', '/tmp/traffic').splitlines()
                self.assertEqual(set(responses), {'active', 'candidate'})
                self.assertGreater(len(responses), 10)
                self.assertEqual(routes.read_bytes(), original)
            finally:
                docker('rm', '-f', name)
