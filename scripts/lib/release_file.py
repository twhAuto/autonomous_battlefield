"""The signed release file: the revision, newest migration and images of one main build.

The file is a registry artifact beside the images. Cosign signs its digest, so a reader
that verifies the digest first can trust the content.
"""
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]
COMPONENTS = ('backend', 'frontend')
APPLICATION = 'autonomous-battlefield'
MEDIA_TYPE = 'application/vnd.autonomous-battlefield.release.v1+json'
FILE_NAME = 'release.json'
REVISION = re.compile(r'[0-9a-f]{40}')
DIGEST = re.compile(r'sha256:[0-9a-f]{64}')
IMAGE = re.compile(r'[a-z0-9][a-z0-9._:/-]*/[a-z0-9._-]+@' + DIGEST.pattern)


def assignments(path):
    lines = path.read_text().splitlines()
    return dict(line.split('=', 1) for line in lines if line and not line.startswith('#'))


def release_repository(image_repository):
    """Release files sit in the same registry namespace as the images."""
    return image_repository.rpartition('/')[0] + '/autonomous-battlefield-release'


def checked(release):
    """Return the release if it is complete and well formed; raise ValueError otherwise."""
    try:
        valid = (release['formatVersion'] == 1 and release['application'] == APPLICATION
                 and REVISION.fullmatch(release['revision'])
                 and type(release['latestMigration']) is int and release['latestMigration'] > 0
                 and set(release['images']) == set(COMPONENTS)
                 and all(IMAGE.fullmatch(image['reference']) and REVISION.fullmatch(image['revision'])
                         for image in release['images'].values()))
    except (KeyError, TypeError):
        valid = False
    if not valid:
        raise ValueError('the release needs a full revision, a migration, and a digest and revision for each image')
    return release


def tool(name, options, *arguments):
    """Run a pinned tool as this user, with the caller's registry login, and return its output."""
    image = assignments(ROOT / 'scripts/ci/tool-versions.env')[name]
    login = os.environ.get('DOCKER_CONFIG') or str(Path.home() / '.docker')
    return subprocess.run(
        ['docker', 'run', '--rm', '--user', f'{os.getuid()}:{os.getgid()}', '--env', 'HOME=/tmp',
         '--env', 'DOCKER_CONFIG=/docker-config', '--volume', f'{login}:/docker-config:ro', *options, image, *arguments],
        check=True, stdout=subprocess.PIPE, text=True).stdout


def verify(reference, public_key):
    return tool('COSIGN_IMAGE', ['--volume', f'{Path(public_key).resolve(strict=True)}:/cosign.pub:ro'],
                'verify', '--key', '/cosign.pub', reference)


def newest(repository):
    """Return the digest reference that the latest tag names now."""
    digest = tool('ORAS_IMAGE', [], 'resolve', f'{repository}:latest').strip()
    if not DIGEST.fullmatch(digest):
        raise ValueError(f'{repository}:latest has no digest')
    return f'{repository}@{digest}'


def fetch(reference, public_key):
    """Return the release that a digest reference names, after verifying its signature."""
    verify(reference, public_key)
    with tempfile.TemporaryDirectory(prefix='battlefield-release-') as directory:
        tool('ORAS_IMAGE', ['--volume', f'{directory}:/workspace', '--workdir', '/workspace'],
             'pull', reference)
        return checked(json.loads((Path(directory) / FILE_NAME).read_text()))
