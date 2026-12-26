#!/usr/bin/env python3
"""Seed a dedicated Jenkins folder/job and its file credentials; never run a build."""
import argparse
import base64
import getpass
import importlib.util
import json
import os
from pathlib import Path
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('bootstrap', ROOT / 'scripts/infra/server.py')
bootstrap = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bootstrap)
MARKER = 'battlefield-platform-managed-v1'
COMPONENTS = {'host': 'infra/jenkins/Jenkinsfile.platform', 'vm': 'infra/jenkins/Jenkinsfile.vm',
              'k3s': 'infra/jenkins/Jenkinsfile.k3s', 'cli': 'infra/jenkins/Jenkinsfile.cli',
              'delivery': 'infra/jenkins/Jenkinsfile.delivery', 'load': 'infra/jenkins/Jenkinsfile.load',
              'observability': 'infra/jenkins/Jenkinsfile.observability'}
# The CLI and observability jobs default to their read-only check. The delivery and load jobs do one thing each.
ACTIONS = {'cli': ('verify', 'plan', 'apply'), 'observability': ('verify', 'plan', 'apply'), 'delivery': (), 'load': ()}
PURPOSE = {'delivery': 'deploys the pinned release when the pin changes', 'load': 'load test of production; manually triggered'}
# Text parameters and their defaults, as the pipeline declares them.
SETTINGS = {'load': {'LOAD_VUS': '20', 'LOAD_DURATION': '10m'}}
# GitHub cannot reach Jenkins, so the delivery job looks for a changed release pin itself.
POLL = {'delivery': 'H/2 * * * *'}
FOLDER = 'battlefield-platform'
REPOSITORY = 'https://github.com/twhAuto/autonomous_battlefield.git'


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Jenkins:
    def __init__(self, url, username, token):
        parsed = urllib.parse.urlsplit(url)
        if parsed.scheme not in ('http', 'https') or parsed.username or parsed.password or parsed.query or parsed.fragment:
            raise ValueError('Use a Jenkins HTTP(S) URL without credentials, query or fragment')
        if parsed.scheme == 'http' and parsed.hostname not in ('127.0.0.1', 'localhost', '::1'):
            raise ValueError('Plain HTTP is limited to loopback; use an SSH tunnel or trusted HTTPS')
        self.url = url.rstrip('/') + '/'
        self.auth = 'Basic ' + base64.b64encode(f'{username}:{token}'.encode()).decode()
        self.opener = urllib.request.build_opener(NoRedirect())

    def request(self, path, data=None, missing=False, content_type='application/xml'):
        request = urllib.request.Request(self.url + path, data=data,
                    headers={'Authorization': self.auth, 'Content-Type': content_type, 'Accept': 'application/json'})
        try:
            with self.opener.open(request, timeout=30) as response:
                return response.read()
        except urllib.error.HTTPError as error:
            if data is not None and path == 'pluginManager/installNecessaryPlugins' and error.code in (302, 303):
                location = urllib.parse.urljoin(request.full_url, error.headers.get('Location', ''))
                if location == urllib.parse.urljoin(self.url, 'pluginManager/updates/'):
                    return b''  # Jenkins accepted the POST. Do not follow any redirect with credentials.
            if missing and error.code == 404:
                return None
            # Error pages may include submitted credentials. Never include their bodies.
            raise ValueError(f'Jenkins request failed with HTTP {error.code}; verify API permissions and URL') from None
        except urllib.error.URLError:
            raise ValueError('Jenkins connection failed; verify tunnel or trusted HTTPS') from None


def xml(tag, **values):
    root = ET.Element(tag)
    for key, value in values.items():
        ET.SubElement(root, key).text = str(value)
    return root


def folder_xml():
    return ET.tostring(xml('com.cloudbees.hudson.plugins.folder.Folder', description=MARKER), encoding='utf-8')


def job_xml(component="host"):
    if component not in COMPONENTS:
        raise ValueError("Unknown platform job")
    actions = ACTIONS.get(component, ('plan', 'apply', 'verify'))
    description = PURPOSE.get(component) or f'{component} {"/".join(sorted(actions))}; manually triggered'
    root = xml('flow-definition', description=MARKER + ': ' + description, keepDependencies='false')
    properties = ET.SubElement(root, 'properties')
    if actions:
        parameter = ET.SubElement(ET.SubElement(ET.SubElement(properties, 'hudson.model.ParametersDefinitionProperty'), 'parameterDefinitions'), 'hudson.model.ChoiceParameterDefinition')
        ET.SubElement(parameter, 'name').text = 'ACTION'
        choices = ET.SubElement(parameter, 'choices', {'class': 'java.util.Arrays$ArrayList'})
        items = ET.SubElement(choices, 'a', {'class': 'string-array'})
        for value in actions:
            ET.SubElement(items, 'string').text = value
    if component == 'vm':
        replacement = ET.SubElement(properties.find('hudson.model.ParametersDefinitionProperty/parameterDefinitions'), 'hudson.model.BooleanParameterDefinition')
        ET.SubElement(replacement, 'name').text = 'REPLACE_OS'
        ET.SubElement(replacement, 'defaultValue').text = 'false'
    if component in SETTINGS:
        parameters = ET.SubElement(ET.SubElement(properties, 'hudson.model.ParametersDefinitionProperty'), 'parameterDefinitions')
        for name, default in SETTINGS[component].items():
            parameter = ET.SubElement(parameters, 'hudson.model.StringParameterDefinition')
            ET.SubElement(parameter, 'name').text = name
            ET.SubElement(parameter, 'defaultValue').text = default
    if component in POLL:
        triggers = ET.SubElement(ET.SubElement(properties, 'org.jenkinsci.plugins.workflow.job.properties.PipelineTriggersJobProperty'), 'triggers')
        ET.SubElement(ET.SubElement(triggers, 'hudson.triggers.SCMTrigger'), 'spec').text = POLL[component]
    definition = ET.SubElement(root, 'definition', {'class': 'org.jenkinsci.plugins.workflow.cps.CpsScmFlowDefinition'})
    scm = ET.SubElement(definition, 'scm', {'class': 'hudson.plugins.git.GitSCM'})
    ET.SubElement(scm, 'configVersion').text = '2'
    remote = ET.SubElement(ET.SubElement(scm, 'userRemoteConfigs'), 'hudson.plugins.git.UserRemoteConfig')
    ET.SubElement(remote, 'url').text = REPOSITORY
    ET.SubElement(remote, 'credentialsId').text = 'github-app-battlefield'
    branch = ET.SubElement(ET.SubElement(scm, 'branches'), 'hudson.plugins.git.BranchSpec')
    ET.SubElement(branch, 'name').text = '*/main'
    # Without this, every platform build replaces the check that main's own build left on its commit.
    checks = ET.SubElement(ET.SubElement(scm, 'extensions'), 'io.jenkins.plugins.checks.github.status.GitSCMStatusChecksExtension')
    ET.SubElement(checks, 'skip').text = 'true'
    ET.SubElement(definition, 'scriptPath').text = COMPONENTS[component]
    # A full checkout of the pipeline file would make polling follow main as well.
    ET.SubElement(definition, 'lightweight').text = str(component in POLL).lower()
    ET.SubElement(root, 'disabled').text = 'false'
    ET.SubElement(root, 'triggers')
    return ET.tostring(root, encoding='utf-8')


def ensure_item(client, path, create, definition):
    current = client.request(path + '/config.xml', missing=True)
    if current is None:
        client.request(create, definition)
        return
    check_owner(current, definition)
    root = ET.fromstring(current)
    if root.tag.endswith('.Folder'):
        return  # Preserve the existing credential store.
    client.request(path + '/config.xml', definition)


def check_owner(current, definition):
    root = ET.fromstring(current)
    if root.tag != ET.fromstring(definition).tag or not (root.findtext('description') or '').startswith(MARKER):
        raise ValueError('Refusing to adopt an unowned Jenkins folder/job')


def credential_xml(identifier, content):
    root = xml('org.jenkinsci.plugins.plaincredentials.impl.FileCredentialsImpl',
               scope='GLOBAL', id=identifier, description=MARKER,
               fileName=identifier, secretBytes=base64.b64encode(content).decode())
    return ET.tostring(root, encoding='utf-8')


def validate_pipeline(client, filename="infra/jenkins/Jenkinsfile.platform"):
    boundary = 'battlefield-platform-validation'
    data = ('--' + boundary + '\r\nContent-Disposition: form-data; name="jenkinsfile"\r\n\r\n' +
            (ROOT / filename).read_text() + '\r\n--' + boundary + '--\r\n').encode()
    result = client.request('pipeline-model-converter/validate', data,
                            content_type='multipart/form-data; boundary=' + boundary)
    if result.strip() != b'Jenkinsfile successfully validated.':
        raise ValueError('Jenkins cannot compile the platform pipeline; check plugin compatibility and arrange an external maintenance restart if a plugin was just installed')


def check_plugins(client, install=False):
    pins = json.loads((ROOT / 'infra/jenkins/platform-plugins.json').read_text())['plugins']
    for attempt in range(31):
        plugins = json.loads(client.request('pluginManager/api/json?tree=plugins[shortName,active]'))
        present = {x['shortName'] for x in plugins['plugins'] if x['active']}
        missing = sorted(set(pins) - present)
        if not missing:
            validate_pipeline(client)
            for script in COMPONENTS.values():
                validate_pipeline(client, script)
            return
        if not install:
            raise ValueError('Required Jenkins plugins are missing/inactive: ' + ', '.join(missing))
        if attempt == 0:
            root = ET.Element('jenkins')
            for name in missing:
                ET.SubElement(root, 'install', {'plugin': name + '@' + pins[name]})
            client.request('pluginManager/installNecessaryPlugins', ET.tostring(root))
        if attempt == 30:
            raise ValueError('Required plugins are not active yet; inspect plugin installation and arrange an external maintenance restart if required')
        time.sleep(2)


def seed(client, files):
    check_plugins(client)
    # Verify all data before writing anything; caller supplies private files outside Git.
    contents = {key: bootstrap.private_file(value).read_bytes() for key, value in files.items()}
    bootstrap.load_inventory(files['host-inventory'])
    if not contents['host-inputs'].startswith(b'$ANSIBLE_VAULT;') or any(not x for x in contents.values()):
        raise ValueError('Encrypted inputs and all credential files must be nonempty')
    for value in files.values():
        bootstrap.outside_repo(bootstrap.safe_path(value))
    # Preflight ownership of every object before sending any credential content.
    for path, definition in [('job/' + FOLDER, folder_xml()), *[('job/' + FOLDER + '/job/' + name, job_xml(name)) for name in COMPONENTS]]:
        current = client.request(path + '/config.xml', missing=True)
        if current is not None:
            check_owner(current, definition)
    store = 'job/' + FOLDER + '/credentials/store/folder/domain/_/'
    retained = set()
    for identifier in contents:
        existing = client.request(store + 'credential/' + identifier + '/config.xml', missing=True)
        if existing is not None:
            root = ET.fromstring(existing)
            if root.tag != 'org.jenkinsci.plugins.plaincredentials.impl.FileCredentialsImpl' or root.findtext('description') != MARKER:
                raise ValueError(f'Existing {identifier} has a different type or owner; inspect before adoption')
            retained.add(identifier)
    ensure_item(client, 'job/' + FOLDER, 'createItem?name=' + FOLDER, folder_xml())
    for identifier, content in contents.items():
        if identifier in retained:
            print(f'Retained existing {identifier}; credential values are never rotated by seeding')
        else:
            client.request(store + 'createCredentials', credential_xml(identifier, content))
    for name in COMPONENTS:
        ensure_item(client, 'job/' + FOLDER + '/job/' + name, 'job/' + FOLDER + '/createItem?name=' + name, job_xml(name))
    print('Configured battlefield-platform/' + ', battlefield-platform/'.join(COMPONENTS) + '. No build was triggered.')


def seed_jobs(client):
    check_plugins(client)
    folder = client.request('job/' + FOLDER + '/config.xml')
    check_owner(folder, folder_xml())
    for name in COMPONENTS:
        current = client.request('job/' + FOLDER + '/job/' + name + '/config.xml', missing=True)
        if current is not None:
            check_owner(current, job_xml(name))
    for name in COMPONENTS:
        ensure_item(client, 'job/' + FOLDER + '/job/' + name, 'job/' + FOLDER + '/createItem?name=' + name, job_xml(name))
    print('Updated platform jobs using their existing folder credentials; no builds triggered.')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--url', default='http://127.0.0.1:8080')
    parser.add_argument('--user', default='whtan')
    parser.add_argument('--token-file', type=bootstrap.safe_path)
    parser.add_argument('--jobs-only', action='store_true', help='Update owned job definitions using existing folder credentials')
    for name in ('inventory', 'vault', 'vault-password-file', 'become-password-file'):
        parser.add_argument('--' + name, type=bootstrap.safe_path)
    args = parser.parse_args()
    token = bootstrap.private_file(args.token_file).read_text().strip() if args.token_file else getpass.getpass('Jenkins API token: ')
    if not token or ':' in args.user or not re.fullmatch('[A-Za-z0-9_.@-]+', args.user):
        raise ValueError('A Jenkins user and API token are required')
    client = Jenkins(args.url, args.user, token)
    if args.jobs_only:
        seed_jobs(client)
        return
    if any(getattr(args, name) is None for name in ('inventory', 'vault', 'vault_password_file', 'become_password_file')):
        parser.error('Credential paths are required unless --jobs-only is selected')
    seed(client, {'host-inventory': args.inventory, 'host-inputs': args.vault,
         'host-vault-password': args.vault_password_file, 'host-sudo-password': args.become_password_file})


if __name__ == '__main__':
    try:
        main()
    except (ValueError, OSError, ET.ParseError) as error:
        print('Platform setup: ' + (str(error) if isinstance(error, ValueError) else 'Setup failed; no private response published'), file=sys.stderr)
        sys.exit(1)
