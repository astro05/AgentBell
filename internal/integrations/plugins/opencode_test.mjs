// SPDX-License-Identifier: MIT

// The OpenCode plugin AgentBell writes, in fake OpenCode 1 and 2 hosts (SPEC-Integrations-001
// AC-44, AC-57). Run by plugins_test.go: AGENTBELL_PLUGIN is the generated plugin, AGENTBELL_EXE the
// program path it was generated for.
import { test } from "node:test";
import assert from "node:assert/strict";
import childProcess from "node:child_process";
import { syncBuiltinESMExports } from "node:module";
import { pathToFileURL } from "node:url";

// spawn records instead of starting anything.
const calls = [];
childProcess.spawn = (file, args, options) => {
  const child = {
    unrefed: false,
    on() {
      return child;
    },
    unref() {
      child.unrefed = true;
    },
  };
  calls.push({ file, args, options, child });
  return child;
};
syncBuiltinESMExports();

// The plugin must never write to its host's console.
const printed = [];
for (const name of ["log", "info", "warn", "error", "debug"]) {
  console[name] = (...args) => printed.push(args);
}

const exe = process.env.AGENTBELL_EXE;
const plugin = (await import(pathToFileURL(process.env.AGENTBELL_PLUGIN).href)).default;
const settle = () => new Promise((resolve) => setTimeout(resolve, 50));

// spawned checks the calls made; cwd is the folder the host gave the plugin.
function spawned(cwd, expected) {
  assert.deepEqual(
    calls.map((c) => [c.file, ...c.args]),
    expected.map(([event, session, message]) => [
      exe, "notify", "--agent", "opencode", "--event", event, JSON.stringify({ session, message, cwd }),
    ]),
  );
  for (const c of calls) {
    assert.deepEqual(c.options, { detached: true, stdio: "ignore" });
    assert.equal(c.child.unrefed, true);
  }
  assert.deepEqual(printed, []);
}

test("SPEC-Integrations-001-AC-44 OpenCode 2: done, waiting and error; nothing for a subagent's session", async () => {
  calls.length = 0;
  assert.equal(plugin.id, "agentbell");
  const events = [
    { id: "evt_1", type: "session.execution.succeeded", data: { sessionID: "ses_1" } },
    { id: "evt_2", type: "permission.asked", data: { id: "per_1", sessionID: "ses_1", action: "bash", resources: ["make test"], message: "Allow bash?" } },
    { id: "evt_3", type: "session.execution.failed", data: { sessionID: "ses_1", error: { type: "provider.auth", message: "no key" } } },
    { id: "evt_4", type: "session.execution.succeeded", data: { sessionID: "child" } },
    { id: "evt_5", type: "form.created", data: { form: { id: "frm_1", sessionID: "ses_1", title: "Pick a branch", fields: [] } } },
    { id: "evt_1", type: "session.execution.succeeded", data: { sessionID: "ses_1" } },
    { id: "evt_6", type: "session.execution.interrupted", data: { sessionID: "ses_1", reason: "user" } },
    { id: "evt_7", type: "permission.asked", data: null },
    { id: "evt_8", type: "permission.asked", data: { id: "per_2", sessionID: "ses_1", action: "edit", title: "Edit main.go?" } },
  ];
  let asked;
  const stop = plugin.setup({
    location: { directory: "/w/v2 proj" },
    event: {
      async *subscribe({ signal, types }) {
        asked = types;
        for (const e of events) {
          if (!signal.aborted && types.includes(e.type)) {
            yield e;
          }
        }
      },
    },
    session: {
      async get({ sessionID }) {
        return sessionID === "child" ? { id: "child", parentID: "ses_1" } : { id: sessionID };
      },
    },
  });
  assert.equal(typeof stop, "function");
  await settle();
  stop();
  assert.deepEqual([...asked].sort(), ["form.created", "permission.asked", "session.execution.failed", "session.execution.succeeded", "session.status"]);
  spawned("/w/v2 proj", [
    ["done", "ses_1", ""],
    ["waiting", "ses_1", "Allow bash?"],
    ["error", "ses_1", ""],
    ["waiting", "ses_1", "Pick a branch"],
    ["waiting", "", ""],
    ["waiting", "ses_1", "Edit main.go?"],
  ]);
});

test("SPEC-Integrations-001-AC-44 OpenCode 1: done, waiting and error; nothing for a subagent's session", async () => {
  calls.length = 0;
  const hooks = await plugin.server({
    directory: "/w/v1",
    client: {
      session: {
        async get({ path: { id } }) {
          return { data: id === "child" ? { id, parentID: "s1" } : { id } };
        },
      },
    },
  });
  for (const event of [
    { type: "session.idle", properties: { sessionID: "s1" } },
    { type: "permission.asked", properties: { id: "per_1", sessionID: "s1", permission: "bash", patterns: ["make test"] } },
    { type: "question.asked", properties: { id: "q_1", sessionID: "s1", questions: [] } },
    { type: "session.error", properties: { sessionID: "s1", error: { name: "APIError", data: { message: "down" } } } },
    { type: "session.idle", properties: { sessionID: "child" } },
    { type: "message.updated", properties: {} },
  ]) {
    assert.equal(await hooks.event({ event }), undefined);
  }
  await hooks.event(undefined);
  await hooks.event({ event: { type: "session.idle", properties: null } });
  await settle();
  spawned("/w/v1", [
    ["done", "s1", ""],
    ["waiting", "s1", ""],
    ["waiting", "s1", ""],
    ["error", "s1", ""],
    ["done", "", ""],
  ]);
});

test("SPEC-Integrations-001-AC-44 a host that fails costs nothing", async () => {
  calls.length = 0;
  const stop = plugin.setup({});
  await settle();
  stop();
  const hooks = await plugin.server({});
  await hooks.event({ event: { type: "session.idle", properties: { sessionID: "s2" } } });
  await settle();
  spawned("", [["done", "s2", ""]]);
});

test("SPEC-Integrations-001-AC-57 OpenCode 2: busy and every tool call report running; idle, retry and a subagent's don't", async () => {
  calls.length = 0;
  const events = [
    { id: "st_1", type: "session.status", data: { sessionID: "ses_9", status: { type: "busy" } } },
    { id: "st_2", type: "session.status", data: { sessionID: "ses_9", status: { type: "retry", attempt: 1, message: "rate limit", next: 0 } } },
    { id: "st_3", type: "session.status", data: { sessionID: "ses_9", status: { type: "idle" } } },
    { id: "st_4", type: "session.status", data: { sessionID: "sub_9", status: { type: "busy" } } },
    { id: "st_5", type: "session.status", data: { sessionID: "ses_9" } },
  ];
  let hook;
  let unhooked = false;
  let lookups = 0;
  const stop = plugin.setup({
    location: { directory: "/w/v2" },
    event: {
      async *subscribe({ signal, types }) {
        for (const e of events) {
          if (!signal.aborted && types.includes(e.type)) {
            yield e;
          }
        }
      },
    },
    tool: {
      hook(name, fn) {
        assert.equal(name, "execute.before");
        hook = fn;
        return () => {
          unhooked = true;
        };
      },
    },
    session: {
      async get({ sessionID }) {
        lookups++;
        return sessionID === "sub_9" ? { id: sessionID, parentID: "ses_9" } : { id: sessionID };
      },
    },
  });
  await settle();
  assert.equal(typeof hook, "function");
  const event = { tool: "bash", sessionID: "ses_9", agent: "build", messageID: "msg_1", id: "call_1", input: { command: "ls" } };
  const before = Date.now();
  assert.equal(hook(event), undefined);
  assert.ok(Date.now() - before < 100, "the hook returns at once");
  hook({ ...event, id: "call_2" });
  hook({ ...event, id: "call_3", sessionID: "sub_9" });
  await settle();
  stop();
  assert.equal(unhooked, true);
  assert.ok(lookups <= 2, `each session is looked up once, not ${lookups} times`);
  spawned("/w/v2", [
    ["running", "ses_9", ""],
    ["running", "ses_9", ""],
    ["running", "ses_9", ""],
  ]);
});

test("SPEC-Integrations-001-AC-57 OpenCode 1: busy and tool.execute.before report running; the hook leaves the call alone", async () => {
  calls.length = 0;
  const hooks = await plugin.server({
    directory: "/w/v1",
    client: {
      session: {
        async get({ path: { id } }) {
          return { data: id === "kid" ? { id, parentID: "s7" } : { id } };
        },
      },
    },
  });
  for (const event of [
    { type: "session.status", properties: { sessionID: "s7", status: { type: "busy" } } },
    { type: "session.status", properties: { sessionID: "s7", status: { type: "idle" } } },
    { type: "session.status", properties: { sessionID: "s7", status: { type: "retry", attempt: 2, message: "", next: 0 } } },
    { type: "session.status", properties: { sessionID: "kid", status: { type: "busy" } } },
  ]) {
    await hooks.event({ event });
  }
  const output = { args: { command: "ls" } };
  const before = Date.now();
  assert.equal(await hooks["tool.execute.before"]({ tool: "bash", sessionID: "s7", callID: "c1" }, output), undefined);
  assert.ok(Date.now() - before < 100, "the hook returns at once");
  assert.deepEqual(output, { args: { command: "ls" } });
  await hooks["tool.execute.before"]({ tool: "bash", sessionID: "kid", callID: "c2" }, output);
  await hooks["tool.execute.before"](undefined, output);
  await settle();
  spawned("/w/v1", [
    ["running", "s7", ""],
    ["running", "s7", ""],
    ["running", "", ""],
  ]);
});
