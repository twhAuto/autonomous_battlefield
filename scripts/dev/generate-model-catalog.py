#!/usr/bin/env python3
"""Generate the shipped model fields without changing deployment-specific settings."""
import argparse
import json
from pathlib import Path
import re
import sys
from textwrap import indent

import yaml

ROOT = Path(__file__).resolve().parents[2]
CATALOG = Path('backend/model-catalog.yaml')
LOCAL = Path('backend/config.yaml')
CLUSTER = Path('infra/deploy/base/infrastructure/configmap.yaml')
VM = Path('infra/deploy/agent-vm/config.yaml')
MANAGED = VM.with_name('managed-settings.json')
BLOCK = re.compile(r'^( +)# BEGIN generated models for (\S+)\n.*?^\1# END generated models$', re.M | re.S)


class CatalogLoader(yaml.SafeLoader):
    """Reject duplicate profile names and option fields instead of silently taking the last."""

    def construct_mapping(self, node, deep=False):
        mapping = super().construct_mapping(node, deep)
        if len(mapping) != len(node.value):
            raise ValueError(f'duplicate YAML key in mapping on line {node.start_mark.line + 1}')
        return mapping


class ModelDumper(yaml.SafeDumper):
    """Expand shared catalog entries into independent, readable YAML blocks."""

    def ignore_aliases(self, data):
        return True

    def increase_indent(self, flow=False, indentless=False):
        return super().increase_indent(flow, False)

    def represent_sequence(self, tag, sequence, flow_style=None):
        return super().represent_sequence(tag, sequence, flow_style=all(isinstance(x, str) for x in sequence))


def render_yaml(path, source, catalog):
    # Match only delimited blocks so comments, environment values and the ConfigMap
    # literal retain their formatting. Check the profile IDs before writing any file.
    names = [name for _, name in BLOCK.findall(source)]
    if len(names) != len(catalog) or set(names) != set(catalog):
        raise ValueError(f'{path}: expected one generated block per profile')

    def replace(match):
        spaces, name = match.groups()
        fields = yaml.dump(catalog[name], Dumper=ModelDumper, sort_keys=False)
        return indent(f'# BEGIN generated models for {name}\n{fields}# END generated models', spaces)

    result = BLOCK.sub(replace, source)
    config = yaml.load(result, Loader=CatalogLoader)
    if path == CLUSTER:
        config = yaml.load(config['data']['config.yaml'], Loader=CatalogLoader)
    profiles = config['ai']['profiles']
    if names != [p['id'] for p in profiles]:
        raise ValueError(f'{path}: generated blocks must match the enclosing profiles')
    for profile in profiles:
        name = profile['id']
        expected = {'modelOptions', 'model'} if profile['runtime'] == 'cli' else {'modelOptions'}
        if set(catalog[name]) != expected:
            raise ValueError(f'{name}: expected catalog fields {sorted(expected)}')
        if any(profile.get(key) != value for key, value in catalog[name].items()):
            raise ValueError(f'{path}: misplaced model fields for {name}')
    return result


def generated_files(root):
    catalog = yaml.load((root / CATALOG).read_text(), Loader=CatalogLoader)
    cli = {name: entry for name, entry in catalog.items() if 'model' in entry}
    for name, entry in catalog.items():
        options = entry.get('modelOptions')
        if not isinstance(options, list) or not options:
            raise ValueError(f'{name}: missing model options')
        if name in cli and entry['model'] not in [option['id'] for option in options]:
            raise ValueError(f'{name}: default model must be a listed ID')

    outputs = {}
    for path in (LOCAL, CLUSTER, VM):
        outputs[path] = render_yaml(path, (root / path).read_text(), cli if path == VM else catalog)

    settings = json.loads((root / MANAGED).read_text())
    settings['models'] = {name: fields['model'] for name, fields in cli.items()}
    settings['modelOptions'] = {name: fields['modelOptions'] for name, fields in cli.items()}
    outputs[MANAGED] = json.dumps(settings, indent=2) + '\n'
    return outputs


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--check', action='store_true', help='report stale files without writing them')
    args = parser.parse_args()
    try:
        outputs = generated_files(ROOT)
    except (KeyError, TypeError, ValueError, yaml.YAMLError) as error:
        sys.exit(f'Invalid model configuration: {error}')
    changed = [path for path, result in outputs.items() if (ROOT / path).read_text() != result]
    for path in changed:
        if args.check:
            print(f'Stale model settings in {path}', file=sys.stderr)
        else:
            (ROOT / path).write_text(outputs[path])
            print(f'Updated {path}')
    if changed and args.check:
        sys.exit('Run python3 scripts/dev/generate-model-catalog.py and commit the generated files.')


if __name__ == '__main__':
    main()
