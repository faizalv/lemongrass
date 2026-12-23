// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package hook

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudePlansWritesAreDeniedInABibliothekProject(t *testing.T) {
	store, _ := storeWithGroup(t, nil)
	home := t.TempDir()
	configDir := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	biblioDir := projectWithBiblio(t)
	plainDir := t.TempDir()
	draft := filepath.Join("plans", "session-drafts", "plan-for-review.md")

	cases := []struct {
		name    string
		project string
		tool    string
		path    string
		denied  bool
	}{
		{"default config dir", biblioDir, "Write", filepath.Join(home, ".claude", draft), true},
		{"account config dir", biblioDir, "Edit", filepath.Join(home, ".claude-work", draft), true},
		{"moved config dir", biblioDir, "Write", filepath.Join(configDir, draft), true},
		{"read", biblioDir, "Read", filepath.Join(home, ".claude", draft), false},
		{"plain project", plainDir, "Write", filepath.Join(home, ".claude", draft), false},
		{"a project's own plans folder", biblioDir, "Write", filepath.Join(biblioDir, draft), false},
	}
	for _, c := range cases {
		event := preTool(gateTabOutside, c.tool, map[string]string{"file_path": c.path, "content": "plan"})
		event.Cwd = c.project
		result := hookPreToolUse(store, event, c.project)
		denied := strings.Contains(result.PermissionDecisionReason, "Claude Code's own plans folder")
		if denied != c.denied {
			t.Errorf("%s: denied = %v, want %v: %+v", c.name, denied, c.denied, result)
		}
	}
}
