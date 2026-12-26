#!/usr/bin/env python3
"""Check the release that a pin names, without changing production.

The release must be signed, come from the application's checked-out main history and be
at least as new as the database. Writes its revision and images as settings for
deploy.sh, or refuses with the reason.
"""
import json
import os
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
# The checkout that holds the application's files and history.
APPLICATION = Path(os.environ.get('BATTLEFIELD_APPLICATION_DIR') or ROOT)
sys.path.insert(0, str(ROOT / 'scripts/lib'))
import release_file  # noqa: E402

PIN = re.compile(rf'(?P<repository>[a-z0-9][a-z0-9._:/-]*):(?P<revision>{release_file.REVISION.pattern})'
                 rf'@(?P<digest>{release_file.DIGEST.pattern})\n?')


def pinned_release(pin, public_key):
    match = PIN.fullmatch(pin)
    if not match:
        raise ValueError('the pin must be one line: <repository>:<revision>@sha256:<digest>')
    release = release_file.fetch(f'{match["repository"]}@{match["digest"]}', public_key)
    if release['revision'] != match['revision']:
        raise ValueError(f'the pin names {match["revision"]}, but the signed file is for {release["revision"]}')
    return release


def on_main(revision):
    return subprocess.run(['git', '-C', str(APPLICATION), 'merge-base', '--is-ancestor', revision, 'HEAD']).returncode == 0


def newest_applied_migration():
    ledger = subprocess.run([str(ROOT / 'scripts/cd/production-recovery.sh'), 'migrations'],
                            check=True, stdout=subprocess.PIPE, text=True).stdout
    versions = json.loads(ledger)
    if not versions:
        raise ValueError('the database has no applied migration')
    return max(versions)


def settings(release):
    lines = [f'RELEASE_REVISION={release["revision"]}']
    for name, image in release['images'].items():
        lines += [f'{name.upper()}_IMAGE_REF={image["reference"]}', f'{name.upper()}_IMAGE_REVISION={image["revision"]}']
    return '\n'.join(lines) + '\n'


def main():
    if len(sys.argv) != 3:
        raise SystemExit(f'Usage: {sys.argv[0]} PIN_FILE SETTINGS_FILE')
    release = pinned_release(Path(sys.argv[1]).read_text(), os.environ['COSIGN_PUBLIC_KEY_FILE'])
    if not on_main(release['revision']):
        raise ValueError(f'{release["revision"]} is not in the history of main')
    applied, latest = newest_applied_migration(), release['latestMigration']
    if applied > latest:
        raise ValueError(f'the database has migration {applied}, but this release knows only up to {latest}')
    Path(sys.argv[2]).write_text(settings(release))
    print(f'Release {release["revision"]} can be deployed.')
    for name, image in release['images'].items():
        print(f'  {name}: {image["reference"]}, built from {image["revision"]}')
    print(f'  database: at migration {applied}, release has {latest}')


if __name__ == '__main__':
    try:
        main()
    except KeyError as error:
        raise SystemExit(f'Release refused: {error} is not set.')
    except subprocess.CalledProcessError as error:
        raise SystemExit(f'Release refused: a signature, registry or database check failed with status {error.returncode}.')
    except (OSError, ValueError) as error:
        raise SystemExit(f'Release refused: {error}.')
