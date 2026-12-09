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

test("SPEC-Integrations-001-AC-45 Amp: agent.end done and error alert, cancelled doesn't; the handler returns nothing", () => {
  const handlers = {};
  plugin({
    on(name, handler) {
      handlers[name] = handler;
    },
  });
  assert.deepEqual(Object.keys(handlers), ["agent.end"]);
  for (const status of ["done", "error", "cancelled"]) {
    const result = handlers["agent.end"]({ thread: { id: "T-1" }, message: "ok", id: "m-1", status, messages: [] }, {});
    assert.equal(result, undefined);
  }
  assert.equal(handlers["agent.end"](undefined, {}), undefined);
  assert.deepEqual(
    calls.map((c) => [c.file, ...c.args]),
    [
      [exe, "notify", "--agent", "amp", "--event", "done", JSON.stringify({ session: "T-1", message: "" })],
      [exe, "notify", "--agent", "amp", "--event", "error", JSON.stringify({ session: "T-1", message: "" })],
      [exe, "notify", "--agent", "amp", "--event", "done", JSON.stringify({ session: "", message: "" })],
    ],
  );
  for (const c of calls) {
    assert.deepEqual(c.options, { detached: true, stdio: "ignore" });
    assert.equal(c.child.unrefed, true);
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
