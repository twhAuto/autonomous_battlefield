#!/usr/bin/env python3
"""The production pin names one signed release, and only a pull request changes it.

Git runs for real against a local remote. Doubles answer Docker, gh and the database.
"""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
CHECK, PIN = 'scripts/cd/check-release.py', 'scripts/cd/pin-release.sh'
RELEASES = 'registry.example/test/release'
DIGEST, EARLIER = ('sha256:' + letter * 64 for letter in 'ab')
DOCKER = '''#!/usr/bin/env python3
import os, pathlib, sys
args = sys.argv[1:]
step = 'verify' if 'verify' in args else 'pull'
with open(os.environ['TEST_CALLS'], 'a') as log:
    log.write(step + ' ' + args[-1] + '\\n')
if step == os.environ.get('TEST_FAIL'):
    sys.exit(1)
if step == 'pull':
    workspace = next(part for part in args if part.endswith(':/workspace')).rpartition(':')[0]
    pathlib.Path(workspace, 'release.json').write_text(os.environ['TEST_CONTENT'])
'''
LEDGER = '#!/bin/sh\necho "ledger $*" >>"$TEST_CALLS"\n[ "$TEST_LEDGER" = unavailable ] && exit 1\nprintf "%s" "$TEST_LEDGER"\n'
GH = '#!/usr/bin/env python3\nimport json, os, sys\nopen(os.environ["TEST_CALLS"], "a").write(json.dumps(sys.argv[1:]) + "\\n")\n'


class ReleasePinTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix='battlefield-pin-')
        self.addCleanup(directory.cleanup)
        self.tmp = Path(directory.name)
        self.project = self.tmp / 'project with spaces'
        for name in (CHECK, PIN, 'scripts/lib/release_file.py', 'scripts/ci/tool-versions.env'):
            target = self.project / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(ROOT / name, target)
        (self.tmp / 'bin').mkdir()
        for path, text in ((self.tmp / 'bin/docker', DOCKER), (self.tmp / 'bin/gh', GH),
                           (self.project / 'scripts/cd/production-recovery.sh', LEDGER)):
            path.write_text(text)
            path.chmod(0o755)
        (self.tmp / 'cosign.pub').write_text('fixture key')
        self.log = self.tmp / 'calls'
        self.env = {name: value for name, value in os.environ.items() if not name.startswith(('TEST_', 'GIT_'))} | {
            'PATH': f'{self.tmp / "bin"}:{os.environ["PATH"]}', 'TEST_CALLS': str(self.log), 'DOCKER_CONFIG': str(self.tmp),
            'COSIGN_PUBLIC_KEY_FILE': str(self.tmp / 'cosign.pub')}
        for name, value in {'GIT_AUTHOR_NAME': 'Test', 'GIT_AUTHOR_EMAIL': 'test@example.invalid'}.items():
            self.env |= {name: value, name.replace('AUTHOR', 'COMMITTER'): value}
        self.git('init', '--quiet', '--initial-branch=main')
        self.first, self.second = self.commit('First change'), self.commit('Second change')

    def git(self, *args, cwd=None):
        return subprocess.run(['git', *args], cwd=cwd or self.project, env=self.env, check=True, capture_output=True, text=True).stdout.strip()

    def commit(self, subject):
        self.git('add', '.')
        self.git('commit', '--quiet', '--allow-empty', '-m', subject)
        return self.git('rev-parse', 'HEAD')

    def run_script(self, *command, **env):
        self.log.write_text('')
        result = subprocess.run([str(part) for part in command], cwd=self.project, env=self.env | env, capture_output=True, text=True)
        return result, self.log.read_text().splitlines()

    def check(self, pin=None, ledger='[0, 1, 2]', release=None, **env):
        content = {'formatVersion': 1, 'application': 'autonomous-battlefield', 'revision': self.first, 'latestMigration': 2,
                   'images': {name: {'reference': f'registry.example/test/{name}@{EARLIER}', 'revision': self.first}
                              for name in ('backend', 'frontend')}} | (release or {})
        path = self.tmp / 'pin'
        path.write_text(f'{RELEASES}:{self.first}@{DIGEST}\n' if pin is None else pin)
        return self.run_script('python3', self.project / CHECK, path, TEST_CONTENT=json.dumps(content), TEST_LEDGER=ledger, **env)

    def refused(self, reason, calls, **options):
        result, made = self.check(**options)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('Release refused: ', result.stderr)
        self.assertIn(reason, result.stderr)
        self.assertNotIn('can be deployed', result.stdout)
        self.assertEqual([call.split()[0] for call in made], calls)

    def test_a_signed_release_from_main_is_accepted(self):
        for ledger in ('[0, 1, 2]', '[0, 1]'):
            result, calls = self.check(ledger=ledger)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn(f'Release {self.first} can be deployed.', result.stdout)
            self.assertEqual(calls, [f'verify {RELEASES}@{DIGEST}', f'pull {RELEASES}@{DIGEST}', 'ledger migrations'])

    def test_the_signature_is_checked_before_anything_is_read(self):
        self.refused('check failed', ['verify'], TEST_FAIL='verify')
        self.refused('check failed', ['verify', 'pull'], TEST_FAIL='pull')

    def test_only_one_complete_pin_line_is_accepted(self):
        good = f'{RELEASES}:{self.first}@{DIGEST}'
        for pin in ('', RELEASES + ':latest', f'{RELEASES}:{self.first}', f'{RELEASES}@{DIGEST}', f'{good}\n{good}\n', good + ' '):
            with self.subTest(pin=pin):
                self.refused('the pin must be one line', [], pin=pin)

    def test_a_release_that_does_not_match_main_or_its_pin_is_refused(self):
        self.refused('but the signed file is for', ['verify', 'pull'], release={'revision': self.second})
        self.git('checkout', '--quiet', '--orphan', 'other')
        stranger = self.commit('Not on main')
        self.git('checkout', '--quiet', 'main')
        self.refused('not in the history of main', ['verify', 'pull'],
                     pin=f'{RELEASES}:{stranger}@{DIGEST}', release={'revision': stranger})

    def test_a_release_older_than_the_database_is_refused(self):
        everything = ['verify', 'pull', 'ledger']
        self.refused('the database has migration 3, but this release knows only up to 2', everything, ledger='[0, 1, 2, 3]')
        self.refused('no applied migration', everything, ledger='[]')
        self.refused('check failed', everything, ledger='unavailable')

    def pin(self, revision, digest=DIGEST):
        return self.run_script(self.project / PIN, f'{RELEASES}:{revision}@{digest}')

    def remote(self, pinned):
        """Give the project a remote whose production branch pins one revision."""
        remote = self.tmp / 'remote.git'
        self.git('clone', '--quiet', '--bare', str(self.project), str(remote))
        self.git('remote', 'add', 'origin', str(remote))
        work = self.tmp / 'work'
        self.git('clone', '--quiet', str(remote), str(work))
        self.git('checkout', '--quiet', '--orphan', 'production', cwd=work)
        self.git('rm', '-rfq', '.', cwd=work)
        (work / 'release').write_text(f'{RELEASES}:{pinned}@{EARLIER}\n')
        (work / 'README.md').write_text('about the pin\n')
        self.git('add', '.', cwd=work)
        self.git('commit', '--quiet', '-m', 'Pin', cwd=work)
        self.git('push', '--quiet', 'origin', 'production', cwd=work)
        return remote

    def test_pinning_opens_a_pull_request_that_changes_one_line(self):
        for pinned, target, title, change in ((self.first, self.second, 'Release ', 'Second change'),
                                              (self.second, self.first, 'Go back to ', 'This removes from production')):
            with self.subTest(title=title):
                remote = self.remote(pinned)
                result, calls = self.pin(target)
                self.assertEqual(result.returncode, 0, result.stderr)
                request = json.loads(calls[0])
                options = dict(zip(request[2::2], request[3::2]))
                self.assertEqual((request[:2], options['--base'], options['--title']), (['pr', 'create'], 'production', title + target[:12]))
                self.assertIn(change, options['--body'])
                self.assertIn('Second change', options['--body'])
                diff = self.git('diff', '--numstat', 'production', options['--head'], cwd=remote)
                self.assertEqual(diff, '1\t1\trelease')
                self.assertEqual(self.git('rev-parse', options['--head'] + '^', cwd=remote), self.git('rev-parse', 'production', cwd=remote))
                self.assertEqual(self.git('show', options['--head'] + ':release', cwd=remote), f'{RELEASES}:{target}@{DIGEST}')
                self.assertEqual(self.git('status', '--porcelain'), '', 'the working tree is untouched')
                shutil.rmtree(remote)
                shutil.rmtree(self.tmp / 'work')
                self.git('remote', 'remove', 'origin')

    def test_nothing_is_opened_for_the_same_or_an_unknown_release(self):
        remote = self.remote(self.first)
        result, calls = self.pin(self.first, EARLIER)
        self.assertEqual((result.returncode, calls), (0, []))
        self.assertIn('already pinned', result.stdout)
        unmerged = self.commit('Not pushed')
        for reference in (f'{RELEASES}:{unmerged}@{DIGEST}', f'{RELEASES}:main@{DIGEST}', f'{RELEASES}:{self.second}'):
            with self.subTest(reference=reference):
                result, calls = self.run_script(self.project / PIN, reference)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(calls, [])
        self.assertEqual(self.git('branch', '--list', 'pin/*', cwd=remote), '')


if __name__ == '__main__':
    unittest.main()
