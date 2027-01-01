// The rules between application settings, and the Secret that holds each one.
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {validateRules} = require('../lib/application-rules.cjs');
const {settings} = require('../../backend/settings/environment.json');

const address = login => `postgres://${login}@database:5432/battlefield`;
const production = {
  DATABASE_URL:address('owner:password'), API_DATABASE_URL:address('api:password'), ENGINE_DATABASE_URL:address('engine:password'), AI_GATEWAY_DATABASE_URL:address('gateway:password'),
  BATTLEFIELD_AGENT_SECRET:'w'.repeat(32), BATTLEFIELD_MCP_CAPABILITY_SECRET:'m'.repeat(32),
  BATTLEFIELD_AUTH_MODE:'cloudflare', BATTLEFIELD_ACCESS_ISSUER:'https://team.cloudflareaccess.com',
  BATTLEFIELD_ACCESS_AUDIENCE:'a'.repeat(64), BATTLEFIELD_PUBLIC_ORIGIN:'https://play.example.com',
  BATTLEFIELD_ACCESS_ROLES:'{"admin":["owner@example.com"]}',
};
const check = (changes, environment = 'production') =>
  validateRules(new Map(Object.entries({...production, ...changes})), environment);
const refuses = (changes, error, environment) => assert.throws(() => check(changes, environment), error);

test('each setting reaches the Secret of the workloads that need it', () => {
  const group = name => settings.find(setting => setting.name === name)?.group;
  for (const [name, expected] of Object.entries({
    API_DATABASE_URL:'database', ENGINE_DATABASE_URL:'database', AI_GATEWAY_DATABASE_URL:'database', ANTHROPIC_PROFILE_AVAILABLE:'ai', BATTLEFIELD_REDIS_URL:'cache',
    BATTLEFIELD_ACCESS_CI_CLIENT_ID:'auth', BATTLEFIELD_ACCESS_GUEST_AUDIENCE:'auth', BATTLEFIELD_GUEST_ORIGIN:'auth',
    BATTLEFIELD_MEMBERS_API_TOKEN:'members',
  })) assert.equal(group(name), expected, name);
});

test('each component has a database login of its own', () => {
  check({ENGINE_DATABASE_URL:address('engine-user:a%20b%7E')});
  for (const key of ['API_DATABASE_URL','ENGINE_DATABASE_URL','AI_GATEWAY_DATABASE_URL']) {
    const refusesIn = (value, error) => {
      for (const environment of ['production','dev']) {
        refuses({[key]:value, BATTLEFIELD_AUTH_MODE:environment === 'dev' ? 'disabled-development' : 'cloudflare'}, new RegExp(`^Error: ${key}: ${error}`), environment);
      }
    };
    for (const missing of ['', address('owner:password'), address('owner:another'), address('own:replace-with-generated-password')]) refusesIn(missing, 'each component');
    for (const unsupported of [address('own'), 'postgres://database/battlefield', address('Own:password'), address(`${'a'.repeat(64)}:password`),
      address('own:caf%C3%A9'), address('own:line%0A'), address('own:50%')]) refusesIn(unsupported, 'a database login needs');
  }
  refuses({DATABASE_URL:'postgres://database/battlefield?user=owner&password=password'}, /DATABASE_URL must name its login/);
  refuses({ENGINE_DATABASE_URL:address('api:another-password')}, /ENGINE_DATABASE_URL: each component/);
  refuses({API_DATABASE_URL:'', ENGINE_DATABASE_URL:''}, /API_DATABASE_URL, ENGINE_DATABASE_URL: each component/);
});

test('worker and gateway secrets are private and distinct', () => {
  check({});
  for (const key of ['BATTLEFIELD_AGENT_SECRET','BATTLEFIELD_MCP_CAPABILITY_SECRET']) {
    for (const published of ['replace-with-at-least-32-random-characters','local-development-capability-secret-change-me']) {
      refuses({[key]:published}, /published placeholder/);
    }
  }
  refuses({BATTLEFIELD_AGENT_SECRET:'m'.repeat(32)}, /must be distinct/);
});

test('each agent has a secret of its own, and a replaced one can stay valid beside it', () => {
  const optional = ['BATTLEFIELD_PREVIOUS_AGENT_SECRET','BATTLEFIELD_CLI_AGENT_SECRET','BATTLEFIELD_PREVIOUS_CLI_AGENT_SECRET'];
  check(Object.fromEntries(optional.map((key, i) => [key, String(i).repeat(32)])));
  check(Object.fromEntries(optional.map(key => [key, ''])));
  for (const key of optional) {
    refuses({[key]:'short'}, new RegExp(`${key} requires at least 32 bytes`));
    refuses({[key]:'replace-with-at-least-32-random-characters'}, /published placeholder/);
    for (const taken of ['w', 'm']) refuses({[key]:taken.repeat(32)}, new RegExp(`and ${key} must be distinct`));
  }
});

test('a CLI profile needs the secret of the agent that runs it', () => {
  const offered = {CLAUDE_CLI_PROFILE_AVAILABLE:'true', BATTLEFIELD_CLI_ISOLATION_VERIFIED:'true'};
  check({...offered, BATTLEFIELD_CLI_AGENT_SECRET:'c'.repeat(32)});
  refuses(offered, /requires BATTLEFIELD_CLI_AGENT_SECRET/);
  refuses({BATTLEFIELD_PREVIOUS_CLI_AGENT_SECRET:'p'.repeat(32)}, /requires BATTLEFIELD_CLI_AGENT_SECRET/);
  for (const key of ['BATTLEFIELD_AGENT_SECRET','BATTLEFIELD_CLI_AGENT_SECRET']) refuses({[key]:'s'.repeat(32) + ' '}, new RegExp(`${key} must not begin or end with a space`));
});

test('production requires Cloudflare sign-in and development configures its own explicitly', () => {
  refuses({BATTLEFIELD_AUTH_MODE:'disabled-development'}, /Cloudflare/);
  check({BATTLEFIELD_AUTH_MODE:'disabled-development'}, 'dev');
  refuses({BATTLEFIELD_AUTH_MODE:'disabled-development', BATTLEFIELD_AUTH_ENABLED:'true'}, /explicitly/, 'dev');
  check({BATTLEFIELD_ACCESS_CI_CLIENT_ID:'a'.repeat(32)+'.access'});
  refuses({BATTLEFIELD_ACCESS_CI_CLIENT_ID:'owner@example.com'}, /CI client ID/);
});

test('Access roles name known roles, one admin and each identity once', () => {
  const roles = value => ({BATTLEFIELD_ACCESS_ROLES:JSON.stringify(value)});
  check(roles({admin:['owner@example.com'],tester:['qa@example.com']}));
  for (const role of ['root','developer']) refuses(roles({admin:['owner@example.com'],[role]:['qa@example.com']}), /role assignment/);
  for (const value of [{admin:[]},{player:['friend@example.com']},{admin:['owner@example.com'],player:['OWNER@example.com']},{admin:['owner']}]) {
    refuses(roles(value), /Access (admin|identity)/);
  }
});

test('guest access needs its own audience and HTTPS origin', () => {
  const guest = (audience, origin) => ({BATTLEFIELD_ACCESS_GUEST_AUDIENCE:audience, BATTLEFIELD_GUEST_ORIGIN:origin});
  const audience = 'b'.repeat(64), origin = 'https://guest.example.com';
  check(guest(audience, origin));
  for (const [a, o] of [[audience,''],['',origin],['a'.repeat(64),origin],[audience,'https://play.example.com'],[audience,'http://guest.example.com'],['guest',origin]]) {
    refuses(guest(a, o), /guest Access/);
  }
});

test('managed Players require complete Cloudflare settings and a deliverable email', () => {
  const managed = {BATTLEFIELD_MANAGED_PLAYERS:'true'};
  refuses(managed, /Managed Players/);
  const complete = {...managed, BATTLEFIELD_MEMBERS_ACCOUNT_ID:'a'.repeat(32),
    BATTLEFIELD_MEMBERS_GROUP_ID:'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', BATTLEFIELD_MEMBERS_API_TOKEN:'private-token'};
  check(complete);
  for (const email of ['user@[10.0.0.1]', 'a'.repeat(65)+'@example.com']) {
    refuses({...complete, BATTLEFIELD_ACCESS_ROLES:JSON.stringify({admin:['owner@example.com'],player:[email]})}, /managed Player email/);
  }
});

test('production offers subscription CLIs only from the isolated worker', () => {
  refuses({CLAUDE_CLI_PROFILE_AVAILABLE:'true', BATTLEFIELD_CLI_AGENT_SECRET:'c'.repeat(32)}, /CLI isolation/);
  check({CLAUDE_CLI_PROFILE_AVAILABLE:'true', BATTLEFIELD_CLI_AGENT_SECRET:'c'.repeat(32), BATTLEFIELD_CLI_ISOLATION_VERIFIED:'true'});
});
