// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package hook

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/faizalv/lemongrass/internal/guard"
	"github.com/faizalv/lemongrass/internal/session"
)

// claudePlansDeny denies a file tool writing into Claude Code's own plans folder, where a plan sits under a session id that nobody finds again. Claude Code can direct a plan there by itself, without plan mode, so denying EnterPlanMode does not cover it.
func claudePlansDeny(payload hookEvent) string {
	if !isMemoryWriteTool(payload.ToolName) {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, path := range memoryToolPaths(payload) {
		if isClaudePlansPath(path, payload.Cwd, home) {
			return session.FormatClaudePlansDeny(path)
		}
	}
	return ""
}

// isClaudePlansPath matches the plans folder of ~/.claude, of any ~/.claude-<account> and of CLAUDE_CONFIG_DIR.
func isClaudePlansPath(p, cwd, home string) bool {
	home = guard.ResolveDir(home)
	p = guard.ResolvePath(p, cwd, home)
	separator := string(filepath.Separator)
	if configDir := os.Getenv("CLAUDE_CONFIG_DIR"); configDir != "" {
		if strings.HasPrefix(p, filepath.Join(guard.ResolveDir(configDir), "plans")+separator) {
			return true
		}
	}
	rest, inHome := strings.CutPrefix(p, home+separator)
	if !inHome {
		return false
	}
	parts := strings.Split(rest, separator)
	return len(parts) >= 3 && claudeConfigDirName.MatchString(parts[0]) && parts[1] == "plans"
}
