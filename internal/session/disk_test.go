// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package session

import (
	"strings"
	"testing"
	"time"
)

var stoppedBench = DiskWrites{Outcome: DiskStopped, Bytes: 31_400_000_000, Minutes: 10, StopAt: 30_000_000_000,
	Command: "cargo bench", Program: "engine", File: "/p/target/run.db"}

func TestDiskRowWakesAnIdleTabAndReachesAWorkingOneAsContext(t *testing.T) {
	store := openTestStore(t)
	store.RegisterTab(tabA, "claude")
	store.RegisterTab(tabB, "codex")
	store.SetActiveTabState(tabA, StateIdle)
	store.SetActiveTabState(tabB, StateWorking)
	for _, tab := range []string{tabA, tabB} {
		if told, err := store.InsertDiskWrites(tab, "", stoppedBench, time.Now()); told != tab || err != nil {
			t.Fatalf("InsertDiskWrites = %q, %v", told, err)
		}
	}
	if tabs, _ := store.PendingTabs(); len(tabs) != 1 || tabs[0] != tabA {
		t.Errorf("tabs to wake = %v, want only the idle one", tabs)
	}
	pending, err := store.SurfaceableAtTool(tabB)
	if err != nil || len(pending.Events) != 1 {
		t.Fatalf("working tab's context = %+v, %v", pending, err)
	}
	want := "[lg] lemongrass stopped a command you ran (cargo bench) and everything it started, to protect the drive. This tab wrote 31 GB to disk within 10 minutes, most of it by engine, into /p/target/run.db. Running it again as it is will be stopped too. Tell the human what it was writing, and change it to write less before you run it again."
	if got := store.NotificationText(pending); got != want {
		t.Errorf("text = %q\nwant   %q", got, want)
	}
}

func TestDiskRowOfAClosedTabGoesToTheMostRecentTabOfItsProject(t *testing.T) {
	store := openTestStore(t)
	for tab, vendor := range map[string]string{tabA: "claude", tabCodex: "codex", tabCursor: "cursor", tabStale: "claude"} {
		store.RegisterTab(tab, vendor)
	}
	setTabActiveAge(t, store, tabA, time.Hour)
	setTabActiveAge(t, store, tabCodex, time.Minute)
	setTabActiveAge(t, store, tabCursor, time.Second)
	setTabActiveAge(t, store, tabStale, 13*time.Hour)
	told, err := store.InsertDiskWrites("gone", testProjectID, stoppedBench, time.Now())
	if err != nil || told != tabCodex {
		t.Fatalf("told %q, %v, want the codex tab", told, err)
	}
	pending, _ := store.SurfaceableForTab(tabCodex)
	if text := store.NotificationText(pending); !strings.Contains(text, "a command from a closed tab of this project (cargo bench)") {
		t.Errorf("text = %q", text)
	}
	if told, err := store.InsertDiskWrites("gone", "empty-project", stoppedBench, time.Now()); told != "" || err != nil {
		t.Errorf("told %q, %v, want nobody in a project with no tabs", told, err)
	}
	if told, err := store.InsertDiskWrites("gone", "", stoppedBench, time.Now()); told != "" || err != nil {
		t.Errorf("told %q, %v, want nobody without a project", told, err)
	}
}

func TestDiskWarningNamesTheStopLimit(t *testing.T) {
	text := formatDiskWrites(`{"outcome":"warned","bytes":10200000000,"minutes":10,"stopAt":30000000000,"command":"make"}`)
	want := "[lg] a command you ran (make) writes a lot. This tab wrote 10 GB to disk within 10 minutes. At 30 GB lemongrass stops the command. Reduce what it writes now, or stop it yourself."
	if text != want {
		t.Errorf("text = %q\nwant   %q", text, want)
	}
}
