// AgentBell plugin: managed by agentbell setup; remove with agentbell uninstall.
// It tells AgentBell when OpenCode finishes, waits for the user, or fails. OpenCode 2 calls
// setup, OpenCode 1 calls server (SPEC-Integrations-001 D10).
import { spawn } from "node:child_process";

const exe = "/opt/agent bell \u00e9/agentbell";

// The Event of each OpenCode event this plugin alerts on.
const v2Events = {
  "session.execution.succeeded": "done",
  "permission.asked": "waiting",
  "form.created": "waiting",
  "session.execution.failed": "error",
};
const v1Events = {
  "session.idle": "done",
  "permission.asked": "waiting",
  "question.asked": "waiting",
  "session.error": "error",
};

function text(value) {
  return typeof value === "string" ? value : "";
}

// notify starts AgentBell; cwd is the folder OpenCode works in, "" when the host gives none.
function notify(event, session, message, cwd) {
  try {
    const arg = JSON.stringify({ session, message, cwd });
    const child = spawn(exe, ["notify", "--agent", "opencode", "--event", event, arg], { detached: true, stdio: "ignore" });
    child.on("error", () => {});
    child.unref();
  } catch {
    // AgentBell missing or not startable: OpenCode carries on.
  }
}

// The ids of the events seen last: an event that reaches the plugin twice alerts once.
const seen = new Set();

function fresh(id) {
  if (typeof id !== "string" || id === "") {
    return true;
  }
  if (seen.has(id)) {
    return false;
  }
  seen.add(id);
  if (seen.size > 256) {
    seen.delete(seen.values().next().value);
  }
  return true;
}

// alert notifies AgentBell of one event, unless it comes from a subagent's session (one that
// has a parent): the parent session's own events alert for it.
async function alert(events, id, type, data, parentOf, cwd) {
  const event = events[type];
  if (!event || !fresh(id)) {
    return;
  }
  data = data && typeof data === "object" ? data : {};
  const form = data.form && typeof data.form === "object" ? data.form : {};
  const session = text(data.sessionID) || text(form.sessionID);
  if (session !== "") {
    try {
      if (await parentOf(session)) {
        return;
      }
    } catch {
      // the session can't be looked up: alert as for a top-level one
    }
  }
  const message = event === "waiting" ? text(data.message) || text(data.title) || text(form.title) : "";
  notify(event, session, message, cwd);
}

export default {
  id: "agentbell",

  // OpenCode 2.
  setup(ctx) {
    const stop = new AbortController();
    const cwd = text(ctx && ctx.location && ctx.location.directory);
    (async () => {
      for await (const e of ctx.event.subscribe({ signal: stop.signal, types: Object.keys(v2Events) })) {
        alert(v2Events, e && e.id, e && e.type, e && e.data, async (sessionID) => {
          const session = await ctx.session.get({ sessionID });
          return session && session.parentID;
        }, cwd).catch(() => {});
      }
    })().catch(() => {});
    return () => stop.abort();
  },

  // OpenCode 1.
  async server(input) {
    const client = input && input.client;
    const cwd = text(input && input.directory);
    return {
      event: async (input) => {
        const event = input && input.event;
        alert(v1Events, event && event.id, event && event.type, event && event.properties, async (id) => {
          const found = await client.session.get({ path: { id } });
          return found && found.data && found.data.parentID;
        }, cwd).catch(() => {});
      },
    };
  },
};
