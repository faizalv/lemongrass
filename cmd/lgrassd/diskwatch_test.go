// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/faizalv/lemongrass/internal/diskwatch"
	"github.com/faizalv/lemongrass/internal/ipc"
	"github.com/faizalv/lemongrass/internal/session"
	"github.com/faizalv/lemongrass/internal/testenv"
	"github.com/faizalv/lemongrass/internal/workgroup"
)

// A stand-in for the app's socket that passes on each request it receives.
func listenAsApp(t *testing.T) <-chan workgroup.Request {
	t.Helper()
	l, err := ipc.Listen(workgroup.AppSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got := make(chan workgroup.Request, 4)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			var req workgroup.Request
			if json.NewDecoder(conn).Decode(&req) == nil {
				got <- req
			}
			json.NewEncoder(conn).Encode(workgroup.Response{OK: true})
			conn.Close()
		}
	}()
	return got
}

func TestDiskWritesReachTheTabAndTheHuman(t *testing.T) {
	testenv.Home(t)
	store, err := session.Open(session.DBPath(), "proj")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const tab = "aaaaaaaa-1111-4111-8111-111111111111"
	store.RegisterTab(tab, "claude")
	app := listenAsApp(t)
	event := diskwatch.Event{Type: diskwatch.EventWarn, Kind: diskwatch.KindAgent, Group: tab, Tab: tab, Bytes: 11e9,
		Minutes: 10, Command: "make bench", Program: "engine"}
	text := func() string {
		pending, err := store.SurfaceableForTab(tab)
		if err != nil {
			t.Fatal(err)
		}
		return store.NotificationText(pending)
	}

	reportDiskWrites(event, diskwatch.DefaultLimits, t.Logf)
	if got := text(); !strings.Contains(got, "(make bench) writes a lot") || !strings.Contains(got, "At 30 GB") {
		t.Errorf("warning = %q", got)
	}
	if len(app) != 0 {
		t.Error("a warning reached the human, which only the agent can act on")
	}

	event.Type, event.Bytes = diskwatch.EventStop, 31e9
	reportDiskWrites(event, diskwatch.DefaultLimits, t.Logf)
	if got := text(); !strings.Contains(got, "lemongrass stopped a command you ran (make bench)") {
		t.Errorf("stop = %q", got)
	}
	req := <-app
	if req.Op != "disk_writes" || req.TabID != tab || req.Disk == nil || req.Disk.Type != "stop" || req.Disk.Group != tab || req.Disk.Bytes != 31e9 {
		t.Errorf("app request = %+v, disk %+v", req, req.Disk)
	}

	outside := diskwatch.Event{Type: diskwatch.EventOver, Kind: diskwatch.KindOutside, Group: "6-6", Program: "gimp", Bytes: 40e9}
	before := text()
	reportDiskWrites(outside, diskwatch.DefaultLimits, t.Logf)
	if req := <-app; req.Disk == nil || req.Disk.Kind != "outside" || req.Disk.Program != "gimp" {
		t.Errorf("app request = %+v", req)
	}
	if text() != before {
		t.Error("a program outside lemongrass was reported to a tab")
	}
}
