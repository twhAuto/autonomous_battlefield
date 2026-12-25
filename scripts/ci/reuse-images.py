#!/usr/bin/env python3
"""Print images.env lines for the images of the latest release that are still current.

An image is current when its source folder and the publish script have not changed since
the revision it was built from. Any doubt, such as no signed release file, prints nothing
for that image, so the caller builds it.
"""
import argparse
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / 'scripts/lib'))
import release_file  # noqa: E402


def unchanged(component, built, revision):
    """False also when Git cannot compare, for example because it lacks the earlier revision."""
    return subprocess.run(['git', '-C', str(ROOT), 'diff', '--quiet', built, revision, '--',
                           component, 'scripts/ci/publish-images.sh']).returncode == 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('revision')
    for component in release_file.COMPONENTS:
        parser.add_argument(component, help=f'{component} image repository')
    args = parser.parse_args()
    try:
        reference = release_file.newest(release_file.release_repository(args.backend))
        release = release_file.fetch(reference, os.environ['COSIGN_PUBLIC_KEY_FILE'])
    except (KeyError, OSError, ValueError, subprocess.CalledProcessError) as error:
        # The failed tool has already printed its own message.
        reason = f'a tool failed with status {error.returncode}' if isinstance(error, subprocess.CalledProcessError) else error
        print(f'Building both images: no usable earlier release file ({reason}).', file=sys.stderr)
        return
    for component in release_file.COMPONENTS:
        repository, image = getattr(args, component), release['images'][component]
        built = image['revision']
        if image['reference'].partition('@')[0] != repository or not unchanged(component, built, args.revision):
            print(f'Building the {component} image: it changed since {built}, or the two cannot be compared.', file=sys.stderr)
            continue
        print(f'Reusing the {component} image built from {built}.', file=sys.stderr)
        for name, value in (('REF', image['reference']), ('TAG', f'{repository}:{built}'), ('REVISION', built), ('REUSED', 'true')):
            print(f'{component.upper()}_IMAGE_{name}={value}')


if __name__ == '__main__':
    main()
