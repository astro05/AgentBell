// AgentBell plugin: managed by agentbell setup; remove with agentbell uninstall.
// It tells AgentBell when Amp's agent ends a turn: done, or error (SPEC-Integrations-001 D10).
import { spawn } from "node:child_process";

const exe = "/opt/agent bell \u00e9/agentbell";

// folder is the path of Amp's workspace, or "" when Amp has none (or can't give its path).
function folder(amp) {
  try {
    const root = amp.system && amp.system.workspaceRoot;
    if (root === null || root === undefined) {
      return "";
    }
    const path = amp.helpers.filePathFromURI(root);
    return typeof path === "string" ? path : "";
  } catch {
    return "";
  }
}

// notify starts AgentBell; cwd is Amp's workspace folder, or "".
function notify(event, session, cwd) {
  try {
    const arg = JSON.stringify({ session: typeof session === "string" ? session : "", message: "", cwd });
    const child = spawn(exe, ["notify", "--agent", "amp", "--event", event, arg], { detached: true, stdio: "ignore" });
    child.on("error", () => {});
    child.unref();
  } catch {
    // AgentBell missing or not startable: Amp carries on.
  }
}

export default function (amp) {
  try {
    amp.on("agent.end", (event) => {
      try {
        const status = event && event.status;
        if (status === "cancelled") {
          return; // the user stopped the turn
        }
        notify(status === "error" ? "error" : "done", event && event.thread && event.thread.id, folder(amp));
      } catch {
        // never into Amp
      }
    });
  } catch {
    // an Amp without this event: the plugin does nothing
  }
}
