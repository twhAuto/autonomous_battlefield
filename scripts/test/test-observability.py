#!/usr/bin/env python3
"""The monitoring operation applies only a reviewed plan, and records only what works.

An in-memory cluster stands in for Kubernetes and for the scripts that the operation calls.
"""
from contextlib import redirect_stderr, redirect_stdout
import copy
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('observability', ROOT / 'scripts/infra/observability.py')
observability = importlib.util.module_from_spec(spec)
spec.loader.exec_module(observability)
lock = observability.platform.lock
REVISION, NEWER = 'a' * 40, 'b' * 40
KIBANA = 'Deployment battlefield/battlefield-kibana'


def workload(name, version, config=None, kind='Deployment', namespace='battlefield'):
    volumes = [{'name': 'config', 'configMap': {'name': config}}] if config else []
    return {'apiVersion': 'apps/v1', 'kind': kind, 'metadata': {'name': 'battlefield-' + name, 'namespace': namespace},
            'spec': {'template': {'spec': {'volumes': volumes, 'containers': [
                {'name': name, 'image': f'registry.example:5000/{name}:{version}@sha256:' + 'c' * 64}]}}}}


def config(name, text, namespace='battlefield'):
    return {'apiVersion': 'v1', 'kind': 'ConfigMap', 'metadata': {'name': name, 'namespace': namespace}, 'data': {'config.yaml': text}}


def manifests():
    return {'observability': [
                config('battlefield-prometheus-config-aaaaaaaaaa', 'interval: 15s\nrules: []\n'),
                workload('prometheus', 'v3.12.0', 'battlefield-prometheus-config-aaaaaaaaaa'),
                workload('elasticsearch', '9.4.4'), workload('kibana', '9.4.4')],
            'logging-collector': [
                {'apiVersion': 'v1', 'kind': 'Namespace', 'metadata': {'name': 'battlefield-logging'}},
                workload('fluent-bit', '4.2.3', kind='DaemonSet', namespace='battlefield-logging')]}


class Cluster(observability.Monitoring):
    """Keeps the objects in memory, and marks them as Kubernetes would."""

    def __init__(self):
        super().__init__({'BF_CLUSTER': 'node', 'BF_UID': 'uid', 'KUBERNETES_CONTEXT': 'fixture'}, '.')
        self.files, self.live, self.calls = manifests(), {}, []
        self.namespaces, self.kibana = {'battlefield'}, 'unchanged'
        self.rollout_fails = self.check_fails = False
        self.not_ready, self.surging = set(), set()

    def script(self, name, *arguments, fd=None, **options):
        self.calls.append((name, *arguments[:1]))
        if arguments[0] == 'render':
            for part, items in self.files.items():
                (self.directory / (part + '.yaml')).write_text(json.dumps(items))
            (self.directory / 'kibana-setup.yaml').write_text('{}')
        elif arguments[0] == 'kibana-needs':
            return 0, self.kibana.encode() + b'\n'
        elif arguments[0] == 'rollout':
            assert fd is not None, 'the rollout must inherit the operation lock'
            if self.rollout_fails:
                return 1, None
            self.namespaces.add('battlefield-logging')
            for item in sum(self.files.values(), []):
                self.live[observability.key(item)] = self.maintained(item, uid='uid', resourceVersion='7')
            self.kibana = 'unchanged'
        elif arguments[0] == 'monitoring':
            return int(self.check_fails), None
        return 0, None

    @staticmethod
    def maintained(item, **metadata):
        item = copy.deepcopy(item)
        item['metadata'] |= {'generation': 2, 'annotations': {'deployment.kubernetes.io/revision': metadata.get('uid', '')}} | metadata
        return item

    def running(self, name):
        item = copy.deepcopy(self.live[name])
        ready = int(name not in self.not_ready)
        item['status'] = {'observedGeneration': 2, 'replicas': 1 + (name in self.surging), 'updatedReplicas': 1, 'availableReplicas': ready,
                          'desiredNumberScheduled': 1, 'updatedNumberScheduled': 1, 'numberAvailable': ready}
        return item

    def kubectl(self, *arguments, document=None):
        self.calls.append(('kubectl', *arguments[:2]))
        def items(found):
            return json.dumps({'kind': 'List', 'items': found}) if found else ''
        if arguments[:2] == ('get', 'namespace'):
            return items([{'kind': 'Namespace', 'metadata': {'name': arguments[2]}}] if arguments[2] in self.namespaces else [])
        if arguments[:2] == ('get', 'configmap'):
            name = f'ConfigMap battlefield/{arguments[2]}'
            return items([self.live[name]] if name in self.live else [])
        if arguments[0] == 'apply' and document:
            item = json.loads(document)
            self.live[observability.key(item)] = item
            return ''
        wanted = json.loads(Path(arguments[arguments.index('-f') + 1]).read_text())
        if arguments[0] == 'apply':
            namespace = wanted[-1]['metadata']['namespace']
            assert arguments[1] == '--dry-run=' + ('server' if namespace in self.namespaces else 'client'), arguments
            return items([self.maintained(item) for item in wanted])
        assert arguments[0] == 'get', arguments
        return items([self.running(name) for name in map(observability.key, wanted) if name in self.live])

    def recorded(self):
        return self.live.get('ConfigMap battlefield/' + observability.RECORD, {}).get('data')


class OperationTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.directory = Path(temporary.name)
        self.receipt = self.directory / 'receipt.json'
        self.cluster = Cluster()
        self.revision = REVISION
        def connect(environment, directory):
            self.cluster.environment, self.cluster.directory = environment, Path(directory)
            return self.cluster
        for patched in (patch.object(observability, 'Monitoring', connect),
                        patch.object(observability, 'production', lambda: self.cluster.environment),
                        patch.object(observability.platform, 'trusted_revision'),
                        patch.object(observability.platform, 'git', lambda *arguments: self.revision),
                        patch.object(lock.Path, 'home', return_value=self.directory)):
            patched.start()
            self.addCleanup(patched.stop)

    def run_action(self, action, revision=None):
        """The exit code, everything printed, and the report."""
        report = self.directory / (action + '.json')
        output = io.StringIO()
        arguments = SimpleNamespace(action=action, report=str(report), revision=revision or self.revision, receipt=str(self.receipt))
        with redirect_stdout(output), redirect_stderr(output):
            code = observability.execute(arguments)
        return code, output.getvalue(), json.loads(report.read_text())

    def install(self):
        self.run_action('plan')
        self.run_action('apply')

    def rollouts(self):
        return self.cluster.calls.count(('observability.sh', 'rollout'))

    def test_a_first_installation_lists_everything_and_is_recorded_after_its_check(self):
        self.cluster.kibana = 'restart'
        _, output, report = self.run_action('plan')
        self.assertIn('create: Deployment battlefield/battlefield-prometheus', output)
        self.assertIn('create: DaemonSet battlefield-logging/battlefield-fluent-bit', output)
        self.assertEqual((report['restarts'], report['record']), ([], None))
        self.assertEqual(self.rollouts(), 0)
        _, _, report = self.run_action('apply')
        record = self.cluster.recorded()
        self.assertEqual((record['revision'], record['elasticsearch']), (REVISION, '9.4.4'))
        self.assertEqual(report['record'], record)
        self.assertLess(self.cluster.calls.index(('observability.sh', 'rollout')), self.cluster.calls.index(('smoke-test.sh', 'monitoring')))
        self.assertEqual(self.run_action('verify')[0], 0)

    def test_an_unchanged_plan_is_empty(self):
        self.install()
        _, output, report = self.run_action('plan')
        self.assertEqual((report['changes'], report['restarts'], report['kibana']), ({}, [], 'unchanged'))
        self.assertIn('Changes: none\nRestarts: none\nKibana setup: unchanged', output)
        self.assertEqual((self.directory / 'plan.diff').read_text().strip(), '')

    def test_a_plan_shows_what_changes_inside_a_config_and_which_programs_lose_data(self):
        self.install()
        items = self.cluster.files['observability']
        items[0] = config('battlefield-prometheus-config-bbbbbbbbbb', 'interval: 30s\nrules: []\n')
        items[1] = workload('prometheus', 'v3.13.0', 'battlefield-prometheus-config-bbbbbbbbbb')
        _, output, report = self.run_action('plan')
        self.assertEqual(report['changes'], {'ConfigMap battlefield/battlefield-prometheus-config-bbbbbbbbbb': 'create',
                                             'Deployment battlefield/battlefield-prometheus': 'change'})
        self.assertIn('Restarts: battlefield-prometheus (loses its stored metrics)', output)
        self.assertIn('prometheus v3.12.0 -> v3.13.0', output)
        difference = (self.directory / 'plan.diff').read_text()
        # The new ConfigMap has another name; its content is compared with the mounted one.
        self.assertIn('--- ConfigMap battlefield/battlefield-prometheus-config-aaaaaaaaaa\n', difference)
        self.assertIn('-    interval: 15s\n+    interval: 30s\n     rules: []\n', difference)

    def test_a_kibana_that_needs_a_restart_or_only_its_setup_is_part_of_the_plan(self):
        self.install()
        for needs, restarts, line in (('restart', ['battlefield-kibana'], 'Kibana setup: runs'), ('setup', [], 'Kibana setup: runs'),
                                      ('unknown', [], 'Kibana setup: decided once Elasticsearch answers')):
            with self.subTest(needs=needs):
                self.cluster.kibana = needs
                _, output, report = self.run_action('plan')
                self.assertEqual(report['restarts'], restarts)
                self.assertIn(line, output)

    def test_apply_refuses_anything_but_the_fresh_reviewed_plan(self):
        self.install()
        rollouts = self.rollouts()
        self.run_action('plan')
        reviewed = json.loads(self.receipt.read_text())
        def refused(message, **changes):
            observability.write(self.receipt, json.dumps(reviewed | changes))
            with self.assertRaisesRegex(ValueError, message):
                self.run_action('apply')
        refused('Plan expired', created=reviewed['created'] - 1801)
        refused('revision or encrypted inputs changed', revision=NEWER)
        refused('Plan target', inputs='another cluster')
        self.cluster.live[KIBANA]['metadata']['labels'] = {'edited': 'by hand'}
        refused('changed since the reviewed plan')
        self.assertEqual(json.loads((self.directory / 'apply.json').read_text())['error'][:33], 'Monitoring in the cluster changed')
        self.assertEqual(self.rollouts(), rollouts)

    def test_a_plan_is_used_once_even_when_its_rollout_fails(self):
        self.cluster.rollout_fails = True
        self.run_action('plan')
        with self.assertRaisesRegex(ValueError, 'rollout failed'):
            self.run_action('apply')
        self.assertIsNone(self.cluster.recorded())
        with self.assertRaises((ValueError, OSError)):
            self.run_action('apply')
        self.assertEqual(self.rollouts(), 1)

    def test_nothing_is_recorded_when_monitoring_does_not_work_after_the_rollout(self):
        for broken in ('check', 'not ready'):
            with self.subTest(broken=broken):
                self.cluster = Cluster()
                self.cluster.check_fails = broken == 'check'
                self.cluster.not_ready = {KIBANA} if broken == 'not ready' else set()
                self.run_action('plan')
                with self.assertRaisesRegex(ValueError, 'does not work as planned'):
                    self.run_action('apply')
                self.assertIsNone(self.cluster.recorded())
                self.assertEqual(self.rollouts(), 1)

    def test_versions_that_could_not_start_are_refused_before_a_receipt_exists(self):
        def refused(message, elasticsearch, kibana):
            self.receipt.unlink(missing_ok=True)
            self.cluster.files['observability'][2:] = [workload('elasticsearch', elasticsearch), workload('kibana', kibana)]
            with self.assertRaisesRegex(ValueError, message):
                self.run_action('plan')
            self.assertFalse(self.receipt.exists())
        refused('needs the same version', '9.4.4', '9.5.0')
        refused('full Elasticsearch and Kibana version', 'latest', 'latest')
        self.cluster = Cluster()
        self.install()
        refused('cannot open data that 9.4.4 stored', '9.4.3', '9.4.3')
        # The record still knows the version when the program itself is gone.
        del self.cluster.live['Deployment battlefield/battlefield-elasticsearch']
        refused('cannot open data that 9.4.4 stored', '9.3.10', '9.3.10')
        self.cluster.files['observability'][2:] = [workload('elasticsearch', '9.10.0'), workload('kibana', '9.10.0')]
        self.run_action('plan')
        self.assertTrue(self.receipt.exists())

    def test_verify_separates_broken_monitoring_from_a_waiting_update(self):
        code, output, _ = self.run_action('verify')
        self.assertEqual(code, 0)
        self.assertIn('notice: no completed apply is recorded', output)
        self.install()
        def outcome(expected, message):
            code, output, report = self.run_action('verify')
            self.assertEqual(code, expected, output)
            self.assertIn(message, output)
            self.assertEqual(bool(report['problems']), expected == 3)
        self.cluster.live[KIBANA]['metadata']['labels'] = {'edited': 'by hand'}
        outcome(3, 'problem: changed outside this job: Deployment battlefield/battlefield-kibana')
        self.cluster.files['observability'][1] = workload('prometheus', 'v3.13.0')
        self.revision = NEWER
        outcome(0, f'notice: a change is waiting: revision {REVISION} is applied and {NEWER} has other monitoring files')
        self.cluster.not_ready = {'DaemonSet battlefield-logging/battlefield-fluent-bit'}
        outcome(3, 'problem: not ready: DaemonSet battlefield-logging/battlefield-fluent-bit')
        self.cluster.not_ready, self.cluster.check_fails = set(), True
        outcome(3, 'problem: the monitoring check failed')
        self.assertEqual(self.rollouts(), 1)

    def test_a_new_pod_that_cannot_start_is_a_problem_while_the_old_one_still_serves(self):
        self.install()
        self.cluster.files['observability'][1] = workload('prometheus', 'v3.13.0')
        self.cluster.surging = {'Deployment battlefield/battlefield-prometheus'}
        code, output, _ = self.run_action('verify')
        self.assertEqual(code, 3)
        self.assertIn('problem: not ready: Deployment battlefield/battlefield-prometheus', output)

    def test_a_lost_kibana_setup_is_a_problem(self):
        self.install()
        self.cluster.kibana = 'setup'
        code, output, _ = self.run_action('verify')
        self.assertEqual(code, 3)
        self.assertIn('changed outside this job: Kibana setup', output)

    def test_it_refuses_to_run_before_the_application_or_beside_another_operation(self):
        self.cluster.namespaces.clear()
        with self.assertRaisesRegex(ValueError, 'application is not installed yet'):
            self.run_action('plan')
        self.cluster.namespaces.add('battlefield')
        holder = subprocess.Popen([sys.executable, str(ROOT / 'scripts/infra/operation-lock.py'), '--', 'sh', '-c', 'echo held; read line'],
                                  env=os.environ | {'HOME': str(self.directory)}, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        try:
            self.assertEqual(holder.stdout.readline(), b'held\n')
            with self.assertRaisesRegex(ValueError, 'Another platform/deployment operation'):
                self.run_action('plan')
            self.assertEqual(self.run_action('verify')[0], 0, 'a check only reads')
        finally:
            holder.communicate(b'\n')
        self.assertEqual(self.run_action('plan')[0], 0)


class EntryPointTests(unittest.TestCase):
    def test_a_pull_request_job_is_refused_before_it_reaches_a_cluster(self):
        with tempfile.TemporaryDirectory() as temporary, patch.dict(os.environ, {'CHANGE_ID': '7'}), \
                patch.object(observability, 'production') as production:
            for action in ('plan', 'apply'):
                with self.subTest(action=action), self.assertRaisesRegex(ValueError, 'PR jobs cannot invoke'):
                    observability.execute(SimpleNamespace(action=action, report=temporary + '/report', revision=REVISION, receipt=temporary + '/receipt'))
            production.assert_not_called()

    def test_plan_and_apply_need_a_revision_and_a_receipt(self):
        for arguments in (['plan'], ['apply', '--revision', REVISION], ['plan', '--receipt', 'receipt']):
            result = subprocess.run([sys.executable, str(ROOT / 'scripts/infra/observability.py'), *arguments, '--report', 'unused'],
                                    capture_output=True, text=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn('require --revision and --receipt', result.stderr)


class PipelineTests(unittest.TestCase):
    def test_the_job_checks_out_main_before_credentials_and_applies_only_after_review(self):
        pipeline = (ROOT / 'infra/jenkins/Jenkinsfile.observability').read_text()
        order = [pipeline.index(text) for text in (
            "lock(resource: 'battlefield-production-platform')", 'timeout(time: 60', "choices: ['verify', 'plan', 'apply']",
            "env.JOB_NAME != 'battlefield-platform/observability' || env.CHANGE_ID", 'def source = checkout scm',
            "credentialsId: 'battlefield-production-kubeconfig'", "operation(params.ACTION == 'verify' ? 'verify' : 'plan')",
            'input message:', "submitter: 'whtan'", 'current.GIT_COMMIT != env.PLATFORM_REVISION', "operation('apply')")]
        self.assertEqual(order, sorted(order))
        self.assertEqual(pipeline.count('credentialsId:'), 1, 'monitoring needs no application secret or registry login')


if __name__ == '__main__':
    unittest.main()
