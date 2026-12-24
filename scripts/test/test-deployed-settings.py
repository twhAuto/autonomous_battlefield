#!/usr/bin/env python3
"""Check that the deployed settings match their source and the application's settings list.

Requires Go, to render the settings, and PyYAML, which the pinned Ansible Python provides.
"""
import json
from pathlib import Path
import subprocess
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[2]
DEPLOY = ROOT / 'infra/deploy'


def containers(directory):
    """Yield (workload name, container) for each workload manifest in a directory."""
    for path in sorted(directory.glob('*.yaml')):
        for document in yaml.safe_load_all(path.read_text()):
            pod = ((document or {}).get('spec') or {}).get('template', {}).get('spec', {})
            for container in pod.get('initContainers', []) + pod.get('containers', []):
                yield document['metadata']['name'], container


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

    def test_workloads_keep_model_variables_for_rollback_targets(self):
        # A rollback restores images alone. Remove this with modelEnvironmentVariable.
        config = yaml.safe_load(yaml.safe_load((DEPLOY / 'base/infrastructure/configmap.yaml').read_text())['data']['config.yaml'])
        variables = {profile['modelEnvironmentVariable'] for profile in config['ai']['profiles'] if profile['runtime'] == 'api'}
        for name in ('battlefield-api', 'battlefield-agent'):
            used = {entry['name'] for workload, container in containers(DEPLOY / 'base/application')
                    if workload == name for entry in container.get('env', [])}
            self.assertEqual(variables - used, set(), name)


if __name__ == '__main__':
    unittest.main()
