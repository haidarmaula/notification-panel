"""Prepare an additive mobile policy and switch the public mobile upstream."""

import argparse
from contextlib import contextmanager
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import sys
from uuid import UUID
from urllib.parse import unquote, urlsplit

from ops_common import atomic


def unique_fields(pairs):
    result = {}
    for key, value in pairs:
        if key in result or key != key.lower():
            raise ValueError('Unexpected policy field.')
        result[key] = value
    return result


def loopback_port(port):
    if type(port) is not int or not 1024 <= port <= 9999:
        raise ValueError('Expected a four-digit unprivileged loopback port.')
    return f'127.0.0.1:{port}'


def candidate_policies(server_bytes, mobile_bytes, app_id, ios_app_id, ios_route,
                       public_port, monitoring_port):
    """Render the candidate bytes and the digest used by the SERVER heartbeat."""
    server = json.loads(server_bytes, object_pairs_hook=unique_fields)
    mobile = json.loads(mobile_bytes, object_pairs_hook=unique_fields)
    projects = [project for project in mobile['projects'] if project['app_id'] == app_id]
    if str(UUID(app_id)) != app_id or len(projects) != 1:
        raise ValueError('Expected one canonical mobile application.')
    project = projects[0]
    check = project['app_check']
    project_number = check['project_number']
    if (not re.fullmatch(r'[1-9][0-9]{0,19}', project_number)
            or not re.fullmatch(rf'1:{project_number}:android:[a-f0-9]+', check['android_app_id'])
            or not re.fullmatch(rf'1:{project_number}:ios:[a-f0-9]+', ios_app_id)
            or check.get('ios_app_id') or project.get('kaiapps_wjx') is not True):
        raise ValueError('Expected the Android-only Kaiapps Firebase App Check policy.')
    routes = project['routes']
    android = [route for route in routes
               if route['platform'] == 'ANDROID' and route['address_type'] == 'FCM_REGISTRATION_TOKEN']
    if (len(android) != 1 or any(route['platform'] != 'ANDROID' for route in routes)
            or not re.fullmatch(r'[a-z0-9][a-z0-9_-]{0,79}', ios_route)
            or any(route['provider_route_key'] == ios_route for route in routes)):
        raise ValueError('Expected an unused iOS route and an existing Android FCM route.')

    endpoint = server['ingress']['endpoint']
    monitoring = server['monitoring']
    public = loopback_port(public_port)
    # The monitoring address is private too, but its established ports may have five digits.
    if type(monitoring_port) is not int or not 1024 <= monitoring_port <= 65535:
        raise ValueError('Invalid candidate monitoring port.')
    private = f'127.0.0.1:{monitoring_port}'
    old_listeners = (endpoint['listen'], monitoring['listen'])
    if (not all(re.fullmatch(r'127\.0\.0\.1:[0-9]+', listener) for listener in old_listeners)
            or public == private or public in old_listeners or private in old_listeners):
        raise ValueError('Candidate listeners must be distinct from the active listeners.')

    endpoint['listen'] = public
    monitoring['listen'] = private
    check['ios_app_id'] = ios_app_id
    routes.append({**android[0], 'platform': 'IOS', 'provider_route_key': ios_route})
    server = (json.dumps(server, separators=(',', ':')) + '\n').encode()
    mobile = (json.dumps(mobile, separators=(',', ':')) + '\n').encode()
    digest = hashlib.sha256(hashlib.sha256(server).digest() + hashlib.sha256(mobile).digest())
    return server, mobile, digest.hexdigest()


def candidate_android_worker(worker_bytes, profile_bytes, candidate_database_url, candidate_image):
    """Render a new login and pinned worker image without changing Android delivery."""
    worker = json.loads(worker_bytes, object_pairs_hook=unique_fields)
    profile = json.loads(profile_bytes, object_pairs_hook=unique_fields)
    old = urlsplit(worker['database_url'])
    new = urlsplit(candidate_database_url)
    candidate_login = unquote(new.username or '')
    if ((new.scheme, new.hostname, new.port, new.path, new.query, new.fragment)
            != (old.scheme, old.hostname, old.port, old.path, old.query, old.fragment)
            or new.scheme not in ('postgres', 'postgresql') or not new.password
            or not re.fullmatch(r'[a-z_][a-z0-9_]{0,62}', candidate_login)
            or candidate_login == unquote(old.username or '')):
        raise ValueError('Expected a dedicated login on the existing database endpoint.')
    delivery = worker['delivery']
    app_id = delivery['application_id']
    routes = delivery['routes']
    if (worker['mode'] != 'delivery_only' or delivery['environment'] != 'staging'
            or str(UUID(app_id)) != app_id or not routes
            or any(route['platform'] != 'ANDROID' for route in routes)):
        raise ValueError('Expected an Android-only staging delivery policy.')
    image = re.compile(r'[a-z0-9][a-z0-9._:/-]{0,254}@sha256:[a-f0-9]{64}')
    if (profile['environment'] != 'staging' or type(profile['revision']) is not int or profile['revision'] < 1
            or not image.fullmatch(profile['delivery_image']) or not image.fullmatch(candidate_image)
            or profile['delivery_image'] == candidate_image):
        raise ValueError('Expected a distinct pinned staging worker image.')

    worker['database_url'] = candidate_database_url
    profile['delivery_image'] = candidate_image
    profile['revision'] += 1
    return tuple((json.dumps(policy, separators=(',', ':')) + '\n').encode()
                 for policy in (worker, profile))


@contextmanager
def locked_routes(path):
    fd = os.open(path, os.O_RDWR | os.O_NOFOLLOW | os.O_NONBLOCK)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or not 0 < info.st_size <= 65536:
            raise ValueError('Unexpected mobile routes file.')
        yield fd, os.pread(fd, info.st_size + 1, 0)
    finally:
        os.close(fd)


def switch_mobile_upstream(path, active, candidate, *, require_candidate, validate, reload, verify):
    """Switch a file-mounted public gateway. The caller holds the operations lock.

    The readiness check must bind the candidate port to approved runtime evidence.
    The ingress probe must observe the expected upstream through new connections.
    The active backend must remain available through rollback and worker drain.
    """
    active_endpoint = loopback_port(active).encode()
    candidate_endpoint = loopback_port(candidate).encode()
    if active == candidate:
        raise ValueError('Candidate port must differ from the active port.')

    with locked_routes(path) as (fd, original):
        upstream = rb'(?m)^\s*proxy_pass https://(127\.0\.0\.1:[0-9]+);[ \t]*$'
        matches = list(re.finditer(upstream, original))
        if len(matches) != 1 or matches[0].group(1) != active_endpoint:
            raise ValueError('Unexpected active mobile API upstream.')
        offset = matches[0].start(1) + len(b'127.0.0.1:')
        require_candidate(candidate)
        validate()

        def write_port(port, expected):
            # The live container bind-mounts this file by inode. Update only the
            # fixed-width port so both mount views see the same bytes.
            if not os.path.samestat(os.fstat(fd), os.stat(path, follow_symlinks=False)):
                raise RuntimeError('The mobile routes mount source was replaced.')
            data = str(port).encode()
            if os.pwrite(fd, data, offset) != len(data):
                raise OSError('Incomplete upstream port write.')
            os.fsync(fd)
            if os.pread(fd, len(expected) + 1, 0) != expected:
                raise RuntimeError('Concurrent change to the mobile routes file.')

        changed = original[:offset] + str(candidate).encode() + original[offset + 4:]
        try:
            write_port(candidate, changed)
            validate()
            reload()
            verify(candidate)
        except BaseException:
            try:
                write_port(active, original)
                validate()
                reload()
                verify(active)
            except BaseException as restore_error:
                raise RuntimeError('Mobile ingress rollback could not be verified.') from restore_error
            raise


def main():
    if len(sys.argv) > 1 and sys.argv[1] == 'android-worker':
        render_android_worker(sys.argv[2:])
        return
    parser = argparse.ArgumentParser(description='Render protected candidate policy files without activating them.')
    parser.add_argument('--server-policy', type=Path, required=True)
    parser.add_argument('--mobile-policy', type=Path, required=True)
    parser.add_argument('--app-id', required=True)
    parser.add_argument('--ios-app-id', required=True)
    parser.add_argument('--ios-route', required=True)
    parser.add_argument('--public-port', type=int, required=True)
    parser.add_argument('--monitoring-port', type=int, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    try:
        server, mobile, digest = candidate_policies(
            args.server_policy.read_bytes(), args.mobile_policy.read_bytes(), args.app_id,
            args.ios_app_id, args.ios_route, args.public_port, args.monitoring_port)
        args.out.mkdir(mode=0o700, exist_ok=False)
        atomic(args.out / 'server.json', server)
        atomic(args.out / 'mobile-policy.json', mobile)
        atomic(args.out / 'server.sha256', (digest + '\n').encode())
    except (OSError, TypeError, KeyError, ValueError):
        parser.exit(1, 'Could not render candidate policies. Check the protected inputs and output directory.\n')
    print('Prepared protected candidate policies.')


def render_android_worker(argv):
    parser = argparse.ArgumentParser(description='Render protected Android-only replacement worker policies.')
    parser.add_argument('--worker-policy', type=Path, required=True)
    parser.add_argument('--runtime-profile', type=Path, required=True)
    parser.add_argument('--candidate-database-url-file', type=Path, required=True)
    parser.add_argument('--candidate-image', required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args(argv)
    try:
        worker, profile = candidate_android_worker(
            args.worker_policy.read_bytes(), args.runtime_profile.read_bytes(),
            args.candidate_database_url_file.read_text().strip(), args.candidate_image)
        args.out.mkdir(mode=0o700, exist_ok=False)
        atomic(args.out / 'worker.json', worker)
        atomic(args.out / 'runtime-preparation-policy.json', profile)
    except (OSError, TypeError, KeyError, ValueError):
        parser.exit(1, 'Could not render the Android worker. Check the protected inputs and output directory.\n')
    print('Prepared protected Android worker and runtime profile.')


if __name__ == '__main__':
    main()
