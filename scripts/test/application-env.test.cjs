// Deployment profiles and the parsing, checking and splitting of application env files.
// application-rules.test.cjs covers the rules between the application's settings.
const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {main, read, validate, profile, group: groupOf} = require('../lib/application-env.cjs');

test('migration preserves literal credentials and extraction isolates Secrets', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'battlefield-env-test-'));
  try {
    const database = path.join(dir,'database'); const auth = path.join(dir,'auth');
    const ai = path.join(dir,'ai'); const members = path.join(dir,'members'); const target = path.join(dir,'.env');
    fs.writeFileSync(database, 'POSTGRES_DB=battlefield\r\nPOSTGRES_USER=battlefield\r\nPOSTGRES_PASSWORD=p=a#ss$word\r\nDATABASE_URL=postgres://example\r\n');
    fs.writeFileSync(auth, 'BATTLEFIELD_ADMIN_PASSWORD=a long $(literal) password\nBATTLEFIELD_AUTH_MODE=local-password\nBATTLEFIELD_ADMIN_USERNAME=admin\nBATTLEFIELD_SESSION_SECRET='+'a'.repeat(32)+'\n');
    fs.writeFileSync(ai, 'OPENAI_API_KEY=key\nBATTLEFIELD_AGENT_SECRET='+ 'w'.repeat(32)+'\nBATTLEFIELD_MCP_CAPABILITY_SECRET='+ 'm'.repeat(32)+'\n');
    fs.writeFileSync(members, 'BATTLEFIELD_MEMBERS_API_TOKEN=private-token\n');
    main(['merge',target,database,auth,ai,members]);
    main(['validate',target]);
    assert.equal(read(target).get('POSTGRES_PASSWORD'), 'p=a#ss$word');
    assert.equal(read(target).get('BATTLEFIELD_ADMIN_PASSWORD'), 'a long $(literal) password');
    assert.equal(fs.statSync(target).mode & 0o777, 0o600);
    const before = fs.readFileSync(target);
    assert.throws(()=>main(['merge',target,database]), /already exists/);
    assert.deepEqual(fs.readFileSync(target), before);
    for (const [group, original] of [['database',database],['auth',auth],['ai',ai],['members',members]]) {
      const output=path.join(dir, group+'-out');
      main(['extract',target,output,group]);
      const actual=read(output);
      for(const [key,value] of read(original)) assert.equal(actual.get(key),value);
      for(const key of actual.keys()) assert.equal(groupOf(key),group);
      if(group==='ai') assert.equal(actual.get('GEMINI_PROFILE_AVAILABLE'),'false');
      if(group==='ai') assert.equal(actual.get('ANTHROPIC_PROFILE_AVAILABLE'),'false');
      main(['extract',target,output,group]);
      assert.equal(fs.statSync(output).mode & 0o777,0o600);
    }
    // An ignored name may stay in the file and reaches no Secret.
    fs.appendFileSync(target,'ANTHROPIC_MODEL=ignored\n');
    main(['validate',target]);
    for (const name of ['database','auth','ai']) {
      const output=path.join(dir,name+'-ignored');
      main(['extract',target,output,name]);
      assert.equal(read(output).has('ANTHROPIC_MODEL'),false);
    }
    fs.writeFileSync(ai, 'POSTGRES_PASSWORD=different\n');
    assert.throws(()=>main(['merge',path.join(dir,'conflict'),database,ai]), /Conflicting/);
    assert.equal(fs.existsSync(path.join(dir,'conflict')),false);
    fs.writeFileSync(ai,'KEY=one\nKEY=two\n');
    assert.throws(()=>read(ai),/Duplicate/);
    fs.writeFileSync(ai,'export KEY=value\n');
    assert.throws(()=>read(ai),/Invalid/);
    const live = path.join(dir,'live.json'); const recovered = path.join(dir,'recovered');
    fs.writeFileSync(live,JSON.stringify({data:{BATTLEFIELD_ADMIN_PASSWORD:Buffer.from('existing login').toString('base64')}}));
    main(['decode',live,recovered]);
    assert.equal(read(recovered).get('BATTLEFIELD_ADMIN_PASSWORD'),'existing login');
    fs.writeFileSync(live,JSON.stringify({data:{KEY:Buffer.from('bad\nentry').toString('base64')}}));
    assert.throws(()=>main(['decode',live,path.join(dir,'bad')]),/cannot be represented/);
  } finally { fs.rmSync(dir,{recursive:true,force:true}); }
});

test('a deployment stops on an invalid setting, an unknown name or a broken application rule', () => {
  const values = new Map(Object.entries({POSTGRES_DB:'battlefield',POSTGRES_USER:'battlefield',POSTGRES_PASSWORD:'password',DATABASE_URL:'postgres://example',
    BATTLEFIELD_AGENT_SECRET:'w'.repeat(32),BATTLEFIELD_MCP_CAPABILITY_SECRET:'m'.repeat(32),BATTLEFIELD_AUTH_MODE:'disabled-development'}));
  validate(values,'dev');
  // The application's rules run too: this mode is for development only.
  assert.throws(()=>validate(values,'production'),/Cloudflare/);
  assert.throws(()=>validate(values,'staging'),/dev or production/);
  for (const [name, value, error] of [
    ['ANTHROPIC_PROFILE_AVAILABLE','true',/ANTHROPIC_API_KEY requires/],
    ['BATTLEFIELD_MANAGED_PLAYERS','yes',/Invalid boolean/],
    ['AI_GATEWAY_DATABASE_URL','https://example',/Invalid database URL/],
    ['BATTLEFIELD_AGENT_SECRET','short',/at least 32 bytes/],
    ['BF_TUNNEL_CREDENTIALS_FILE','file',/Unknown application/],
  ]) assert.throws(()=>validate(new Map(values).set(name,value),'dev'),error);
  validate(new Map(values).set('ANTHROPIC_PROFILE_AVAILABLE','true').set('ANTHROPIC_API_KEY','key'),'dev');
});

test('a deployment profile accepts only its own fields and resolves paths beside itself', () => {
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'battlefield-profile-'));
  try {
    const file=path.join(dir,'deployment.env');
    fs.writeFileSync(file,'BF_ENV=dev\nBF_CONTEXT=dev\nBF_CLUSTER=battlefield\nBF_UID=uid\nBF_DOCKER_HOST=unix:///var/run/docker.sock\nBF_URL=http://localhost\nBF_KUBECONFIG=kubeconfig\n');
    assert.equal(profile(file).get('BF_KUBECONFIG'),path.join(dir,'kubeconfig'));
    fs.appendFileSync(file,'POSTGRES_PASSWORD=secret\n');
    assert.throws(()=>profile(file),/Unknown deployment/);
  } finally {fs.rmSync(dir,{recursive:true,force:true});}
});

test('cluster driver defaults to Kind and K3s requires an explicit production storage/TLS contract', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'battlefield-driver-'));
  const file = path.join(dir, 'deployment.env');
  const base = 'BF_ENV=production\nBF_CONTEXT=k3s\nBF_CLUSTER=node\nBF_UID=uid\nBF_URL=https://play.example.com\nBF_KUBECONFIG=kubeconfig\n';
  try {
    fs.writeFileSync(file, base + 'BF_DOCKER_HOST=unix:///var/run/docker.sock\n');
    assert.equal(profile(file).get('BF_DRIVER'), 'kind');
    fs.writeFileSync(file, base + 'BF_DRIVER=k3s\nBF_KUBELET_CA_FILE=ca.crt\n');
    assert.equal(profile(file).get('BF_DRIVER'), 'k3s');
    assert.equal(profile(file).get('BF_KUBELET_CA_FILE'), path.join(dir, 'ca.crt'));
    const recipient = 'age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p';
    fs.appendFileSync(file, `BF_BACKUP_RECIPIENT=${recipient}\n`);
    assert.equal(profile(file).get('BF_BACKUP_RECIPIENT'), recipient);
    for (const [body, error] of [
      [base + 'BF_DRIVER=other\n', /Invalid cluster driver/],
      [base + 'BF_DRIVER=k3s\n', /BF_KUBELET_CA_FILE/],
      [base + 'BF_DRIVER=k3s\nBF_DOCKER_HOST=unix:///var/run/docker.sock\n', /must not bind/],
      [base.replace('production', 'dev') + 'BF_DRIVER=k3s\n', /production profile/],
      [base + 'BF_DRIVER=k3s\nBF_KUBELET_CA_FILE=ca.crt\nBF_BACKUP_RECIPIENT=age1short\n', /age public key/],
    ]) {
      fs.writeFileSync(file, body);
      assert.throws(() => profile(file), error);
    }
  } finally { fs.rmSync(dir, {recursive: true, force: true}); }
});
