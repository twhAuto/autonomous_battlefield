// The .env of local development: reading, checking, splitting into Secrets and creating it.
// application-rules.test.cjs covers the rules between settings.
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {execFileSync, spawnSync} = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {read, check, secrets, live, create} = require('../dev/local-settings.cjs');
const {add} = require('../dev/add-database-logins.cjs');

const address = login => `postgres://${login}@database:5432/battlefield?sslmode=disable`;
const components = {API_DATABASE_URL: address('api:password'), ENGINE_DATABASE_URL: address('engine:password'), AI_GATEWAY_DATABASE_URL: address('gateway:password')};
const valid = {POSTGRES_DB: 'battlefield', POSTGRES_USER: 'battlefield', POSTGRES_PASSWORD: 'p=a#ss$word', DATABASE_URL: address('owner:password'), ...components,
  BATTLEFIELD_AGENT_SECRET: 'w'.repeat(32), BATTLEFIELD_MCP_CAPABILITY_SECRET: 'm'.repeat(32), BATTLEFIELD_AUTH_MODE: 'disabled-development'};
const values = (changes = {}) => new Map(Object.entries({...valid, ...changes}));
const encoded = data => Object.fromEntries(Object.entries(data).map(([name, value]) => [name, Buffer.from(value).toString('base64')]));
const clusterSecrets = groups => JSON.stringify({kind: 'List', items: Object.entries(groups).map(([group, data]) => ({metadata: {name: `battlefield-${group}`}, data: encoded(data)}))});

function inDirectory(run) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'battlefield-settings-'));
  try { run(directory); } finally { fs.rmSync(directory, {recursive: true, force: true}); }
}

function decodedSecrets(settings) {
  return Object.fromEntries(secrets(settings).items.map(({metadata, data}) => [metadata.name,
    Object.fromEntries(Object.entries(data).map(([name, value]) => [name, Buffer.from(value, 'base64').toString('utf8')]))]));
}

test('values are literal, and a line that is not KEY=value or repeats a name is refused', () => inDirectory(directory => {
  const file = path.join(directory, '.env');
  fs.writeFileSync(file, '# comment\r\n\r\nPOSTGRES_PASSWORD=p=a#ss$word\r\nBATTLEFIELD_ADMIN_PASSWORD=a long $(literal) "password"\n');
  assert.deepEqual([...read(file)], [['POSTGRES_PASSWORD', 'p=a#ss$word'], ['BATTLEFIELD_ADMIN_PASSWORD', 'a long $(literal) "password"']]);
  for (const [text, error] of [['KEY=one\nKEY=two\n', /Duplicate/], ['export KEY=value\n', /literal/], ['key=value\n', /literal/]]) {
    fs.writeFileSync(file, text);
    assert.throws(() => read(file), error);
  }
}));

test('an invalid value, an unknown name or a broken rule is refused', () => {
  check(values());
  check(values({ANTHROPIC_PROFILE_AVAILABLE: 'true', ANTHROPIC_API_KEY: 'key', ANTHROPIC_MODEL: 'ignored'}));
  for (const [changes, error] of [
    [{POSTGRES_PASSWORD: ''}, /POSTGRES_PASSWORD requires/],
    [{ANTHROPIC_PROFILE_AVAILABLE: 'true'}, /ANTHROPIC_API_KEY requires/],
    [{BATTLEFIELD_MANAGED_PLAYERS: 'yes'}, /Invalid boolean/],
    [{AI_GATEWAY_DATABASE_URL: 'https://example'}, /Invalid database URL/],
    [{BATTLEFIELD_AGENT_SECRET: 'short'}, /at least 32 bytes/],
    [{BF_UID: 'deployment setting'}, /Unknown application/],
    [{BATTLEFIELD_AUTH_MODE: 'local-password'}, /BATTLEFIELD_ADMIN_USERNAME requires/],
  ]) assert.throws(() => check(values(changes)), error);
});

test('each group becomes its own Secret with defaults, and ignored names reach none', () => {
  const found = decodedSecrets(values({OPENAI_API_KEY: 'key', LOG_LEVEL: 'debug', ANTHROPIC_MODEL: 'ignored'}));
  assert.deepEqual(Object.keys(found).sort(), ['ai', 'auth', 'cache', 'database', 'members', 'runtime'].map(group => `battlefield-${group}`));
  assert.equal(found['battlefield-database'].POSTGRES_PASSWORD, 'p=a#ss$word');
  assert.equal(found['battlefield-ai'].OPENAI_API_KEY, 'key');
  assert.equal(found['battlefield-ai'].GEMINI_PROFILE_AVAILABLE, 'false');
  assert.equal(found['battlefield-runtime'].LOG_LEVEL, 'debug');
  assert.deepEqual(found['battlefield-auth'], {BATTLEFIELD_AUTH_MODE: 'disabled-development'});
  assert.ok(!JSON.stringify(found).includes('ANTHROPIC_MODEL'));
});

test('the Secret names the AI gateway address by its current name', () => {
  const login = changes => decodedSecrets(values(changes))['battlefield-database'].AI_GATEWAY_DATABASE_URL;
  assert.equal(login(), valid.AI_GATEWAY_DATABASE_URL);
  assert.equal(login({MCP_DATABASE_URL: address('legacy:password'), AI_GATEWAY_DATABASE_URL: ''}), address('legacy:password'));
});

test('components without a database login of their own get one, and nothing else changes', () => inDirectory(directory => {
  const file = path.join(directory, '.env'), link = path.join(directory, 'link');
  const {API_DATABASE_URL, ENGINE_DATABASE_URL, AI_GATEWAY_DATABASE_URL, ...others} = valid;
  const lines = settings => Object.entries(settings).map(([name, value]) => `${name}=${value}\n`).join('');
  fs.symlinkSync(file, link);

  // The engine keeps its login, and the AI gateway had the application's under both names.
  const kept = `# comment\r\n\n${lines({...others, ENGINE_DATABASE_URL})}`;
  fs.writeFileSync(file, kept + lines({AI_GATEWAY_DATABASE_URL: valid.DATABASE_URL, MCP_DATABASE_URL: valid.DATABASE_URL}), {mode: 0o644});
  assert.deepEqual(add(link), ['API_DATABASE_URL', 'AI_GATEWAY_DATABASE_URL']);
  const text = fs.readFileSync(file, 'utf8'), written = check(read(file));
  assert.ok(text.startsWith(kept));
  assert.equal(written.has('MCP_DATABASE_URL'), false);
  assert.match(written.get('API_DATABASE_URL'), /^postgres:\/\/battlefield_api_login:[0-9a-f]{48}@database:5432\/battlefield\?sslmode=disable$/);
  assert.match(written.get('AI_GATEWAY_DATABASE_URL'), /^postgres:\/\/battlefield_ai_gateway_login:[0-9a-f]{48}@/);
  assert.notEqual(new URL(written.get('API_DATABASE_URL')).password, new URL(written.get('AI_GATEWAY_DATABASE_URL')).password);
  assert.equal(fs.statSync(file).mode & 0o777, 0o600);
  assert.ok(fs.lstatSync(link).isSymbolicLink());
  assert.deepEqual(fs.readdirSync(directory).sort(), ['.env', 'link']);

  assert.deepEqual(add(file), []);
  assert.equal(fs.readFileSync(file, 'utf8'), text);
}));

test('a login that a deployment cannot create is refused and never replaced', () => inDirectory(directory => {
  const file = path.join(directory, '.env');
  const write = changes => {
    fs.writeFileSync(file, Object.entries({...valid, API_DATABASE_URL: '', ...changes}).map(([name, value]) => `${name}=${value}\n`).join(''));
    return fs.readFileSync(file, 'utf8');
  };
  // The first of two missing logins must not be written either.
  for (const login of ['Gateway:password', 'gateway']) {
    const before = write({AI_GATEWAY_DATABASE_URL: address(login)});
    assert.throws(() => add(file), /^Error: AI_GATEWAY_DATABASE_URL: a database login needs/);
    assert.equal(fs.readFileSync(file, 'utf8'), before);
  }
  // A login under the earlier name stays when the current name holds anything else.
  for (const current of ['gateway:replace-with-generated-password', 'owner:password']) {
    const before = write({AI_GATEWAY_DATABASE_URL: address(current), MCP_DATABASE_URL: address('ai-gateway-user:password')});
    assert.throws(() => add(file), /MCP_DATABASE_URL disagree/);
    assert.equal(fs.readFileSync(file, 'utf8'), before);
  }
  write({AI_GATEWAY_DATABASE_URL: address('ai-gateway-user:password')});
  assert.deepEqual(add(file), ['API_DATABASE_URL']);
  assert.equal(read(file).get('AI_GATEWAY_DATABASE_URL'), address('ai-gateway-user:password'));
}));

test('the copy of an env file is private to Git and does not outlive a failure or a second run', () => inDirectory(directory => {
  const file = path.join(directory, '.env'), copy = `${file}.backup-new`;
  const {API_DATABASE_URL, ...others} = valid;
  fs.writeFileSync(file, Object.entries(others).map(([name, value]) => `${name}=${value}\n`).join(''));
  fs.writeFileSync(copy, 'left by an interruption');
  const {renameSync} = fs;
  fs.renameSync = () => { throw new Error('disk full'); };
  try { assert.throws(() => add(file), /disk full/); } finally { fs.renameSync = renameSync; }
  assert.deepEqual(fs.readdirSync(directory), ['.env']);
  assert.deepEqual(add(file), ['API_DATABASE_URL']);
  execFileSync('git', ['check-ignore', '--quiet', '--no-index', '.env.backup-new'], {cwd: path.join(__dirname, '../..')});
}));

test('the command that adds database logins shows names and no values', () => inDirectory(directory => {
  const file = path.join(directory, '.env'), command = () => spawnSync('node', [path.join(__dirname, '../dev/add-database-logins.cjs'), file], {encoding: 'utf8'});
  fs.writeFileSync(file, `DATABASE_URL=${valid.DATABASE_URL}\n`);
  assert.deepEqual([command().status, command().stderr], [1, 'POSTGRES_DB requires at least 1 bytes.\n']);
  fs.appendFileSync(file, 'POSTGRES_DB=battlefield\nPOSTGRES_USER=owner\nPOSTGRES_PASSWORD=password');
  assert.equal(command().stdout, 'Added API_DATABASE_URL, ENGINE_DATABASE_URL, AI_GATEWAY_DATABASE_URL.\n');
  assert.equal(command().stdout, 'Every component already has a database login of its own.\n');
  assert.equal(read(file).get('POSTGRES_PASSWORD'), 'password');
}));

test('a first file gets random secrets, a login and unavailable providers', () => {
  const first = create(live(''), ''), second = create(live(''), '');
  for (const name of ['POSTGRES_PASSWORD', 'BATTLEFIELD_ADMIN_PASSWORD', 'BATTLEFIELD_SESSION_SECRET', 'BATTLEFIELD_AGENT_SECRET', 'BATTLEFIELD_MCP_CAPABILITY_SECRET']) {
    assert.ok(first.get(name).length >= 48, name);
    assert.notEqual(first.get(name), second.get(name), name);
  }
  assert.ok(first.get('DATABASE_URL').includes(first.get('POSTGRES_PASSWORD')));
  const passwords = ['DATABASE_URL', ...Object.keys(components)].map(name => new URL(first.get(name)).password);
  assert.equal(new Set(passwords).size, 4);
  for (const provider of ['OPENAI', 'GEMINI', 'ANTHROPIC']) assert.equal(first.get(`${provider}_PROFILE_AVAILABLE`), 'false');
});

test('credentials of the cluster are kept, and only what is missing is generated', () => {
  const {POSTGRES_DB, POSTGRES_USER, POSTGRES_PASSWORD, DATABASE_URL} = valid;
  const database = {POSTGRES_DB, POSTGRES_USER, POSTGRES_PASSWORD, DATABASE_URL};
  const kept = create(live(clusterSecrets({database, ai: {OPENAI_API_KEY: 'live key'}})), 'the volume');
  assert.equal(kept.get('POSTGRES_PASSWORD'), POSTGRES_PASSWORD);
  assert.equal(kept.get('OPENAI_API_KEY'), 'live key');
  assert.equal(kept.get('DATABASE_URL'), DATABASE_URL);
  assert.equal(new URL(kept.get('API_DATABASE_URL')).username, 'battlefield_api_login');
  assert.ok(kept.get('BATTLEFIELD_AGENT_SECRET').length >= 32);
  assert.throws(() => create(live(''), 'the volume'), /recover the password/);
  assert.throws(() => create(live(clusterSecrets({database: {POSTGRES_DB}})), ''), /POSTGRES_USER requires/);
  assert.throws(() => live(clusterSecrets({database: {...database, POSTGRES_PASSWORD: 'two\nlines'}})), /cannot represent/);
});

test('the command writes a private file once and names no value in an error', () => inDirectory(directory => {
  const script = path.join(__dirname, '../dev/local-settings.cjs'), file = path.join(directory, '.env');
  execFileSync('node', [script, 'create', file, ''], {input: ''});
  assert.equal(fs.statSync(file).mode & 0o777, 0o600);
  const before = fs.readFileSync(file);
  assert.notEqual(spawnSync('node', [script, 'create', file, ''], {input: ''}).status, 0);
  assert.deepEqual(fs.readFileSync(file), before);
  assert.equal(JSON.parse(execFileSync('node', [script, 'secrets', file])).items.length, 6);
  fs.appendFileSync(file, 'BATTLEFIELD_MANAGED_PLAYERS=private-value\n');
  const refused = spawnSync('node', [script, 'secrets', file], {encoding: 'utf8'});
  assert.equal(refused.status, 1);
  assert.equal(refused.stdout, '');
  assert.match(refused.stderr, /^Invalid boolean: BATTLEFIELD_MANAGED_PLAYERS\n$/);
}));
