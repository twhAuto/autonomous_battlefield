#!/usr/bin/env python3
"""Plan, apply and verify production monitoring, separately from application delivery.

`verify` only reads: it checks that monitoring works, and compares the cluster with the last
completed apply and with this checkout. `plan` also only reads. It shows what an apply would
change and which programs would restart, and keeps a short-lived receipt. `apply` accepts that
receipt only while the revision and the cluster are still the same, uses it up, rolls out, checks,
and only then records the revision in the cluster. Run it as the registered operator, who has the
production profile; it needs no application secret.
"""
import argparse
from datetime import datetime, timezone
import difflib
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('platform_operations', ROOT / 'scripts/infra/platform.py')
platform = importlib.util.module_from_spec(spec)
spec.loader.exec_module(platform)

JOB = 'battlefield-platform/observability'
NAMESPACE = 'battlefield'
RECORD = 'battlefield-observability-release'
# The overlays that scripts/cd/observability.sh renders, and the namespace of each.
PARTS = {'observability': NAMESPACE, 'logging-collector': 'battlefield-logging'}
WORKLOADS = ('Deployment', 'DaemonSet', 'StatefulSet')
# These keep their data only as long as their pod.
LOST_ON_RESTART = {'battlefield-prometheus': 'stored metrics', 'battlefield-tempo': 'stored traces'}
IMAGE = re.compile(r'.+:([^:@/]+)@sha256:[0-9a-f]{64}')
VERSION = re.compile(r'v?(\d+)\.(\d+)\.(\d+)')
# Kustomize names a generated ConfigMap after its content.
GENERATED = re.compile(r'(.+)-[0-9a-z]{10}')
# Kubernetes maintains these itself, so a difference in them is not a change.
MAINTAINED = ('managedFields', 'resourceVersion', 'uid', 'generation', 'creationTimestamp')
MAINTAINED_ANNOTATIONS = ('kubectl.kubernetes.io/last-applied-configuration', 'deployment.kubernetes.io/revision',
                          'deprecated.daemonset.template.generation')


def production():
    """The settings of the registered production cluster, after checking that it is that cluster."""
    script = '. "$0" && battlefield_env_preflight >&2 && env -0'
    result = subprocess.run(['bash', '-c', script, str(ROOT / 'scripts/lib/deployment-environment.sh')],
                            env=os.environ | {'DEPLOY_ENV': 'production'}, stdout=subprocess.PIPE)
    if result.returncode:
        raise ValueError('The registered production cluster is not available')
    return dict(entry.split('=', 1) for entry in result.stdout.decode().split('\0') if '=' in entry)


class Monitoring:
    def __init__(self, environment, directory):
        self.environment, self.directory = environment, Path(directory)

    def run(self, command, fd=None, **options):
        environment = dict(self.environment)
        if fd is not None:
            environment[platform.lock.ENV] = str(fd)
            options['pass_fds'] = (fd,)
        with platform.lock.supervised(command, env=environment, **options) as child:
            output = child.communicate()[0]
            return child.returncode, output

    def script(self, name, *arguments, fd=None, **options):
        return self.run([str(ROOT / 'scripts/cd' / name), *arguments], fd, **options)

    def kubectl(self, *arguments, document=None):
        command = ['kubectl', '--context', self.environment['KUBERNETES_CONTEXT'], '--request-timeout=30s', *arguments]
        result = subprocess.run(command, env=self.environment, input=document, stdout=subprocess.PIPE, text=True)
        if result.returncode:
            raise ValueError('kubectl ' + arguments[0] + ' failed')
        return result.stdout

    def objects(self, *arguments):
        """The objects kubectl prints: a list, a single object, or nothing."""
        output = self.kubectl(*arguments, '-o', 'json')
        value = json.loads(output) if output.strip() else {'kind': 'List', 'items': []}
        return value['items'] if value['kind'] == 'List' else [value]

    def record(self):
        found = self.objects('get', 'configmap', RECORD, '--namespace', NAMESPACE, '--ignore-not-found')
        return found[0]['data'] if found else None

    def render(self):
        code, _ = self.script('observability.sh', 'render', str(self.directory))
        if code:
            raise ValueError('Could not render the monitoring manifests')
        digest = hashlib.sha256()
        for name in (*PARTS, 'kibana-setup'):
            digest.update((self.directory / (name + '.yaml')).read_bytes() + b'\0')
        return digest.hexdigest()

    def states(self):
        """Every object as it runs and as an apply would leave it, by name."""
        live, wanted = {}, {}
        for part, namespace in PARTS.items():
            path = str(self.directory / (part + '.yaml'))
            installed = self.objects('get', 'namespace', namespace, '--ignore-not-found')
            if not installed and namespace == NAMESPACE:
                raise ValueError('The application is not installed yet; deliver it first, then monitoring')
            # The server cannot try out objects in a namespace that does not exist.
            trial = 'server' if installed else 'client'
            wanted |= {key(item): settled(item) for item in self.objects('apply', '--dry-run=' + trial, '-f', path)}
            live |= {key(item): settled(item) for item in self.objects('get', '-f', path, '--ignore-not-found')}
        return live, wanted

    def kibana_needs(self, live):
        if 'Deployment battlefield/battlefield-kibana' not in live:
            return 'restart'
        code, output = self.script('observability.sh', 'kibana-needs', stdout=subprocess.PIPE)
        needs = output.decode().strip()
        if code or needs not in ('restart', 'setup', 'unchanged', 'unknown'):
            raise ValueError('Could not inspect Kibana')
        return needs

    def inspect(self):
        checksum = self.render()
        live, wanted = self.states()
        changed = [name for name in wanted if live.get(name) != wanted[name]]
        kibana = self.kibana_needs(live)
        state = {
            'checksum': checksum,
            'record': self.record(),
            'versions': {'running': versions(live), 'wanted': versions(wanted)},
            'changes': {name: 'change' if name in live else 'create' for name in changed},
            'restarts': restarts(live, wanted, kibana),
            'kibana': kibana,
            'not_ready': sorted(name for name, item in live.items() if not ready(item)),
        }
        self.difference = self.compare(live, wanted, changed)
        # Binds a plan to the cluster it was made for: any other difference is another plan.
        state['change_digest'] = hashlib.sha256(json.dumps(
            [state[name] for name in ('checksum', 'record', 'versions', 'changes', 'kibana')] + self.difference).encode()).hexdigest()
        return state

    def compare(self, live, wanted, changed):
        """A readable difference; a generated ConfigMap is compared with the one it replaces."""
        mounted = set(config_maps(list(live.values())))
        result = []
        for name in changed:
            old, before = name, live.get(name)
            generated = GENERATED.fullmatch(name.split('/')[-1])
            if before is None and name.startswith('ConfigMap ') and generated:
                previous = [item for item in sorted(mounted) if item == generated[1]
                            or (match := GENERATED.fullmatch(item)) and match[1] == generated[1]]
                for item in previous:
                    namespace = name.split()[1].split('/')[0]
                    found = self.objects('get', 'configmap', item, '--namespace', namespace, '--ignore-not-found')
                    if found:
                        old, before = key(found[0]), settled(found[0])
            result += difflib.unified_diff(list(lines(before or {})), list(lines(wanted[name])),
                                           old if before else 'nothing', name, lineterm='')
        return result

    def write_record(self, revision, state):
        data = {'revision': revision, 'checksum': state['checksum'],
                'elasticsearch': state['versions']['wanted']['elasticsearch'],
                'applied': datetime.now(timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')}
        self.kubectl('apply', '-f', '-', document=json.dumps({
            'apiVersion': 'v1', 'kind': 'ConfigMap', 'data': data,
            'metadata': {'name': RECORD, 'namespace': NAMESPACE,
                         'labels': {'app.kubernetes.io/component': 'observability', 'app.kubernetes.io/part-of': 'autonomous-battlefield'}}}))

    def works(self):
        sys.stdout.flush()
        return self.script('smoke-test.sh', 'monitoring')[0] == 0


def key(item):
    metadata = item['metadata']
    return item['kind'] + ' ' + '/'.join(filter(None, (metadata.get('namespace'), metadata['name'])))


def settled(item):
    """The object without the fields Kubernetes maintains; keeps a workload's status for ready()."""
    metadata = {name: value for name, value in item['metadata'].items() if name not in MAINTAINED}
    annotations = {name: value for name, value in metadata.pop('annotations', {}).items() if name not in MAINTAINED_ANNOTATIONS}
    if annotations:
        metadata['annotations'] = annotations
    return Settled({name: value for name, value in item.items() if name != 'status'} | {'metadata': metadata},
                   status=item.get('status', {}), generation=item['metadata'].get('generation', 0))


class Settled(dict):
    """Compares only its content; the status and generation are for the readiness check."""

    def __init__(self, content, status, generation):
        super().__init__(content)
        self.status, self.generation = status, generation


def ready(item):
    status = item.status
    if item['kind'] == 'DaemonSet':
        wanted, counts = status.get('desiredNumberScheduled', 1), ('updatedNumberScheduled', 'numberAvailable')
    elif item['kind'] in WORKLOADS:
        # An old pod that still serves beside a new one that cannot start is available too.
        wanted, counts = item['spec'].get('replicas', 1), ('replicas', 'updatedReplicas', 'availableReplicas')
    else:
        return True
    return (wanted > 0 and status.get('observedGeneration', 0) >= item.generation
            and all(status.get(name, 0) == wanted for name in counts))


def restarts(live, wanted, kibana):
    """The running programs whose pods an apply replaces."""
    names = [name for name, item in wanted.items() if item['kind'] in WORKLOADS and name in live
             and live[name]['spec']['template'] != item['spec']['template']]
    kibana_name = 'Deployment battlefield/battlefield-kibana'
    if kibana == 'restart' and kibana_name in live and kibana_name not in names:
        names.append(kibana_name)
    return sorted(name.split('/')[-1] for name in names)


def versions(objects):
    """The version of each program, by container name."""
    found = {}
    for item in objects.values():
        if item['kind'] in WORKLOADS:
            for container in item['spec']['template']['spec']['containers']:
                image = IMAGE.fullmatch(container['image'])
                found[container['name']] = image[1] if image else container['image']
    return found


def check_versions(state):
    """Refuse a combination that Elasticsearch or Kibana would not start with."""
    def number(value):
        match = VERSION.fullmatch(value)
        if not match:
            raise ValueError('Expected a full Elasticsearch and Kibana version: ' + value)
        return tuple(int(part) for part in match.groups())
    wanted = state['versions']['wanted']
    if number(wanted['elasticsearch']) != number(wanted['kibana']):
        raise ValueError(f"Kibana {wanted['kibana']} needs the same version of Elasticsearch, not {wanted['elasticsearch']}")
    stored = [state['versions']['running'].get('elasticsearch'), (state['record'] or {}).get('elasticsearch')]
    for version in filter(None, stored):
        if number(version) > number(wanted['elasticsearch']):
            raise ValueError(f"Elasticsearch {wanted['elasticsearch']} cannot open data that {version} stored; "
                             'keep the newer version, or move to an empty store')


def config_maps(value):
    """The names of the ConfigMaps that workloads mount."""
    if isinstance(value, dict):
        if isinstance(value.get('configMap'), dict):
            yield value['configMap']['name']
        value = list(value.values())
    if isinstance(value, list):
        for item in value:
            yield from config_maps(item)


def lines(value, path=''):
    """An object as sorted `path: value` lines; text of several lines stays readable."""
    if isinstance(value, dict) and value:
        for name in sorted(value):
            yield from lines(value[name], f'{path}.{name}' if path else name)
    elif isinstance(value, list) and value:
        for index, item in enumerate(value):
            yield from lines(item, f'{path}[{index}]')
    elif isinstance(value, str) and '\n' in value:
        yield path + ':'
        yield from ('    ' + line for line in value.splitlines())
    elif value != {}:
        yield f'{path}: {json.dumps(value)}'


def findings(state, working, revision):
    """Split what verify found into problems to repair and notices."""
    problems, notices = [], []
    if state['not_ready']:
        problems.append('not ready: ' + ', '.join(state['not_ready']))
    if not working:
        problems.append('the monitoring check failed; its output is above')
    if state['record'] is None:
        notices.append(f'no completed apply is recorded in the cluster; start {JOB}')
    elif state['record'].get('checksum') != state['checksum']:
        notices.append(f"a change is waiting: revision {state['record'].get('revision')} is applied and {revision} "
                       f'has other monitoring files; start {JOB}')
    elif changed := [*state['changes'], *(['Kibana setup'] if state['kibana'] in ('restart', 'setup') else [])]:
        problems.append('changed outside this job: ' + ', '.join(changed) + f'; repair it with {JOB}')
    return problems, notices


def summary(state):
    record = state['record'] or {}
    yield f"Applied revision: {record.get('revision', 'none recorded')}"
    running, wanted = state['versions']['running'], state['versions']['wanted']
    yield 'Versions: ' + ', '.join(name + ' ' + (wanted[name] if running.get(name, wanted[name]) == wanted[name]
                                                 else f'{running[name]} -> {wanted[name]}') for name in sorted(wanted))
    yield 'Changes:' + ('' if state['changes'] else ' none')
    yield from (f'  {action}: {name}' for name, action in state['changes'].items())
    yield 'Restarts: ' + (', '.join(name + (f' (loses its {LOST_ON_RESTART[name]})' if name in LOST_ON_RESTART else '')
                                    for name in state['restarts']) or 'none')
    yield 'Kibana setup: ' + {'unchanged': 'unchanged', 'unknown': 'decided once Elasticsearch answers'}.get(state['kibana'], 'runs')


def write(path, text):
    fd = os.open(path, os.O_CREAT | os.O_TRUNC | os.O_WRONLY, 0o600)
    with os.fdopen(fd, 'w') as stream:
        stream.write(text)


def verify(monitoring, args, report):
    state = monitoring.inspect()
    problems, notices = findings(state, monitoring.works(), report['revision'])
    report.update(state, problems=problems, notices=notices)
    for kind, entries in (('notice', notices), ('problem', problems)):
        for entry in entries:
            print(f'Monitoring {kind}: {entry}', file=sys.stderr)
    return 3 if problems else 0


def plan(monitoring, args, report):
    state = monitoring.inspect()
    report.update(state)
    check_versions(state)
    receipt = {'schema': 1, 'revision': args.revision, 'inputs': monitoring.environment['BF_UID'],
               'created': time.time(), 'change_digest': state['change_digest']}
    write(args.receipt, json.dumps(receipt) + '\n')
    write(Path(args.report).with_suffix('.diff'), '\n'.join(monitoring.difference) + '\n')
    print('\n'.join(summary(state)))


def apply(monitoring, args, report, fd):
    receipt = json.loads(platform.bootstrap.private_file(args.receipt).read_text())
    platform.check_receipt(receipt, args, monitoring.environment['BF_UID'])
    state = monitoring.inspect()
    if state['change_digest'] != receipt.get('change_digest'):
        raise ValueError('Monitoring in the cluster changed since the reviewed plan; run and review a new plan')
    check_versions(state)
    Path(args.receipt).unlink()  # A failed or interrupted apply needs a new review.
    report['applied'] = state
    sys.stdout.flush()
    if monitoring.script('observability.sh', 'rollout', fd=fd)[0]:
        raise ValueError('The rollout failed, so the revision is not recorded; repair the cause and start a new plan')
    state = monitoring.inspect()
    report.update(state)
    if state['changes'] or state['kibana'] != 'unchanged' or state['not_ready'] or not monitoring.works():
        raise ValueError('Monitoring does not work as planned after the rollout, so the revision is not recorded')
    monitoring.write_record(args.revision, state)
    report['record'] = monitoring.record()


def execute(args):
    report = {'schema': 1, 'action': args.action, 'revision': platform.git('rev-parse', 'HEAD')}
    if args.action != 'verify':
        platform.trusted_revision(args.revision)
        platform.bootstrap.outside_repo(Path(args.receipt).absolute())
    environment = production()
    report['target'] = {'cluster': environment['BF_CLUSTER'], 'uid': environment['BF_UID']}
    with tempfile.TemporaryDirectory(prefix='battlefield-observability-') as directory:
        monitoring = Monitoring(environment, directory)
        try:
            if args.action == 'verify':
                return verify(monitoring, args, report)
            print(f"Cluster {environment['BF_CLUSTER']} ({environment['BF_UID']}), revision {args.revision}")
            with platform.lock.acquire() as fd:
                if args.action == 'plan':
                    plan(monitoring, args, report)
                else:
                    apply(monitoring, args, report, fd)
        except ValueError as error:
            report['error'] = str(error)  # Still publish what was found.
            raise
        finally:
            write(args.report, json.dumps(report, indent=2) + '\n')
    print(f'Monitoring {args.action} completed')
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['verify', 'plan', 'apply'])
    parser.add_argument('--report', required=True, help='JSON report; a plan also writes its difference beside it')
    parser.add_argument('--revision', help='Reviewed origin/main revision (plan and apply)')
    parser.add_argument('--receipt', help='Private plan receipt outside the checkout (plan and apply)')
    args = parser.parse_args()
    if args.action != 'verify' and not (args.revision and args.receipt):
        parser.error('plan and apply require --revision and --receipt')
    os.umask(0o077)
    return execute(args)


if __name__ == '__main__':
    try:
        sys.exit(main())
    except KeyboardInterrupt:
        sys.exit(130)
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        print('Monitoring: ' + str(error), file=sys.stderr)
        sys.exit(1)
