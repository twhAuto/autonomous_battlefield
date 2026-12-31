#!/usr/bin/env node
// Gives each component that has no database login of its own a new one, in an application env
// file: ./scripts/dev/add-database-logins.cjs FILE. Every other line stays as it is. It prints the
// names of the settings, never a value. The next deployment creates the logins.
const fs = require('node:fs');
const {read, newComponentLogins} = require('./local-settings.cjs');

function add(file) {
  // A link must keep pointing to its file.
  const target = fs.realpathSync(file);
  const added = newComponentLogins(read(target));
  if (!added.size) return [];
  const replaced = new Set([...added.keys(), ...(added.has('AI_GATEWAY_DATABASE_URL') ? ['MCP_DATABASE_URL'] : [])]);
  const kept = fs.readFileSync(target, 'utf8').split('\n').filter(line => !replaced.has(line.split('=')[0]));
  while (kept.at(-1) === '') kept.pop();
  const lines = [...kept, ...[...added].map(([name, value]) => `${name}=${value}`)];
  // A full copy takes the place of the file at once, so an interruption cannot leave half of it.
  // Git ignores the name of the copy, which holds every secret of the file.
  const copy = `${target}.backup-new`;
  fs.rmSync(copy, {force: true});
  try {
    fs.writeFileSync(copy, `${lines.join('\n')}\n`, {mode: 0o600, flag: 'wx'});
    fs.renameSync(copy, target);
  } finally { fs.rmSync(copy, {force: true}); }
  return [...added.keys()];
}

if (require.main === module) {
  try {
    if (process.argv.length !== 3) throw new Error('Usage: add-database-logins.cjs FILE');
    const added = add(process.argv[2]);
    console.log(added.length ? `Added ${added.join(', ')}.` : 'Every component already has a database login of its own.');
  } catch (error) { console.error(error.message); process.exitCode = 1; }
}
module.exports = {add};
