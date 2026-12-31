// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package agentusage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeSettings(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeCompactAt(t *testing.T) {
	const model = "claude-opus-5-5[1m]"
	cases := []struct {
		name    string
		env     map[string]string
		user    string
		project string
		local   string
		window  int64
		want    int64
	}{
		{name: "default on a 1M model", window: 1_000_000, want: 367_000},
		{name: "default on a 200K model compacts at its window", window: 200_000, want: 167_000},
		{name: "managed by lemongrass", env: map[string]string{CompactionEnv: CompactionManaged}, window: 1_000_000},
		{name: "turned off by variable", env: map[string]string{"DISABLE_AUTO_COMPACT": "1"}, window: 1_000_000},
		{name: "turned off in settings", user: `{"autoCompactEnabled": false}`, window: 1_000_000},
		{name: "user window", user: `{"autoCompactWindow": 1000000}`, window: 1_000_000, want: 967_000},
		{name: "model window from /autocompact", user: `{"autoCompactWindow": 500000, "modelSettings": {"claude-opus-5-5": {"autoCompactWindow": 700000}}}`, window: 1_000_000, want: 667_000},
		{name: "another model's window is ignored", user: `{"modelSettings": {"claude-sonnet-5-5": {"autoCompactWindow": 700000}}}`, window: 1_000_000, want: 367_000},
		{name: "local replaces project and user", user: `{"autoCompactWindow": 500000}`, project: `{"autoCompactWindow": 600000}`, local: `{"autoCompactWindow": "800k"}`, window: 1_000_000, want: 767_000},
		{name: "project re-enables what user turned off", user: `{"autoCompactEnabled": false}`, project: `{"autoCompactEnabled": true}`, window: 1_000_000, want: 367_000},
		{name: "variable outranks settings", env: map[string]string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "600k"}, user: `{"autoCompactWindow": 1000000}`, window: 1_000_000, want: 567_000},
		{name: "capped at the model window", user: `{"autoCompactWindow": 1000000}`, window: 200_000, want: 167_000},
		{name: "unreadable settings fall back to the default", user: `{not json`, window: 1_000_000, want: 367_000},
		{name: "unknown window", window: 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearCompactionEnv(t)
			home, project := t.TempDir(), t.TempDir()
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			if c.user != "" {
				writeSettings(t, filepath.Join(home, ".claude", "settings.json"), c.user)
			}
			if c.project != "" {
				writeSettings(t, filepath.Join(project, ".claude", "settings.json"), c.project)
			}
			if c.local != "" {
				writeSettings(t, filepath.Join(project, ".claude", "settings.local.json"), c.local)
			}
			if got := claudeCompactAt(home, project, model, c.window); got != c.want {
				t.Errorf("claudeCompactAt = %d, want %d", got, c.want)
			}
		})
	}
}

func TestClaudeCompactAtReadsTheAccountConfigDir(t *testing.T) {
	clearCompactionEnv(t)
	home, account := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", account)
	writeSettings(t, filepath.Join(account, "settings.json"), `{"autoCompactWindow": 1000000}`)
	if got := claudeCompactAt(home, "", "claude-opus-5-5", 1_000_000); got != 967_000 {
		t.Errorf("claudeCompactAt = %d, want 967000", got)
	}
}

func TestAgyCompactAt(t *testing.T) {
	cases := []struct {
		name   string
		env    map[string]string
		window int64
		want   int64
	}{
		{name: "default on a 1M window", window: 1_048_576, want: 512_000},
		{name: "default capped at smaller window", window: 200_000, want: 200_000},
		{name: "managed by lemongrass", env: map[string]string{CompactionEnv: CompactionManaged, agyCompactOverrideEnv: "80%"}, window: 1_048_576},
		{name: "user percentage override", env: map[string]string{agyCompactOverrideEnv: "80%"}, window: 1_048_576, want: 838_860},
		{name: "user percentage above 100 clamps to window", env: map[string]string{agyCompactOverrideEnv: "120%"}, window: 1_048_576, want: 1_048_576},
		{name: "user exact token override", env: map[string]string{agyCompactOverrideEnv: "700000"}, window: 1_048_576, want: 700_000},
		{name: "user K shorthand override", env: map[string]string{agyCompactOverrideEnv: "800K"}, window: 1_048_576, want: 800_000},
		{name: "user M shorthand override", env: map[string]string{agyCompactOverrideEnv: "0.5M"}, window: 1_048_576, want: 500_000},
		{name: "user override capped at model window", env: map[string]string{agyCompactOverrideEnv: "2M"}, window: 1_048_576, want: 1_048_576},
		{name: "invalid override falls back to default", env: map[string]string{agyCompactOverrideEnv: "bogus"}, window: 1_048_576, want: 512_000},
		{name: "NaN override falls back to default", env: map[string]string{agyCompactOverrideEnv: "NaN"}, window: 1_048_576, want: 512_000},
		{name: "unknown window", window: 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearCompactionEnv(t)
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			if got := agyCompactAt(c.window); got != c.want {
				t.Errorf("agyCompactAt(%d) = %d, want %d", c.window, got, c.want)
			}
		})
	}
}

func TestRecordContextCarriesCompactionPoint(t *testing.T) {
	clearCompactionEnv(t)
	home := t.TempDir()
	if err := RecordAgyContext(home, tabA, contextPayload(2, 0, 1000), time.Unix(1793170000, 0)); err != nil {
		t.Fatal(err)
	}
	got, _ := ReadContexts(home)
	if got[tabA].CompactAt != agyDefaultCompactAt {
		t.Errorf("agy compact_at = %d, want %d", got[tabA].CompactAt, agyDefaultCompactAt)
	}
	t.Setenv(CompactionEnv, CompactionManaged)
	if err := RecordAgyContext(home, tabA, contextPayload(4, 0, 1000), time.Unix(1793170000, 0)); err != nil {
		t.Fatal(err)
	}
	got, _ = ReadContexts(home)
	if got[tabA].CompactAt != 0 {
		t.Errorf("managed agy compact_at = %d, want 0", got[tabA].CompactAt)
	}
	if err := RecordContext(home, tabA, contextPayload(5, 0, 1000), time.Unix(1793170000, 0)); err != nil {
		t.Fatal(err)
	}
	got, _ = ReadContexts(home)
	if got[tabA].CompactAt != 0 {
		t.Errorf("managed Claude compact_at = %d, want 0", got[tabA].CompactAt)
	}
}
