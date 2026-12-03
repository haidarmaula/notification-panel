"""Shared staging operations primitives; never print captured secret-bearing output."""
import contextlib
import fcntl
import io
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import tarfile
import time
import uuid

ROOT=Path.home()/'hello-staging-ops'
SEED='postgres@sha256:a426e44bac0b759c95894d68e1a0ac03ecc20b619f498a91aae373bf06d8508d'
ROLES={'server':('hello-staging-server-mobile-policy','server.json',19101),
       'scheduler':('hello-staging-scheduler-policy','scheduler.json',19102),
       'admission':('hello-staging-admission-policy','worker.json',19103),
       'delivery':('hello-staging-delivery-policy','worker.json',19104)}
ORDER=['delivery','admission','scheduler','server']
def refresh_inventory():
    # Call only after acquiring the command lock; imports may predate bootstrap.
    if (ROOT/'dashboard-enabled.json').exists():
        ROLES['dashboard']=('hello-staging-dashboard-policy','dashboard.json',19105)
        if 'dashboard' not in ORDER:ORDER.insert(0,'dashboard')
    else:
        ROLES.pop('dashboard',None)
        if 'dashboard' in ORDER:ORDER.remove('dashboard')

refresh_inventory()


def run(args,data=None,timeout=60):
    r=subprocess.run(args,input=data,capture_output=True,timeout=timeout)
    if r.returncode:
        log=ROOT/'failures'/(str(time.time_ns())+'.log')
        atomic(log,b'STDERR\n'+r.stderr+b'\nSTDOUT\n'+r.stdout)
        raise RuntimeError('Operation failed: '+str(args[0])+'; protected diagnostics: '+str(log))
    return r.stdout


def inspect(name):return json.loads(run(['docker','inspect',name]))[0]


def db(sql):
    return run(['docker','exec','-i','hello-staging-postgres','psql','-XqAt','-U','hello_staging','-d','hello_staging','-v','ON_ERROR_STOP=1'],sql.encode()).decode().strip()


def atomic(path,data):
    path=Path(path);path.parent.mkdir(mode=0o700,parents=True,exist_ok=True)
    if path.is_symlink():raise RuntimeError('Refusing symlink output.')
    tmp=path.with_name(path.name+'.tmp')
    fd=os.open(tmp,os.O_WRONLY|os.O_CREAT|os.O_TRUNC|os.O_NOFOLLOW,0o600)
    with os.fdopen(fd,'wb') as f:f.write(data);f.flush();os.fsync(f.fileno())
    os.replace(tmp,path)


def save(path,value):atomic(path,(json.dumps(value,sort_keys=True,indent=2)+'\n').encode())


def read_container(name,path):
    data=run(['docker','cp',name+':'+path,'-'])
    with tarfile.open(fileobj=io.BytesIO(data)) as tar:return tar.extractfile(Path(path).name).read()


def write_policy(role,data):
    volume,filename,_=ROLES[role];out=io.BytesIO()
    with tarfile.open(fileobj=out,mode='w') as tar:
        info=tarfile.TarInfo(filename);info.uid=0;info.gid=65532;info.mode=0o640;info.size=len(data)
        tar.addfile(info,io.BytesIO(data))
    run(['docker','run','--rm','-i','--network','none','--read-only','--user','0:0','--cap-drop','ALL','--cap-add','CHOWN',
         '--security-opt','no-new-privileges','--mount',f'type=volume,src={volume},dst=/policy','--entrypoint','tar',SEED,'-xpf','-','-C','/policy'],out.getvalue())


STATE_SQL = """SELECT json_build_object('sealed',r.sealed,'migration_hold',r.migration_hold,
    'origin_epoch',r.origin_epoch,'source_epoch',r.source_epoch,
    'policies',(SELECT json_agg(row_to_json(p) ORDER BY application_id) FROM application_dispatch_policy p),
    'schema',(SELECT json_build_object('version',version,'dirty',dirty) FROM schema_migrations))::jsonb
    || CASE WHEN to_jsonb(r) ? 'deployment_hold'
       THEN jsonb_build_object('deployment_hold',to_jsonb(r)->'deployment_hold') ELSE '{}'::jsonb END
    FROM notification_runtime r"""

DRAINED_SQL = """SELECT NOT EXISTS (SELECT FROM notifications WHERE status IN ('QUEUED','PROCESSING'))
    AND NOT EXISTS (SELECT FROM notification_delivery_intents WHERE status='PENDING')
    AND NOT EXISTS (SELECT FROM notification_send_outbox)"""


def state():
    return json.loads(db(STATE_SQL))


def maintenance_matches(before,after):return after=={**before,'migration_hold':True}


def scoped_delivery():
    """Resolve each active reservation to its existing approved Docker allocation."""
    inventory = json.loads(db("""SELECT json_build_object(
      'open', (SELECT count(*) FROM application_runtime_reservations WHERE released_at IS NULL),
      'active', (SELECT count(*) FROM applications a JOIN application_onboarding o ON o.application_id=a.id
                 WHERE a.status='ACTIVE' AND o.runtime_generation>0),
      'workers', coalesce(json_agg(json_build_object(
        'reservation',r.id,'application',a.public_id,'configuration',r.configuration_id,
        'generation',r.generation,'profile',r.profile_revision,
        'policy-sha256',encode(p.delivery_policy_sha256,'hex')) ORDER BY r.id),'[]'::json))
    FROM application_runtime_reservations r
    JOIN applications a ON a.id=r.application_id AND a.status='ACTIVE'
    JOIN application_onboarding o ON o.application_id=a.id
      AND (o.runtime_generation,o.current_configuration_id)=(r.generation,r.configuration_id)
    JOIN application_worker_preflight_scopes p
      ON (p.application_id,p.generation,p.configuration_id,p.profile_revision,p.environment)
       = (r.application_id,r.generation,r.configuration_id,r.profile_revision,r.environment)
    JOIN notification_runtime n ON n.singleton AND (n.origin_epoch,n.source_epoch)=(r.origin_epoch,r.source_epoch)
    WHERE r.released_at IS NULL AND r.environment='staging';"""))
    workers = inventory['workers']
    if len(workers) != inventory['open'] or len(workers) != inventory['active']:
        raise RuntimeError('Runtime reservation is incomplete or changing; refuse deployment.')
    if workers and inspect('hello-staging-delivery')['State']['Running']:
        raise RuntimeError('Legacy delivery must remain stopped while scoped delivery is active.')
    for worker in workers:
        labels = {key: str(worker[key]) for key in (
            'application', 'configuration', 'generation', 'profile', 'policy-sha256')}
        labels.update(environment='staging', state='delivery-live')
        filters = ['docker', 'ps', '-aq', '--no-trunc',
                   '--filter', 'label=hello.onboarding.application='+labels['application'],
                   '--filter', 'label=hello.onboarding.generation='+labels['generation']]
        candidates = run(filters).decode().split()
        if len(candidates) != 1:
            raise RuntimeError('Expected exactly one approved delivery allocation per active reservation.')
        spec = inspect(candidates[0])
        config, host = spec['Config'], spec['HostConfig']
        runtime = f"{labels['application']}/staging/{labels['configuration']}"
        mounts = {(m['Type'],m['Source'],m['Destination'],m['RW']) for m in spec['Mounts']}
        expected_mounts = {
            ('bind',f"/var/lib/hello/runtime/{runtime}/{labels['generation']}/worker.json",'/etc/hello/worker.json',False),
            ('bind',f'/var/lib/hello/credentials/{runtime}/service-account.json','/etc/hello/fcm/service-account.json',False),
            ('bind','/etc/hello/runtime-preparation-postgres-ca.crt','/etc/hello/postgres-ca.crt',False),
        }
        if (spec['Id'] != candidates[0] or not re.fullmatch(r'[0-9a-f]{64}', spec['Id'])
                or not re.fullmatch(r'sha256:[0-9a-f]{64}', spec['Image'])
                or config.get('Entrypoint') != ['/worker'] or config.get('Cmd') != ['--run-approved-delivery']
                or config.get('User') != '65532:65532'
                or any((config.get('Labels') or {}).get('hello.onboarding.'+key) != value
                       for key,value in labels.items())
                or host['RestartPolicy']['Name'] != 'no' or not host['ReadonlyRootfs']
                or host['Privileged'] or host.get('CapAdd') or host.get('CapDrop') != ['ALL']
                or host.get('SecurityOpt') != ['no-new-privileges']
                or host['NetworkMode'] != 'hello-staging-delivery'
                or mounts != expected_mounts or len(spec['Mounts']) != len(mounts)):
            raise RuntimeError('Approved delivery allocation does not match its runtime reservation.')
        worker.update(container=spec['Id'], image=spec['Image'])
    return workers


LIVE_SCOPED_LEASES_SQL = """SELECT r.id, coalesce(json_agg(a.component ORDER BY a.component)
                             FILTER (WHERE a.component IS NOT NULL),'[]'::json) AS components
      FROM application_runtime_reservations r
      JOIN application_worker_preflight_scopes p
        ON (p.application_id,p.generation)=(r.application_id,r.generation)
      LEFT JOIN application_runtime_acknowledgements a
        ON (a.application_id,a.generation,a.configuration_id,a.profile_revision,a.origin_epoch,a.source_epoch)
         = (r.application_id,r.generation,r.configuration_id,r.profile_revision,r.origin_epoch,r.source_epoch)
        AND a.lease_expires_at>clock_timestamp()
        AND (a.component<>'DELIVERY' OR a.policy_sha256=p.delivery_policy_sha256)
        AND EXISTS (SELECT FROM application_runtime_component_scopes scope
          WHERE (scope.application_id,scope.generation,scope.component,scope.policy_sha256)
             = (a.application_id,a.generation,a.component,a.policy_sha256))
      WHERE r.released_at IS NULL GROUP BY r.id"""


def scoped_leases():
    """Return live components for each current reservation, including its exact lineage."""
    return json.loads(db(f"SELECT coalesce(json_object_agg(id,components),'{{}}'::json) FROM ({LIVE_SCOPED_LEASES_SQL}) live;"))


def scoped_delivery_ready(workers, shared=False):
    leases = scoped_leases()
    required = {'DELIVERY','SERVER','SCHEDULER','ADMISSION'} if shared else {'DELIVERY'}
    return all(required <= set(leases.get(w['reservation'], []))
               and inspect(w['container'])['State']['Running'] for w in workers)


def guarded_runtime_update(expected_state, assignment, check='TRUE'):
    expected=json.dumps(expected_state).replace("'","''")
    db(f"""BEGIN; SET LOCAL lock_timeout='3s'; SELECT singleton FROM notification_runtime FOR UPDATE;
      DO $guard$ BEGIN
        IF ({STATE_SQL}) IS DISTINCT FROM '{expected}'::jsonb OR NOT ({check})
        THEN RAISE EXCEPTION 'Runtime or deploy preconditions changed'; END IF; END $guard$;
      UPDATE notification_runtime SET {assignment} WHERE singleton; COMMIT;""")


def start_deployment_hold(before, token):
    if 'deployment_hold' not in before or before['deployment_hold'] is not None:
        raise RuntimeError('Deployment hold already owned or unsupported.')
    guarded_runtime_update(before, f"deployment_hold='{uuid.UUID(token)}'")


def wait_for_delivery_drain():
    deadline=time.monotonic()+60
    while db(DRAINED_SQL)!='t':
        if time.monotonic()>=deadline:raise RuntimeError('Notification work did not drain before deployment.')
        time.sleep(1)


def finish_deployment_hold(paused, workers=None):
    if not paused.get('deployment_hold'):
        raise RuntimeError('Deployment hold token required.')
    check='TRUE'
    if workers is not None:
        ids=','.join(f"'{uuid.UUID(w['reservation'])}'::uuid" for w in workers)
        expected=f'ARRAY[{ids}]::uuid[]'
        check=f"""({DRAINED_SQL}) AND (
          SELECT coalesce(array_agg(id ORDER BY id),'{{}}'::uuid[])
          FROM ({LIVE_SCOPED_LEASES_SQL}) live WHERE json_array_length(components)=4
        )=ARRAY(SELECT unnest({expected}) ORDER BY 1)
        AND (SELECT count(*) FROM application_runtime_reservations WHERE released_at IS NULL)={len(workers)}"""
    guarded_runtime_update(paused, 'deployment_hold=NULL', check)


def enter_maintenance(expected_state=None):
    before=state()
    if expected_state is not None and before!=expected_state:
        raise RuntimeError('Runtime changed before maintenance.')
    if before.get('schema',{}).get('dirty'):raise RuntimeError('Dirty migration state; refuse maintenance mutation.')
    check=DRAINED_SQL if before.get('deployment_hold') else "SELECT NOT EXISTS (SELECT FROM notification_delivery_intents WHERE status='PENDING')"
    guarded_runtime_update(before, 'migration_hold=true', check)
    if not maintenance_matches(before,state()):raise RuntimeError('Dispatch state changed; leave maintenance held and inspect.')
    return before


def leave_maintenance(before):
    if not maintenance_matches(before,state()):raise RuntimeError('Unrelated hold/policy/schema changed; refusing to reopen.')
    if not before['migration_hold']:
        guarded_runtime_update({**before,'migration_hold':True}, 'migration_hold=false')


def clone_args(role,image,spec):
    h=spec['HostConfig'];mounts=spec['Mounts'];volume=ROLES[role][0]
    if not re.fullmatch(r'sha256:[0-9a-f]{64}',image):raise RuntimeError('Immutable image ID required.')
    if h['Privileged'] or h['NetworkMode']!='host' or not h['ReadonlyRootfs'] or h.get('CapAdd') or h.get('CapDrop')!=['ALL'] or 'no-new-privileges' not in h.get('SecurityOpt',[]) or spec['Config'].get('Cmd'):
        raise RuntimeError('Unexpected runtime security/command configuration.')
    protected=[m for m in mounts if m['Type']=='volume' and m.get('Name')==volume
               and m['Destination']=='/etc/hello' and not m['RW']]
    if len(protected)!=1:
        raise RuntimeError('Unexpected active protected policy mount.')
    overrides=[m for m in mounts if m not in protected]
    filename={'server':'mobile-policy.json','scheduler':'scheduler.json','admission':'worker.json'}.get(role)
    extra=[]
    if overrides:
        if len(overrides)!=1 or not filename:raise RuntimeError('Unexpected staging policy override.')
        mount=overrides[0]
        source=mount['Source']
        if (mount['Type']!='bind' or mount['RW'] or mount['Destination']!='/etc/hello/'+filename
                or not re.fullmatch(r'/etc/hello/[a-z0-9-]+-generation-[1-9][0-9]*/'+re.escape(filename),source)):
            raise RuntimeError('Unexpected staging policy override.')
        extra=['--mount',f"type=bind,src={source},dst={mount['Destination']},readonly"]
    return ['docker','create','--name','hello-staging-'+role,'--restart','unless-stopped','--network','host','--read-only',
        '--cap-drop','ALL','--security-opt','no-new-privileges','--pids-limit',str(h['PidsLimit']),
        '--memory',str(h['Memory']),'--cpus',str(h['NanoCpus']/1e9),'--log-opt','max-size=10m','--log-opt','max-file=3',
        '--mount',f'type=volume,src={volume},dst=/etc/hello,readonly',*extra,image]


@contextlib.contextmanager
def lock(nonblocking=False,name="operations.lock",timeout=None):
    if socket.gethostname()!='srv-kafka':raise RuntimeError('Run remote operations only on srv-kafka.')
    ROOT.mkdir(mode=0o700,exist_ok=True);os.chmod(ROOT,0o700)
    with (ROOT/name).open('a') as f:
        if timeout is None:fcntl.flock(f,fcntl.LOCK_EX|(fcntl.LOCK_NB if nonblocking else 0))
        else:
            deadline=time.monotonic()+timeout
            while True:
                try:
                    fcntl.flock(f,fcntl.LOCK_EX|fcntl.LOCK_NB);break
                except BlockingIOError:
                    if time.monotonic()>=deadline:raise TimeoutError('Operations lock wait timed out.')
                    time.sleep(.1)
        yield
