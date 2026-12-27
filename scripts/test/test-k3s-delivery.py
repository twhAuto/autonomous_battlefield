"""Exercise actual delivery entry points with isolated external command doubles."""
import hashlib
import importlib.util
import json
import os
import ssl
from pathlib import Path
import shutil
import subprocess
import tempfile
import time
import unittest

ROOT = Path(__file__).resolve().parents[2]
APPLICATION = Path(os.environ.get('BATTLEFIELD_APPLICATION_DIR') or ROOT)
BACKEND = 'ghcr.io/test/backend@sha256:' + 'a' * 64
# age's documented example public key; the fake age below only checks it is passed.
RECIPIENT = 'age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p'
FRONTEND = 'ghcr.io/test/frontend@sha256:' + 'b' * 64


class DeliveryTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.kubectl = shutil.which('kubectl')
        cls.ca_bundle = ssl.get_default_verify_paths().cafile
        if not cls.kubectl:
            raise RuntimeError('K3s delivery tests require kubectl for real Kustomize rendering')
        if not cls.ca_bundle or not Path(cls.ca_bundle).is_file():
            raise RuntimeError('K3s delivery tests require a system TLS CA bundle')

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix='bf-k3s-delivery-')
        self.addCleanup(self.tmp.cleanup)
        self.directory = Path(self.tmp.name)
        self.project = self.directory / 'project'
        for name in ('scripts', 'infra/k3s', 'infra/deploy'):
            shutil.copytree(ROOT / name, self.project / name, ignore=shutil.ignore_patterns('__pycache__'))
        self.application = self.directory / 'application'
        self.separate_application()
        # Use the real interprocess lock, scoped to the disposable controller home.
        lock = self.project / 'scripts/infra/operation-lock.py'
        lock.write_text('import pathlib,runpy\npathlib.Path.home=lambda:pathlib.Path(' + repr(str(self.directory)) + ')\n'
                        'runpy.run_path(' + repr(str(ROOT / 'scripts/infra/operation-lock.py')) + ',run_name="__main__")\n')
        self.profile = self.directory / 'deployment.env'
        self.kubeconfig = self.directory / 'kubeconfig'
        self.kubeconfig.touch()
        self.ca = self.directory / 'ca.pem'
        self.ca.write_bytes(Path(self.ca_bundle).read_bytes())
        self.profile.write_text('BF_ENV=production\nBF_DRIVER=k3s\nBF_CONTEXT=fixture\nBF_CLUSTER=node\nBF_UID=uid\n'
                                'BF_URL=https://play.example.com\nBF_KUBECONFIG=kubeconfig\nBF_KUBELET_CA_FILE=ca.pem\n'
                                'BF_BACKUP_RECIPIENT=' + RECIPIENT + '\n')
        (self.directory / '.env').write_text('POSTGRES_DB=battlefield\nPOSTGRES_USER=battlefield\nPOSTGRES_PASSWORD=synthetic\n'
            'DATABASE_URL=postgres://battlefield:synthetic@battlefield-postgres:5432/battlefield\nBATTLEFIELD_AUTH_MODE=cloudflare\n'
            'BATTLEFIELD_ACCESS_ISSUER=https://fixture.cloudflareaccess.com\nBATTLEFIELD_ACCESS_AUDIENCE=' + 'c'*64 + '\n'
            'BATTLEFIELD_PUBLIC_ORIGIN=https://play.example.com\nBATTLEFIELD_ACCESS_ROLES={"admin":["owner@example.com"]}\n'
            'BATTLEFIELD_AGENT_SECRET=' + 'd'*32 + '\nBATTLEFIELD_MCP_CAPABILITY_SECRET=' + 'e'*32 + '\n')
        (self.directory / 'config.json').write_text('{"auths":{}}')
        self.log = self.directory / 'commands.jsonl'
        self.log.touch()
        self.bins = self.directory / 'bin'
        self.bins.mkdir()
        self.command('kind', 'raise SystemExit("Kind must never be called for K3s")')
        # Stands in for age: the reversed bytes behind a header prove no plaintext reaches disk.
        self.command('age', '''
if os.environ.get('AGE_FAIL'): sys.exit(1)
assert args==['--encrypt','--recipient',RECIPIENT], args
sys.stdout.buffer.write(b'age-encryption.org/v1\\n'+sys.stdin.buffer.read()[::-1])
''', {'RECIPIENT': RECIPIENT})
        self.command('git', 'print("f"*40)')
        self.command('docker', '''
if 'verify' in args:
    if os.environ.get('SIGNATURE_FAIL'): sys.exit(5)
    print(json.dumps([{'optional': {'revision': 'f'*40}}]))
elif 'verify-attestation' in args:
    if os.environ.get('ATTESTATION_FAIL'): sys.exit(6)
    print('{}')
elif args[0] == 'login':
    Path(os.environ['DOCKER_CONFIG'], 'config.json').write_text('{"auths":{}}')
    sys.stdin.read()
elif args[0] != 'logout':
    raise SystemExit('K3s requires no Docker cluster operations')
''')
        pins = json.loads((ROOT / 'infra/k3s/pins.json').read_text())
        self.command('kubectl', '''
text=' '.join(args)
if 'get namespace kube-system' in text: print(os.environ.get('LIVE_UID','uid'))
elif 'get nodes' in text:
    if 'jsonpath=' in text: print('node')
    else: print(json.dumps({'items':[{'metadata':{'name':'node'}, 'status':{'nodeInfo':{'kubeletVersion':os.environ.get('K3S_VERSION',PINS['k3s']['version'])}, 'conditions':[{'type':'Ready','status':'True'}]}}]}))
elif 'get storageclass' in text:
    print(json.dumps({'provisioner':'rancher.io/local-path','reclaimPolicy':os.environ.get('RECLAIM','Retain'),'volumeBindingMode':'WaitForFirstConsumer','parameters':{'nodePath':'/srv/battlefield/storage'}}))
elif 'get deployment envoy-gateway' in text or 'get deployment kyverno-admission-controller' in text:
    envoy='envoy-gateway' in text
    image='envoyproxy/gateway:'+PINS['envoy']['version'] if envoy else 'reg.kyverno.io/kyverno/kyverno:'+PINS['kyverno']['version']
    print(json.dumps({'metadata':{'generation':1},'spec':{'replicas':1,'template':{'spec':{'containers':[{'image':image}]}}},'status':{'observedGeneration':1,'updatedReplicas':1,'readyReplicas':int(os.environ.get('CONTROLLER_READY','1')),'availableReplicas':1}}))
elif 'get deployment/' in text and '.image}' in text:
    print(FRONTEND if 'battlefield-frontend' in text else BACKEND)
elif 'get deployments' in text and '-o json' in text:
    names=['api','engine','agent','ai-gateway','frontend']
    print(json.dumps({'items':[{'metadata':{'name':'battlefield-'+n,'generation':1},'spec':{'replicas':1,'template':{'spec':{'containers':[{'name':n,'image':FRONTEND if n=='frontend' else BACKEND}]}}},'status':{'observedGeneration':1,'updatedReplicas':1,'readyReplicas':1}} for n in names]}))
elif args[0]=='kustomize': sys.exit(subprocess.run([REAL_KUBECTL,*args]).returncode)
elif ' apply -k ' in ' '+text+' ':
    directory=Path(args[args.index('-k')+1])
    result=subprocess.run([REAL_KUBECTL,'kustomize',str(directory)],capture_output=True,text=True,check=True)
    Path(os.environ['FIXTURE'],directory.name+'.yaml').write_text(result.stdout)
elif 'exec battlefield-postgres-0' in text and 'psql' in text:
    if os.environ.get('DATABASE_UNAVAILABLE'): sys.exit(1)
    print(os.environ.get('MIGRATIONS','[0,1]'))
elif 'pg_dump' in text or 'pg_restore' in text:
    step='pg_dump' if 'pg_dump' in text else 'pg_restore'
    if os.environ.get('STALL')==step:
        import time
        if os.environ.get('STALL_TRANSPORT'): time.sleep(60)
        # Like the pod's BusyBox timeout: stop after the seconds it was given.
        remote=args[args.index('--')+1:]
        assert remote[0]=='timeout', remote
        time.sleep(int(remote[1])); sys.exit(143)
    if step=='pg_dump': print('synthetic dump')
    else:
        # The real pg_restore --list stops after the table of contents; the script must drain the rest.
        assert 'cat >/dev/null' in text, text
        sys.stdin.read()
elif 'create secret' in text: print('{}')
elif 'config view' in text: print('synthetic-kubeconfig')
elif 'get pvc' in text: print('{"items":[]}')
elif 'rollout status' in text and 'ROLLOUT_FAILS' in os.environ and os.environ['ROLLOUT_FAILS'] in text: sys.exit(1)
elif 'logs' in args and 'app.kubernetes.io/component=api' in args:
    if os.environ.get('API_LOGS_UNAVAILABLE'): sys.exit(1)
    print(os.environ.get('API_LOGS',''))
elif 'get job battlefield-kibana-setup' in text: print('Complete=True')
elif 'exec deployment/battlefield-elasticsearch' in text: print('{"cluster_uuid":"store-a"}')
elif 'get deployment/battlefield-kibana' in text: print(os.environ.get('KIBANA_RECORD',''),end='')
elif 'get services' in text: print(os.environ.get('GATEWAY_SERVICES','envoy-battlefield-local'))
elif 'port-forward' in args:
    import time
    time.sleep(60)
elif 'apply' in args and '-f' in args and args[args.index('-f')+1]=='-': sys.stdin.read()
''', {'PINS':pins, 'REAL_KUBECTL':self.kubectl, 'BACKEND':BACKEND, 'FRONTEND':FRONTEND})
        excluded = ('BF_', 'BATTLEFIELD_', 'DEPLOY_', 'KUBERNETES_', 'KIND_', 'DOCKER_', 'SMOKE_', 'BACKEND_', 'FRONTEND_')
        self.env = {k:v for k,v in os.environ.items() if not k.startswith(excluded) and k not in
                    ('KUBECONFIG','CLUSTER_DRIVER','IMAGE_SOURCE','ENFORCE_SUPPLY_CHAIN_POLICY','TARGET_URL','ZAP_TARGET_URL','LANGFUSE_ENABLED')}
        self.env.update(PATH=str(self.bins)+':'+os.environ['PATH'], FIXTURE=str(self.directory), CALLS=str(self.log),
            BATTLEFIELD_APPLICATION_DIR=str(self.application), BATTLEFIELD_ENV_FILE=str(self.profile), DEPLOY_ENV='production', BACKEND_IMAGE_REF=BACKEND,
            FRONTEND_IMAGE_REF=FRONTEND, GHCR_USER='fixture', GHCR_TOKEN='synthetic', DOCKER_CONFIG=str(self.directory),
            COSIGN_PUBLIC_KEY_FILE=str(self.ca), VERIFY_ARTIFACT_DIR=str(self.directory/'verification'),
            BATTLEFIELD_BACKUP_DIR=str(self.directory/'backups'), LANGFUSE_ENABLED='0', ROLLOUT_TIMEOUT='10s')

    def separate_application(self):
        """Keep the application's files in a checkout of their own, so that delivery finds them only there."""
        manifests = subprocess.run(['bash', '-c', 'source "$1"; printf "%s\n" "${application_manifests[@]}"', '_',
                                    str(ROOT / 'scripts/lib/application-files.sh')],
                                   env=os.environ | {'BATTLEFIELD_APPLICATION_DIR': str(APPLICATION)},
                                   check=True, capture_output=True, text=True).stdout.split()
        for name in (*manifests, 'backend/settings'):
            shutil.copytree(APPLICATION / name, self.application / name)
            shutil.rmtree(self.project / name, ignore_errors=True)
        rules = 'scripts/lib/application-rules.cjs'
        (self.application / rules).parent.mkdir(parents=True)
        shutil.copy(APPLICATION / rules, self.application / rules)
        (self.project / rules).unlink(missing_ok=True)

    def command(self, name, code, values=None):
        p=self.bins/name
        p.write_text('#!/usr/bin/env python3\nimport json,os,sys,subprocess\nfrom pathlib import Path\nargs=sys.argv[1:]\n'
            'with open(os.environ["CALLS"],"a") as stream: stream.write(json.dumps([Path(sys.argv[0]).name,*args])+"\\n")\n'
            + ''.join(k+'='+repr(v)+'\n' for k,v in (values or {}).items())+code)
        p.chmod(0o755)

    def run_script(self, name, *args, ok=True, **settings):
        self.log.write_text('')
        result=subprocess.run(['bash',str(self.project/'scripts/cd'/name),*args], env=self.env|settings,
                              capture_output=True,text=True,timeout=45)
        self.assertEqual(result.returncode==0,ok,(result.stdout,result.stderr))
        self.calls=[json.loads(line) for line in self.log.read_text().splitlines()]
        return result

    def live_forwards(self):
        fake=str(self.bins/'kubectl').encode()
        live=[]
        for entry in Path('/proc').iterdir():
            try: arguments=(entry/'cmdline').read_bytes().split(b'\0')
            except OSError: continue
            if fake in arguments and b'port-forward' in arguments: live.append(entry.name)
        return live

    def test_k3s_full_delivery_uses_retained_overlays_without_kind_or_controller_install(self):
        self.run_script('deploy.sh','f'*40)
        self.assertFalse(any(c[0]=='kind' for c in self.calls))
        self.assertFalse(any('https://github.com/kyverno' in ' '.join(c) for c in self.calls))
        self.assertFalse(any('terraform' in c or 'ansible-playbook' in c for c in self.calls))
        # The revision to deploy is looked up in the application's history.
        self.assertEqual({tuple(c[1:3]) for c in self.calls if c[0]=='git'},{('-C',str(self.application))})
        infrastructure=(self.directory/'infrastructure.yaml').read_text()
        self.assertIn('catalogProfile: openai-api', infrastructure)
        self.assertIn('storageClassName: battlefield-retained',infrastructure)
        self.assertIn('storage: 10Gi',infrastructure)
        self.assertIn(BACKEND,(self.directory/'migration.yaml').read_text())
        self.assertIn(FRONTEND,(self.directory/'application.yaml').read_text())
        self.assertTrue(any('pg_dump' in ' '.join(c) for c in self.calls))
        self.assertTrue(any('pg_restore' in ' '.join(c) for c in self.calls))

    def test_production_delivery_never_touches_monitoring(self):
        monitoring=('observability','logging','kibana','elasticsearch','grafana','prometheus','tempo','collector','fluent')
        for components in ('all','infrastructure,backend,frontend,gateway,network-policy'):
            with self.subTest(components=components):
                self.run_script('deploy.sh','f'*40,DEPLOY_COMPONENTS=components)
                applied={path.stem for path in self.directory.glob('*.yaml')}
                self.assertEqual(applied,{'infrastructure','migration','application','gateway'})
                touched=[c for c in self.calls if c[0]=='kubectl' and any(name in ' '.join(c) for name in monitoring)]
                self.assertEqual(touched,[])
        for components in ('observability','backend,observability'):
            with self.subTest(components=components):
                result=self.run_script('deploy.sh','f'*40,ok=False,DEPLOY_COMPONENTS=components)
                self.assertIn('battlefield-platform/observability',result.stderr)
                self.assertFalse(any('apply' in c for c in self.calls))

    def run_monitoring(self, action, *args, locked=True, **settings):
        script=str(self.project/'scripts/cd/observability.sh')
        command=[script,action,*args]
        if locked: command=['python3',str(self.project/'scripts/infra/operation-lock.py'),'--',*command]
        self.log.write_text('')
        result=subprocess.run(command,env=self.env|settings,capture_output=True,text=True,timeout=45)
        self.calls=[json.loads(line) for line in self.log.read_text().splitlines()]
        return result

    def test_monitoring_rolls_out_alone_without_application_secrets_and_under_the_operation_lock(self):
        (self.directory/'.env').unlink()
        rendered=self.directory/'rendered'
        rendered.mkdir()
        result=self.run_monitoring('render',str(rendered),locked=False)
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertFalse(any('apply' in c for c in self.calls))
        result=self.run_monitoring('rollout',locked=False)
        self.assertNotEqual(result.returncode,0)
        self.assertIn('Missing inherited operation lock',result.stderr)
        self.assertFalse(any('apply' in c for c in self.calls))
        result=self.run_monitoring('rollout')
        self.assertEqual(result.returncode,0,result.stderr)
        for part in ('observability','logging-collector'):
            # What a plan compares is what a rollout applies.
            self.assertEqual((rendered/(part+'.yaml')).read_text(),(self.directory/(part+'.yaml')).read_text())
        self.assertEqual((rendered/'kibana-setup.yaml').read_text(),(ROOT/'infra/deploy/base/observability/kibana/setup-job.yaml').read_text())
        manifest=(self.directory/'observability.yaml').read_text()
        self.assertIn('storageClassName: battlefield-retained',manifest)
        self.assertIn('insecure_skip_verify: false',manifest)
        self.assertNotIn('insecure_skip_verify: true',manifest)
        self.assertFalse(any((self.directory/(part+'.yaml')).exists() for part in ('infrastructure','migration','application','gateway')))

    def test_repeated_rollout_leaves_kibana_and_its_setup_alone(self):
        setup=hashlib.sha256((ROOT/'infra/deploy/base/observability/kibana/setup-job.yaml').read_bytes()).hexdigest()
        for record,needs in (('','restart'),('store-a '+setup,'unchanged'),('store-b '+setup,'restart')):
            with self.subTest(record=record):
                self.assertEqual(self.run_monitoring('kibana-needs',locked=False,KIBANA_RECORD=record).stdout,needs+'\n')
                self.assertFalse(any(verb in c for c in self.calls for verb in ('annotate','delete','apply','restart')))
                self.assertEqual(self.run_monitoring('rollout',KIBANA_RECORD=record).returncode,0)
                restarted=needs=='restart'
                calls=[' '.join(c) for c in self.calls]
                self.assertEqual(any('rollout restart deployment/battlefield-kibana' in c for c in calls),restarted)
                self.assertEqual(any('delete job battlefield-kibana-setup' in c for c in calls),restarted)
                self.assertEqual(any('kibana-setup=store-a '+setup in c for c in calls),restarted)

    def test_collector_declares_the_health_port_its_probes_use(self):
        manifest=(ROOT/'infra/deploy/base/observability/otel-collector/deployment.yaml').read_text()
        self.assertIn('port: health',manifest)
        self.assertIn('{name: health, containerPort: 13133}',manifest)

    def test_configuration_only_preserves_verified_images_and_component_selection(self):
        self.run_script('deploy.sh','f'*40,DEPLOY_COMPONENTS='application',BACKEND_IMAGE_REF='',FRONTEND_IMAGE_REF='')
        self.assertIn(BACKEND,(self.directory/'application.yaml').read_text())
        self.assertFalse((self.directory/'migration.yaml').exists())
        self.assertFalse((self.directory/'observability.yaml').exists())
        self.assertTrue(any('verify' in c for c in self.calls))

    def test_wrong_identity_driver_platform_and_supply_chain_fail_before_mutation(self):
        for settings in ({'LIVE_UID':'other'},{'CLUSTER_DRIVER':'kind'},{'K3S_VERSION':'wrong'},
                         {'RECLAIM':'Delete'},{'CONTROLLER_READY':'0'},{'IMAGE_SOURCE':'local'},{'SIGNATURE_FAIL':'1'},
                         {'ATTESTATION_FAIL':'1'},{'GHCR_TOKEN':''},{'KIND_CLUSTER_NAME':'old'},{'BACKUP_TIMEOUT':'5m'}):
            with self.subTest(settings=settings):
                self.run_script('deploy.sh','f'*40,ok=False,**settings)
                self.assertFalse(any(any(v in c for v in ['apply','delete','patch','create']) for c in self.calls),self.calls)

    def test_stalled_backup_fails_fast_without_migration_or_partial_dump(self):
        # The pod's deadline ends a stalled step; the local deadline (15 s later) ends a stalled exec stream.
        for step,transport,label,limit in (('pg_dump','','pg_dump',10),('pg_restore','','pg_restore --list',10),
                                           ('pg_dump','1','pg_dump',30)):
            with self.subTest(step=step,transport=bool(transport)):
                started=time.monotonic()
                result=self.run_script('deploy.sh','f'*40,ok=False,STALL=step,STALL_TRANSPORT=transport,BACKUP_TIMEOUT='1s')
                self.assertLess(time.monotonic()-started,limit)
                self.assertIn(f'Database backup failed: {label} did not finish within 1s; refusing migration.',result.stderr)
                self.assertFalse((self.directory/'migration.yaml').exists())
                self.assertFalse(any('battlefield-migrate' in c for c in self.calls))
                self.assertEqual(list((self.directory/'backups').iterdir()),[])
                self.assertTrue(any(c[3:6]==['get','pod','battlefield-postgres-0'] for c in self.calls),self.calls)
                sessions=[' '.join(c) for c in self.calls if 'pg_stat_activity' in ' '.join(c)]
                self.assertTrue(sessions)
                self.assertNotIn('query',sessions[0].split('from pg_stat_activity')[0])

    def test_backup_is_encrypted_and_keeps_only_the_newest_three_dumps(self):
        backups=self.directory/'backups'
        backups.mkdir(mode=0o700)
        older=['pre-migration-20260101T000000Z.aaaaaa.dump.age','pre-migration-20260102T000000Z.bbbbbb.dump.age',
               'pre-migration-20260103T000000Z.cccccc.dump.age']
        for name in [*older,'pre-migration-20251201T000000Z.dddddd.dump','notes.txt']:
            (backups/name).write_text('old')
        result=self.run_script('deploy.sh','f'*40)
        remaining=sorted(path.name for path in backups.iterdir())
        dumps=[name for name in remaining if name.endswith('.dump.age')]
        self.assertEqual(len(dumps),3,remaining)
        self.assertEqual(dumps[:2],older[1:])
        self.assertEqual(sorted(set(remaining)-set(dumps)),['notes.txt'])
        latest=backups/dumps[2]
        self.assertEqual(latest.read_bytes(),b'age-encryption.org/v1\n'+b'synthetic dump\n'[::-1])
        self.assertEqual(latest.stat().st_mode & 0o777,0o600)
        self.assertIn(f'Database backup verified and encrypted: {latest}',result.stdout)
        self.assertTrue(any('battlefield-migrate' in c for c in self.calls))

    def test_backup_without_a_recipient_or_with_failed_encryption_refuses_migration(self):
        profile=self.profile.read_text()
        for name,settings,message in (('missing recipient',{},'BF_BACKUP_RECIPIENT in the deployment profile is not an age public key'),
                                      ('failed encryption',{'AGE_FAIL':'1'},'age could not encrypt the dump')):
            with self.subTest(name):
                self.profile.write_text(profile if settings else profile.replace('BF_BACKUP_RECIPIENT='+RECIPIENT+'\n',''))
                result=self.run_script('deploy.sh','f'*40,ok=False,**settings)
                self.assertIn(f'Database backup failed: {message}; refusing migration.',result.stderr)
                self.assertFalse(any('battlefield-migrate' in c for c in self.calls))
                self.assertEqual(list((self.directory/'backups').iterdir()) if (self.directory/'backups').exists() else [],[])

    def test_recovery_requires_matching_database_and_keeps_uid_guard(self):
        self.run_script('production-recovery.sh','record','f'*40)
        record=json.loads((self.directory/'recovery.json').read_text())
        self.assertEqual(record['database_migrations'],[0,1])
        self.run_script('rollback.sh',BACKEND,FRONTEND,BATTLEFIELD_ACCESS_COMPATIBLE_BACKEND_DIGEST=BACKEND)
        self.assertEqual(sum('set' in c and 'image' in c for c in self.calls),5)
        self.run_script('rollback.sh',BACKEND,FRONTEND,ok=False,MIGRATIONS='[0,1,2]',BATTLEFIELD_ACCESS_COMPATIBLE_BACKEND_DIGEST=BACKEND)
        self.assertFalse(any('set' in c and 'image' in c for c in self.calls))

    def test_running_images_are_captured_without_mutation_and_keep_identity_guard(self):
        output=self.directory/'artifacts/deployment/rollback-images.env'
        self.run_script('capture-rollback-images.sh',str(output))
        self.assertEqual(output.read_text(),
            f'PREVIOUS_BACKEND_IMAGE_REF={BACKEND}\nPREVIOUS_FRONTEND_IMAGE_REF={FRONTEND}\n')
        self.assertFalse(any(any(v in c for v in ['apply','delete','patch','set']) for c in self.calls),self.calls)
        output.unlink()
        self.run_script('capture-rollback-images.sh',str(output),ok=False,LIVE_UID='other')
        self.assertFalse(output.exists())
        self.run_script('capture-rollback-images.sh',ok=False)
        self.assertEqual(self.calls,[])

    def test_failed_verification_rolls_back_only_application_changes_with_both_digests(self):
        self.run_script('production-recovery.sh','record','f'*40)
        refs={'PREVIOUS_BACKEND_IMAGE_REF':BACKEND,'PREVIOUS_FRONTEND_IMAGE_REF':FRONTEND,
              'BATTLEFIELD_ACCESS_COMPATIBLE_BACKEND_DIGEST':BACKEND}
        for components in ('all','frontend,application','migration,backend,application'):
            with self.subTest(components=components):
                self.run_script('rollback-on-failed-verification.sh',DEPLOY_COMPONENTS=components,**refs)
                self.assertEqual(sum('set' in c and 'image' in c for c in self.calls),5)
        for components in ('infrastructure','observability','gateway','migration'):
            with self.subTest(components=components):
                result=self.run_script('rollback-on-failed-verification.sh',DEPLOY_COMPONENTS=components,**refs)
                self.assertIn('did not change application images',result.stdout)
                self.assertEqual(self.calls,[])
        for missing in ({'PREVIOUS_BACKEND_IMAGE_REF':''},{'PREVIOUS_FRONTEND_IMAGE_REF':'ghcr.io/test/frontend:latest'}):
            with self.subTest(missing=missing):
                result=self.run_script('rollback-on-failed-verification.sh',DEPLOY_COMPONENTS='all',**(refs|missing))
                self.assertIn('not both available',result.stdout)
                self.assertEqual(self.calls,[])
        # A refused rollback still fails the build so the operator sees it.
        self.run_script('rollback-on-failed-verification.sh',ok=False,DEPLOY_COMPONENTS='all',MIGRATIONS='[0,1,2]',**refs)
        self.assertFalse(any('set' in c and 'image' in c for c in self.calls))

    def test_failed_verification_reports_auth_failure_reasons_before_rolling_back(self):
        self.run_script('production-recovery.sh','record','f'*40)
        refs={'PREVIOUS_BACKEND_IMAGE_REF':BACKEND,'PREVIOUS_FRONTEND_IMAGE_REF':FRONTEND,
              'BATTLEFIELD_ACCESS_COMPATIBLE_BACKEND_DIGEST':BACKEND,'DEPLOY_COMPONENTS':'all'}
        def line(pod,**event):
            return f'[pod/{pod}/api] '+json.dumps({'time':'2026-11-02T05:43:18.123Z','actor_id':'owner@example.com',
                                                   'path':'/v1/secret-path','authorization':'secret-token',**event})
        logs='\n'.join([
            line('battlefield-api-1',event='http_request_completed',auth_failure='jwks_timeout'),
            line('battlefield-api-1',event='http_request_completed',auth_failure='jwks_timeout'),
            line('battlefield-api-1',event='http_request_completed',auth_failure=''),
            line('battlefield-api-2',event='access_keys_load_failed',reason='jwks_dns_failed'),
            line('battlefield-api-2',event='league_failed',reason='unrelated_reason'),
            line('battlefield-api-2',event='http_request_completed',auth_failure='secret-token owner@example.com'),
            '[pod/battlefield-api-2/api] panic: secret-token'])
        result=self.run_script('rollback-on-failed-verification.sh',API_LOGS=logs,**refs)
        self.assertIn('  battlefield-api-1: jwks_timeout x2, last at 2026-11-02T05:43:18\n'
                      '  battlefield-api-2: jwks_dns_failed x1, last at 2026-11-02T05:43:18\n',result.stdout)
        for private in ('secret','owner@example.com','unrelated_reason'):
            self.assertNotIn(private,result.stdout+result.stderr)
        read=next(i for i,c in enumerate(self.calls) if 'logs' in c)
        changed=[i for i,c in enumerate(self.calls) if 'set' in c and 'image' in c]
        self.assertEqual(len(changed),5)
        self.assertLess(read,changed[0])
        self.assertIn('none recorded',self.run_script('rollback-on-failed-verification.sh',**refs).stdout)
        # Unreadable logs must not stop the rollback.
        result=self.run_script('rollback-on-failed-verification.sh',API_LOGS_UNAVAILABLE='1',**refs)
        self.assertIn('API logs could not be read',result.stderr)
        self.assertEqual(sum('set' in c and 'image' in c for c in self.calls),5)

    def test_failed_rollout_reports_auth_failure_reasons_before_rolling_back(self):
        self.run_script('production-recovery.sh','record','f'*40)
        logs='[pod/battlefield-api-2/api] '+json.dumps({'time':'2026-11-02T05:43:18Z','event':'access_keys_load_failed','reason':'jwks_timeout'})
        result=self.run_script('deploy.sh','f'*40,ok=False,ROLLBACK_ON_FAILURE='1',ROLLOUT_FAILS='battlefield-api',API_LOGS=logs,
                               BATTLEFIELD_ACCESS_COMPATIBLE_BACKEND_DIGEST=BACKEND)
        self.assertIn('battlefield-api-2: jwks_timeout x1',result.stdout)
        read=next(i for i,c in enumerate(self.calls) if 'app.kubernetes.io/component=api' in c)
        failed=next(i for i,c in enumerate(self.calls) if 'status' in c and 'deployment/battlefield-api' in c)
        self.assertLess(failed,read)
        restored=[i for i,c in enumerate(self.calls) if 'set' in c and 'image' in c]
        self.assertEqual(len(restored),5,result.stderr)
        self.assertLess(read,restored[0])

    def test_unknown_database_disables_rollback_without_blocking_forward_delivery(self):
        self.run_script('production-recovery.sh','record','f'*40)
        record=self.directory/'recovery.json'
        original=record.read_bytes()
        for settings in ({'DATABASE_UNAVAILABLE':'1'},{'MIGRATIONS':'[]'},{'MIGRATIONS':'invalid-json'}):
            result=self.run_script('production-recovery.sh','read',BACKEND,FRONTEND,**settings)
            self.assertEqual(result.stdout.strip(),'')
            self.run_script('rollback.sh',BACKEND,FRONTEND,ok=False,
                BATTLEFIELD_ACCESS_COMPATIBLE_BACKEND_DIGEST=BACKEND,**settings)
            self.assertFalse(any('set' in c and 'image' in c for c in self.calls))
            self.run_script('production-recovery.sh','record','f'*40,ok=False,**settings)
            self.assertEqual(record.read_bytes(),original)
        self.run_script('production-recovery.sh','invalid',ok=False)
        self.assertEqual(self.calls,[])

    def test_applied_migrations_are_printed_without_a_recovery_record(self):
        result=self.run_script('production-recovery.sh','migrations',MIGRATIONS='[0,1,2]')
        self.assertEqual(json.loads(result.stdout),[0,1,2])
        self.assertFalse((self.directory/'recovery.json').exists())
        self.run_script('production-recovery.sh','migrations',ok=False,DATABASE_UNAVAILABLE='1')

    def test_recovery_keeps_identity_and_storage_guards_during_controller_restart(self):
        self.run_script('production-recovery.sh','record','f'*40)
        self.run_script('rollback.sh',BACKEND,FRONTEND,CONTROLLER_READY='0',K3S_VERSION='upgrading',
                        BATTLEFIELD_ACCESS_COMPATIBLE_BACKEND_DIGEST=BACKEND)
        self.assertEqual(sum('set' in c and 'image' in c for c in self.calls),5)
        for settings in ({'LIVE_UID':'other'},{'RECLAIM':'Delete'}):
            self.run_script('rollback.sh',BACKEND,FRONTEND,ok=False,CONTROLLER_READY='0',
                            BATTLEFIELD_ACCESS_COMPATIBLE_BACKEND_DIGEST=BACKEND,**settings)
            self.assertFalse(any('set' in c and 'image' in c for c in self.calls))

    def test_smoke_selects_k3s_gateway_and_rejects_ambiguous_services(self):
        self.command('curl','pass')
        result=self.run_script('smoke-test.sh',ok=False,SMOKE_TEST_OBSERVABILITY='1')
        # Stop at the existing production-auth guard, after the private forwards.
        self.assertIn('refuses a non-Cloudflare',result.stderr)
        forwards=[c for c in self.calls if 'port-forward' in c]
        self.assertTrue(any('service/envoy-battlefield-local' in c and '18888:80' in c for c in forwards))
        self.assertFalse(any('8888:80' in c for c in forwards))
        self.assertTrue(any('--context' in c and 'fixture' in c for c in forwards))
        # Cleanup must stop the kubectl forwards themselves, not only wrapper subshells.
        self.assertEqual(self.live_forwards(),[])
        for services in ('','one two'):
            self.run_script('smoke-test.sh','monitoring',ok=False,GATEWAY_SERVICES=services)
            self.assertFalse(any('port-forward' in c for c in self.calls))

    def test_registration_reuses_platform_without_docker_and_refuses_overwrite(self):
        target=self.directory/'registration'
        settings=dict(BATTLEFIELD_CONFIG_DIR=str(target),BATTLEFIELD_ENV_FILE=str(target/'deployment.env'),
                      KUBELET_CA_FILE=str(self.ca),TARGET_URL='https://play.example.com',BACKUP_RECIPIENT=RECIPIENT)
        self.run_script('setup-environment.sh','production','default','k3s',**settings)
        self.assertIn('BF_DRIVER=k3s',(target/'deployment.env').read_text())
        self.assertIn('BF_BACKUP_RECIPIENT='+RECIPIENT+'\n',(target/'deployment.env').read_text())
        self.assertEqual((target/'kubelet-ca.crt').read_bytes(),self.ca.read_bytes())
        self.assertFalse(any(c[0] in ('docker','kind') for c in self.calls))
        before=(target/'deployment.env').read_bytes()
        self.run_script('setup-environment.sh','production','default','k3s',ok=False,**settings)
        self.assertEqual((target/'deployment.env').read_bytes(),before)


if __name__=='__main__':
    unittest.main()
