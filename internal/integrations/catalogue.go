// SPDX-License-Identifier: MIT

package integrations

import "github.com/astro05/AgentBell/internal/setup"

// All returns every Integration in catalogue order: the order of status, of the picker and of
// --all.
func All() []setup.Integration {
	return []setup.Integration{
		claudeCode{},
		codex{},
		geminiCLI{},
		antigravityCLI{},
		copilotCLI{},
		opencode{},
		grokBuild{},
		qwenCode{},
		kimiCode{},
		auggie{},
		devin{},
		kiro{},
		vibe{},
		aider{},
		cline{},
		amp{},
		rooCode,
		zed,
	}
}
