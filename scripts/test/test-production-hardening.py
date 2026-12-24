"""Production boundaries with synthetic credentials and no live cluster mutations."""
import importlib.util
import os
from pathlib import Path
import shutil
import ssl
import subprocess
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[2]


def module(name, file):
    spec = importlib.util.spec_from_file_location(name, ROOT / file)
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


recovery = module('recovery', 'scripts/lib/production_recovery.py')
tls = module('tls', 'scripts/ops/configure-production-prometheus.py')


class RecoveryTests(unittest.TestCase):
    def state(self):
        return {'items': [{'metadata': {'name': name, 'generation': 3}, 'status': {'observedGeneration': 3, 'updatedReplicas': 1, 'readyReplicas': 1},
            'spec': {'replicas': 1, 'template': {'spec': {'containers': [{'name': name.removeprefix('battlefield-'), 'image': 'ghcr.io/test/image@sha256:'+'a'*64}]}}}}
            for name in (*recovery.BACKENDS, 'battlefield-frontend')]}

    def test_only_exact_cluster_and_image_pair_authorizes_recovery(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp)/'recovery.json'
            digest = 'ghcr.io/test/image@sha256:'+'a'*64
            self.assertEqual(recovery.approved(path, 'cluster', digest, digest, [0, 1]), '')
            recovery.record(path, 'cluster', 'b'*40, self.state(), [0, 1])
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            self.assertEqual(recovery.approved(path, 'cluster', digest, digest, [0, 1]), digest)
            self.assertEqual(recovery.approved(path, 'cluster', digest, digest, [0, 1, 2]), '')
            self.assertEqual(recovery.approved(path, 'cluster', digest, digest, [0]), '')
            self.assertEqual(recovery.approved(path, 'other-cluster', digest, digest, [0, 1]), '')
            self.assertEqual(recovery.approved(path, 'cluster', digest, 'other', [0, 1]), '')
            previous = path.read_bytes()
            state = self.state(); state['items'][0]['status']['readyReplicas'] = 0
            with self.assertRaises(ValueError): recovery.record(path, 'cluster', 'b'*40, state, [0, 1])
            self.assertEqual(path.read_bytes(), previous)
            state = self.state(); state['items'][1]['spec']['template']['spec']['containers'][0]['image'] = 'ghcr.io/test/image@sha256:'+'c'*64
            with self.assertRaises(ValueError): recovery.record(path, 'cluster', 'b'*40, state, [0, 1])
            state = self.state(); state['items'][-1]['spec']['replicas'] = 0
            state['items'][-1]['status'].update(updatedReplicas=0, readyReplicas=0)
            with self.assertRaises(ValueError): recovery.record(path, 'cluster', 'b'*40, state, [0, 1])
            alias = Path(tmp)/'alias.json'; alias.symlink_to(path)
            with self.assertRaises(ValueError): recovery.approved(alias, 'cluster', digest, digest, [0, 1])
            path.chmod(0o644)
            with self.assertRaises(ValueError): recovery.approved(path, 'cluster', digest, digest, [0, 1])


class RenderingTests(unittest.TestCase):
    def test_kubelet_export_requires_identity_and_public_unexpired_certificates(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            fixture = directory/'project'
            script = fixture/'scripts/ops/export-kind-kubelet-ca.sh'
            script.parent.mkdir(parents=True)
            shutil.copy(ROOT/'scripts/ops/export-kind-kubelet-ca.sh', script)
            (fixture/'scripts/lib').mkdir()
            (fixture/'scripts/lib/deployment-environment.sh').write_text('''
battlefield_env_preflight() {
  export BATTLEFIELD_ENV_FILE="$FIXTURE/deployment.env" KIND_CLUSTER_NAME=test
}
battlefield_env_verify_docker() { [[ "${WRONG_CLUSTER:-0}" == 0 ]]; }
''')
            bins = directory/'bin'; bins.mkdir()
            (bins/'kind').write_text('#!/bin/sh\n[ "$*" = "get nodes --name test" ] || exit 1\necho test-node\n')
            (bins/'docker').write_text('#!/bin/sh\n[ "$*" = "exec test-node cat /var/lib/kubelet/pki/kubelet.crt" ] || exit 1\ncat "$FIXTURE/source.pem"\n')
            for command in bins.iterdir(): command.chmod(0o755)
            certificate = directory/'source.pem'
            subprocess.run(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '8',
                '-subj', '/CN=test-node', '-keyout', str(directory/'key.pem'), '-out', str(certificate)],
                check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            env = {**os.environ, 'FIXTURE': str(directory), 'PATH': str(bins)+':'+os.environ['PATH']}
            command = ['bash', str(script)]
            subprocess.run(command, env=env, check=True, stdout=subprocess.DEVNULL)
            exported = directory/'kubelet-ca.crt'
            self.assertEqual(exported.read_bytes(), certificate.read_bytes())
            self.assertEqual(exported.stat().st_mode & 0o777, 0o600)
            previous = exported.read_bytes()
            result = subprocess.run(command, env={**env, 'WRONG_CLUSTER': '1'}, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(exported.read_bytes(), previous)
            certificate.write_bytes((directory/'key.pem').read_bytes())
            result = subprocess.run(command, env=env, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(exported.read_bytes(), previous)
            subprocess.run(['openssl', 'req', '-x509', '-key', str(directory/'key.pem'), '-days', '1',
                '-subj', '/CN=test-node', '-out', str(certificate)], check=True, capture_output=True)
            result = subprocess.run(command, env=env, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(exported.read_bytes(), previous)

    def test_tls_requires_public_trust_and_keeps_narrow_rbac(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)/'prometheus'
            shutil.copytree(ROOT/'infra/deploy/base/observability/prometheus', directory)
            source = (directory/'prometheus.yml').read_text()
            bad = Path(tmp)/'bad.pem'; bad.write_text('not a certificate')
            with self.assertRaises((ValueError, ssl.SSLError)): tls.configure(directory, bad)
            self.assertEqual((directory/'prometheus.yml').read_text(), source)
            tls.configure(directory, Path(ssl.get_default_verify_paths().cafile))
            result = (directory/'prometheus.yml').read_text()
            self.assertNotIn('insecure_skip_verify: true', result)
            self.assertIn('ca_file: /etc/prometheus/kubelet-ca.crt', result)
            self.assertNotIn('nodes/proxy', (directory/'rbac.yaml').read_text())
            rendered = subprocess.check_output(['kubectl', 'kustomize', str(directory)], text=True)
            self.assertIn('kubelet-ca.crt:', rendered)

    def test_policy_only_reconciliation_never_starts_or_restarts_tunnel(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            fixture = directory/'project'
            for relative in ('scripts/cd/reconcile-network-policies.sh', 'scripts/ops/render-limited-launch.py'):
                target = fixture/relative; target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy(ROOT/relative, target)
            (fixture/'scripts/lib').mkdir()
            (fixture/'scripts/lib/deployment-environment.sh').write_text('battlefield_env_preflight() { export KUBERNETES_CONTEXT=test KUBERNETES_NAMESPACE=battlefield; }\n')
            bins = directory/'bin'; bins.mkdir()
            kubectl = bins/'kubectl'
            kubectl.write_text('#!/usr/bin/env python3\nimport json,sys\nassert sys.argv[5:7]==["apply","-f"]\nitems=json.load(open(sys.argv[7]))["items"]\nassert len(items)==2 and all(i["kind"]=="NetworkPolicy" for i in items)\n')
            kubectl.chmod(0o755)
            subprocess.run(['bash', str(fixture/'scripts/cd/reconcile-network-policies.sh')], check=True,
                env={**os.environ, 'DEPLOY_ENV': 'production', 'PATH': str(bins)+':'+os.environ['PATH']})


if __name__ == '__main__':
    unittest.main()
