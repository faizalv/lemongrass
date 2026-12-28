// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package diskwatch

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// Groups are what a limit applies to. An agent tab is known by its tab id. A Shell tab and a program outside
// lemongrass carry no id of their own, so their topmost process names them.
const (
	KindAgent   = "agent"
	KindShell   = "shell"
	KindOutside = "outside"
)

type group struct {
	kind string
	id   string
}

// tracked is what the watch remembers about a process between two looks.
type tracked struct {
	Proc
	last  uint64
	group group
	agent bool
	// job is the topmost process of the command this one belongs to, zero for the agent itself. It is kept once set, so
	// a process whose parent has exited still belongs to the command that started it.
	job   Key
	env   Env
	args  []string
	looks int
}

// A process looked at between its fork and its exec still shows its parent's environment and command line, so both are
// read again on its first looks.
const identityLooks = 3

var agentNames = map[string]bool{"claude": true, "codex": true, "agy": true, "agent": true}

// An agent installed as a script runs under one of these, with the script among its first arguments.
var launchers = map[string]bool{"node": true, "bun": true, "cmd": true, "sh": true, "bash": true}

func programName(arg string) string {
	name := strings.ToLower(arg[strings.LastIndexAny(arg, `/\`)+1:])
	for _, ext := range []string{".exe", ".cmd", ".js", ".mjs"} {
		name = strings.TrimSuffix(name, ext)
	}
	return name
}

func isAgent(args []string) bool {
	if len(args) == 0 {
		return false
	}
	first := programName(args[0])
	if agentNames[first] {
		return true
	}
	if !launchers[first] {
		return false
	}
	for _, arg := range args[1:min(len(args), 4)] {
		if agentNames[programName(arg)] {
			return true
		}
	}
	return false
}

// view is one look at the processes, with each one's group, agent mark and job settled.
type view struct {
	procs map[Key]*tracked
	byPID map[int]*tracked
	// own is this process and everything above it: lemongrass, and whatever it was started from. None of it is ever
	// stopped, and nothing takes its tab from it.
	own map[*tracked]bool
}

func (v *view) parent(t *tracked) *tracked {
	p := v.byPID[t.PPID]
	// A parent cannot be younger than its child, so a younger one is an unrelated process that took over the pid.
	if p == nil || p == t || p.Start > t.Start {
		return nil
	}
	return p
}

func (w *Watch) look() (*view, error) {
	procs, err := w.Reader.List()
	if err != nil {
		return nil, err
	}
	v := &view{procs: make(map[Key]*tracked, len(procs)), byPID: make(map[int]*tracked, len(procs))}
	for _, p := range procs {
		t := &tracked{}
		if old := w.known[p.Key]; old != nil {
			*t = *old
		}
		t.Proc = p
		if !p.Counted {
			t.Written = t.last
		}
		if t.looks < identityLooks {
			t.looks++
			if env := w.Reader.Env(p.PID); env != (Env{}) {
				t.env = env
			}
			t.args = w.Reader.Args(p.PID)
		}
		v.procs[p.Key] = t
		v.byPID[p.PID] = t
	}
	v.own = map[*tracked]bool{}
	for t := v.byPID[w.self]; t != nil && !v.own[t]; t = v.parent(t) {
		v.own[t] = true
	}
	settled := map[*tracked]bool{}
	for _, t := range v.procs {
		v.settleGroup(t, settled)
	}
	v.settleAgents()
	clear(settled)
	for _, t := range v.procs {
		v.settleJob(t, settled)
	}
	return v, nil
}

func (v *view) settleGroup(t *tracked, settled map[*tracked]bool) group {
	if settled[t] {
		return t.group
	}
	settled[t] = true
	if v.own[t] {
		t.group = group{KindOutside, t.id()}
		return t.group
	}
	if t.env.Tab != "" {
		t.group = group{KindAgent, t.env.Tab}
		return t.group
	}
	parent := v.parent(t)
	above := group{}
	if parent != nil {
		above = v.settleGroup(parent, settled)
	}
	switch {
	case t.env.Shell:
		if above.kind == KindShell {
			t.group = above
		} else if t.group.kind != KindShell {
			t.group = group{KindShell, t.id()}
		}
	case above.kind == KindAgent || above.kind == KindShell:
		t.group = above
	case t.group.kind != "" && t.group.kind != KindOutside:
	case above.kind == KindOutside && !startsPrograms(parent.Name):
		t.group = above
	default:
		t.group = group{KindOutside, t.id()}
	}
	return t.group
}

// Session managers start every program the human opens, so a program's group begins below them.
func startsPrograms(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, "systemd") || name == "launchd" || name == "explorer.exe"
}

func (t *tracked) id() string { return fmt.Sprintf("%d-%d", t.PID, t.Start) }

// The agent is the topmost process of its tab, together with the wrapper chain it was started through. When nothing
// there looks like an agent, and in a Shell tab, the oldest topmost process stands in, so a tab's own shell is never
// taken for a command. One already known as a command is passed over, since it only outlived its agent.
func (v *view) settleAgents() {
	tops := map[group][]*tracked{}
	for _, t := range v.procs {
		if t.group.kind == KindOutside {
			continue
		}
		if p := v.parent(t); p == nil || p.group != t.group {
			tops[t.group] = append(tops[t.group], t)
		}
	}
	for _, list := range tops {
		slices.SortFunc(list, func(a, b *tracked) int {
			if a.Start != b.Start {
				if a.Start < b.Start {
					return -1
				}
				return 1
			}
			return a.PID - b.PID
		})
		found := false
		for _, t := range list {
			if t.agent || (t.group.kind == KindAgent && isAgent(t.args)) {
				t.agent, found = true, true
			}
		}
		for _, t := range list {
			if !found && t.job == (Key{}) {
				t.agent, found = true, true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, t := range v.procs {
			if p := v.parent(t); !t.agent && t.group.kind == KindAgent && p != nil && p.agent && p.group == t.group && isAgent(t.args) {
				t.agent, changed = true, true
			}
		}
	}
}

func (v *view) settleJob(t *tracked, settled map[*tracked]bool) Key {
	if settled[t] {
		return t.job
	}
	settled[t] = true
	if t.agent || t.group.kind == KindOutside {
		t.job = Key{}
		return t.job
	}
	p := v.parent(t)
	switch {
	case p != nil && p.group == t.group && !p.agent:
		t.job = v.settleJob(p, settled)
	case t.job == Key{}:
		t.job = t.Key
	}
	return t.job
}

// Both ways a shell script writes a single quote inside a single-quoted word.
var quotedQuote = strings.NewReplacer(`'\''`, "'", `'"'"'`, "'")

// commandText is the command as the human or the agent would recognise it, on one line and cut short. Claude wraps
// what it runs in a shell setup around eval '...', and only the inner part means anything to a reader.
func commandText(args []string) string {
	text := strings.Join(args, " ")
	if _, after, ok := strings.Cut(text, "eval '"); ok {
		if end := strings.LastIndex(after, "'"); end > 0 {
			text = quotedQuote.Replace(after[:end])
			if head, _, ok := strings.Cut(text, "' < /dev/null"); ok {
				text = head
			}
		}
	} else if len(args) > 2 && launchers[programName(args[0])] && strings.HasPrefix(args[1], "-") && strings.HasSuffix(args[1], "c") {
		text = strings.Join(args[2:], " ")
	} else if len(args) > 0 {
		text = strings.Join(append([]string{filepath.Base(args[0])}, args[1:]...), " ")
	}
	return clean(text, maxCommand)
}

const maxCommand = 160

func clean(text string, limit int) string {
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return r <= ' ' || r == 0x7f || (r >= 0x80 && r < 0xa0) }), " ")
	if runes := []rune(text); len(runes) > limit {
		text = string(runes[:limit]) + "..."
	}
	return text
}
