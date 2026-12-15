#!/usr/bin/env python3
"""Exercise catalog edits in a disposable copy of the shipped configurations."""
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[2]
GENERATOR = 'scripts/dev/generate-model-catalog.py'
CATALOG = 'backend/model-catalog.yaml'
LOCAL = 'backend/config.yaml'
CLUSTER = 'infra/deploy/base/infrastructure/configmap.yaml'
VM = 'infra/deploy/agent-vm/config.yaml'
MANAGED = 'infra/deploy/agent-vm/managed-settings.json'
OUTPUTS = (LOCAL, CLUSTER, VM, MANAGED)


class ModelCatalogTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        for name in (GENERATOR, CATALOG, *OUTPUTS):
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / name, path)

    def generate(self, *args, success=True):
        result = subprocess.run([sys.executable, self.root / GENERATOR, *args], capture_output=True, text=True)
        self.assertEqual(result.returncode == 0, success, result.stderr)
        return result

    def outputs(self):
        return {name: (self.root / name).read_text() for name in OUTPUTS}

    def test_one_edit_reaches_both_runtimes_without_overwriting_other_fields(self):
        catalog = yaml.safe_load((self.root / CATALOG).read_text())
        option = {'id': 'test-gpt', 'aliases': ['experimental'], 'reasoningEfforts': ['low', 'high'],
                  'defaultReasoningEffort': 'low'}
        catalog['openai-api-balanced']['modelOptions'].append(option)
        catalog['codex-subscription-local']['model'] = option['id']
        (self.root / CATALOG).write_text(yaml.safe_dump(catalog, sort_keys=False))
        before = self.outputs()
        stale = self.generate('--check', success=False)
        self.assertEqual(self.outputs(), before)
        for name in OUTPUTS:
            self.assertIn(name, stale.stderr)

        self.generate()
        after = self.outputs()
        for name in (LOCAL, CLUSTER, VM):
            config = yaml.safe_load(before[name])
            inner = yaml.safe_load(config['data']['config.yaml']) if name == CLUSTER else config
            for profile in inner['ai']['profiles']:
                if profile['provider'] in ('openai', 'codex-cli'):
                    profile['modelOptions'].append(option)
                if profile['provider'] == 'codex-cli':
                    profile['model'] = option['id']
            actual = yaml.safe_load(after[name])
            if name == CLUSTER:
                actual = yaml.safe_load(actual['data']['config.yaml'])
            self.assertEqual(actual, inner, name)
        expected = json.loads(before[MANAGED])
        expected['models']['codex-subscription-local'] = option['id']
        expected['modelOptions']['codex-subscription-local'].append(option)
        self.assertEqual(json.loads(after[MANAGED]), expected)
        self.generate('--check')
        self.assertEqual(self.generate().stdout, '')
        self.assertEqual(self.outputs(), after)

    def test_missing_block_stops_generation_before_any_write(self):
        vm = self.root / VM
        vm.write_text(vm.read_text().replace('# END generated models', '# missing', 1))
        local = self.root / LOCAL
        local.write_text(local.read_text().replace('reasoningEfforts: [low, medium, high]', 'reasoningEfforts: [low]', 1))
        before = self.outputs()
        self.assertIn(VM, self.generate(success=False).stderr)
        self.assertEqual(self.outputs(), before)

    def test_rejects_unlisted_cli_default(self):
        catalog = yaml.safe_load((self.root / CATALOG).read_text())
        catalog['codex-subscription-local']['model'] = 'not-an-option'
        (self.root / CATALOG).write_text(yaml.safe_dump(catalog))
        self.assertIn('default model', self.generate(success=False).stderr)

    def test_duplicate_profile_cannot_replace_the_shared_list(self):
        path = self.root / CATALOG
        path.write_text(path.read_text() + '\nopenai-api-balanced: {}\n')
        self.assertIn('duplicate YAML key', self.generate(success=False).stderr)


if __name__ == '__main__':
    unittest.main()
