#!/usr/bin/env python3
"""Check file-layers.txt: every tracked file has a layer, and infra stays separable.

Infra is planned to have its own repository. A file on one side may therefore name a file
on the other only where a `link` line allows it, and a link that nothing uses is refused.

The check reads paths written in a file. It cannot see a path built from variables. It
skips Markdown, whose links test-doc-links.py checks, and directories with files from both
sides.

Infra scripts, Ansible roles and Jenkins jobs must also work for any application, so they may
not name a model, a player role or a part of the game.
"""

import os
import posixpath
import re
import subprocess
import sys
import unittest
from fnmatch import fnmatchcase
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
LIST = 'scripts/test/file-layers.txt'
LAYERS = ('infra', 'platform', 'game', 'dev-tools')
PATH = re.compile(r'(?:[\w.@-]+/)+[\w.@-]*[\w-]')
# 'a' / 'b' and "a", "b" are how Python and Go join paths.
JOINED = re.compile(r'''['"]\s*[/,]\s*['"]''')
AUTOMATION = re.compile(r'scripts/(?!test/)|infra/(?:ansible|jenkins)/')
# Whole words, also inside names such as MANAGED_PLAYERS. The CLIs that infra installs are
# programs, so "claude" alone is not a model.
GAME_WORD = re.compile(r'''(?<![a-z])(?:players?|testers?|battles?|factions?|scenarios?|rulesets?
                           |sonnet|opus|haiku|fable|(?:gpt|gemini)-\d[\w.-]*)(?![a-z])''', re.I | re.X)


def parse(text):
    """Return the (layer, pattern) rules in order and the allowed (from, to pattern) links."""
    rules, links = [], []
    for number, line in enumerate(text.splitlines(), 1):
        fields = line.split()
        if not fields or fields[0].startswith('#'):
            continue
        if fields[0] in LAYERS and len(fields) == 2:
            rules.append((fields[0], fields[1]))
        elif fields[0] == 'link' and len(fields) == 3:
            links.append((fields[1], fields[2]))
        else:
            raise ValueError(f'{LIST}:{number}: expected "<layer> <pattern>" or "link <from> <to>"')
    return rules, links


def matches(path, pattern):
    return path.startswith(pattern) if pattern.endswith('/') else fnmatchcase(path, pattern)


def assign(files, rules):
    """Map each file to the layer of its last matching rule; also return the unused patterns."""
    layers, used = {}, set()
    for path in files:
        winner = next((rule for rule in reversed(rules) if matches(path, rule[1])), None)
        if winner:
            layers[path] = winner[0]
            used.add(winner)
    return layers, [pattern for layer, pattern in rules if (layer, pattern) not in used]


def sides(layers):
    """Map each file, and each directory whose files are all on one side, to whether it is infra."""
    found = {}
    for path, layer in layers.items():
        found[path] = {layer == 'infra'}
        parent = posixpath.dirname(path)
        while parent:
            found.setdefault(parent, set()).add(layer == 'infra')
            parent = posixpath.dirname(parent)
    return {path: side.pop() for path, side in found.items() if len(side) == 1}


def named_paths(path, text, known):
    """The known files and directories that a file names, from the root or relative to itself."""
    found = set()
    # Quoted paths side by side are the parts of one path or separate paths, so read both ways.
    for token in PATH.findall(text) + PATH.findall(JOINED.sub('/', text)):
        from_root = re.sub(r'^(?:\.\.?/)+', '', token)
        for candidate in (from_root, posixpath.join(posixpath.dirname(path), token)):
            candidate = posixpath.normpath(candidate)
            if candidate in known and '/' in candidate:
                found.add(candidate)
    return found


def crossings(layers, read):
    """Every (from, to) pair where a file names something on the other side."""
    known = sides(layers)
    return {(path, target)
            for path in layers if path != LIST and not path.endswith('.md')
            for target in named_paths(path, read(path), known)
            if known[target] != known[path]}


def game_words(layers, read):
    """Every (path, word) where infra automation, tests aside, names something of the game."""
    return sorted({(path, word.lower()) for path, layer in layers.items()
                   if layer == 'infra' and AUTOMATION.match(path) and not path.endswith('.md')
                   for word in GAME_WORD.findall(read(path))})


def problems(files, text, read):
    rules, links = parse(text)
    layers, unused = assign(files, rules)
    found = [f'{path}: no layer in {LIST}' for path in files if path not in layers]
    found += [f'{LIST}: {pattern} decides no file' for pattern in unused]
    crossed = sorted(crossings(layers, read))
    used = {link: [pair for pair in crossed if pair[0] == link[0] and matches(pair[1], link[1])]
            for link in links}
    allowed = {pair for pairs in used.values() for pair in pairs}
    found += [f'{source} names {target}, which is on the other side of the infra boundary'
              for source, target in crossed if (source, target) not in allowed]
    found += [f'{LIST}: nothing uses the link {source} {target}'
              for (source, target), pairs in used.items() if not pairs]
    found += [f'{path} names "{word}"; infra automation must not know the game'
              for path, word in game_words(layers, read)]
    return found


def tracked_files():
    listed = subprocess.run(['git', 'ls-files', '-z'], cwd=ROOT, capture_output=True, check=True)
    return [name for name in listed.stdout.decode().split('\0') if name and os.path.lexists(ROOT / name)]


def read_text(path):
    file = ROOT / path
    return file.read_text(encoding='utf-8', errors='ignore') if file.is_file() else ''


class FileLayersTest(unittest.TestCase):
    tree = {
        'app/main.py': "run('ops/deploy.sh')",
        'app/settings.json': '{}',
        'ops/deploy.sh': 'cat "${root}/app/settings.json" ../app/settings.json',
        'ops/lib/a.sh': '',
    }

    def check(self, text, tree=None):
        tree = tree or self.tree
        return problems(list(tree), text, tree.__getitem__)

    def test_repository(self):
        self.assertEqual([], problems(tracked_files(), read_text(LIST), read_text))

    def test_reports_paths_that_cross_the_boundary(self):
        self.assertEqual([
            'app/main.py names ops/deploy.sh, which is on the other side of the infra boundary',
            'ops/deploy.sh names app/settings.json, which is on the other side of the infra boundary',
        ], self.check('game app/\ninfra ops/'))

    def test_accepts_listed_links_and_refuses_stale_ones(self):
        rules = 'game app/\ninfra ops/\nlink app/main.py ops/deploy.sh\nlink ops/deploy.sh app/*\n'
        self.assertEqual([], self.check(rules))
        self.assertEqual([f'{LIST}: nothing uses the link ops/lib/a.sh app/main.py'],
                         self.check(rules + 'link ops/lib/a.sh app/main.py'))

    def test_reports_files_without_a_layer_and_unused_patterns(self):
        tree = {'app/main.py': '', 'new.txt': ''}
        self.assertEqual([f'new.txt: no layer in {LIST}', f'{LIST}: old/ decides no file'],
                         self.check('game app/\ninfra old/', tree))

    def test_last_match_wins_and_mixed_directories_have_no_side(self):
        tree = {'app/main.py': 'ls ops/lib; ls ops', 'ops/lib/a.sh': '', 'ops/b.sh': ''}
        self.assertEqual(['app/main.py names ops/lib, which is on the other side of the infra boundary'],
                         self.check('infra ops/\ngame app/\ngame ops/b.sh', tree))

    def test_finds_joined_and_relative_paths(self):
        known = {'infra/deploy/a.yaml': True, 'scripts/lib/b.sh': True}
        self.assertEqual({'infra/deploy/a.yaml'}, named_paths('x.py', "ROOT / 'infra' / 'deploy/a.yaml'", known))
        self.assertEqual({'infra/deploy/a.yaml'}, named_paths('x_test.go', 'Join("..", "infra", "deploy", "a.yaml")', known))
        self.assertEqual({'scripts/lib/b.sh'}, named_paths('scripts/ci/c.sh', 'source ../lib/b.sh', known))
        self.assertEqual(set(known), named_paths('x.py', "('infra/deploy/a.yaml', 'scripts/lib/b.sh')", known))

    def test_infra_automation_names_no_model_role_or_game_part(self):
        tree = {
            'scripts/infra/a.py': "MANAGED_PLAYERS, '/v1/battles', 'gpt-6-sol', 'Sonnet'",
            'scripts/infra/b.py': "battlefield 'admin' 'claude' 'gemini' replayers opusculum",
            'scripts/test/c.py': 'player',
            'infra/deploy/d.yaml': 'battle',
            'scripts/game/e.sh': 'scenario',
        }
        self.assertEqual([f'scripts/infra/a.py names "{word}"; infra automation must not know the game'
                          for word in ('battles', 'gpt-6-sol', 'players', 'sonnet')],
                         self.check('infra scripts/\ninfra infra/\ngame scripts/game/', tree))

    def test_refuses_an_unknown_layer(self):
        with self.assertRaisesRegex(ValueError, 'file-layers.txt:1'):
            parse('backend app/')


if __name__ == '__main__':
    unittest.main()
