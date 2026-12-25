#!/usr/bin/env python3
"""A main build reuses the images of the latest signed release whose sources did not change.

The real publish script runs in a small Git repository. A Docker double answers the
build, ORAS and Cosign calls.
"""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
PUBLISH = 'scripts/ci/publish-images.sh'
FILES = (PUBLISH, 'scripts/ci/reuse-images.py', 'scripts/ci/tool-versions.env',
         'scripts/lib/image-metadata.sh', 'scripts/lib/release_file.py')
REPOSITORY = 'ghcr.io/test/autonomous-battlefield-'
EARLIER, NEW, RELEASE = ('sha256:' + letter * 64 for letter in 'abc')
DOCKER = '''#!/usr/bin/env python3
import json, os, pathlib, sys
args = sys.argv[1:]
if '--metadata-file' in args:
    step = 'build ' + pathlib.Path(args[-1]).name
    pathlib.Path(args[args.index('--metadata-file') + 1]).write_text(json.dumps({'containerimage.digest': os.environ['TEST_NEW']}))
elif args[0] == 'run':
    step = next(name for name in ('resolve', 'verify', 'pull') if name in args) + ' ' + args[-1]
else:
    sys.exit(0)
with open(os.environ['TEST_CALLS'], 'a') as log:
    log.write(step + '\\n')
if step.split()[0] == os.environ.get('TEST_FAIL'):
    sys.exit(1)
if step.startswith('resolve'):
    print(os.environ['TEST_RELEASE'])
elif step.startswith('pull'):
    workspace = next(part for part in args if part.endswith(':/workspace')).rpartition(':')[0]
    pathlib.Path(workspace, 'release.json').write_text(os.environ['TEST_CONTENT'])
'''


class ImageReuseTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix='battlefield-reuse-')
        self.addCleanup(directory.cleanup)
        self.tmp = Path(directory.name)
        self.project = self.tmp / 'project with spaces'
        for name in FILES:
            target = self.project / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(ROOT / name, target)
        for name in ('backend/app.go', 'frontend/app.ts', 'README.md'):
            self.write(name, 'first\n')
        self.write('.gitignore', 'artifacts/\n__pycache__/\n')
        self.git('init', '--quiet')
        self.git('remote', 'add', 'origin', 'https://example.test/team/repo')
        self.built = self.commit()
        docker = self.tmp / 'bin/docker'
        docker.parent.mkdir()
        docker.write_text(DOCKER)
        docker.chmod(0o755)
        key = self.tmp / 'cosign.pub'
        key.write_text('fixture key')
        self.log = self.tmp / 'calls'
        kept = {name: value for name, value in os.environ.items()
                if not name.startswith(('TEST_', 'IMAGE_', 'BUILD', 'PUBLISHED_', 'SOURCE_', 'REBUILD_', 'DEPLOY_'))}
        self.env = kept | {'PATH': f'{docker.parent}:{os.environ["PATH"]}', 'TEST_CALLS': str(self.log), 'TEST_NEW': NEW,
                           'TEST_RELEASE': RELEASE, 'REGISTRY_NAMESPACE': 'ghcr.io/test', 'DOCKER_CONFIG': str(self.tmp),
                           'COSIGN_PUBLIC_KEY_FILE': str(key)}
        self.release = {'formatVersion': 1, 'application': 'autonomous-battlefield', 'revision': self.built, 'latestMigration': 3,
                        'images': {name: {'reference': f'{REPOSITORY}{name}@{EARLIER}', 'revision': self.built}
                                   for name in ('backend', 'frontend')}}

    def write(self, name, text):
        path = self.project / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)

    def git(self, *args):
        return subprocess.run(['git', '-C', str(self.project), '-c', 'user.name=Test', '-c', 'user.email=test@example.invalid', *args],
                              check=True, capture_output=True, text=True).stdout.strip()

    def commit(self, **changes):
        for name, text in changes.items():
            self.write(name, text)
        self.git('add', '.')
        self.git('commit', '--quiet', '--allow-empty', '-m', 'change')
        return self.git('rev-parse', 'HEAD')

    def publish(self, release=None, **env):
        """Return the build steps, every step and the resulting images.env."""
        self.log.write_text('')
        content = release if isinstance(release, str) else json.dumps(release or self.release)
        result = subprocess.run(['bash', str(self.project / PUBLISH)], env=self.env | {'TEST_CONTENT': content} | env,
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.message = result.stderr
        steps = self.log.read_text().splitlines()
        images = dict(line.split('=', 1) for line in (self.project / 'artifacts/build/images.env').read_text().splitlines())
        return [step.split()[1] for step in steps if step.startswith('build')], steps, images

    def test_only_the_changed_image_is_built(self):
        for changed, other in (('backend', 'frontend'), ('frontend', 'backend')):
            with self.subTest(changed=changed):
                self.git('reset', '--hard', '--quiet', self.built)
                revision = self.commit(**{f'{changed}/new file.txt': 'new'})
                built, _, images = self.publish()
                self.assertEqual(built, [changed])
                expected = {}
                for name, digest, source in ((changed, NEW, revision), (other, EARLIER, self.built)):
                    expected |= {f'{name.upper()}_IMAGE_REF': f'{REPOSITORY}{name}@{digest}',
                                 f'{name.upper()}_IMAGE_TAG': f'{REPOSITORY}{name}:{source}',
                                 f'{name.upper()}_IMAGE_REVISION': source}
                self.assertEqual(images, expected | {f'{other.upper()}_IMAGE_REUSED': 'true'})

    def test_other_changes_reuse_both_images_after_verifying_the_release_digest(self):
        self.commit(**{'README.md': 'second\n', 'docs/guide.md': 'new\n'})
        built, steps, _ = self.publish()
        self.assertEqual(built, [])
        self.assertEqual(steps, [f'resolve {REPOSITORY}release:latest', f'verify {REPOSITORY}release@{RELEASE}',
                                 f'pull {REPOSITORY}release@{RELEASE}'])

    def test_an_image_is_compared_with_the_revision_it_was_built_from(self):
        # The release reused a frontend from before the change that this build must include.
        changed = self.commit(**{'frontend/app.ts': 'second\n'})
        self.release['revision'] = self.release['images']['backend']['revision'] = changed
        self.commit()
        self.assertEqual(self.publish()[0], ['frontend'])

    def test_a_changed_publish_script_or_a_request_rebuilds_both(self):
        self.assertEqual(self.publish(REBUILD_IMAGES='true')[1], ['build backend', 'build frontend'])
        self.assertEqual(self.publish(REBUILD_IMAGES='false')[0], [])
        script = (self.project / PUBLISH).read_text()
        self.commit(**{PUBLISH: script + '# changed\n'})
        self.assertEqual(self.publish()[0], ['backend', 'frontend'])

    def test_without_a_trusted_release_both_images_are_built(self):
        self.commit()
        for step, reached in (('resolve', 1), ('verify', 2), ('pull', 3)):
            with self.subTest(step=step):
                built, steps, _ = self.publish(TEST_FAIL=step)
                self.assertEqual(built, ['backend', 'frontend'])
                self.assertEqual(len(steps), reached + 2)
                self.assertIn('no usable earlier release file', self.message)
        self.assertEqual(self.publish(TEST_RELEASE='')[0], ['backend', 'frontend'])
        self.assertEqual(self.publish(COSIGN_PUBLIC_KEY_FILE=str(self.tmp / 'missing'))[0], ['backend', 'frontend'])

    def test_a_malformed_or_foreign_release_is_not_reused(self):
        self.commit()
        backend = self.release['images']['backend']
        images = self.release['images']
        cases = {
            'not json': 'release', 'a list': '[]', 'another format': self.release | {'formatVersion': 2},
            'another application': self.release | {'application': 'other'}, 'no migration': self.release | {'latestMigration': 0},
            'a short revision': self.release | {'revision': 'main'}, 'one image': self.release | {'images': {'backend': backend}},
            'a tag': self.release | {'images': images | {'backend': backend | {'reference': REPOSITORY + 'backend:latest'}}},
        }
        for name, release in cases.items():
            with self.subTest(name):
                self.assertEqual(self.publish(release)[0], ['backend', 'frontend'])
        for name, change in {'another repository': {'reference': f'ghcr.io/other/backend@{EARLIER}'},
                             'an unknown revision': {'revision': 'f' * 40}}.items():
            with self.subTest(name):
                self.assertEqual(self.publish(self.release | {'images': images | {'backend': backend | change}})[0], ['backend'])


if __name__ == '__main__':
    unittest.main()
