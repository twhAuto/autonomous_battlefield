#!/usr/bin/env python3
"""The release file names one build's revision, migration and images, and is signed by digest.

A Docker double answers the ORAS and Cosign calls.
"""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
PUBLISH = 'scripts/ci/publish-release-file.py'
REVISION = 'b' * 40
EARLIER = 'd' * 40
BACKEND = 'ghcr.io/test/autonomous-battlefield-backend@sha256:' + 'a' * 64
FRONTEND = 'ghcr.io/test/autonomous-battlefield-frontend@sha256:' + 'c' * 64
DIGEST = 'sha256:' + 'e' * 64
REPOSITORY = 'ghcr.io/test/autonomous-battlefield-release'
IMAGES = {'BACKEND_IMAGE_REF': BACKEND, 'BACKEND_IMAGE_REVISION': REVISION,
          'FRONTEND_IMAGE_REF': FRONTEND, 'FRONTEND_IMAGE_REVISION': EARLIER}
DOCKER = '''#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
with open(os.environ['TEST_CALLS'], 'a') as log:
    log.write(json.dumps(args) + '\\n')
step = next(name for name in ('push', 'sign', 'verify') if name in args)
if step == os.environ.get('TEST_FAIL'):
    sys.exit(1)
print(json.dumps({'digest': os.environ['TEST_DIGEST']} if step == 'push' else [{'critical': {}}]))
'''


class ReleaseFileTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix='battlefield-release-')
        self.addCleanup(directory.cleanup)
        self.tmp = Path(directory.name)
        self.project = self.tmp / 'project with spaces'
        for name in (PUBLISH, 'scripts/ci/tool-versions.env'):
            target = self.project / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(ROOT / name, target)
        migrations = self.project / 'backend/migrations'
        migrations.mkdir(parents=True)
        for name in ('00009_nine.sql', '00010_ten.sql', '00099_helpers_test.go', 'embed.go'):
            (migrations / name).touch()
        docker = self.tmp / 'bin/docker'
        docker.parent.mkdir()
        docker.write_text(DOCKER)
        docker.chmod(0o755)
        key = self.tmp / 'key.pem'
        key.write_text('fixture key')
        self.images = self.tmp / 'images.env'
        self.log = self.tmp / 'calls'
        self.output = self.project / 'artifacts/release'
        self.env = {name: value for name, value in os.environ.items() if not name.startswith('TEST_')}
        self.env.update(PATH=f'{docker.parent}:{os.environ["PATH"]}', TEST_CALLS=str(self.log), TEST_DIGEST=DIGEST,
                        IMAGE_TAG=REVISION, BUILD_IMAGES_FILE=str(self.images), DOCKER_CONFIG=str(self.tmp),
                        COSIGN_KEY_FILE=str(key), COSIGN_PUBLIC_KEY_FILE=str(key), COSIGN_PASSWORD='fixture-password')

    def publish(self, images=IMAGES, **env):
        self.images.write_text(''.join(f'{name}={value}\n' for name, value in images.items()))
        self.log.write_text('')
        result = subprocess.run(['python3', str(self.project / PUBLISH)], env=self.env | env, capture_output=True, text=True)
        return result, [json.loads(line) for line in self.log.read_text().splitlines()]

    def test_the_file_is_pushed_then_signed_and_verified_by_digest(self):
        result, calls = self.publish()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads((self.output / 'release.json').read_text()), {
            'formatVersion': 1, 'application': 'autonomous-battlefield', 'revision': REVISION, 'latestMigration': 10,
            'images': {'backend': {'reference': BACKEND, 'revision': REVISION},
                       'frontend': {'reference': FRONTEND, 'revision': EARLIER}}})
        push, sign, verify = calls
        self.assertIn('push', push)
        self.assertEqual(push[-2:], [f'{REPOSITORY}:{REVISION}', 'release.json:application/json'])
        self.assertIn('sign', sign)
        self.assertIn('verify', verify)
        self.assertEqual((sign[-1], verify[-1]), (f'{REPOSITORY}@{DIGEST}',) * 2)
        self.assertEqual((self.output / 'reference.txt').read_text(), f'{REPOSITORY}:{REVISION}@{DIGEST}\n')

    def test_only_signing_receives_the_private_key_and_its_password(self):
        result, calls = self.publish()
        self.assertEqual([('COSIGN_PASSWORD' in call, any(':/cosign.key:ro' in part for part in call)) for call in calls],
                         [(False, False), (True, True), (False, False)])
        self.assertNotIn('fixture-password', json.dumps(calls) + result.stdout + result.stderr)

    def test_a_failed_step_reports_no_release(self):
        for step, count in (('push', 1), ('sign', 2), ('verify', 3)):
            with self.subTest(step=step):
                result, calls = self.publish(TEST_FAIL=step)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('Cannot publish the release file', result.stderr)
                self.assertEqual(len(calls), count)
                self.assertFalse((self.output / 'reference.txt').exists())
        result, calls = self.publish(TEST_DIGEST='latest')
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(len(calls), 1, 'nothing is signed without a digest')

    def test_a_build_of_one_image_publishes_no_release_file(self):
        result, calls = self.publish({name: value for name, value in IMAGES.items() if name.startswith('BACKEND')})
        self.assertEqual((result.returncode, calls), (0, []), result.stderr)
        self.assertIn('published no frontend image', result.stdout)

    def test_incomplete_release_details_are_refused_before_publication(self):
        tagged = BACKEND.split('@')[0] + ':latest'
        cases = [(IMAGES | {'BACKEND_IMAGE_REF': tagged}, {}), (IMAGES | {'FRONTEND_IMAGE_REVISION': 'main'}, {}),
                 (IMAGES, {'IMAGE_TAG': 'main'}), (IMAGES, {'COSIGN_KEY_FILE': str(self.tmp / 'missing')})]
        for images, env in cases:
            with self.subTest(images=images, env=env):
                result, calls = self.publish(images, **env)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('Cannot publish the release file', result.stderr)
                self.assertEqual(calls, [])
        for path in (self.project / 'backend/migrations').glob('*.sql'):
            path.unlink()
        result, calls = self.publish()
        self.assertIn('no migrations found', result.stderr)
        self.assertEqual(calls, [])


if __name__ == '__main__':
    unittest.main()
