// SPDX-License-Identifier: MIT

package integrations

import "github.com/astro05/AgentBell/internal/setup"

// The values of a Form, shortened for the table below.
const (
	hooks       = setup.FormHooksYes
	unconfirmed = setup.FormUnconfirmed
	none        = setup.FormNone
)

// restartApp is the note of an app that loads its hooks when it starts.
const restartApp = "Restart the app if it was open during setup."

// forms is SPEC-Integrations-001 §3.1 "Forms" (D22): each Agent's Forms besides the terminal, and
// what its vendor documents about hooks there, read on 2026-12-22. It says what the vendors
// write, never what was run: docs/acceptance/apps.md records the runs.
var forms = map[string][]setup.Form{
	claudeCodeID: {
		{Name: "Claude desktop app, Code tab (local session)", Hooks: hooks, Note: restartApp},
		{Name: "VS Code extension (also in Cursor and Windsurf)", Hooks: hooks},
		{Name: "JetBrains plugin", Hooks: hooks, Note: "It runs claude in the IDE's terminal."},
		{Name: "Claude desktop app: Cowork and chat", Hooks: none, Note: "They don't read Claude Code's settings."},
		{Name: "Cloud, SSH and WSL sessions; Claude Code on the web", Hooks: none, Note: "Their hooks run on the other machine, not here."},
	},
	codexID: {
		{Name: "Codex in the ChatGPT desktop app", Hooks: hooks, Note: "Trust the hooks once more in the app: Settings › Hooks."},
		{Name: "IDE extension (VS Code, Cursor, Windsurf)", Hooks: unconfirmed, Note: "OpenAI's docs don't say whether it runs hooks."},
		{Name: "Cloud tasks", Hooks: none, Note: "They run on OpenAI's machines."},
	},
	geminiCLIID: {
		{Name: "IDE companion (VS Code and its forks)", Hooks: hooks, Note: "It is gemini in the IDE's terminal."},
		{Name: "gemini --acp (Zed, JetBrains); Gemini Code Assist agent mode", Hooks: unconfirmed, Note: "Google's docs don't mention hooks there."},
	},
	antigravityCLIID: {
		{Name: "Antigravity App and Antigravity IDE", Hooks: unconfirmed, Note: "Google's docs say they run these hooks; users report that they don't fire. There is no event for a question."},
	},
	copilotCLIID: {
		{Name: "Copilot in VS Code (agent hooks, preview)", Hooks: hooks, Note: "Done and running only."},
		{Name: "GitHub Copilot app", Hooks: unconfirmed, Note: "GitHub's docs disagree on which hooks it runs."},
		{Name: "Copilot in JetBrains and Visual Studio", Hooks: none, Note: "They have no user-level hooks."},
	},
	opencodeID: {
		{Name: "OpenCode Desktop", Hooks: hooks, Note: restartApp},
		{Name: "Zed (ACP)", Hooks: unconfirmed, Note: "OpenCode's docs don't say."},
	},
	grokBuildID: {
		{Name: "Grok Build desktop app (formerly Cursor)", Hooks: hooks, Note: "Done, error and running: the app has no event for a question. Restart it if it was open during setup."},
		{Name: "Cloud agents (web, mobile, background agents)", Hooks: none, Note: "Their hooks run on the cloud machine."},
		{Name: "cursor-agent acp (Zed, JetBrains)", Hooks: none, Note: "It skips the stop hook there."},
	},
	qwenCodeID: {
		{Name: "Qwen Code desktop app; VS Code companion; Zed, JetBrains (ACP)", Hooks: unconfirmed, Note: "Qwen's docs don't say whether they run hooks."},
	},
	kimiCodeID: {
		{Name: "Kimi Code Desktop", Hooks: hooks, Note: restartApp},
		{Name: "VS Code extension; Zed, JetBrains (kimi acp)", Hooks: unconfirmed, Note: "Kimi's docs don't say."},
	},
	auggieID: {
		{Name: "Augment for VS Code and IntelliJ", Hooks: hooks},
		{Name: "auggie --acp", Hooks: unconfirmed, Note: "Augment's docs don't say."},
	},
	devinID: {
		{Name: "Devin Desktop (formerly Windsurf)", Hooks: hooks, Note: restartApp},
		{Name: "devin acp (JetBrains, Zed)", Hooks: unconfirmed, Note: "Devin's docs don't say."},
	},
	kiroID: {
		{Name: "Kiro IDE 1.0.182 or later", Hooks: hooks, Note: "A question is heard from Kiro IDE 1.4.236."},
		{Name: "kiro-cli acp", Hooks: hooks, Note: "In a trusted workspace only."},
	},
	vibeID: {
		{Name: "VS Code extension, vibe-acp (JetBrains, Zed, Xcode), desktop app", Hooks: unconfirmed, Note: "Mistral's docs don't list hooks among what they share."},
	},
	clineID: {
		{Name: "VS Code extension", Hooks: hooks, Note: "Done only."},
		{Name: "JetBrains plugin, cline --acp", Hooks: unconfirmed, Note: "Cline's docs don't say."},
	},
	ampID: {
		{Name: "Amp apps (macOS, Windows, Linux, mobile)", Hooks: none, Note: "The agent runs on Amp's machines, not on this computer; the app has its own notifications."},
	},
}

// Forms of each Integration (setup.FormLister): its rows of the table, in order.

func (claudeCode) Forms() []setup.Form     { return forms[claudeCodeID] }
func (codex) Forms() []setup.Form          { return forms[codexID] }
func (geminiCLI) Forms() []setup.Form      { return forms[geminiCLIID] }
func (antigravityCLI) Forms() []setup.Form { return forms[antigravityCLIID] }
func (copilotCLI) Forms() []setup.Form     { return forms[copilotCLIID] }
func (opencode) Forms() []setup.Form       { return forms[opencodeID] }
func (grokBuild) Forms() []setup.Form      { return forms[grokBuildID] }
func (qwenCode) Forms() []setup.Form       { return forms[qwenCodeID] }
func (kimiCode) Forms() []setup.Form       { return forms[kimiCodeID] }
func (auggie) Forms() []setup.Form         { return forms[auggieID] }
func (devin) Forms() []setup.Form          { return forms[devinID] }
func (kiro) Forms() []setup.Form           { return forms[kiroID] }
func (vibe) Forms() []setup.Form           { return forms[vibeID] }
func (cline) Forms() []setup.Form          { return forms[clineID] }
func (amp) Forms() []setup.Form            { return forms[ampID] }
