// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package session

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// SourceDisk rows tell a tab that a command it ran wrote more to disk than a limit allows.
const SourceDisk = "disk"

// Only a tab used this recently is told about a command whose own tab is closed.
const diskNoticeWindow = 12 * time.Hour

// DiskWrites is a disk row's ref.
type DiskWrites struct {
	// Outcome is warned, stopped, or ended when nothing was left to stop.
	Outcome string `json:"outcome"`
	Bytes   uint64 `json:"bytes"`
	Minutes int    `json:"minutes"`
	// StopAt is the limit at which a command is stopped.
	StopAt  uint64 `json:"stopAt"`
	Command string `json:"command,omitempty"`
	Program string `json:"program,omitempty"`
	File    string `json:"file,omitempty"`
	// Again is a command stopped because the tab was already over its limit.
	Again bool `json:"again,omitempty"`
	// Closed is set when the tab that ran the command is gone, so another tab of the project reads this.
	Closed bool `json:"closed,omitempty"`
}

const (
	DiskWarned  = "warned"
	DiskStopped = "stopped"
	DiskEnded   = "ended"
)

// InsertDiskWrites queues a disk row for tabID, or for the project's most recently active agent tab when tabID is
// closed. projectID is used only then. It returns the tab told, empty when there is none.
func (s *Store) InsertDiskWrites(tabID, projectID string, writes DiskWrites, at time.Time) (string, error) {
	target := tabID
	var known string
	err := s.db.QueryRow(`SELECT project_id FROM lg_tabs WHERE tab_id = ? ORDER BY updated_at DESC LIMIT 1`, tabID).Scan(&known)
	switch {
	case err == nil:
		projectID = known
	case !errors.Is(err, sql.ErrNoRows):
		return "", err
	case projectID == "":
		return "", nil
	default:
		cutoff := at.Add(-diskNoticeWindow).UTC().Format(time.RFC3339Nano)
		err := s.db.QueryRow(`
			SELECT t.tab_id FROM lg_tabs t JOIN lg_tab_state st ON st.tab_id = t.tab_id
			WHERE t.project_id = ? AND t.vendor IN ('claude', 'codex', 'agy') AND st.last_active_at > ?
			ORDER BY st.last_active_at DESC LIMIT 1
		`, projectID, cutoff).Scan(&target)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		writes.Closed = true
	}
	ref, err := json.Marshal(writes)
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(`
		INSERT INTO lg_notifications (project_id, source, ref, target_tab_id, kind, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, projectID, SourceDisk, string(ref), target, KindYou, now())
	if err != nil {
		return "", err
	}
	return target, nil
}

func gigabytes(n uint64) string {
	if n >= 10_000_000_000 {
		return fmt.Sprintf("%d GB", n/1_000_000_000)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// The command, program and file are what the tab itself ran, already cleaned to one line and cut short by the watch.
func formatDiskWrites(ref string) string {
	var d DiskWrites
	if err := json.Unmarshal([]byte(ref), &d); err != nil {
		return Prefix + " a command you ran wrote a lot to disk. Reduce what it writes before you run it again."
	}
	what := "a command you ran"
	if d.Closed {
		what = "a command from a closed tab of this project"
	}
	if d.Command != "" {
		what += fmt.Sprintf(" (%s)", d.Command)
	}
	wrote := fmt.Sprintf("%s to disk within %d minutes", gigabytes(d.Bytes), d.Minutes)
	if d.Program != "" {
		wrote += ", most of it by " + d.Program
	}
	if d.File != "" {
		wrote += ", into " + d.File
	}
	var b strings.Builder
	b.WriteString(Prefix + " ")
	switch d.Outcome {
	case DiskStopped:
		fmt.Fprintf(&b, "lemongrass stopped %s and everything it started, to protect the drive. This tab wrote %s.", what, wrote)
		if d.Again {
			b.WriteString(" The tab was already over its limit.")
		}
	case DiskEnded:
		// With no command, the writes came from the agent's own process, which lemongrass never stops.
		if d.Command == "" && !d.Closed {
			fmt.Fprintf(&b, "this tab wrote %s, over the limit that protects the drive. No command of yours is behind it, so nothing was stopped. Tell the human.", wrote)
			return b.String()
		}
		fmt.Fprintf(&b, "%s has ended. This tab wrote %s, over the limit that protects the drive.", what, wrote)
	default:
		fmt.Fprintf(&b, "%s writes a lot. This tab wrote %s. At %s lemongrass stops the command. Reduce what it writes now, or stop it yourself.", what, wrote, gigabytes(d.StopAt))
		return b.String()
	}
	b.WriteString(" Running it again as it is will be stopped too. Tell the human what it was writing, and change it to write less before you run it again.")
	return b.String()
}
