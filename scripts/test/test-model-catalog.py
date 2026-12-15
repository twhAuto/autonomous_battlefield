#!/usr/bin/env python3
"""Ensure deployment produces a rollback-compatible, equivalent ConfigMap."""
import copy
from pathlib import Path
import runpy
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[2]
renderer = runpy.run_path(ROOT / 'scripts/lib/render-model-profiles.py')


class ModelCatalogTests(unittest.TestCase):
    def test_staged_profiles_keep_settings_and_expand_only_model_fields(self):
        source = yaml.safe_load(renderer['CONFIG_MAP'].read_text())
        config = yaml.safe_load(source['data']['config.yaml'])
        catalog = yaml.safe_load(renderer['CATALOG'].read_text())
        deployed = yaml.safe_load(renderer['render']())
        expected = copy.deepcopy(config)
        local = yaml.safe_load((ROOT / 'backend/config.yaml').read_text())
        local_refs = {p['id']: p['catalogProfile'] for p in local['ai']['profiles']}
        cluster_refs = {p['id']: p['catalogProfile'] for p in config['ai']['profiles']}
        self.assertEqual(local_refs, cluster_refs)
        for profile in expected['ai']['profiles']:
            entry = catalog[profile.pop('catalogProfile')]
            self.assertEqual(profile['provider'], entry['provider'])
            self.assertEqual(profile['runtime'], entry['runtime'])
            self.assertFalse({'model', 'modelOptions'} & profile.keys())
            profile.update(entry)
        self.assertEqual(yaml.safe_load(deployed['data']['config.yaml']), expected)
        self.assertNotIn('catalogProfile', deployed['data']['config.yaml'])

    def test_rejects_unresolved_mismatched_or_conflicting_choices(self):
        catalog = yaml.safe_load(renderer['CATALOG'].read_text())
        profile = {'catalogProfile': 'codex', 'provider': 'codex-cli', 'runtime': 'cli'}
        for change in [{'catalogProfile': 'missing'}, {'provider': 'claude-cli'}, {'runtime': 'api'},
                       {'model': 'conflicting'}, {'modelOptions': []}]:
            with self.subTest(change=change), self.assertRaises((KeyError, ValueError)):
                renderer['expand_profiles']([dict(profile, **change)], catalog)


if __name__ == '__main__':
    unittest.main()
