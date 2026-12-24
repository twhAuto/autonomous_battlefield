#!/usr/bin/python3
"""Ansible SSA with a real, normalized Kubernetes diff in check mode."""
import re

from ansible.module_utils.basic import AnsibleModule

HUNK = re.compile(r'@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@')


def stable_diff(text):
    """Keep object names and changes; drop the random temporary directories.

    The approved plan is compared by hash, so equal changes must give equal text. The
    diff bundled with K3s writes no "diff -u" line before its file headers. Hunk line
    counts are what tells a header from a changed line that looks like one.
    """
    lines, before, after = [], 0, 0
    for line in text.split('\n'):
        hunk = HUNK.match(line)
        if before or after:
            before -= line[:1] in ('', ' ', '-')
            after -= line[:1] in ('', ' ', '+')
        elif hunk:
            before, after = (int(count or 1) for count in hunk.groups())
        elif line.startswith('diff -u '):
            continue
        elif line.startswith(('--- ', '+++ ')):
            line = line[:4] + line[4:].split('\t')[0].rsplit('/', 1)[-1]
        lines.append(line)
    return '\n'.join(lines)


def main():
    module = AnsibleModule(argument_spec={
        'content': {'type': 'str', 'required': True},
        'sensitive': {'type': 'bool', 'default': False},
    }, supports_check_mode=True)
    # Callers mark secret-bearing tasks no_log; never echo the request or errors.
    command = ['/usr/local/bin/k3s', 'kubectl', '--kubeconfig=/etc/rancher/k3s/k3s.yaml', '--request-timeout=60s']
    rc, out, err = module.run_command(command + ['diff', '--server-side', '--field-manager=battlefield-platform', '-f', '-'], data=module.params['content'])
    if rc not in (0, 1):
        module.fail_json(msg='Kubernetes manifest diff failed', detail='[private]' if module.params['sensitive'] else err[-2000:])
    changed = rc == 1
    result = {'changed': changed}
    if not module.params['sensitive']:
        result['diff'] = {'before': '', 'after': stable_diff(out)}
    if changed and not module.check_mode:
        rc, _, _ = module.run_command(command + ['apply', '--server-side', '--field-manager=battlefield-platform', '-f', '-'], data=module.params['content'])
        if rc:
            module.fail_json(msg='Kubernetes manifest apply failed; no private output published')
    module.exit_json(**result)


if __name__ == '__main__':
    main()
