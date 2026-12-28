// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Package diskwatch counts what each tab's processes write to disk, warns at one limit and stops the agent's command
// at a higher one. The engine is the same on every system; a small reader per system lists the processes.
package diskwatch

import "time"

// Key names one process for good, since a pid alone is reused.
type Key struct {
	PID   int
	Start uint64
}

// Proc is one process of the current user as a reader sees it.
type Proc struct {
	Key
	PPID    int
	Name    string
	Written uint64
	// Counted is false when the counter could not be read, such as a process that is just exiting.
	Counted bool
}

// Env is what a process's own environment says about where it was started.
type Env struct {
	Tab     string
	Shell   bool
	Project string
}

// Reader is what the engine needs from the operating system.
type Reader interface {
	// List returns the current user's processes. One that vanishes while it is read is left out.
	List() ([]Proc, error)
	Env(pid int) Env
	Args(pid int) []string
	// OpenFile is the largest disk file the process holds open for writing, empty when none can be seen. A file the
	// starter also holds is left out, since a command may inherit the app's own files without ever writing to them.
	OpenFile(pid, starter int) string
	// CollectsChildren is true when a finished child's count moves to the parent that collects it.
	CollectsChildren() bool
	// Every is how often to look. A reader that loses a finished child's count looks more often.
	Every() time.Duration
	Freeze(pid int) error
	Kill(pid int) error
}

const (
	tabEnv     = "LGRASS_TAB_ID"
	shellEnv   = "LGRASS_SHELL_TAB"
	projectEnv = "LGRASS_PROJECT_DIR"
)

func envOf(lookup func(name string) string) Env {
	return Env{Tab: lookup(tabEnv), Shell: lookup(shellEnv) == "1", Project: lookup(projectEnv)}
}

func envFromList(vars []string) Env {
	return envOf(func(name string) string {
		for _, v := range vars {
			if len(v) > len(name) && v[len(name)] == '=' && v[:len(name)] == name {
				return v[len(name)+1:]
			}
		}
		return ""
	})
}
