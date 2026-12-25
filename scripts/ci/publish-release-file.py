#!/usr/bin/env python3
"""Publish a signed file that names what one build of main released.

The file lists the Git revision, the newest database migration and both image digests.
It goes to the registry beside the images and is signed with the same Cosign key.
"""
import json
import os
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[2]
COMPONENTS = ('backend', 'frontend')
REVISION = re.compile(r'[0-9a-f]{40}')
DIGEST = re.compile(r'sha256:[0-9a-f]{64}')
IMAGE = re.compile(r'(?P<registry>[a-z0-9][a-z0-9._:/-]*)/[a-z0-9._-]+@' + DIGEST.pattern)
MEDIA_TYPE = 'application/vnd.autonomous-battlefield.release.v1+json'


def assignments(path):
    lines = path.read_text().splitlines()
    return dict(line.split('=', 1) for line in lines if line and not line.startswith('#'))


def newest_migration(directory):
    versions = [int(match[1]) for path in directory.iterdir() if (match := re.fullmatch(r'(\d+)_.+\.sql', path.name))]
    if not versions:
        raise ValueError(f'no migrations found in {directory}')
    return max(versions)


def release(revision, images, migration):
    if not REVISION.fullmatch(revision):
        raise ValueError('IMAGE_TAG must be a full Git commit SHA')
    entries = {}
    for component in COMPONENTS:
        entry = {key: images.get(f'{component.upper()}_IMAGE_{name}', '')
                 for key, name in (('reference', 'REF'), ('revision', 'REVISION'))}
        if not IMAGE.fullmatch(entry['reference']) or not REVISION.fullmatch(entry['revision']):
            raise ValueError(f'the {component} image needs a digest reference and a full revision')
        entries[component] = entry
    return {'formatVersion': 1, 'application': 'autonomous-battlefield', 'revision': revision,
            'latestMigration': migration, 'images': entries}


def container(image, options, *arguments):
    """Run a pinned tool as this user, with the caller's registry login, and return its output."""
    login = os.environ.get('DOCKER_CONFIG') or str(Path.home() / '.docker')
    return subprocess.run(
        ['docker', 'run', '--rm', '--user', f'{os.getuid()}:{os.getgid()}', '--env', 'HOME=/tmp',
         '--env', 'DOCKER_CONFIG=/docker-config', '--volume', f'{login}:/docker-config:ro', *options, image, *arguments],
        check=True, stdout=subprocess.PIPE, text=True).stdout


def main():
    images = assignments(Path(os.environ.get('BUILD_IMAGES_FILE') or ROOT / 'artifacts/build/images.env'))
    missing = [component for component in COMPONENTS if f'{component.upper()}_IMAGE_REF' not in images]
    if missing:
        print(f'No release file: this build published no {" or ".join(missing)} image.')
        return
    revision = os.environ['IMAGE_TAG']
    content = release(revision, images, newest_migration(ROOT / 'backend/migrations'))
    tools = assignments(ROOT / 'scripts/ci/tool-versions.env')
    private_key, public_key = (Path(os.environ[name]).resolve(strict=True)
                               for name in ('COSIGN_KEY_FILE', 'COSIGN_PUBLIC_KEY_FILE'))

    output = ROOT / 'artifacts/release'
    output.mkdir(parents=True, exist_ok=True)
    (output / 'release.json').write_text(json.dumps(content, indent=2) + '\n')

    repository = IMAGE.fullmatch(content['images']['backend']['reference'])['registry'] + '/autonomous-battlefield-release'
    pushed = container(tools['ORAS_IMAGE'], ['--volume', f'{output}:/workspace:ro', '--workdir', '/workspace'],
                       'push', '--format', 'json', '--artifact-type', MEDIA_TYPE,
                       f'{repository}:{revision}', 'release.json:application/json')
    digest = json.loads(pushed)['digest']
    if not DIGEST.fullmatch(digest):
        raise ValueError('the registry returned no digest for the release file')

    # Sign and verify the digest: the tag can move, and a changed file has another digest.
    container(tools['COSIGN_IMAGE'], ['--env', 'COSIGN_PASSWORD', '--volume', f'{private_key}:/cosign.key:ro'],
              'sign', '--yes', '--key', '/cosign.key', f'{repository}@{digest}')
    verified = container(tools['COSIGN_IMAGE'], ['--volume', f'{public_key}:/cosign.pub:ro'],
                         'verify', '--key', '/cosign.pub', f'{repository}@{digest}')
    (output / 'signature-verification.json').write_text(verified)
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
