// Literal Kubernetes env-file format: no shell evaluation, interpolation or unquoting.
const fs = require('node:fs');
const path = require('node:path');
// The checkout that holds the application's files, as in application-files.sh.
const application = process.env.BATTLEFIELD_APPLICATION_DIR || path.resolve(__dirname, '../..');
const {validateRules} = require(path.join(application, 'scripts/lib/application-rules.cjs'));
// The application's own list of its settings; nothing here names one of them.
const {settings, ignored} = require(path.join(application, 'backend/settings/environment.json'));
const settingsByName = new Map(settings.map(setting => [setting.name, setting]));
const profileFields = 'BF_ENV BF_CONTEXT BF_CLUSTER BF_UID BF_DOCKER_HOST BF_URL BF_KUBECONFIG BF_DISPOSABLE BF_TUNNEL_ID BF_TUNNEL_CREDENTIALS_FILE BF_TUNNEL_IMAGE BF_KUBELET_CA_FILE BF_DRIVER BF_BACKUP_RECIPIENT'.split(' ');

function read(file) {
  const values = new Map();
  for (const line of fs.readFileSync(file, 'utf8').split(/\r?\n/)) {
    if (!line.trim() || line.trimStart().startsWith('#')) continue;
    const match = /^([A-Z_][A-Z0-9_]*)=([^\r\n\0]*)$/.exec(line);
    if (!match) throw new Error('Invalid env-file entry (use literal KEY=value lines).');
    if (values.has(match[1])) throw new Error(`Duplicate setting: ${match[1]}`);
    values.set(match[1], match[2]);
  }
  return values;
}

// The Secret group of a setting; undefined for a name that is accepted and dropped.
function group(key) {
  if (ignored.includes(key)) return undefined;
  if (!settingsByName.has(key)) throw new Error(`Unknown application setting: ${key}`);
  return settingsByName.get(key).group;
}

function validateDatabaseURL(key, value) {
  let url;
  try { url = new URL(value); } catch { throw new Error(`Invalid database URL: ${key}`); }
  if (!['postgres:','postgresql:'].includes(url.protocol) || !url.hostname) throw new Error(`Invalid database URL: ${key}`);
}

function validateSetting(setting, values) {
  const {name, type, minBytes = 1} = setting;
  const value = values.get(name) || '';
  const required = setting.required || (setting.requiredWhen && values.get(setting.requiredWhen) === 'true');
  if (required && Buffer.byteLength(value) < minBytes) throw new Error(`${name} requires at least ${minBytes} bytes.`);
  if (!value) return;
  if (type === 'boolean' && !['true','false'].includes(value)) throw new Error(`Invalid boolean: ${name}`);
  if (type === 'postgres-url') validateDatabaseURL(name, value);
}

function validate(values, environment) {
  if (!['dev','production'].includes(environment)) throw new Error('Environment must be dev or production.');
  for (const key of values.keys()) group(key);
  for (const setting of settings) validateSetting(setting, values);
  validateRules(values, environment);
}

function profile(file) {
  const values = read(file);
  for (const key of values.keys()) if (!profileFields.includes(key)) throw new Error(`Unknown deployment setting: ${key}`);
  // Profiles created before driver selection describe Kind.
  if (!values.has('BF_DRIVER')) values.set('BF_DRIVER', 'kind');
  const driver = values.get('BF_DRIVER');
  if (!['kind', 'k3s'].includes(driver)) throw new Error('Invalid cluster driver.');
  for (const key of ['BF_ENV','BF_CONTEXT','BF_CLUSTER','BF_UID','BF_URL','BF_KUBECONFIG']) {
    if (!values.get(key)) throw new Error(`Missing deployment setting: ${key}`);
  }
  if (driver === 'kind' && !values.get('BF_DOCKER_HOST')) throw new Error('Missing deployment setting: BF_DOCKER_HOST');
  if (driver === 'k3s') {
    if (values.get('BF_ENV') !== 'production') throw new Error('K3s delivery requires a production profile.');
    if (values.get('BF_DOCKER_HOST')) throw new Error('K3s profiles must not bind a Docker daemon.');
    if (!values.get('BF_KUBELET_CA_FILE')) throw new Error('K3s requires BF_KUBELET_CA_FILE.');
  }
  if (!['dev','production'].includes(values.get('BF_ENV'))) throw new Error('Invalid deployment environment.');
  if (values.has('BF_DISPOSABLE') && !['0','1'].includes(values.get('BF_DISPOSABLE'))) throw new Error('Invalid disposable flag.');
  if (values.get('BF_ENV') === 'production' && values.get('BF_DISPOSABLE') === '1') throw new Error('Production cannot be disposable.');
  if (values.get('BF_TUNNEL_ID') && !/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(values.get('BF_TUNNEL_ID'))) throw new Error('Invalid tunnel UUID.');
  if (values.get('BF_TUNNEL_IMAGE') && !/^cloudflare\/cloudflared@sha256:[a-f0-9]{64}$/.test(values.get('BF_TUNNEL_IMAGE'))) throw new Error('Tunnel image must use a verified digest.');
  // Pre-migration dumps are encrypted to this age public key; see kubernetes-deployment.sh.
  if (values.get('BF_BACKUP_RECIPIENT') && !/^age1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{58}$/.test(values.get('BF_BACKUP_RECIPIENT'))) throw new Error('Backup recipient must be an age public key.');
  for (const key of ['BF_KUBECONFIG','BF_TUNNEL_CREDENTIALS_FILE','BF_KUBELET_CA_FILE']) if (values.get(key)) values.set(key,path.resolve(path.dirname(file),values.get(key)));
  return values;
}

function write(file, values, exclusive = true) {
  fs.writeFileSync(file, [...values].map(([k,v]) => `${k}=${v}\n`).join(''), { mode: 0o600, flag: exclusive ? 'wx' : 'w' });
  fs.chmodSync(file, 0o600);
}

function main([command, source, target, ...inputs]) {
  if (command === 'decode') {
    const data = JSON.parse(fs.readFileSync(source, 'utf8')).data || {};
    const values = Object.entries(data).map(([key, encoded]) => {
      const value = Buffer.from(encoded, 'base64').toString('utf8');
      if (!/^[A-Z_][A-Z0-9_]*$/.test(key) || /[\r\n\0]/.test(value)) throw new Error('Secret cannot be represented as an env file.');
      return [key, value];
    });
    if (!values.length) throw new Error('Existing Secret is empty; recover it before setup.');
    write(target, values);
  } else if (command === 'merge') {
    if (fs.existsSync(source)) throw new Error('Root .env already exists; refusing to overwrite it.');
    const values = new Map();
    for (const file of [target, ...inputs]) {
      for (const [key, value] of read(file)) {
        if (values.has(key) && values.get(key) !== value) throw new Error(`Conflicting setting: ${key}`);
        values.set(key, value);
      }
    }
    write(source, values);
  } else if (command === 'extract') {
    if (source === target) throw new Error('Extraction must not overwrite its source.');
    const selected = settings.filter(setting => setting.group === inputs[0]);
    if (!selected.length) throw new Error('Unknown Secret group.');
    const values = new Map(selected.filter(setting => 'default' in setting).map(setting => [setting.name, setting.default]));
    for (const [key,value] of read(source)) if (group(key) === inputs[0]) values.set(key,value);
    write(target, values, false);
  } else if (command === 'validate') {
    validate(read(source),target || 'dev');
  } else if (command === 'profile' || command === 'json') {
    const values = command === 'profile' ? profile(source) : read(source);
    process.stdout.write(command === 'profile' ? [...values].map(([k,v])=>`${k}=${v}`).join('\n') : JSON.stringify(Object.fromEntries(values)));
  } else throw new Error('Unknown dev-env command.');
}

if (require.main === module) {
  try { main(process.argv.slice(2)); } catch (error) { console.error(error.message); process.exitCode = 1; }
}
module.exports = {read, write, group, validate, profile, main};
