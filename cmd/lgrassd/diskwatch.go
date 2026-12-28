// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/faizalv/lemongrass/internal/agent"
	"github.com/faizalv/lemongrass/internal/diskwatch"
	"github.com/faizalv/lemongrass/internal/project"
	"github.com/faizalv/lemongrass/internal/session"
	"github.com/faizalv/lemongrass/internal/threadsvc"
	"github.com/faizalv/lemongrass/internal/workgroup"
)

func startDiskWatch(svc *agent.Service) {
	logf := func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, "lgrassd agent: "+format+"\n", args...)
	}
	limits := diskwatch.DefaultLimits
	w := diskwatch.New(diskwatch.NewReader(), limits, func(e diskwatch.Event) {
		logf("disk watch: %s %s %s wrote %d bytes, program %q, command %q", e.Type, e.Kind, e.Group, e.Bytes, e.Program, e.Command)
		reportDiskWrites(e, limits, logf)
	}, logf)
	if err := w.LoadAllowances(diskwatch.AllowancesPath(), time.Now()); err != nil {
		logf("disk watch: loading allowances: %v", err)
	}
	svc.DiskAllow = func(group string) (time.Time, bool, error) {
		until, ok := w.Allow(group, time.Now())
		return until, ok, nil
	}
	svc.DiskStop = func(group string) (string, error) {
		result, err := w.StopNow(group, time.Now())
		return string(result), err
	}
	go w.Run(context.Background())
}

// The human is always told through the app. A tab is told only about a command an agent ran.
func reportDiskWrites(e diskwatch.Event, limits diskwatch.Limits, logf func(string, ...any)) {
	path := e.Project
	if e.Kind == diskwatch.KindAgent && e.Type != diskwatch.EventDay {
		if err := tellDiskWrites(e, limits); err != nil {
			logf("disk watch: telling the tab: %v", err)
		}
	}
	// The agent can still act on a warning alone, so the human hears only of what went further.
	if e.Type == diskwatch.EventWarn {
		return
	}
	notice := workgroup.DiskNotice{Type: e.Type, Kind: e.Kind, Group: e.Group, Program: e.Program, Command: e.Command,
		Bytes: e.Bytes, Minutes: e.Minutes}
	if err := workgroup.DiskWrites(workgroup.AppSocketPath(), e.Tab, path, notice); err != nil {
		logf("disk watch: telling the app: %v", err)
	}
}

func tellDiskWrites(e diskwatch.Event, limits diskwatch.Limits) error {
	store, err := session.Open(session.DBPath(), "")
	if err != nil {
		return err
	}
	defer store.Close()
	projectID := ""
	if e.Project != "" {
		if p, err := project.Resolve(e.Project); err == nil {
			projectID = p.ID
		}
	}
	outcome := map[string]string{diskwatch.EventWarn: session.DiskWarned, diskwatch.EventStop: session.DiskStopped,
		diskwatch.EventOver: session.DiskEnded}[e.Type]
	told, err := store.InsertDiskWrites(e.Tab, projectID, session.DiskWrites{Outcome: outcome, Bytes: e.Bytes,
		Minutes: e.Minutes, StopAt: limits.Stop, Command: e.Command, Program: e.Program, File: e.File, Again: e.Again}, time.Now())
	if err != nil || told == "" {
		return err
	}
	return threadsvc.Wake(threadsvc.SocketPath())
}
