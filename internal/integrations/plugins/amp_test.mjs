// SPDX-License-Identifier: MIT

// The Amp plugin AgentBell writes, in a fake Amp host (SPEC-Integrations-001 AC-45). Run by
// plugins_test.go: AGENTBELL_PLUGIN is the generated plugin, AGENTBELL_EXE the program path it was
// generated for.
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

const printed = [];
for (const name of ["log", "info", "warn", "error", "debug"]) {
  console[name] = (...args) => printed.push(args);
}

const exe = process.env.AGENTBELL_EXE;
const plugin = (await import(pathToFileURL(process.env.AGENTBELL_PLUGIN).href)).default;

// helpers is a fake amp.helpers: filePathFromURI turns a file URI into its path.
const helpers = {
  filePathFromURI(uri) {
    return decodeURIComponent(new URL(String(uri)).pathname);
  },
};

test("SPEC-Integrations-001-AC-45 Amp: agent.end done and error alert, cancelled doesn't; the handler returns nothing", () => {
  calls.length = 0;
  const handlers = {};
  plugin({
    system: { workspaceRoot: "file:///w/amp%20proj" },
    helpers,
    on(name, handler) {
      handlers[name] = handler;
    },
  });
  assert.deepEqual(Object.keys(handlers), ["agent.end", "agent.start", "tool.call"]);
  for (const status of ["done", "error", "cancelled"]) {
    const result = handlers["agent.end"]({ thread: { id: "T-1" }, message: "ok", id: "m-1", status, messages: [] }, {});
    assert.equal(result, undefined);
  }
  assert.equal(handlers["agent.end"](undefined, {}), undefined);
  assert.deepEqual(
    calls.map((c) => [c.file, ...c.args]),
    [
      [exe, "notify", "--agent", "amp", "--event", "done", JSON.stringify({ session: "T-1", message: "", cwd: "/w/amp proj" })],
      [exe, "notify", "--agent", "amp", "--event", "error", JSON.stringify({ session: "T-1", message: "", cwd: "/w/amp proj" })],
      [exe, "notify", "--agent", "amp", "--event", "done", JSON.stringify({ session: "", message: "", cwd: "/w/amp proj" })],
    ],
  );
  for (const c of calls) {
    assert.deepEqual(c.options, { detached: true, stdio: "ignore" });
    assert.equal(c.child.unrefed, true);
  }
  assert.deepEqual(printed, []);
});

test("SPEC-Integrations-001-AC-45 Amp: no workspace, or no helpers, gives an empty cwd", () => {
  for (const host of [
    { system: { workspaceRoot: null }, helpers },
    { system: { workspaceRoot: "file:///w/x" } },
    { system: { workspaceRoot: "file:///w/x" }, helpers: { filePathFromURI() { throw new Error("bad URI"); } } },
  ]) {
    calls.length = 0;
    const handlers = {};
    plugin({ ...host, on(name, handler) { handlers[name] = handler; } });
    handlers["agent.end"]({ thread: { id: "T-2" }, status: "done" }, {});
    assert.deepEqual(calls.map((c) => c.args.at(-1)), [JSON.stringify({ session: "T-2", message: "", cwd: "" })]);
  }
  assert.deepEqual(printed, []);
});

test("SPEC-Integrations-001-AC-45 Amp: an Amp without agent.end doesn't stop the plugin loading", () => {
  assert.doesNotThrow(() =>
    plugin({
      on() {
        throw new Error("unknown event");
      },
    }),
  );
  assert.doesNotThrow(() => plugin({}));
  assert.deepEqual(printed, []);
});

test("SPEC-Integrations-001-AC-57 Amp: agent.start and tool.call report running with the thread; tool.call decides nothing", () => {
  calls.length = 0;
  const handlers = {};
  plugin({ system: { workspaceRoot: "file:///w/amp" }, helpers, on(name, handler) { handlers[name] = handler; } });
  assert.equal(handlers["agent.start"]({ thread: { id: "T-3" }, id: "m-2", message: "go" }, {}), undefined);
  const before = Date.now();
  assert.equal(handlers["tool.call"]({ thread: { id: "T-3" }, tool: "Bash", input: { cmd: "ls" } }, {}), undefined);
  assert.ok(Date.now() - before < 100, "tool.call returns at once");
  const running = JSON.stringify({ session: "T-3", message: "", cwd: "/w/amp" });
  assert.deepEqual(
    calls.map((c) => [c.file, ...c.args]),
    [
      [exe, "notify", "--agent", "amp", "--event", "running", running],
      [exe, "notify", "--agent", "amp", "--event", "running", running],
    ],
  );
  assert.deepEqual(printed, []);
});
