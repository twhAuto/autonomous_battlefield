#!/usr/bin/env python3
"""Publish and sign the release file of this main build, then make it the latest one.

It describes the images in images.env, whether this build made them or reused them.
"""
import json
import os
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / 'scripts/lib'))
import release_file  # noqa: E402


def newest_migration(directory):
    versions = [int(match[1]) for path in directory.iterdir() if (match := re.fullmatch(r'(\d+)_.+\.sql', path.name))]
    if not versions:
        raise ValueError(f'no migrations found in {directory}')
    return max(versions)


def main():
    images = release_file.assignments(Path(os.environ.get('BUILD_IMAGES_FILE') or ROOT / 'artifacts/build/images.env'))
    revision, public_key = os.environ['IMAGE_TAG'], os.environ['COSIGN_PUBLIC_KEY_FILE']
    private_key = Path(os.environ['COSIGN_KEY_FILE']).resolve(strict=True)
    release = release_file.checked({
        'formatVersion': 1, 'application': release_file.APPLICATION, 'revision': revision,
        'latestMigration': newest_migration(ROOT / 'backend/migrations'),
        'images': {name: {'reference': images.get(f'{name.upper()}_IMAGE_REF'),
                          'revision': images.get(f'{name.upper()}_IMAGE_REVISION')} for name in release_file.COMPONENTS}})

    output = ROOT / 'artifacts/release'
    output.mkdir(parents=True, exist_ok=True)
    (output / release_file.FILE_NAME).write_text(json.dumps(release, indent=2) + '\n')

    repository = release_file.release_repository(release['images']['backend']['reference'].partition('@')[0])
    pushed = release_file.tool(
        'ORAS_IMAGE', ['--volume', f'{output}:/workspace:ro', '--workdir', '/workspace'],
        'push', '--format', 'json', '--artifact-type', release_file.MEDIA_TYPE,
        f'{repository}:{revision}', f'{release_file.FILE_NAME}:application/json')
    digest = json.loads(pushed)['digest']
    if not release_file.DIGEST.fullmatch(digest):
        raise ValueError('the registry returned no digest for the release file')

    # Sign and verify the digest: the tag can move, and a changed file has another digest.
    release_file.tool('COSIGN_IMAGE', ['--env', 'COSIGN_PASSWORD', '--volume', f'{private_key}:/cosign.key:ro'],
                      'sign', '--yes', '--key', '/cosign.key', f'{repository}@{digest}')
    (output / 'signature-verification.json').write_text(release_file.verify(f'{repository}@{digest}', public_key))
    # The next build compares its sources with the latest release.
    release_file.tool('ORAS_IMAGE', [], 'tag', f'{repository}@{digest}', 'latest')
    (output / 'reference.txt').write_text(f'{repository}:{revision}@{digest}\n')
    print(f'Published and signed the release file {repository}:{revision}@{digest}')


if __name__ == '__main__':
    try:
        main()
    except KeyError as error:
        raise SystemExit(f'Cannot publish the release file: {error} is not set.')
    except subprocess.CalledProcessError as error:
        raise SystemExit(f'Cannot publish the release file: a registry or signing command failed with status {error.returncode}.')
    except (OSError, ValueError) as error:
        raise SystemExit(f'Cannot publish the release file: {error}.')
