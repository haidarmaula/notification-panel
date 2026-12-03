"""Immutable-image staging replacement with guarded maintenance and rollback."""
import json
from pathlib import Path
import re
import subprocess
import time
import uuid
from ops_common import (ROOT, ROLES, ORDER, clone_args, enter_maintenance, inspect, leave_maintenance,
                        run, save, state, maintenance_matches, scoped_delivery, scoped_delivery_ready, scoped_leases,
                        start_deployment_hold, wait_for_delivery_drain, finish_deployment_hold)
from ops_health import probe
import ops_docs as docs


def exists(name):return subprocess.run(['docker','inspect',name],capture_output=True).returncode==0


def ready(roles=None):
    for _ in range(40):
        try:
            for role in (ROLES if roles is None else roles):probe(role)
            return
        except Exception:time.sleep(1)
    raise RuntimeError('Role readiness deadline exceeded.')


def stop_roles(roles=None):
    if roles is None:roles=ROLES
    for role in ORDER:
        if role not in roles:continue
        name='hello-staging-'+role
        if exists(name):run(['docker','stop','--time','30',name],timeout=45)


def verify_delivery_scope(journal):
    workers = journal.get('scoped_delivery', [])
    if workers != scoped_delivery():
        raise RuntimeError('Approved delivery inventory changed; inspect before deployment or recovery.')
    before = journal['before']
    if before.get('deployment_hold'):
        raise RuntimeError('Another deployment hold owns the runtime.')
    if workers or journal.get('deployment_hold'):
        policies = before['policies'] or []
        if before['sealed'] or before['migration_hold']:
            raise RuntimeError('Scoped deployment requires open runtime.')
        if not journal.get('deployment_hold') and workers and (
                not policies or any(p['dispatch_mode']!='HELD' or not p['hold_new'] for p in policies)):
            raise RuntimeError('Schema without a deployment hold requires all dispatch held.')
    return workers


def paused_state(journal):
    if journal.get('deployment_hold'):
        return {**journal['before'],'deployment_hold':journal['deployment_hold']}
    return journal['before']


def wait_scoped_leases(workers, components):
    if not workers:return
    deadline = time.monotonic()+20
    while True:
        leases = scoped_leases()
        if all(not components.intersection(leases.get(w['reservation'], [])) for w in workers):return
        if time.monotonic()>=deadline:raise RuntimeError('Previous runtime leases did not expire.')
        time.sleep(.5)


def stop_scoped_delivery(workers):
    for worker in workers:
        if inspect(worker['container'])['State']['Running']:
            run(['docker','stop','--time','30',worker['container']],timeout=45)
    wait_scoped_leases(workers, {'DELIVERY','SERVER','SCHEDULER','ADMISSION'})


def resume_scoped_delivery(journal, reopened=False):
    workers = verify_delivery_scope(journal)
    if not workers:return
    expected=journal['before'] if reopened else paused_state(journal)
    if state()!=expected:
        raise RuntimeError('Runtime changed before approved delivery restart.')
    stopped=[worker for worker in workers if not inspect(worker['container'])['State']['Running']]
    if reopened and journal.get('deployment_hold') and stopped:
        raise RuntimeError('Approved runtime stopped after deployment reopened; inspect before recovery.')
    wait_scoped_leases(stopped, {'DELIVERY'})
    for worker in stopped:
        run(['docker','start',worker['container']])
    deadline = time.monotonic()+20
    while not scoped_delivery_ready(workers, shared=True):
        if time.monotonic()>=deadline:raise RuntimeError('Approved delivery or shared runtime lease unavailable.')
        time.sleep(.5)
    if state()!=expected:
        raise RuntimeError('Runtime changed while waiting for delivery readiness.')


def reopen(journal):
    paused=paused_state(journal)
    leave_maintenance(paused)
    try:
        resume_scoped_delivery(journal)
        if journal.get('deployment_hold'):
            finish_deployment_hold(paused,verify_delivery_scope(journal))
    except Exception:
        ensure_fence(journal)
        raise


def deployment_matches(journal, images):
    workers=verify_delivery_scope(journal)
    roles={role for role in ROLES if role!='delivery' or not workers}
    return roles==set(journal.get('old_names',{})) and all(
        inspect('hello-staging-'+role)['Image']==images[role] for role in roles)


def capture(release):
    if not re.fullmatch('[a-z0-9][a-z0-9-]{0,63}',release):raise RuntimeError('Invalid release name.')
    target=ROOT/'releases'/release
    if target.exists():raise RuntimeError('Release already exists.')
    current=state()
    if current['schema']['dirty']:raise RuntimeError('Database migration is dirty.')
    manifest={'release':release,'schema':current['schema'],'images':{},'created':time.time(),'kind':'captured-current'}
    manifest['docs_release']=docs.current()
    docs.verify(manifest['docs_release'])
    for role in ROLES:manifest['images'][role]=inspect('hello-staging-'+role)['Image']
    save(target/'release.json',manifest)
    return manifest


def image_check(role,image):
    obj=json.loads(run(['docker','image','inspect',image]))[0]
    target='worker' if role in ['admission','delivery'] else role
    expected=['/'+target]+(['--deployment'] if role in ['server','dashboard'] else [])
    if obj['Config']['User']!='65532:65532' or obj['Config']['Entrypoint']!=expected:raise RuntimeError('Unexpected candidate image identity.')
    if obj['Os']!='linux' or obj['Architecture']!='amd64':raise RuntimeError('Candidate image platform mismatch.')


def ensure_fence(journal):
    current=state()
    paused=paused_state(journal)
    if journal.get('deployment_hold') and current==journal['before']:
        start_deployment_hold(journal['before'],journal['deployment_hold'])
        current=paused
    if current==paused:
        if journal.get('deployment_hold'):wait_for_delivery_drain()
        enter_maintenance(paused)
    elif not maintenance_matches(paused,current):
        raise RuntimeError('Unrelated incident state changed; leave held and inspect.')


def cancel_drain(journal):
    if not deployment_matches(journal,journal['old_images']):
        raise RuntimeError('Original service inventory changed before deployment.')
    current=state()
    if current==paused_state(journal):
        ready(journal['old_names'])
        workers=verify_delivery_scope(journal)
        if workers and not scoped_delivery_ready(workers,shared=True):
            raise RuntimeError('Original application runtime unready; retain the deployment hold.')
        finish_deployment_hold(current)
    elif current!=journal['before']:
        raise RuntimeError('Runtime changed during drain; leave hold for recovery.')
    journal['phase']='rolled-back';journal['completed']=time.time()
    save(ROOT/'deployment.json',journal)


def rollback_journal(journal):
    workers=verify_delivery_scope(journal)
    ensure_fence(journal)
    stop_scoped_delivery(workers)
    roles=journal['old_names']
    stop_roles(roles)
    for role in reversed(ORDER):
        if role not in roles:continue
        name='hello-staging-'+role;old=journal['old_names'][role]
        if exists(old):
            if exists(name):run(['docker','rm',name])
            run(['docker','rename',old,name])
        elif not exists(name):raise RuntimeError('Both old and current containers missing: '+role)
        if inspect(name)['Image']!=journal['old_images'][role]:raise RuntimeError('Rollback image identity mismatch.')
        run(['docker','start',name])
    ready(roles)
    docs.switch(journal.get('old_docs'));docs.verify(journal.get('old_docs'))
    journal['phase']='rollback-reopening';save(ROOT/'deployment.json',journal)
    reopen(journal)
    journal['phase']='rolled-back';journal['completed']=time.time();save(ROOT/'deployment.json',journal)


def deploy(release):
    manifest=json.loads((ROOT/'releases'/release/'release.json').read_text())
    if manifest['release']!=release or manifest['schema']!=state()['schema']:raise RuntimeError('Release/schema mismatch; migrations require separate review.')
    if set(manifest['images'])!=set(ROLES):raise RuntimeError('Incomplete release role inventory.')
    workers=scoped_delivery()
    roles=[role for role in ROLES if role!='delivery' or not workers]
    current={role:inspect('hello-staging-'+role) for role in roles}
    for role,image in manifest['images'].items():
        image_check(role,image)
        if role in current:clone_args(role,image,current[role])
    prior=ROOT/'deployment.json'
    if prior.exists() and json.loads(prior.read_text())['phase'] not in ['committed','rolled-back','baseline']:
        raise RuntimeError('Incomplete deployment requires recover first.')
    suffix=str(int(time.time()))
    journal={'release':release,'phase':'prepared','before':state(),'started':time.time(),
        'scoped_delivery':workers,'old_names':{r:'hello-staging-'+r+'-rollback-'+suffix for r in roles},
        'old_images':{r:current[r]['Image'] for r in roles},'old_docs':docs.current()}
    if 'deployment_hold' in journal['before']:
        journal['deployment_hold']=str(uuid.uuid4())
        journal['phase']='draining'
    verify_delivery_scope(journal)
    if workers and not scoped_delivery_ready(workers, shared=True):
        raise RuntimeError('Approved application runtime unready before deployment.')
    next_docs=docs.publish(release,manifest['docs_sha256']) if manifest.get('docs_sha256') else manifest.get('docs_release')
    journal['new_docs']=next_docs
    # Journal before changing the maintenance fence, then stop/join each process.
    save(prior,journal)
    try:
        ensure_fence(journal)
        journal['phase']='replacing';save(prior,journal)
        stop_scoped_delivery(verify_delivery_scope(journal))
        stop_roles(roles)
        for role in reversed(ORDER):
            if role not in roles:continue
            name='hello-staging-'+role
            run(['docker','rename',name,journal['old_names'][role]])
            run(clone_args(role,manifest['images'][role],current[role]))
            run(['docker','start',name])
        ready(roles)
        docs.switch(next_docs);docs.verify(next_docs)
        journal['phase']='reopening';save(prior,journal)
        reopen(journal)
        journal['phase']='committed';journal['completed']=time.time();save(prior,journal)
    except BaseException:
        # Once reopened, never stop services without reacquiring a guarded fence.
        # Recovery can finalize the already healthy running release after an I/O crash.
        if journal['phase'] in ['reopening','committed','rollback-reopening','rolled-back'] and state()==journal['before']:
            raise RuntimeError('Services reopened; finalize the interrupted journal with recover.')
        if journal['phase']=='draining' and state() in (journal['before'],paused_state(journal)):
            cancel_drain(journal)
        else:
            rollback_journal(journal)
        raise
    return {'release':release,'phase':'committed','rollback_available':True,'scoped_delivery_preserved':len(workers)}


def rollback():
    journal=json.loads((ROOT/'deployment.json').read_text())
    if journal['phase']!='committed':raise RuntimeError('No committed deployment to roll back.')
    if state()['schema']!=journal['before']['schema']:raise RuntimeError('Schema changed; refuse executable-only rollback.')
    journal['before']=state()
    if 'deployment_hold' in journal['before']:
        journal['deployment_hold']=str(uuid.uuid4())
    verify_delivery_scope(journal)
    journal['phase']='rollback-requested';save(ROOT/'deployment.json',journal)
    rollback_journal(journal)
    return {'release':journal['release'],'phase':'rolled-back'}


def recover():
    journal=json.loads((ROOT/'deployment.json').read_text())
    if journal['phase'] in ['committed','rolled-back','baseline']:raise RuntimeError('No incomplete deployment.')
    current=state()
    if journal['phase']=='draining' and current in (journal['before'],paused_state(journal)):
        cancel_drain(journal)
        return {'phase':'rolled-back'}
    if journal['phase'] in ['reopening','rollback-reopening'] and current in (journal['before'],paused_state(journal)):
        expected=(json.loads((ROOT/'releases'/journal['release']/'release.json').read_text())['images']
                  if journal['phase']=='reopening' else journal['old_images'])
        if not deployment_matches(journal,expected):raise RuntimeError('Recovered image inventory mismatch.')
        ready(journal['old_names'])
        resume_scoped_delivery(journal,reopened=current==journal['before'])
        docs.verify(journal.get('new_docs') if journal['phase']=='reopening' else journal.get('old_docs'))
        if journal.get('deployment_hold') and current==paused_state(journal):
            finish_deployment_hold(current,verify_delivery_scope(journal))
        journal['phase']='committed' if journal['phase']=='reopening' else 'rolled-back'
        journal['completed']=time.time();save(ROOT/'deployment.json',journal)
        return {'phase':journal['phase']}
    rollback_journal(journal)
    return {'phase':'rolled-back'}
