#!/usr/bin/env python3
"""Render the staged ConfigMap for image-only rollbacks to strict inline readers."""
from pathlib import Path
import sys

import yaml

ROOT = Path(__file__).resolve().parents[2]
CATALOG = ROOT / 'backend/internal/config/model-catalog.yaml'
CONFIG_MAP = ROOT / 'infra/deploy/base/infrastructure/configmap.yaml'


def expand_profiles(profiles, catalog):
    for profile in profiles:
        if 'catalogProfile' not in profile:
            continue
        name = profile.pop('catalogProfile')
        if 'model' in profile or 'modelOptions' in profile:
            raise ValueError(f'{name}: cannot mix catalog and inline model settings')
        entry = catalog[name]
        if any(profile[key] != entry[key] for key in ('provider', 'runtime')):
            raise ValueError(f'{name}: provider or runtime mismatch')
        profile['modelOptions'] = entry['modelOptions']
        if profile['runtime'] == 'cli':
            profile['model'] = entry['model']


def render():
    manifest = yaml.safe_load(CONFIG_MAP.read_text())
    config = yaml.safe_load(manifest['data']['config.yaml'])
    expand_profiles(config['ai']['profiles'], yaml.safe_load(CATALOG.read_text()))
    manifest['data']['config.yaml'] = yaml.safe_dump(config, sort_keys=False)
    return yaml.safe_dump(manifest, sort_keys=False)


if __name__ == '__main__':
    try:
        sys.stdout.write(render())
    except (ValueError, KeyError, yaml.YAMLError) as error:
        sys.exit(f'Cannot render model profiles: {error}')
