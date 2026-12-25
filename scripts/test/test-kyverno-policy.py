#!/usr/bin/env python3
"""The admission policy covers exactly the published images, and Kyverno installs only as pinned."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
APPLY = 'scripts/cd/apply-kyverno-policy.sh'
FILES = (APPLY,
         'infra/deploy/overlays/jenkins/kyverno/verify-images.yaml.template',
         'scripts/ci/tool-versions.env',
         'scripts/lib/image-metadata.sh')
MANIFEST = 'fixture kyverno install manifest\n'
KUBECTL = '''#!/usr/bin/env python3
import json, os, pathlib, sys
args = sys.argv[1:]
with open(os.environ['TEST_COMMANDS'], 'a') as log:
    log.write(json.dumps(args) + '\\n')
if '-f' in args:
    path = args[args.index('-f') + 1]
    if path == '-':
        sys.stdin.read()
    elif pathlib.Path(path).is_file():
        pathlib.Path(os.environ['TEST_POLICY']).write_text(pathlib.Path(path).read_text())
'''
CURL = '''#!/usr/bin/env python3
import json, os, pathlib, sys
args = sys.argv[1:]
with open(os.environ['TEST_COMMANDS'], 'a') as log:
    log.write(json.dumps(['curl', *args]) + '\\n')
pathlib.Path(args[args.index('--output') + 1]).write_text(os.environ['TEST_MANIFEST'])
'''


class KyvernoPolicyTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix='battlefield-kyverno-test-')
        self.addCleanup(directory.cleanup)
        tmp = Path(directory.name)
        self.project = tmp / 'project with spaces'
        for name in FILES:
            target = self.project / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(ROOT / name, target)
        # The fixture pins the synthetic manifest that the curl double serves.
        versions = self.project / 'scripts/ci/tool-versions.env'
        versions.write_text(re.sub(r'^KYVERNO_INSTALL_SHA256=.*$',
                                   'KYVERNO_INSTALL_SHA256=' + hashlib.sha256(MANIFEST.encode()).hexdigest(),
                                   versions.read_text(), count=1, flags=re.M))
        (self.project / 'scripts/lib/deployment-environment.sh').write_text('battlefield_env_preflight() { :; }\n')
        bins = tmp / 'bin'
        bins.mkdir()
        for name, text in (('kubectl', KUBECTL), ('curl', CURL)):
            (bins / name).write_text(text)
            (bins / name).chmod(0o755)
        (tmp / 'config.json').write_text('{}')
        key = tmp / 'key.pem'
        key.write_text('-----BEGIN PUBLIC KEY-----\nfixture\n-----END PUBLIC KEY-----\n')
        self.log = tmp / 'commands'
        self.policy = tmp / 'policy.yaml'
        self.env = {name: value for name, value in os.environ.items()
                    if not name.startswith(('PUBLISHED_', 'POLICY_', 'REGISTRY_', 'IMAGE_'))}
        self.env.update(PATH=f'{bins}:{os.environ["PATH"]}', TEST_COMMANDS=str(self.log), TEST_POLICY=str(self.policy),
                        TEST_MANIFEST=MANIFEST, DOCKER_CONFIG=str(tmp), COSIGN_PUBLIC_KEY_FILE=str(key),
                        KUBERNETES_CONTEXT='fixture')

    def apply(self, ok=True, **env):
        self.log.write_text('')
        result = subprocess.run(['bash', str(self.project / APPLY)], env=self.env | env, capture_output=True, text=True)
        self.assertEqual(result.returncode == 0, ok, result.stderr)
        return [json.loads(line) for line in self.log.read_text().splitlines()]

    def test_policy_names_only_the_published_repositories(self):
        for env, backend, frontend in (
                ({}, 'ghcr.io/twh09/autonomous-battlefield-backend', 'ghcr.io/twh09/autonomous-battlefield-frontend'),
                ({'REGISTRY_NAMESPACE': 'ghcr.io/fork'},
                 'ghcr.io/fork/autonomous-battlefield-backend', 'ghcr.io/fork/autonomous-battlefield-frontend'),
                ({'PUBLISHED_BACKEND_IMAGE': 'ghcr.io/custom/api', 'PUBLISHED_FRONTEND_IMAGE': 'ghcr.io/custom/web'},
                 'ghcr.io/custom/api', 'ghcr.io/custom/web')):
            with self.subTest(backend=backend):
                self.apply(**env)
                text = self.policy.read_text()
                self.assertEqual(re.findall(r'^            - "(.*)"$', text, re.M),
                                 [backend + ':*', backend + '@sha256:*', frontend + ':*', frontend + '@sha256:*'])
                self.assertEqual(text.count('-----BEGIN PUBLIC KEY-----'), 4)
                self.assertNotIn('__', text)

    def test_policy_keeps_the_repository_of_a_running_image(self):
        self.apply(REGISTRY_NAMESPACE='ghcr.io/new', POLICY_BACKEND_IMAGE_REF='ghcr.io/old/backend@sha256:' + 'b' * 64,
                   POLICY_FRONTEND_IMAGE_REF='ghcr.io/new/frontend@sha256:' + 'a' * 64)
        self.assertIn('ghcr.io/old/backend@sha256:*', self.policy.read_text())
        self.assertIn('ghcr.io/new/frontend:*', self.policy.read_text())

    def test_invalid_references_never_reach_kubectl(self):
        for env in ({'PUBLISHED_BACKEND_IMAGE': 'ghcr.io/*'}, {'PUBLISHED_FRONTEND_IMAGE': 'ghcr.io/team/image:latest'},
                    {'REGISTRY_NAMESPACE': 'ghcr.io/team\nmalicious'}, {'POLICY_BACKEND_IMAGE_REF': 'ghcr.io/team/image:latest'}):
            with self.subTest(env=env):
                self.assertEqual(self.apply(ok=False, **env), [])

    def test_kind_installs_the_pinned_manifest_and_k3s_installs_none(self):
        calls = self.apply()
        downloads = [call for call in calls if call[0] == 'curl']
        self.assertEqual(len(downloads), 1)
        self.assertIn('=https', downloads[0])
        self.assertTrue(downloads[0][-1].startswith('https://github.com/kyverno/kyverno/releases/download/v'), downloads)
        installed = downloads[0][downloads[0].index('--output') + 1]
        self.assertIn(['--context', 'fixture', 'apply', '--server-side', '--force-conflicts',
                       '--field-manager=battlefield-jenkins', '-f', installed], calls)
        tampered = self.apply(ok=False, TEST_MANIFEST='tampered manifest\n')
        self.assertEqual([call for call in tampered if call[0] != 'curl'], [])
        self.assertFalse(any(call[0] == 'curl' for call in self.apply(CLUSTER_DRIVER='k3s')))


if __name__ == '__main__':
    unittest.main()
