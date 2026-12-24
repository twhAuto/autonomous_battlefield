#!/usr/bin/env python3
"""The dev cluster helpers touch only the registered dev cluster and keep existing data.

Command doubles replace Docker, Kind and kubectl. The deployment environment that the
helpers load has its own test, test-deployment-environment.sh.
"""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
DEV = 'scripts/dev'
MUTATIONS = (' apply ', ' delete ', ' set image ', ' start ', ' create cluster ', ' build ')
DOUBLES = {
    'kubectl': '''echo "kubectl $*" >>"$TEST_LOG"
if [[ "$*" == *"get namespace kube-system"* ]]; then printf '%s' "${TEST_UID:-cluster-dev}"; fi
''',
    'docker': '''echo "docker $*" >>"$TEST_LOG"
case "$1" in
 context) echo unix:///var/run/docker.sock ;;
 ps) [[ "${TEST_STATE:-healthy}" == absent ]] || echo battlefield-control-plane ;;
 inspect) [[ "${TEST_STATE:-healthy}" == stopped ]] && echo false || echo true ;;
esac
''',
    'kind': '''echo "kind $*" >>"$TEST_LOG"
if [[ "$1 $2" == 'get kubeconfig' ]]; then echo fixture; fi
''',
}


class DevEnvironmentTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix='battlefield-dev-environment-')
        self.addCleanup(directory.cleanup)
        self.tmp = Path(directory.name)
        self.log = self.tmp / 'commands'
        bins = self.tmp / 'bin'
        bins.mkdir()
        for name, text in DOUBLES.items():
            self.executable(bins / name, 'set -eu\n' + text)
        (self.tmp / 'kubeconfig').touch()
        self.profile = self.tmp / 'deployment.env'
        self.register('dev')
        self.env = {key: value for key, value in os.environ.items()
                    if not key.startswith(('BF_', 'BATTLEFIELD_', 'DEPLOY_', 'KUBERNETES_', 'KIND_', 'DOCKER_', 'SMOKE_TEST_'))
                    and key not in ('KUBECONFIG', 'IMAGE_SOURCE', 'ENFORCE_SUPPLY_CHAIN_POLICY', 'TARGET_URL', 'ZAP_TARGET_URL')}
        self.env.update(PATH=f'{bins}:{os.environ["PATH"]}', BATTLEFIELD_ENV_FILE=str(self.profile), TEST_LOG=str(self.log))
        # The helpers write to their own checkout, so each test gets a copy.
        self.project = self.tmp / 'project'
        for part in (DEV, 'scripts/cd', 'scripts/lib', 'backend/settings'):
            shutil.copytree(ROOT / part, self.project / part)

    def register(self, environment):
        self.profile.write_text(''.join(f'{key}={value}\n' for key, value in dict(
            BF_ENV=environment, BF_CONTEXT='battlefield-' + environment, BF_CLUSTER='battlefield', BF_UID='cluster-dev',
            BF_DOCKER_HOST='unix:///var/run/docker.sock', BF_URL='http://battlefield.localhost:8888',
            BF_KUBECONFIG=self.tmp / 'kubeconfig', BF_DISPOSABLE='0').items()))

    def executable(self, path, text):
        path.write_text('#!/usr/bin/env bash\n' + text)
        path.chmod(0o755)

    def run_helper(self, name, *args, error=None, **env):
        """Run a helper and return its commands. A refusal gives its reason and changes nothing."""
        self.log.write_text('')
        result = subprocess.run(['bash', str(self.project / DEV / name), *args],
                                env=self.env | env, capture_output=True, text=True)
        self.assertEqual(result.returncode == 0, error is None, (name, args, env, result.stdout, result.stderr))
        commands = self.log.read_text()
        if error is not None:
            self.assertIn(error, result.stderr)
            self.assertFalse([word for word in MUTATIONS if word in commands], commands)
        return commands

    def test_helpers_refuse_production(self):
        self.register('production')
        confirmed = {'RUN_DESTRUCTIVE_KIND_DRILLS': 'I_UNDERSTAND_THIS_RESTARTS_DISPOSABLE_KIND_WORKLOADS'}
        for name, error, env in (('deploy-local.sh', 'only deploys dev', {}),
                                 ('prepare-dev-secrets.sh', 'cannot target production', {}),
                                 ('create-kind-cluster.sh', 'dev only', {}),
                                 ('run-kind-failure-drills.sh', 'production is forbidden', confirmed)):
            with self.subTest(name=name):
                self.run_helper(name, error=error, DEPLOY_ENV='production', **env)

    def test_local_deployment_refuses_another_cluster(self):
        self.run_helper('deploy-local.sh', error='Cluster identity mismatch', TEST_UID='wrong')

    def test_bootstrap_starts_a_registered_cluster_and_never_replaces_it(self):
        commands = self.run_helper('create-kind-cluster.sh')
        self.assertNotIn('docker start', commands)
        self.assertNotIn('create cluster', commands)
        commands = self.run_helper('create-kind-cluster.sh', TEST_STATE='stopped')
        self.assertIn('docker start battlefield-control-plane', commands)
        self.assertNotIn('create cluster', commands)
        self.run_helper('create-kind-cluster.sh', error='refusing to replace', TEST_STATE='absent')
        self.run_helper('create-kind-cluster.sh', '--recreate', error='recreation is not supported')

    def test_first_bootstrap_creates_and_registers_a_cluster(self):
        self.executable(self.project / 'scripts/cd/setup-environment.sh', 'cp "$TEST_PROFILE" "$BATTLEFIELD_ENV_FILE"\n')
        commands = self.run_helper('create-kind-cluster.sh', TEST_STATE='absent',
                                   BATTLEFIELD_ENV_FILE=str(self.tmp / 'new.env'), TEST_PROFILE=str(self.profile))
        self.assertIn('kind create cluster --name battlefield', commands)

    def test_secrets_cover_every_provider_and_survive_a_rerun(self):
        self.run_helper('prepare-dev-secrets.sh')
        env_file = self.project / '.env'
        settings = dict(line.split('=', 1) for line in env_file.read_text().splitlines())
        self.assertLessEqual({'OPENAI_API_KEY', 'GEMINI_API_KEY', 'ANTHROPIC_API_KEY', 'BATTLEFIELD_MCP_CAPABILITY_SECRET'},
                             settings.keys())
        for provider in ('OPENAI', 'GEMINI', 'ANTHROPIC'):
            self.assertEqual(settings[provider + '_PROFILE_AVAILABLE'], 'false')
        before = env_file.read_bytes()
        self.run_helper('prepare-dev-secrets.sh')
        self.assertEqual(env_file.read_bytes(), before)


if __name__ == '__main__':
    unittest.main()
