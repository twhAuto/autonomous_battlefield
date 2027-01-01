#!/usr/bin/env python3
"""Check that the deployed settings match their source and what the application expects.

Requires Go, to render the settings, and PyYAML.
"""
import importlib.util
import json
from pathlib import Path
import re
import subprocess
import sys
import unittest

import yaml

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[2]
DEPLOY = ROOT / 'infra/deploy'
WORKER = DEPLOY / 'agent-vm'
SPEC = importlib.util.spec_from_file_location('cli_agent_tests', ROOT / 'scripts/test/test-cli-agent.py')
cli_agent = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(cli_agent)


def containers(directory):
    """Yield (workload name, container) for each workload manifest in a directory."""
    for path in sorted(directory.glob('*.yaml')):
        for document in yaml.safe_load_all(path.read_text()):
            pod = ((document or {}).get('spec') or {}).get('template', {}).get('spec', {})
            for container in pod.get('initContainers', []) + pod.get('containers', []):
                yield document['metadata']['name'], container


def ai_settings(text):
    return yaml.safe_load(text)['ai']


def cluster_settings():
    return ai_settings(yaml.safe_load((DEPLOY / 'base/application-settings/configmap.yaml').read_text())['data']['config.yaml'])


def launcher_settings(mode, available):
    """The settings that the local CLI launcher writes."""
    generated = cli_agent.CLIProfiles().run_profile(mode, available)
    if generated.returncode:
        raise AssertionError(generated.stderr)
    return ai_settings(generated.stdout)


class DeployedSettings(unittest.TestCase):
    def test_deployed_copies_are_current(self):
        result = subprocess.run([str(ROOT / 'scripts/dev/render-settings.sh'), '--check'], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_worker_gets_only_cli_model_settings(self):
        worker = yaml.safe_load((DEPLOY / 'agent-vm/config.yaml').read_text())
        self.assertEqual(set(worker), {'ai'})
        self.assertEqual({profile['runtime'] for profile in worker['ai']['profiles']}, {'cli'})

    def test_workloads_use_only_listed_variables(self):
        listed = json.loads((ROOT / 'backend/settings/environment.json').read_text())
        names = {setting['name'] for setting in listed['settings'] + listed['workload']}
        used = {(workload, entry['name']) for directory in ('application', 'migration')
                for workload, container in containers(DEPLOY / 'base' / directory) for entry in container.get('env', [])}
        self.assertTrue(used)
        self.assertEqual({(workload, name) for workload, name in used if name not in names}, set())

    def test_each_component_gets_only_its_own_database_login(self):
        """A pod knows its address as DATABASE_URL; only the migration job, which creates the logins, gets all."""
        expected = {'battlefield-api': {'DATABASE_URL': 'API_DATABASE_URL'},
                    'battlefield-engine': {'DATABASE_URL': 'ENGINE_DATABASE_URL'},
                    'battlefield-ai-gateway': {'DATABASE_URL': 'AI_GATEWAY_DATABASE_URL'},
                    'battlefield-migrate': {name: name for name in ('DATABASE_URL', 'API_DATABASE_URL', 'ENGINE_DATABASE_URL', 'AI_GATEWAY_DATABASE_URL')}}
        found = {}
        for directory in ('application', 'migration'):
            for workload, container in containers(DEPLOY / 'base' / directory):
                self.assertNotIn('battlefield-database', json.dumps(container.get('envFrom', [])), workload)
                for entry in container.get('env', []):
                    secret = entry.get('valueFrom', {}).get('secretKeyRef', {})
                    if secret.get('name') == 'battlefield-database':
                        found.setdefault(workload, {})[entry['name']] = secret['key']
        self.assertEqual(found, expected)

    def test_only_the_gateway_gets_the_secrets_of_every_agent(self):
        """The cluster's agent knows its own secret; the one of the CLI agent would open CLI tasks to it."""
        found = {}
        for workload, container in containers(DEPLOY / 'base/application'):
            self.assertNotIn('battlefield-ai', json.dumps(container.get('envFrom', [])), workload)
            for entry in container.get('env', []):
                key = entry.get('valueFrom', {}).get('secretKeyRef', {}).get('key', '')
                if key.endswith('AGENT_SECRET'):
                    self.assertEqual(entry['name'], key)
                    found.setdefault(workload, set()).add(key)
        self.assertEqual(found, {
            'battlefield-agent': {'BATTLEFIELD_AGENT_SECRET'},
            'battlefield-ai-gateway': {'BATTLEFIELD_AGENT_SECRET', 'BATTLEFIELD_PREVIOUS_AGENT_SECRET',
                                       'BATTLEFIELD_CLI_AGENT_SECRET', 'BATTLEFIELD_PREVIOUS_CLI_AGENT_SECRET'}})

    def test_gateway_probe_outlasts_its_database_ping(self):
        manifest = (DEPLOY / 'base/application/ai-gateway-deployment.yaml').read_text()
        source = (ROOT / 'backend/cmd/aigateway/main.go').read_text()
        probe = re.search(r'readinessProbe: \{httpGet: \{path: /readyz, port: http\}.*timeoutSeconds: (\d+)\}', manifest)
        ping = re.search(r'readinessHandler\(db, (\d+)\*time\.Second\)', source)
        self.assertGreater(int(probe.group(1)), int(ping.group(1)))


class WorkerSettings(unittest.TestCase):
    """The CLI worker runs the profiles, catalog entries and CLI releases the application expects."""

    def setUp(self):
        self.backend = ai_settings((ROOT / 'backend/config.yaml').read_text())
        self.worker = ai_settings((WORKER / 'config.yaml').read_text())

    def test_managed_profiles_match_the_model_catalog(self):
        managed = json.loads((WORKER / 'managed-settings.json').read_text())
        if managed['agentConcurrency'] is not None:
            self.assertEqual(self.worker['agentConcurrency'], managed['agentConcurrency'])
        catalog = yaml.safe_load((ROOT / 'backend/internal/config/model-catalog.yaml').read_text())
        for config in (self.worker, self.backend, cluster_settings(), launcher_settings('all', 'codex gemini claude')):
            profiles = [profile for profile in config['profiles'] if profile['runtime'] == 'cli']
            self.assertEqual({profile['id']: profile['catalogProfile'] for profile in profiles}, managed['catalogProfiles'])
            for profile in profiles:
                self.assertFalse({'model', 'modelOptions'} & profile.keys())
                entry = catalog[profile['catalogProfile']]
                self.assertEqual((entry['provider'], entry['runtime']), (profile['provider'], 'cli'))

    def test_profiles_accept_the_pinned_cli_releases(self):
        # Codex and Antigravity accept a minor version family; Claude Code only its exact release.
        expected = {'codex': ('codex-cli', 'codex-cli {0}.{1}.'), 'claude': ('claude-cli', '{0}.{1}.{2} '),
                    'agy': ('antigravity-cli', '{0}.{1}.')}
        releases = json.loads((WORKER / 'cli-releases.json').read_text())
        self.assertEqual(set(releases), set(expected))
        # The launcher sets the minimum local versions one CLI at a time.
        sources = [self.backend, self.worker, cluster_settings(),
                   *(launcher_settings(mode, mode) for mode in ('codex', 'claude', 'gemini'))]
        for cli, (provider, prefix) in expected.items():
            prefixes = {profile['supportedVersionPrefix'] for config in sources
                        for profile in config['profiles'] if profile['provider'] == provider}
            with self.subTest(cli=cli):
                self.assertEqual(prefixes, {prefix.format(*releases[cli]['version'].split('.'))})


if __name__ == '__main__':
    unittest.main()
