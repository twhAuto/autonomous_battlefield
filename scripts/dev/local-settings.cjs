// The project-root .env of local development. It holds literal KEY=value lines: no quotes,
// no shell evaluation. backend/settings/environment.json lists the settings, and
// scripts/lib/application-rules.cjs has the rules between them.
//
//   check FILE                        stop on an invalid file
//   secrets FILE                      print the Kubernetes Secrets, one for each group of settings
//   create FILE [DATABASE_VOLUME]     write a first file, from the live Secrets on standard input
//                                     and random values for what they do not hold
const crypto = require('node:crypto');
const fs = require('node:fs');
const {validateRules, withoutOwnLogin} = require('../lib/application-rules.cjs');
const {settings, ignored} = require('../../backend/settings/environment.json');

const known = new Set([...settings.map(setting => setting.name), ...ignored]);
const random = (bytes = 32) => crypto.randomBytes(bytes).toString('hex');

function read(file) {
  const values = new Map();
  for (const line of fs.readFileSync(file, 'utf8').split(/\r?\n/)) {
    if (!line.trim() || line.trimStart().startsWith('#')) continue;
    const match = /^([A-Z_][A-Z0-9_]*)=([^\0]*)$/.exec(line);
    if (!match) throw new Error('Invalid entry in the env file (use literal KEY=value lines).');
    if (values.has(match[1])) throw new Error(`Duplicate setting: ${match[1]}`);
    values.set(match[1], match[2]);
  }
  return values;
}

function isDatabaseURL(value) {
  try {
    const url = new URL(value);
    return ['postgres:', 'postgresql:'].includes(url.protocol) && url.hostname !== '';
  } catch { return false; }
}

function checkSetting({name, type, required, requiredWhen, minBytes = 1}, values) {
  const value = values.get(name) || '';
  if ((required || values.get(requiredWhen) === 'true') && Buffer.byteLength(value) < minBytes) throw new Error(`${name} requires at least ${minBytes} bytes.`);
  if (!value) return;
  if (type === 'boolean' && !['true', 'false'].includes(value)) throw new Error(`Invalid boolean: ${name}`);
  if (type === 'postgres-url' && !isDatabaseURL(value)) throw new Error(`Invalid database URL: ${name}`);
}

function check(values) {
  for (const name of values.keys()) if (!known.has(name)) throw new Error(`Unknown application setting: ${name}`);
  for (const setting of settings) checkSetting(setting, values);
  validateRules(values, 'dev');
  return values;
}

function secrets(values) {
  const groups = {};
  for (const {name, group, default: value} of settings) {
    groups[group] ??= {};
    if (values.has(name) || value !== undefined) groups[group][name] = values.get(name) ?? value;
  }
  const encode = data => Object.fromEntries(Object.entries(data).map(([name, value]) => [name, Buffer.from(value).toString('base64')]));
  const items = Object.entries(groups).map(([group, data]) => ({
    apiVersion: 'v1', kind: 'Secret', type: 'Opaque',
    metadata: {name: `battlefield-${group}`, namespace: 'battlefield'}, data: encode(data),
  }));
  return {apiVersion: 'v1', kind: 'List', items};
}

// The values of the live Secrets, by Secret name.
function live(text) {
  const document = text.trim() ? JSON.parse(text) : {items: []};
  return new Map((document.items || [document]).map(({metadata, data = {}}) => [metadata.name,
    Object.entries(data).map(([name, value]) => {
      const decoded = Buffer.from(value, 'base64').toString('utf8');
      if (/[\r\n\0]/.test(decoded)) throw new Error(`${metadata.name} holds a value that an env file cannot represent.`);
      return [name, decoded];
    })]));
}

function newDatabase() {
  const password = random(24);
  return [['POSTGRES_DB', 'battlefield'], ['POSTGRES_USER', 'battlefield'], ['POSTGRES_PASSWORD', password],
    ['DATABASE_URL', `postgres://battlefield:${password}@battlefield-postgres:5432/battlefield?sslmode=disable`]];
}

// Addresses with a new login and password for the components that have none of their own. The
// migration job creates the logins, so a new password needs no change in the database.
function newComponentLogins(values) {
  for (const setting of settings) if (setting.group === 'database') checkSetting(setting, values);
  const missing = withoutOwnLogin(values), earlier = values.get('MCP_DATABASE_URL');
  // The AI gateway's setting had this name before. A login of its own there must not be replaced unnoticed.
  if (missing.includes('AI_GATEWAY_DATABASE_URL') && earlier && new URL(earlier).username !== new URL(values.get('DATABASE_URL')).username) {
    throw new Error('Rename MCP_DATABASE_URL to AI_GATEWAY_DATABASE_URL to keep its login, or remove it to get a new one.');
  }
  return new Map(missing.map(key => {
    const address = new URL(values.get('DATABASE_URL'));
    address.username = `battlefield_${key.replace('_DATABASE_URL', '').toLowerCase()}_login`;
    address.password = random(24);
    return [key, address.href];
  }));
}

function newLogin() {
  return [['BATTLEFIELD_AUTH_MODE', 'local-password'], ['BATTLEFIELD_AUTH_ENABLED', 'true'], ['BATTLEFIELD_ADMIN_USERNAME', 'admin'],
    ['BATTLEFIELD_ADMIN_PASSWORD', random()], ['BATTLEFIELD_SESSION_SECRET', random()], ['BATTLEFIELD_AUTH_COOKIE_SECURE', 'false']];
}

function create(found, databaseVolume) {
  const database = found.get('battlefield-database');
  // PostgreSQL sets its password only on an empty volume, so an invented one would not work.
  if (!database && databaseVolume) throw new Error('The database Secret is missing but its volume exists; recover the password instead of replacing it.');
  const values = new Map([
    ...(database || newDatabase()),
    ...(found.get('battlefield-auth') || newLogin()),
    // Required AI secrets are random, and other AI settings start at their defaults.
    ...settings.filter(({group}) => group === 'ai').map(({name, secret, required, default: value = ''}) => [name, secret && required ? random() : value]),
    ['BATTLEFIELD_CLI_AGENT_SECRET', random()],
    ...(found.get('battlefield-ai') || []),
  ]);
  return check(new Map([...values, ...newComponentLogins(values)]));
}

function main([command, file, databaseVolume]) {
  if (command === 'check') check(read(file));
  else if (command === 'secrets') process.stdout.write(JSON.stringify(secrets(check(read(file)))));
  else if (command === 'create') {
    const values = create(live(fs.readFileSync(0, 'utf8')), databaseVolume);
    fs.writeFileSync(file, [...values].map(([name, value]) => `${name}=${value}\n`).join(''), {mode: 0o600, flag: 'wx'});
  } else throw new Error('Usage: local-settings.cjs check|secrets|create FILE');
}

if (require.main === module) {
  try { main(process.argv.slice(2)); } catch (error) { console.error(error.message); process.exitCode = 1; }
}
module.exports = {read, check, secrets, live, create, newComponentLogins};
