// Rules between application settings that the list in backend/settings/environment.json
// cannot express. They repeat checks the binaries make at startup, so that a deployment
// stops before it changes the cluster.
const uuid = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/;

// The address each component signs in to the database with.
const componentDatabases = ['API_DATABASE_URL', 'ENGINE_DATABASE_URL', 'AI_GATEWAY_DATABASE_URL'];

// Mirrors ParseLogin in backend/internal/platform/postgres. An address may hold the password
// percent-encoded.
function isSupportedLogin({username, password}) {
  return /^[a-z_][a-z0-9_-]{0,62}$/.test(username) && /^(?:[^%]|%(?!7f)[2-7][0-9a-f])+$/i.test(password);
}

// The components that need a new login: one without an address, with the login of the owner or
// of another component, or with a published password. DATABASE_URL holds the owner's login. An
// address that a deployment cannot use for another reason may still be in use, so it is refused
// instead.
function withoutOwnLogin(values) {
  const owner = new URL(values.get('DATABASE_URL')).username;
  if (!owner) throw new Error('DATABASE_URL must name its login before the host.');
  const taken = new Set([owner]), unsupported = [];
  const missing = componentDatabases.filter(key => {
    const address = values.get(key);
    if (!address) return true;
    const login = new URL(address);
    if (taken.has(login.username) || login.password.startsWith('replace-with-')) return true;
    taken.add(login.username);
    if (!isSupportedLogin(login)) unsupported.push(key);
    return false;
  });
  if (unsupported.length) throw new Error(`${unsupported.join(', ')}: a database login needs a name of lowercase letters, digits, hyphens and underscores, and a password of printable ASCII characters. Correct the address, or remove it to get a new login.`);
  return missing;
}

function validateDatabaseLogins(values) {
  const missing = withoutOwnLogin(values);
  if (missing.length) throw new Error(`${missing.join(', ')}: each component needs a database login of its own. scripts/dev/add-database-logins.cjs adds them to an env file.`);
}

const cliProfiles = ['CODEX_CLI_PROFILE_AVAILABLE','GEMINI_CLI_PROFILE_AVAILABLE','CLAUDE_CLI_PROFILE_AVAILABLE'];

// Mirrors parseGateway in backend/internal/config: a secret opens the AI gateway for one holder.
function validateSecrets(values) {
  const holders = new Map();
  for (const key of ['BATTLEFIELD_MCP_CAPABILITY_SECRET','BATTLEFIELD_AGENT_SECRET','BATTLEFIELD_PREVIOUS_AGENT_SECRET','BATTLEFIELD_CLI_AGENT_SECRET','BATTLEFIELD_PREVIOUS_CLI_AGENT_SECRET']) {
    const secret = values.get(key);
    if (!secret) continue;
    if (secret.startsWith('replace-with-') || secret === 'local-development-capability-secret-change-me') throw new Error(`${key} uses a published placeholder; generate a random secret.`);
    if (Buffer.byteLength(secret) < 32) throw new Error(`${key} requires at least 32 bytes.`);
    if (secret !== secret.trim()) throw new Error(`${key} must not begin or end with a space.`);
    if (holders.has(secret)) throw new Error(`${holders.get(secret)} and ${key} must be distinct.`);
    holders.set(secret, key);
  }
  const needed = values.get('BATTLEFIELD_PREVIOUS_CLI_AGENT_SECRET') || cliProfiles.some(key => values.get(key) === 'true');
  if (needed && !values.get('BATTLEFIELD_CLI_AGENT_SECRET')) throw new Error('A CLI profile requires BATTLEFIELD_CLI_AGENT_SECRET, the secret of the agent that runs the CLIs. If that agent holds the value of BATTLEFIELD_AGENT_SECRET, move the value here and give BATTLEFIELD_AGENT_SECRET a new one.');
}

function validateManagedPlayers(values) {
  if (values.get('BATTLEFIELD_MANAGED_PLAYERS') !== 'true') return;
  if (values.get('BATTLEFIELD_AUTH_MODE') !== 'cloudflare' || !/^[a-f0-9]{32}$/.test(values.get('BATTLEFIELD_MEMBERS_ACCOUNT_ID') || '') || !uuid.test(values.get('BATTLEFIELD_MEMBERS_GROUP_ID') || '') || !(values.get('BATTLEFIELD_MEMBERS_API_TOKEN') || '').trim()) throw new Error('Managed Players require Cloudflare authentication, account ID, group UUID and API token.');
}

// The optional guest Access application needs its own audience and HTTPS origin, set
// together and distinct from the game's.
function validateGuest(values, origin) {
  const audience = values.get('BATTLEFIELD_ACCESS_GUEST_AUDIENCE') || '';
  const guestOrigin = values.get('BATTLEFIELD_GUEST_ORIGIN') || '';
  if (!audience && !guestOrigin) return;
  let guest;
  try { guest = new URL(guestOrigin); } catch { throw new Error('Invalid guest Access audience or origin.'); }
  if (!/^[a-fA-F0-9]{64}$/.test(audience) || audience === values.get('BATTLEFIELD_ACCESS_AUDIENCE') || guest.protocol !== 'https:' || guest.username || guest.password || guest.pathname !== '/' || guest.search || guest.hash || guest.origin === origin.origin) {
    throw new Error('Invalid guest Access audience or origin.');
  }
}

function validateManagedPlayerEmail(email) {
  const at = email.lastIndexOf('@');
  const domain = email.slice(at + 1).toLowerCase();
  if (email.length > 254 || at > 64 || !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$/.test(domain)) throw new Error('Invalid managed Player email.');
}

function validateRoles(roles, managedPlayers) {
  const seen = new Set();
  if (!roles || !Array.isArray(roles.admin) || !roles.admin.length) throw new Error('Assign at least one Access admin.');
  for (const [role, emails] of Object.entries(roles)) {
    if (!['admin','tester','player'].includes(role) || !Array.isArray(emails)) throw new Error('Invalid Access role assignment.');
    for (const email of emails) {
      if (typeof email !== 'string' || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email) || seen.has(email.toLowerCase())) throw new Error('Invalid or duplicate Access identity.');
      if (managedPlayers && role === 'player') validateManagedPlayerEmail(email);
      seen.add(email.toLowerCase());
    }
  }
}

function validateCloudflare(values) {
  const enabled = values.get('BATTLEFIELD_AUTH_ENABLED');
  if (values.get('BATTLEFIELD_AUTH_MODE') !== 'cloudflare' || (enabled && enabled !== 'true')) throw new Error('Production requires Cloudflare authentication.');
  if (!/^https:\/\/[a-z0-9-]+\.cloudflareaccess\.com\/?$/.test(values.get('BATTLEFIELD_ACCESS_ISSUER') || '')) throw new Error('Invalid Access issuer.');
  if (!/^[a-fA-F0-9]{64}$/.test(values.get('BATTLEFIELD_ACCESS_AUDIENCE') || '')) throw new Error('Invalid Access audience.');
  const ciClientID = values.get('BATTLEFIELD_ACCESS_CI_CLIENT_ID');
  if (ciClientID && !/^[a-f0-9]{32}\.access$/.test(ciClientID)) throw new Error('Invalid Access CI client ID.');
  let origin, roles;
  try { origin = new URL(values.get('BATTLEFIELD_PUBLIC_ORIGIN')); roles = JSON.parse(values.get('BATTLEFIELD_ACCESS_ROLES')); } catch { throw new Error('Invalid Access origin or roles.'); }
  if (origin.protocol !== 'https:' || origin.username || origin.password || origin.pathname !== '/' || origin.search || origin.hash) throw new Error('Invalid Access origin.');
  validateGuest(values, origin);
  validateRoles(roles, values.get('BATTLEFIELD_MANAGED_PLAYERS') === 'true');
  if (cliProfiles.some(key => values.get(key) === 'true') && values.get('BATTLEFIELD_CLI_ISOLATION_VERIFIED') !== 'true') throw new Error('Production CLI isolation must be verified.');
}

function validateLocalLogin(values) {
  const mode = values.get('BATTLEFIELD_AUTH_MODE');
  const enabled = values.get('BATTLEFIELD_AUTH_ENABLED');
  if (mode === 'disabled-development' && enabled !== 'true') return;
  if (mode !== 'local-password' || enabled === 'false') throw new Error('Configure development authentication explicitly.');
  for (const [key, minimum] of [['BATTLEFIELD_ADMIN_USERNAME',1],['BATTLEFIELD_ADMIN_PASSWORD',12],['BATTLEFIELD_SESSION_SECRET',32]]) {
    if (Buffer.byteLength(values.get(key) || '') < minimum) throw new Error(`${key} requires at least ${minimum} bytes.`);
  }
}

function validateRules(values, environment) {
  validateDatabaseLogins(values);
  validateSecrets(values);
  validateManagedPlayers(values);
  if (environment === 'production' || values.get('BATTLEFIELD_AUTH_MODE') === 'cloudflare') validateCloudflare(values);
  else validateLocalLogin(values);
}

module.exports = {validateRules, withoutOwnLogin};
