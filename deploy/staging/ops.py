#!/usr/bin/env python3
"""VM-side staging maintenance entry point; use staging.py from the workstation."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
from ops_common import ROOT, ROLES, SEED, atomic, lock, run, save, state, enter_maintenance, leave_maintenance, refresh_inventory, scoped_delivery
from ops_backup import backup, validate_restore
from ops_health import health
from ops_release import capture, deploy, recover, rollback, ready
from ops_setup import diagnostics, schedule


def check_release_images(source, directory):
    docker = shutil.which('docker')
    if not docker:
        raise RuntimeError('Docker is required for the staging image gate.')
    docker = shlex.quote(str(Path(docker).resolve()))
    # The daemon starts build steps independently of the Docker CLI process.
    with tempfile.TemporaryDirectory(dir=directory) as tools:
        wrapper = Path(tools)/'docker'
        wrapper.write_text(
            '#!/bin/sh\n'
            'if [ "${1:-}" = build ]; then\n'
            '  shift\n'
            f'  DOCKER_BUILDKIT=0 exec {docker} build --cpu-period=100000 --cpu-quota=200000 "$@"\n'
            'fi\n'
            f'exec {docker} "$@"\n'
        )
        wrapper.chmod(0o700)
        env = {**os.environ, 'PATH': tools+os.pathsep+os.environ.get('PATH', os.defpath)}
        log_path = directory/'image-check.log'
        with log_path.open('wb') as log:
            result=subprocess.run([sys.executable,'scripts/check-images.py'],cwd=source,env=env,
                                  stdout=log,stderr=subprocess.STDOUT,timeout=1800)
        if result.returncode:raise RuntimeError('Image gate failed; inspect '+str(log_path))


def prepare(name,revision,schema,archive=None):
    if not re.fullmatch('[a-z0-9][a-z0-9-]{0,63}',name) or not re.fullmatch('[0-9a-f]{40}',revision):raise RuntimeError('Invalid immutable source identity.')
    directory=ROOT/'releases'/name
    if directory.exists():raise RuntimeError('Release already exists.')
    if archive is None:archive=sys.stdin.buffer.read(64*1024**2+1)
    if len(archive)>64*1024**2:raise RuntimeError('Source archive too large.')
    directory.mkdir(mode=0o700,parents=True)
    source=directory/'source';source.mkdir(mode=0o700)
    with tarfile.open(fileobj=io.BytesIO(archive),mode='r:') as tar:
        for member in tar.getmembers():
            if not (member.isfile() or member.isdir()) or member.name.startswith('/') or '..' in Path(member.name).parts:raise RuntimeError('Unsafe source archive member.')
        tar.extractall(source,filter='data')
    # The image gate checks active roles plus the separately staged provisioner candidate.
    check_release_images(source,directory)
    current=state()
    if current['schema']!={'version':schema,'dirty':False}:raise RuntimeError('Reviewed schema compatibility does not match live database.')
    images={}
    for role in ROLES:
        target='worker' if role in ['admission','delivery'] else role
        obj=json.loads(run(['docker','image','inspect','hello-'+target+':local-verify']))[0]
        images[role]=obj['Id']
    candidate_images={
        role:json.loads(run(['docker','image','inspect',f'hello-{role}:local-verify']))[0]['Id']
        for role in ('provisioner','controlplane','issuer')
    }
    manifest={'release':name,'revision':revision,'schema':current['schema'],'images':images,'source_sha256':hashlib.sha256(archive).hexdigest(),
        'candidate_images':candidate_images,'created':time.time(),'checks':['offline hardened production image gates'],'hosted_ci':'not asserted; verify repository CI separately','scope':'staging only'}
    docs_source=source/'scripts/api_docs.py'
    if docs_source.exists():
        run([sys.executable,str(docs_source),'--output',str(directory/'api-docs'),'--release',name])
        out=io.BytesIO()
        with tarfile.open(fileobj=out,mode='w') as tar:
            for path in sorted((directory/'api-docs').rglob('*')):
                if path.is_file():tar.add(path,arcname=str(path.relative_to(directory/'api-docs')),recursive=False)
        atomic(directory/'api-docs.tar',out.getvalue())
        manifest['docs_sha256']=hashlib.sha256(out.getvalue()).hexdigest()
    manifest['dashboard_image']=json.loads(run(['docker','image','inspect','hello-dashboard:local-verify']))[0]['Id']
    save(directory/'release.json',manifest)
    return manifest


def main():
    os.umask(0o077)
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('command',choices=['diagnostics','schedule','health','backup','restore-check','capture','prepare','deploy','rollback','recover','status','health-drill','cd','sync-cd-schema','docs-gateway','dashboard-bootstrap','onboarding-enable','onboarding-verifier','onboarding-approve-app','onboarding-reconcile'])
    parser.add_argument('--release');parser.add_argument('--revision');parser.add_argument('--schema',type=int);parser.add_argument('--cron',action='store_true')
    parser.add_argument('--application');parser.add_argument('--configuration');parser.add_argument('--setup-revision',type=int)
    parser.add_argument('--firebase-project');parser.add_argument('--android-package');parser.add_argument('--ios-bundle')
    args=parser.parse_args()
    if args.command in ['capture','prepare','deploy'] and (not args.release or not re.fullmatch('[a-z0-9][a-z0-9-]{0,63}',args.release)):raise SystemExit('Valid --release is required.')
    cron_timeout = {'backup': 300, 'onboarding-reconcile': 30}.get(args.command) if args.cron else None
    try:
        with lock(nonblocking=args.cron and cron_timeout is None,name='cd.lock' if args.command in ['cd','dashboard-bootstrap','sync-cd-schema'] else 'build.lock' if args.command=='prepare' else 'operations.lock',timeout=cron_timeout):
            refresh_inventory()
            if args.command=='dashboard-bootstrap':
                from ops_dashboard import configure
                with lock():result=configure()
            elif args.command=='docs-gateway':
                from ops_gateway_docs import configure
                result=configure()
            elif args.command=='cd':
                from ops_cd import poll
                result=poll()
                if result['phase']!='retry-paused':(ROOT/'cd/last-error.json').unlink(missing_ok=True)
                if args.cron and result['phase'] in ['unchanged','waiting-for-successful-ci','retry-paused','disabled']:return
            elif args.command=='sync-cd-schema':
                from ops_cd import sync_schema
                with lock():result=sync_schema()
            elif args.command=='onboarding-enable':
                from ops_onboarding import enable
                result=enable()
            elif args.command=='onboarding-approve-app':
                from ops_onboarding import approve_app
                result=approve_app(args.application,args.firebase_project,args.android_package,args.ios_bundle)
            elif args.command=='onboarding-reconcile':
                from ops_onboarding import reconcile_verifiers
                result=reconcile_verifiers()
                if args.cron and result is None:return
            elif args.command=='onboarding-verifier':
                from ops_onboarding import release
                from ops_onboarding_verifier import start_verifier
                _, manifest=release()
                result=start_verifier(args.application,args.setup_revision,manifest['candidate_images']['controlplane'],args.configuration)
            elif args.command=='diagnostics':
                if scoped_delivery():raise RuntimeError('Legacy diagnostics setup cannot restart approved delivery.')
                result=diagnostics()
            elif args.command=='schedule':result=schedule()
            elif args.command=='health-drill':
                if scoped_delivery():raise RuntimeError('Legacy health drill cannot restart approved delivery.')
                before=enter_maintenance()
                try:
                    run(['docker','stop','--time','30','hello-staging-server'])
                    failed=health(persist=False)
                    if failed['roles'].get('server')!='unready':raise RuntimeError('Stopped API was not detected.')
                finally:
                    run(['docker','start','hello-staging-server']);ready();leave_maintenance(before)
                recovered=health()
                if recovered['alerts']:raise RuntimeError('Health drill did not recover cleanly.')
                result={'stopped_server_detected':True,'recovery':'all roles ready','dispatch_state_restored':True}
            elif args.command=='health':
                result=health()
                # Cron logs transitions through syslog/status, not one line every minute.
                if args.cron:
                    if result['alerts']:raise RuntimeError('Local staging health alerts active; inspect status.json.')
                    return
            elif args.command=='backup':result=backup()
            elif args.command=='restore-check':result=validate_restore(sys.stdin.buffer.read(256*1024**2+1))
            elif args.command=='capture':result=capture(args.release)
            elif args.command=='prepare':result=prepare(args.release,args.revision,args.schema)
            elif args.command=='deploy':
                backup()
                result=deploy(args.release)
            elif args.command=='rollback':result=rollback()
            elif args.command=='recover':result=recover()
            elif args.command=='status':
                result={name:json.loads((ROOT/name).read_text()) for name in ['deployment.json','latest-backup.json','last-restore-drill.json','status.json','cd/status.json','cd/last-error.json'] if (ROOT/name).exists()}
            if args.command=='health':
                print(json.dumps({k:v for k,v in result.items() if k!='metrics'},indent=2))
                if result['alerts']:raise SystemExit(1)
            else:print(json.dumps(result,indent=2))
    except BlockingIOError:
        if not args.cron:raise
    except Exception as error:
        if args.command=='cd':save(ROOT/'cd/last-error.json',{'at':time.time(),'error':str(error)})
        if args.cron:
            run(['logger','-t','hello-staging','Scheduled '+args.command+' failed; inspect protected operations logs.'])
        raise SystemExit(str(error))


if __name__=='__main__':main()
