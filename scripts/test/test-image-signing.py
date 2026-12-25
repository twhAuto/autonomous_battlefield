#!/usr/bin/env python3
"""Publication signs both images, attests their evidence and verifies the result.

A Docker double answers the Cosign and registry calls in Cosign's own formats.
"""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
SIGN = 'scripts/ci/attest-and-sign-images.sh'
REVISION = 'b' * 40
BACKEND = 'ghcr.io/test/backend@sha256:' + 'a' * 64
FRONTEND = 'ghcr.io/test/frontend@sha256:' + 'c' * 64
DOCKER = '''#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
with open(os.environ['TEST_CALLS'], 'a') as log:
    log.write(json.dumps(args) + '\\n')
if args[:3] == ['buildx', 'imagetools', 'inspect']:
    print('{"builder":{"id":"fixture"}}')
elif 'verify' in args:
    if args[args.index('--annotations') + 1] != 'revision=' + os.environ['TEST_REVISION']:
        sys.exit(1)
    print(json.dumps([{'optional': {'revision': os.environ['TEST_REVISION']}}]))
else:
    print('{}')
'''


class ImageSigningTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix='battlefield-signing-')
        self.addCleanup(directory.cleanup)
        tmp = Path(directory.name)
        self.project = tmp / 'project with spaces'
        for name in (SIGN, 'scripts/ci/tool-versions.env'):
            target = self.project / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(ROOT / name, target)
        generator = self.project / 'scripts/ci/generate-ai-manifest.sh'
        generator.write_text('#!/bin/sh\nexit 0\n')
        docker = tmp / 'bin/docker'
        docker.parent.mkdir()
        docker.write_text(DOCKER)
        for program in (generator, docker):
            program.chmod(0o755)
        key = tmp / 'key.pem'
        key.write_text('fixture key')
        images = tmp / 'images.env'
        images.write_text(f'IMAGE_TAG={REVISION}\nBACKEND_IMAGE_REF={BACKEND}\nFRONTEND_IMAGE_REF={FRONTEND}\n')
        self.log = tmp / 'calls'
        self.env = {name: value for name, value in os.environ.items() if not name.startswith(('TEST_', 'BACKEND_', 'FRONTEND_'))}
        self.env.update(PATH=f'{docker.parent}:{os.environ["PATH"]}', TEST_CALLS=str(self.log), TEST_REVISION=REVISION,
                        COSIGN_PUBLIC_KEY_FILE=str(key), COSIGN_KEY_FILE=str(key),
                        BUILD_IMAGES_FILE=str(images), DOCKER_CONFIG=str(tmp))

    def sign(self, **env):
        self.log.write_text('')
        result = subprocess.run(['bash', str(self.project / SIGN)], env=self.env | env, capture_output=True, text=True)
        return result, [json.loads(line) for line in self.log.read_text().splitlines()]

    def test_both_images_are_signed_in_both_formats_and_verified(self):
        result, calls = self.sign()
        self.assertEqual(result.returncode, 0, result.stderr)
        # Kyverno discovers the legacy format; it needs Cosign's new signing config off.
        signs = [call for call in calls if 'sign' in call]
        legacy = [call for call in signs if '--new-bundle-format=false' in call]
        self.assertEqual((len(signs), len(legacy)), (4, 2))
        self.assertTrue(all('--use-signing-config=false' in call for call in legacy))
        signatures = [call for call in calls if 'verify' in call]
        self.assertEqual(len(signatures), 2)
        self.assertTrue(all('--new-bundle-format=false' in call and 'revision=' + REVISION in call for call in signatures))
        self.assertEqual(len([call for call in calls if 'verify-attestation' in call]), 6)

    def test_a_reused_image_keeps_its_earlier_evidence(self):
        result, calls = self.sign(FRONTEND_IMAGE_REUSED='true')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(any(BACKEND in call for call in calls))
        self.assertFalse(any(FRONTEND in call for call in calls))

    def test_a_signature_for_another_revision_fails_publication(self):
        result, _ = self.sign(TEST_REVISION='d' * 40)
        self.assertNotEqual(result.returncode, 0)


if __name__ == '__main__':
    unittest.main()
