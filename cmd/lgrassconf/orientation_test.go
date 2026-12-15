// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/faizalv/lemongrass/internal/how"
)

var installedOrientations = []string{"tab.md", "thinker.md", "codex-tab.md", "codex-thinker.md", "agy-tab.md", "agy-thinker.md"}

// embeddedOrientation is the expected installed text for an installed name, codex- prefixed for Codex and agy- for Antigravity.
func embeddedOrientation(t *testing.T, name string) string {
	t.Helper()
	vendor, source := "claude", name
	for _, v := range []string{"codex", "agy"} {
		if rest, ok := strings.CutPrefix(name, v+"-"); ok {
			vendor, source = v, rest
		}
	}
	data, err := orientationFS.ReadFile("orientation/" + source)
	if err != nil {
		t.Fatal(err)
	}
	return string(installedOrientation(data, vendor))
}

func TestOrientationCarriesTheConvention(t *testing.T) {
	k, _ := fakeHome(t)
	if err := k.reconcile(); err != nil {
		t.Fatal(err)
	}
	for _, name := range installedOrientations {
		data, err := os.ReadFile(filepath.Join(k.orientationDir(), name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if !strings.Contains(text, "# The biblio convention") || !strings.Contains(text, "## The folders") {
			t.Errorf("%s does not carry the biblio convention", name)
		}
		if !strings.Contains(text, "`biblio/mailbox/`") || !strings.Contains(text, "both you and the human write in it") {
			t.Errorf("%s misses mailbox or human terminology in the biblio convention", name)
		}
		if strings.Contains(text, "MANDATORY: invoke bibliothek") || strings.Contains(text, "name: bibliothek") {
			t.Errorf("%s carries the autoload trigger or the skill frontmatter", name)
		}
	}
}

func TestOrientationIsInstalledForTabsAndThinkers(t *testing.T) {
	k, _ := fakeHome(t)
	if err := k.reconcile(); err != nil {
		t.Fatal(err)
	}
	for _, name := range installedOrientations {
		got, err := os.ReadFile(filepath.Join(k.orientationDir(), name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != embeddedOrientation(t, name) {
			t.Errorf("%s differs from its embedded copy", name)
		}
	}
}

func TestOrientationIsAdaptedPerVendor(t *testing.T) {
	k, _ := fakeHome(t)
	if err := k.reconcile(); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(k.orientationDir(), name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, name := range installedOrientations {
		text := read(name)
		orientation, _, _ := strings.Cut(text, conventionHeading)
		if strings.Contains(orientation, "<!--") || strings.Contains(text, "\n\n\n") {
			t.Errorf("%s keeps a vendor marker or a doubled gap", name)
		}
	}
	for _, role := range []string{"tab.md", "thinker.md"} {
		// Only the orientation itself, since the appended convention is the same for every vendor.
		claudeText, _, _ := strings.Cut(read(role), conventionHeading)
		codexText, _, _ := strings.Cut(read("codex-"+role), conventionHeading)
		agyText, _, _ := strings.Cut(read("agy-"+role), conventionHeading)
		for _, harness := range []string{"ToolSearch", "Claude Code's", "memory gate"} {
			if !strings.Contains(claudeText, harness) {
				t.Errorf("%s lost %q", role, harness)
			}
			if strings.Contains(codexText, harness) {
				t.Errorf("codex-%s carries %q", role, harness)
			}
			if strings.Contains(agyText, harness) {
				t.Errorf("agy-%s carries %q", role, harness)
			}
		}
		// A command the model would hand the human goes through lemongrass instead, worded the same for every vendor.
		for vendor, text := range map[string]string{"claude": claudeText, "codex": codexText, "agy": agyText} {
			if !strings.Contains(text, "Whenever a command needs the human to approve or run it") {
				t.Errorf("%s %s lacks the command hand-off rule", vendor, role)
			}
			// The agent's own safety layer can hold a call and reject it unanswered, which no lemongrass gate sees.
			if !strings.Contains(text, "your own agent would hold and reject it on timeout") {
				t.Errorf("%s %s lacks the agent-held call rule", vendor, role)
			}
			if !strings.Contains(text, "Only a Claude, Codex or Antigravity tab can drive it.") {
				t.Errorf("%s %s misses Antigravity in web channel support", vendor, role)
			}
		}
		if role == "tab.md" && strings.Contains(claudeText, "If you were started as a thinker") {
			t.Errorf("tab.md still carries the stray thinker line")
		}
		if role == "thinker.md" {
			for _, tabOnly := range []string{"lgrass how ask request", "offer it to the human in chat"} {
				if strings.Contains(claudeText, tabOnly) {
					t.Errorf("thinker.md still carries tab-only rule %q", tabOnly)
				}
			}
		}
		if !strings.Contains(codexText, "changes to Codex's config, hooks or the lemongrass binaries") {
			t.Errorf("codex-%s does not name Codex's config in the blocked list", role)
		}
		for _, own := range []string{"changes to Antigravity's settings, hooks or the lemongrass binaries", "A GEMINI.md or AGENTS.md file", "running Claude, Codex or Antigravity"} {
			if !strings.Contains(agyText, own) {
				t.Errorf("agy-%s lacks %q", role, own)
			}
		}
		// A mid-turn note reaches Antigravity at its next model call, so its text never promises one at the next tool call.
		for _, other := range []string{"Codex's config", "CLAUDE.md", "at your next tool call"} {
			if strings.Contains(agyText, other) {
				t.Errorf("agy-%s carries %q", role, other)
			}
		}
	}
}

func TestForVendorKeepsOneParagraphGap(t *testing.T) {
	src := "a\n\n<!-- claude -->\nb\n<!-- end -->\n<!-- codex -->\nc\n<!-- end -->\n\n<!-- claude -->\nd\n<!-- end -->\n\ne\n"
	if got := string(forVendor([]byte(src), "claude")); got != "a\n\nb\n\nd\n\ne\n" {
		t.Errorf("claude = %q", got)
	}
	if got := string(forVendor([]byte(src), "codex")); got != "a\n\nc\n\ne\n" {
		t.Errorf("codex = %q", got)
	}
}

func TestForVendorBlockNamesSeveralVendors(t *testing.T) {
	src := "a\n\n<!-- claude -->\nb\n<!-- end -->\n<!-- codex agy -->\nc\n<!-- end -->\n<!-- agy -->\nd\n<!-- end -->\n\ne\n"
	for vendor, want := range map[string]string{"claude": "a\n\nb\n\ne\n", "codex": "a\n\nc\n\ne\n", "agy": "a\n\nc\nd\n\ne\n"} {
		if got := string(forVendor([]byte(src), vendor)); got != want {
			t.Errorf("%s = %q, want %q", vendor, got, want)
		}
	}
}

func TestMatchingOrientationIsNotRewritten(t *testing.T) {
	k, _ := fakeHome(t)
	if err := k.reconcile(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(k.orientationDir(), "tab.md")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := k.reconcile(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(old) {
		t.Error("an unchanged orientation was rewritten")
	}
}

func TestWatcherRestoresEditedOrientation(t *testing.T) {
	k, _ := fakeHome(t)
	w := startWatcher(t, k)

	path := filepath.Join(k.orientationDir(), "thinker.md")
	want := embeddedOrientation(t, "thinker.md")
	restored := func() bool {
		data, err := os.ReadFile(path)
		return err == nil && string(data) == want
	}
	w.waitFor(t, "initial install", restored)
	if err := os.WriteFile(path, []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.waitFor(t, "orientation restored after an edit", restored)
	if err := os.RemoveAll(k.orientationDir()); err != nil {
		t.Fatal(err)
	}
	w.waitFor(t, "orientation restored after deletion", restored)
}

func TestOrientationListsEveryHowDomain(t *testing.T) {
	for _, name := range installedOrientations {
		text := embeddedOrientation(t, name)
		if strings.Contains(text, howDomainsMarker) {
			t.Errorf("%s keeps the domain marker", name)
		}
		for _, d := range how.Domains() {
			if !strings.Contains(text, "- `"+d.Name+"`: "+d.Summary+"\n") {
				t.Errorf("%s does not list domain %s", name, d.Name)
			}
		}
	}
}
