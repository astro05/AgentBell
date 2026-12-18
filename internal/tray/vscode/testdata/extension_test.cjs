// SPDX-License-Identifier: MIT

// The helper extension AgentBell makes, in a fake VS Code (SPEC-Tray-001 AC-36). Run by
// vscode_test.go: AGENTBELL_EXTENSION is the generated extension.js, AGENTBELL_DIR the folder it
// watches.
'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const Module = require('node:module');

const shown = [];
const commands = [];
let commandFails = false;
const terminal = (name, pid) => ({ name, processId: Promise.resolve(pid), show: (keep) => shown.push([name, keep]) });
const fakeVSCode = {
  window: { terminals: [terminal('zsh', 100), terminal('bash', 4241)] },
  workspace: { name: 'shop', workspaceFolders: [{ uri: { fsPath: '/home/ada/shop' } }] },
  commands: {
    executeCommand: async (...args) => {
      commands.push(args);
      if (commandFails) throw new Error('command not found');
    },
  },
};
const load = Module._load;
Module._load = function (request, ...rest) {
  return request === 'vscode' ? fakeVSCode : load.call(this, request, ...rest);
};

const dir = process.env.AGENTBELL_DIR;
const ext = require(process.env.AGENTBELL_EXTENSION);
const subscriptions = [];
ext.activate({ subscriptions });

const ask = (id, pids, at = Date.now(), claudeSession) => {
  const file = path.join(dir, 'go-' + id + '.json');
  fs.writeFileSync(file + '.tmp', JSON.stringify({ id, pids, at, claudeSession }));
  fs.renameSync(file + '.tmp', file);
};
const answer = async (id, tries = 100) => {
  const file = path.join(dir, 'done-' + id + '.json');
  for (let i = 0; i < tries; i++) {
    if (fs.existsSync(file)) return JSON.parse(fs.readFileSync(file, 'utf8'));
    await new Promise((r) => setTimeout(r, 10));
  }
  return null;
};

test('SPEC-Tray-001-AC-36 the window with the terminal of the chain shows it and answers', async () => {
  ask('aa01', [4242, 4241, 5000]);
  assert.deepEqual(await answer('aa01'), { shown: 'terminal', terminal: 'bash', window: 'shop', folder: '/home/ada/shop' });
  assert.deepEqual(shown, [['bash', false]]);
});

test('SPEC-Tray-001-AC-36 no terminal of the chain, or an old request: no answer, nothing shown', async () => {
  shown.length = 0;
  ask('bb02', [7, 8]);
  ask('cc03', [4241], Date.now() - 60000);
  assert.equal(await answer('bb02', 30), null);
  assert.equal(await answer('cc03', 1), null);
  assert.deepEqual(shown, []);
});

const session = 'b2129c42-d5f2-4764-83bf-8318d49f9324';

test("SPEC-Tray-001-AC-38 the window whose extension host started the Agent shows its Claude Code session with Claude Code's command", async () => {
  ask('dd04', [18092, process.pid, 12780], Date.now(), session);
  assert.deepEqual(await answer('dd04'), { shown: 'claude', terminal: '', window: 'shop', folder: '/home/ada/shop' });
  assert.deepEqual(commands, [['claude-vscode.editor.open', session, undefined, undefined, undefined, undefined, { programmatic: 'honor-preferred-location' }]]);
  assert.deepEqual(shown, []);
});

test('SPEC-Tray-001-AC-38 no session, a session that is not a UUID, or a failing command: the window answers without showing; another extension host: no answer', async () => {
  commands.length = 0;
  ask('ee05', [18092, process.pid]);
  assert.deepEqual(await answer('ee05'), { shown: '', terminal: '', window: 'shop', folder: '/home/ada/shop' });
  ask('ff06', [18092, process.pid], Date.now(), '../../x; rm -rf');
  assert.equal((await answer('ff06')).shown, '');
  commandFails = true;
  ask('ab07', [18092, process.pid], Date.now(), session);
  assert.equal((await answer('ab07')).shown, '');
  assert.equal(commands.length, 1);
  ask('ab08', [18092, process.pid + 1], Date.now(), session);
  assert.equal(await answer('ab08', 30), null);
  for (const s of subscriptions) s.dispose();
});
