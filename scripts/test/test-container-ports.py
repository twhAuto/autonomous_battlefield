#!/usr/bin/env python3
"""Reject rendered workload containers that declare the same port twice.

The API server refuses a duplicate port only when it creates a workload. Applied over an
existing workload the entries merge, and removing the duplicate later deletes the port.

Requires kubectl for rendering, and PyYAML.
"""
from collections import Counter
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[2]
WORKLOADS = ('CronJob', 'DaemonSet', 'Deployment', 'Job', 'Pod', 'StatefulSet')


def pod_spec(workload):
    spec = workload['spec']
    if workload['kind'] == 'CronJob':
        spec = spec['jobTemplate']['spec']
    return spec if workload['kind'] == 'Pod' else spec['template']['spec']


def repeated_ports(container):
    """Return the port names and containerPort/protocol pairs the container declares more than once."""
    ports = container.get('ports') or []
    declared = Counter(port['name'] for port in ports if 'name' in port)
    declared.update(f"{port['containerPort']}/{port.get('protocol', 'TCP')}" for port in ports)
    return [port for port, count in declared.items() if count > 1]


def duplicate_ports(manifests):
    """Return (workload, container, port) for each repeated port in a YAML stream."""
    problems = []
    for document in yaml.safe_load_all(manifests):
        if not document or document['kind'] not in WORKLOADS:
            continue
        workload = f"{document['kind']}/{document['metadata']['name']}"
        pod = pod_spec(document)
        for container in pod.get('initContainers', []) + pod['containers']:
            problems += [(workload, container['name'], port) for port in repeated_ports(container)]
    return problems


def render(directory):
    result = subprocess.run(['kubectl', 'kustomize', str(directory)], capture_output=True, text=True)
    if result.returncode:
        raise RuntimeError(f'{directory} does not render: {result.stderr}')
    return result.stdout


class ContainerPortTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix='bf-container-ports-')
        self.addCleanup(temporary.cleanup)
        self.directory = Path(temporary.name)

    def rendered_fixture(self, *ports):
        """Render a Deployment with the given ports, so the cases cover what Kustomize emits."""
        container = {'name': 'app', 'image': 'fixture', 'ports': list(ports)}
        deployment = {'apiVersion': 'apps/v1', 'kind': 'Deployment', 'metadata': {'name': 'fixture'},
                      'spec': {'template': {'spec': {'containers': [container]}}}}
        (self.directory / 'deployment.yaml').write_text(yaml.safe_dump(deployment))
        (self.directory / 'kustomization.yaml').write_text('resources: [deployment.yaml]\n')
        return render(self.directory)

    def test_repeated_port_number_and_protocol_is_rejected(self):
        rendered = self.rendered_fixture({'name': 'health', 'containerPort': 13133},
                                         {'name': 'probe', 'containerPort': 13133, 'protocol': 'TCP'})
        self.assertEqual(duplicate_ports(rendered), [('Deployment/fixture', 'app', '13133/TCP')])

    def test_repeated_port_name_is_rejected(self):
        rendered = self.rendered_fixture({'name': 'health', 'containerPort': 13133},
                                         {'name': 'health', 'containerPort': 13134})
        self.assertEqual(duplicate_ports(rendered), [('Deployment/fixture', 'app', 'health')])

    def test_one_port_number_may_serve_two_protocols(self):
        rendered = self.rendered_fixture({'name': 'dns', 'containerPort': 53, 'protocol': 'UDP'},
                                         {'name': 'dns-tcp', 'containerPort': 53, 'protocol': 'TCP'})
        self.assertEqual(duplicate_ports(rendered), [])

    def test_repository_workloads_declare_each_port_once(self):
        infra = self.directory / 'infra'
        # Private inputs are never read: empty files stand in for the staged Secret sources.
        for part in ('deploy', 'local'):
            shutil.copytree(ROOT / 'infra' / part, infra / part, ignore=shutil.ignore_patterns('*.env'))
        kustomizations = sorted(infra.rglob('kustomization.yaml'))
        # A component only adds to a base, so it is rendered through the overlays that include it.
        kustomizations = [path for path in kustomizations if yaml.safe_load(path.read_text())['kind'] != 'Component']
        for path in kustomizations:
            for generator in yaml.safe_load(path.read_text()).get('secretGenerator', []):
                for source in generator.get('envs', []):
                    (path.parent / source).touch()
        # Bases are rendered too, because an overlay patch can merge a duplicate out of sight.
        self.assertTrue(kustomizations)
        for path in kustomizations:
            with self.subTest(kustomization=str(path.parent.relative_to(infra))):
                self.assertEqual(duplicate_ports(render(path.parent)), [])


if __name__ == '__main__':
    unittest.main()
