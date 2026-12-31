#!/usr/bin/env python3
"""The local cluster scripts touch only the registered cluster and keep its data.

Command doubles replace Docker, Kind, curl and the cluster; `kubectl kustomize` is real.
"""
import base64
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
DEV = 'scripts/dev'
MUTATIONS = (' apply ', ' delete ', ' exec ', ' rollout restart ', ' start ', ' create cluster ', ' load ', 'build-images')
# The kubectl double answers from the environment and keeps what is applied from a pipe.
DOUBLES = {
    'kubectl': r'''
if [[ "$1" == kustomize ]]; then exec "$REAL_KUBECTL" "$@"; fi
echo "kubectl $*" >>"$TEST_LOG"
case "$*" in
 *"get namespace kube-system"*) printf '%s' "${TEST_UID:-cluster-dev}" ;;
 *"apply -f -"*) n="$(ls "$TEST_APPLIED" | wc -l)"; cat >"$TEST_APPLIED/$n" ;;
 *"exec -i"*) cat >>"$TEST_LOG" ;;
 *"get pvc"*) printf '%s' "${TEST_VOLUME:-}" ;;
 *"get secret battlefield-database battlefield-auth"*) [[ -z "${TEST_SECRETS_UNREADABLE:-}" ]] || { echo 'connection refused' >&2; exit 1; } ;;
 *"get secret battlefield-auth -o json"*) printf '%s' "${TEST_LOGIN:-}" ;;
 *"get crd"*) [[ -z "${TEST_NO_GATEWAY:-}" ]] ;;
 *"wait --for=condition=complete"*) [[ -z "${TEST_MIGRATION_FAILS:-}" ]] ;;
esac
''',
    'docker': r'''
echo "docker $*" >>"$TEST_LOG"
case "$1" in
 context) echo unix:///var/run/docker.sock ;;
 ps) [[ "${TEST_STATE:-healthy}" == absent ]] || echo battlefield-control-plane ;;
 inspect) [[ "${TEST_STATE:-healthy}" == stopped ]] && echo false || echo true ;;
esac
''',
    'kind': r'''
echo "kind $*" >>"$TEST_LOG"
case "$1 $2" in 'get kubeconfig') echo fixture ;; 'get nodes') echo battlefield-control-plane ;; esac
''',
    'curl': r'''
echo "curl $*" >>"$TEST_LOG"
if [[ "$*" == *"--data-binary @-"* ]]; then cat >"$TEST_APPLIED/login"; fi
[[ -z "${TEST_REFUSED:-}" || "$*" != *"$TEST_REFUSED"* ]] || exit 22
''',
}


def login(**values):
    """The JSON of the login Secret in the cluster."""
    return json.dumps({'data': {key: base64.b64encode(value.encode()).decode() for key, value in values.items()}})


class LocalClusterTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix='battlefield-dev-environment-')
        self.addCleanup(directory.cleanup)
        self.tmp = Path(directory.name)
        self.log = self.tmp / 'commands'
        self.applied = self.tmp / 'applied'
        bins = self.tmp / 'bin'
        bins.mkdir()
        for name, text in DOUBLES.items():
            self.executable(bins / name, 'set -eu\n' + text)
        (self.tmp / 'kubeconfig').touch()
        self.profile = self.tmp / 'deployment.env'
        self.register()
        self.env = {key: value for key, value in os.environ.items()
                    if not key.startswith(('BF_', 'BATTLEFIELD_', 'DEPLOY_', 'KUBERNETES_', 'KIND_', 'DOCKER_', 'TEST_'))
                    and key not in ('KUBECONFIG', 'TARGET_URL', 'ROLLOUT_TIMEOUT')}
        self.env.update(PATH=f'{bins}:{os.environ["PATH"]}', BATTLEFIELD_ENV_FILE=str(self.profile), TEST_LOG=str(self.log),
                        TEST_APPLIED=str(self.applied), REAL_KUBECTL=shutil.which('kubectl'))
        # The scripts write to their own checkout, so each test gets a copy with one commit.
        self.project = self.tmp / 'project'
        for part in (DEV, 'backend/settings', 'infra/local/cluster', 'infra/deploy/base', 'infra/deploy/overlays/local'):
            shutil.copytree(ROOT / part, self.project / part, ignore=shutil.ignore_patterns('*.env'))
        for name in ('scripts/lib/application-rules.cjs', 'infra/deploy/kind.yaml'):
            (self.project / name).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(ROOT / name, self.project / name)
        (self.project / 'scripts/ci').mkdir()
        self.executable(self.project / 'scripts/ci/build-images.sh', 'echo "build-images" >>"$TEST_LOG"\n')
        for command in (('init', '-q'), ('add', '.'), ('-c', 'user.name=Test', '-c', 'user.email=test@example.invalid', 'commit', '-qm', 'fixture')):
            subprocess.run(['git', '-C', str(self.project), *command], check=True)
        self.commit = subprocess.run(['git', '-C', str(self.project), 'rev-parse', 'HEAD'], check=True, capture_output=True, text=True).stdout.strip()

    def register(self, **changes):
        settings = dict(BF_ENV='dev', BF_CONTEXT='battlefield-dev', BF_CLUSTER='battlefield', BF_UID='cluster-dev',
                        BF_DOCKER_HOST='unix:///var/run/docker.sock', BF_URL='http://battlefield.localhost:8888',
                        BF_KUBECONFIG='kubeconfig', BF_DISPOSABLE='0') | changes
        self.profile.write_text(''.join(f'{key}={value}\n' for key, value in settings.items()))

    def executable(self, path, text):
        path.write_text('#!/usr/bin/env bash\n' + text)
        path.chmod(0o755)

    def run_script(self, name, *args, error=None, unchanged=True, **env):
        """Run a script and return its commands. A refusal gives its reason and changes nothing."""
        self.log.write_text('')
        shutil.rmtree(self.applied, ignore_errors=True)
        self.applied.mkdir()
        result = subprocess.run(['bash', str(self.project / DEV / name), *args],
                                env=self.env | env, capture_output=True, text=True)
        self.assertEqual(result.returncode == 0, error is None, (name, args, env, result.stdout, result.stderr))
        commands = self.log.read_text()
        if error is not None:
            self.assertIn(error, result.stderr)
            if unchanged:
                self.assertFalse([word for word in MUTATIONS if word in commands], commands)
        return commands

    def settings(self):
        return dict(line.split('=', 1) for line in (self.project / '.env').read_text().splitlines())


class RegistrationTests(LocalClusterTests):
    def test_scripts_refuse_production(self):
        confirmed = {'RUN_DESTRUCTIVE_KIND_DRILLS': 'I_UNDERSTAND_THIS_RESTARTS_DISPOSABLE_KIND_WORKLOADS'}
        commands = {'deploy-local.sh': (), 'check-local.sh': (), 'prepare-dev-secrets.sh': (), 'create-kind-cluster.sh': (),
                    'run-kind-failure-drills.sh': (), 'ai-policy.sh': ('stop',), 'run-k8s-cli-agent.sh': ()}
        for name, args in commands.items():
            with self.subTest(name=name):
                self.run_script(name, *args, error='dev only', DEPLOY_ENV='production', **confirmed)
        self.register(BF_ENV='production')
        self.run_script('deploy-local.sh', error='does not describe a dev Kind cluster')

    def test_scripts_refuse_another_cluster_and_an_unclear_target(self):
        for name, args in (('deploy-local.sh', ()), ('prepare-dev-secrets.sh', ()), ('ai-policy.sh', ('stop',))):
            with self.subTest(name=name):
                self.run_script(name, *args, error='identity mismatch', TEST_UID='another')
        for name in ('KUBERNETES_CONTEXT', 'KIND_CLUSTER_NAME', 'DOCKER_HOST', 'TARGET_URL'):
            with self.subTest(name=name):
                self.run_script('deploy-local.sh', error=f'{name} differs from the registered value', **{name: 'another'})
        for changes, error in (({'BF_DRIVER': 'k3s'}, 'does not describe a dev Kind cluster'), ({'POSTGRES_PASSWORD': 'x'}, 'unknown setting'),
                               ({'BF_UID': ''}, 'has no BF_UID'), ({'BF_DOCKER_HOST': 'tcp://remote:2375'}, 'local Docker socket')):
            with self.subTest(changes=changes):
                self.register(**changes)
                self.run_script('deploy-local.sh', error=error)

    def test_bootstrap_starts_a_registered_cluster_and_never_replaces_it(self):
        commands = self.run_script('create-kind-cluster.sh')
        self.assertNotIn('docker start', commands)
        self.assertNotIn('create cluster', commands)
        commands = self.run_script('create-kind-cluster.sh', TEST_STATE='stopped')
        self.assertIn('docker start battlefield-control-plane', commands)
        self.assertNotIn('create cluster', commands)
        self.run_script('create-kind-cluster.sh', error='refusing to replace', TEST_STATE='absent')
        self.run_script('create-kind-cluster.sh', '--recreate', error='recreation is not supported')

    def test_bootstrap_registers_a_first_or_an_unregistered_cluster(self):
        for state, creates in (('absent', True), ('healthy', False)):
            with self.subTest(state=state):
                profile = self.tmp / state / 'deployment.env'
                commands = self.run_script('create-kind-cluster.sh', TEST_STATE=state, BATTLEFIELD_ENV_FILE=str(profile))
                self.assertEqual('kind create cluster --name battlefield' in commands, creates)
                registered = dict(line.split('=', 1) for line in profile.read_text().splitlines())
                self.assertEqual(registered, dict(
                    BF_ENV='dev', BF_DRIVER='kind', BF_CONTEXT='battlefield-dev', BF_CLUSTER='battlefield', BF_UID='cluster-dev',
                    BF_DOCKER_HOST='unix:///var/run/docker.sock', BF_URL='http://battlefield.localhost:8888',
                    BF_KUBECONFIG='kubeconfig', BF_DISPOSABLE='0'))
                self.assertEqual({path.name: path.stat().st_mode & 0o777 for path in profile.parent.iterdir()},
                                 {'deployment.env': 0o600, 'kubeconfig': 0o600})
        # A kubeconfig without its profile may belong to a cluster with data.
        profile.unlink()
        self.run_script('create-kind-cluster.sh', error='exists without its deployment.env', BATTLEFIELD_ENV_FILE=str(profile))


class DeploymentTests(LocalClusterTests):
    def applied_documents(self):
        return [(self.applied / str(index)).read_text() for index in range(len(list(self.applied.glob('[0-9]'))))]

    def test_secrets_are_created_once_and_never_for_a_volume_with_an_unknown_password(self):
        self.run_script('prepare-dev-secrets.sh', error='recover the password', TEST_VOLUME='persistentvolumeclaim/data')
        self.assertFalse((self.project / '.env').exists())
        # Secrets that could not be read are not missing Secrets.
        self.run_script('prepare-dev-secrets.sh', error='connection refused', TEST_SECRETS_UNREADABLE='1')
        self.assertFalse((self.project / '.env').exists())
        self.run_script('prepare-dev-secrets.sh')
        before = self.settings()
        self.assertEqual(before['ANTHROPIC_PROFILE_AVAILABLE'], 'false')
        self.run_script('prepare-dev-secrets.sh', TEST_VOLUME='persistentvolumeclaim/data')
        self.assertEqual(self.settings(), before)

    def test_an_env_file_without_component_logins_gets_them_before_a_deployment(self):
        self.run_script('prepare-dev-secrets.sh')
        env_file = self.project / '.env'
        components = {name for name in self.settings() if name.endswith('_DATABASE_URL')}
        self.assertEqual(components, {'API_DATABASE_URL', 'ENGINE_DATABASE_URL', 'AI_GATEWAY_DATABASE_URL'})
        others = {name: value for name, value in self.settings().items() if name not in components}
        env_file.write_text(''.join(f'{name}={value}\n' for name, value in others.items()))
        self.run_script('deploy-local.sh', error='each component needs a database login of its own')
        self.run_script('prepare-dev-secrets.sh')
        self.assertEqual({name: value for name, value in self.settings().items() if name not in components}, others)
        self.assertEqual(set(self.settings()), components | set(others))

    def test_deployment_migrates_before_it_changes_the_application(self):
        self.run_script('deploy-local.sh', error='run ./scripts/dev/prepare-dev-secrets.sh first')
        self.run_script('prepare-dev-secrets.sh')
        self.run_script('deploy-local.sh', error='no gateway controller', TEST_NO_GATEWAY='1')

        account = login(BATTLEFIELD_AUTH_MODE='local-password', BATTLEFIELD_ADMIN_USERNAME='admin')
        commands = self.run_script('deploy-local.sh', TEST_LOGIN=account)
        steps = ['build-images', 'crictl rmi', 'kind load docker-image', 'apply -f -', 'apply -k', 'rollout status statefulset/battlefield-postgres',
                 'delete job/battlefield-migrate', 'wait --for=condition=complete', 'rollout restart', 'rollout status deployment/battlefield-api',
                 'condition=Programmed', '/livez', '/v1/auth/login', '/v1/admin/model-access']
        positions = [commands.index(step) for step in steps]
        self.assertEqual(positions, sorted(positions), commands)
        self.assertNotIn(self.settings()['POSTGRES_PASSWORD'], commands)

        secrets, migration, application = self.applied_documents()
        self.assertEqual(len(json.loads(secrets)['items']), 6)
        self.assertIn(f'image: autonomous-battlefield-backend:{self.commit}', migration)
        for image in ('backend', 'frontend'):
            self.assertIn(f'image: autonomous-battlefield-{image}:{self.commit}', application)
        for manifest in (migration, application):
            self.assertIn('value: dev\n', manifest)
            self.assertNotRegex(manifest, r'value: production|image: \S+:dev\n')

        commands = self.run_script('deploy-local.sh', error='The migration did not complete', unchanged=False, TEST_MIGRATION_FAILS='1')
        self.assertIn('logs job/battlefield-migrate', commands)
        self.assertNotIn('rollout restart', commands)
        self.assertEqual(len(self.applied_documents()), 2)

    def test_check_signs_in_without_showing_the_password_and_reports_a_refusal(self):
        password = 'a "private" password'
        account = login(BATTLEFIELD_AUTH_MODE='local-password', BATTLEFIELD_ADMIN_USERNAME='admin', BATTLEFIELD_ADMIN_PASSWORD=password)
        commands = self.run_script('check-local.sh', TEST_LOGIN=account)
        self.assertNotIn('private', commands)
        self.assertEqual(json.loads((self.applied / 'login').read_text()), {'username': 'admin', 'password': password})
        for address in ('/livez', '/v1/auth/login', '/v1/admin/model-access'):
            result = self.run_script('check-local.sh', error='', TEST_LOGIN=account, TEST_REFUSED=address)
            self.assertIn(address, result.splitlines()[-1])
        commands = self.run_script('check-local.sh', TEST_LOGIN=login(BATTLEFIELD_AUTH_MODE='disabled-development'))
        self.assertNotIn('/v1/auth/login', commands)

    def test_ai_policy_sends_only_valid_statements(self):
        commands = self.run_script('ai-policy.sh', 'cli-slots', '8')
        self.assertIn('--context battlefield-dev --namespace battlefield exec -i statefulset/battlefield-postgres', commands)
        self.assertIn('UPDATE runtime_policy SET cli_concurrency=8 WHERE id;', commands)
        for value in ('0', '9', '10', '4;DROP', ''):
            with self.subTest(value=value):
                self.assertEqual(self.run_script('ai-policy.sh', 'cli-slots', value, error='from 1 to 8'), '')
        self.run_script('ai-policy.sh', error='Usage')


if __name__ == '__main__':
    unittest.main()
