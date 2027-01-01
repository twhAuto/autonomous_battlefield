#!/usr/bin/env python3
"""Keep this repository's copies of the shared dev tools equal to one fixed version.

  check         fail when a copy differs from the version recorded in .shared-files.json
  update [REF]  copy the files of that version (default: the tip of main) and record it
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
SOURCE = 'https://github.com/twhAuto/wh-dev-tools.git'
LIST, LOCK, RULES = 'shared-files.txt', '.shared-files.json', 'AGENTS.md'
BEGIN, END = '<!-- shared-rules:begin -->', '<!-- shared-rules:end -->'


def rules(text):
    """The shared block of AGENTS.md, with its markers."""
    start, end = text.find(BEGIN), text.find(END)
    if text.count(BEGIN) != 1 or text.count(END) != 1 or end < start:
        raise ValueError(f'{RULES} needs one line {BEGIN} followed by one line {END}')
    return text[start:end + len(END)]


def digest(root, path):
    file = root / path
    if path == RULES:
        content = rules(file.read_text(encoding='utf-8')).encode()
    else:
        content = os.readlink(file).encode() if file.is_symlink() else file.read_bytes()
    return hashlib.sha256(content).hexdigest()


def listed(root):
    lines = (root / LIST).read_text(encoding='utf-8').splitlines()
    return [line for line in lines if line and not line.startswith('#')]


def check(root):
    """The recorded version, and the copies that differ from it."""
    lock = json.loads((root / LOCK).read_text(encoding='utf-8'))
    changed = []
    for path, expected in lock['files'].items():
        try:
            same = digest(root, path) == expected
        except (OSError, ValueError):
            same = False
        if not same:
            changed.append(path)
    return lock, changed


def copy(source, root, path):
    target = root / path
    if path == RULES:
        text = target.read_text(encoding='utf-8')
        target.write_text(text.replace(rules(text), rules((source / path).read_text(encoding='utf-8'))), encoding='utf-8')
        return
    target.parent.mkdir(parents=True, exist_ok=True)
    target.unlink(missing_ok=True)
    shutil.copy2(source / path, target, follow_symlinks=False)


def update(root, ref, repository=SOURCE):
    before = {}
    if (root / LOCK).exists():
        lock, changed = check(root)
        if changed:
            raise ValueError('These copies were edited here, and an update would undo that: ' + ', '.join(changed))
        before = lock['files']
    with tempfile.TemporaryDirectory(prefix='shared-files-') as directory:
        source = Path(directory)
        subprocess.run(['git', 'clone', '--quiet', repository, directory], check=True)
        subprocess.run(['git', '-C', directory, 'checkout', '--quiet', '--detach', ref], check=True)
        commit = subprocess.check_output(['git', '-C', directory, 'rev-parse', 'HEAD'], text=True).strip()
        paths = listed(source)
        linked = [path for path in sorted({*paths, *before})
                  if (root / path).parent.resolve() != (root.resolve() / path).parent]
        if linked:
            raise ValueError('These files would land in a linked folder, such as a submodule: ' + ', '.join(linked))
        for path in paths:
            copy(source, root, path)
        for path in set(before) - set(paths):
            (root / path).unlink()
    files = {path: digest(root, path) for path in paths}
    (root / LOCK).write_text(json.dumps({'source': repository, 'commit': commit, 'files': files}, indent=2) + '\n', encoding='utf-8')
    return commit


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest='command', required=True)
    commands.add_parser('check')
    commands.add_parser('update').add_argument('ref', nargs='?', default='origin/main')
    args = parser.parse_args()
    if args.command == 'update':
        try:
            print(f'Copied the shared files of {update(ROOT, args.ref)}.')
        except ValueError as error:
            sys.exit(str(error))
        return
    lock, changed = check(ROOT)
    for path in changed:
        print(f'{path} differs from version {lock["commit"]} of {lock["source"]}', file=sys.stderr)
    if changed:
        sys.exit('Change a shared file in that repository, then run: python3 scripts/dev/shared-files.py update')
    print(f'{len(lock["files"])} shared files match version {lock["commit"]}.')


if __name__ == '__main__':
    main()
