// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package diskwatch

import (
	"cmp"
	"context"
	"os"
	"slices"
	"sync"
	"time"
)

const gb = 1_000_000_000

// Limits are per tab, Shell tab or outside program.
type Limits struct {
	Window time.Duration
	Warn   uint64
	Stop   uint64
	// Again is what a tab may still write after a stop before the next command is stopped too.
	Again uint64
	Day   uint64
	// Allow is how long the human's Allow more lifts the stop.
	Allow time.Duration
}

var DefaultLimits = Limits{
	Window: 10 * time.Minute,
	Warn:   10 * gb,
	Stop:   30 * gb,
	Again:  1 * gb,
	Day:    150 * gb,
	Allow:  time.Hour,
}

const (
	EventWarn = "warn"
	EventStop = "stop"
	// EventOver is the stop limit passed with nothing for lemongrass to stop: the command already ended, the agent
	// itself wrote it, or the human started it.
	EventOver = "over"
	EventDay  = "day"
)

// Event is one limit passed, with where the writes came from.
type Event struct {
	Type    string `json:"type"`
	Kind    string `json:"kind"`
	Group   string `json:"group"`
	Tab     string `json:"tab,omitempty"`
	Project string `json:"project,omitempty"`
	// Bytes were written in the window, or since midnight for a day event.
	Bytes   uint64 `json:"bytes"`
	Minutes int    `json:"minutes"`
	Command string `json:"command,omitempty"`
	Program string `json:"program,omitempty"`
	File    string `json:"file,omitempty"`
	// Again is a command stopped because an earlier one in the tab already was.
	Again bool `json:"again,omitempty"`
}

// source is who wrote: a program within a command.
type source struct {
	job  Key
	name string
	// unsure marks bytes that may be a finished process's no look caught, so they do not name the program.
	unsure bool
}

type slice struct {
	at time.Time
	by map[source]uint64
}

// Slices are this long, so a window holds a bounded number of them however often the reader looks.
const sliceLength = 10 * time.Second

type account struct {
	slices  []slice
	day     string
	dayUsed uint64
	project string
	wroteAt time.Time

	warned, over, dayTold bool
	stoppedAt             time.Time
	sinceStop             map[source]uint64
	allowedUntil          time.Time
}

type Watch struct {
	Reader Reader
	Limits Limits
	// Report is called for each limit passed, outside the watch's lock.
	Report func(Event)
	Logf   func(format string, args ...any)

	self           int
	mu             sync.Mutex
	started        bool
	allowancesPath string
	known          map[Key]*tracked
	accounts       map[group]*account
	// commands keeps the text of commands that wrote, since one may have ended by the time a limit is passed.
	commands map[Key]command
}

type command struct {
	text string
	seen time.Time
}

func New(reader Reader, limits Limits, report func(Event), logf func(string, ...any)) *Watch {
	return &Watch{Reader: reader, Limits: limits, Report: report, Logf: logf, self: os.Getpid(),
		known: map[Key]*tracked{}, accounts: map[group]*account{}, commands: map[Key]command{}}
}

func (w *Watch) Run(ctx context.Context) {
	tick := time.NewTicker(w.Reader.Every())
	defer tick.Stop()
	failing := false
	for {
		err := w.Tick(time.Now())
		if err != nil && !failing {
			w.Logf("disk watch: %v", err)
		}
		failing = err != nil
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Tick looks once, counts what was written since the last look and acts on the limits.
func (w *Watch) Tick(now time.Time) error {
	w.mu.Lock()
	v, err := w.look()
	if err != nil {
		w.mu.Unlock()
		return err
	}
	touched := w.count(v, now)
	events := w.judge(v, touched, now)
	w.mu.Unlock()
	for _, e := range events {
		w.Report(e)
	}
	return nil
}

// Allow lifts the stop for an agent tab currently under a stop limit until the allowance runs out.
// Returns the expiry time and true only when a stop is active; refuses unstopped, expired, or non-agent groups.
func (w *Watch) Allow(id string, now time.Time) (time.Time, bool) {
	w.mu.Lock()
	g, a := w.find(id)
	if a == nil || g.kind != KindAgent || a.sinceStop == nil || now.Sub(a.stoppedAt) > w.Limits.Window {
		w.mu.Unlock()
		return time.Time{}, false
	}
	until := now.Add(w.Limits.Allow)
	a.allowedUntil = until
	a.stoppedAt, a.sinceStop = time.Time{}, nil
	path := w.allowancesPath
	active := w.activeAllowancesLocked(now)
	w.mu.Unlock()
	w.writeAllowances(path, active)
	return until, true
}

// What StopNow found to do.
type StopResult string

const (
	StopNothing StopResult = "nothing"
	StopKilled  StopResult = "killed"
	// StopInterrupt means the writes come from many short commands, a loop the human typed that runs in the shell
	// itself. Killing one command only starts the next, so the caller has to press Ctrl+C in that tab.
	StopInterrupt StopResult = "interrupt"
)

// A shell that wrote nothing for this long has no loop left to interrupt.
const loopQuiet = 15 * time.Second

// StopNow serves the human's Stop button on a Shell tab.
func (w *Watch) StopNow(id string, now time.Time) (StopResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	g, a := w.find(id)
	if a == nil || g.kind != KindShell {
		return StopNothing, nil
	}
	v, err := w.look()
	if err != nil {
		return StopNothing, err
	}
	a.trim(now, w.Limits.Window)
	jobs := map[Key]uint64{}
	var all uint64
	for from, n := range a.sums() {
		all += n
		if v.runs(g, from.job) {
			jobs[from.job] += n
		}
	}
	if job := largestKey(jobs); job != (Key{}) && jobs[job] >= all/2 && w.stop(job) {
		return StopKilled, nil
	}
	if now.Sub(a.wroteAt) <= loopQuiet {
		return StopInterrupt, nil
	}
	return StopNothing, nil
}

func (w *Watch) find(id string) (group, *account) {
	for g, a := range w.accounts {
		if g.id == id {
			return g, a
		}
	}
	return group{}, nil
}

// count turns the counters into what each group wrote since the last look, and returns the groups that wrote.
func (w *Watch) count(v *view, now time.Time) map[group]bool {
	delta := map[*tracked]uint64{}
	for key, t := range v.procs {
		old := w.known[key]
		switch {
		case old != nil && t.Written > old.last:
			delta[t] = t.Written - old.last
		case old == nil && w.started:
			delta[t] = t.Written
		}
		t.last = max(t.Written, t.last)
	}
	var unsure map[*tracked]bool
	if w.Reader.CollectsChildren() {
		unsure = w.settleFinished(v, delta)
	}
	touched := map[group]bool{}
	for t, n := range delta {
		if n == 0 {
			continue
		}
		w.credit(v, t, n, unsure[t], now)
		touched[t.group] = true
	}
	w.known, w.started = v.procs, true
	for key, c := range w.commands {
		if now.Sub(c.seen) > w.Limits.Window {
			delete(w.commands, key)
		}
	}
	return touched
}

// A finished child's whole count shows up in the process that collected it, where most of it was already counted while
// the child ran. That part is taken off again. What the child wrote after the last look is left over, and is credited
// to the child when its parent is not part of the same command, such as the agent or the session manager. The result
// holds the processes whose leftover may be a sibling's that no look caught.
func (w *Watch) settleFinished(v *view, delta map[*tracked]uint64) map[*tracked]bool {
	lastPID := make(map[int]*tracked, len(w.known))
	var finished []*tracked
	for key, t := range w.known {
		lastPID[t.PID] = t
		if v.procs[key] == nil {
			finished = append(finished, t)
		}
	}
	// Largest first: a shell's count holds its children's, so taking a child off first would leave too little for the
	// shell, and all of it would be counted again.
	slices.SortFunc(finished, func(a, b *tracked) int { return cmp.Compare(b.last, a.last) })
	largest := map[*tracked]*tracked{}
	for _, gone := range finished {
		above := v.collectors(gone, lastPID)
		for i, collector := range above {
			if delta[collector] < gone.last {
				continue
			}
			delta[collector] -= gone.last
			// An orphan is collected further up, by the session manager, whose leftover may be anyone's.
			if i == 0 && largest[collector] == nil {
				largest[collector] = gone
			}
			break
		}
	}
	unsure := map[*tracked]bool{}
	for collector, gone := range largest {
		rest := delta[collector]
		if rest == 0 {
			continue
		}
		if collector.group == gone.group && collector.job == gone.job {
			unsure[collector] = true
			continue
		}
		delete(delta, collector)
		delta[gone] += rest
		unsure[gone] = gone.last == 0
	}
	return unsure
}

// The ancestors still running, nearest first, climbing over those that finished since the last look.
func (v *view) collectors(gone *tracked, lastPID map[int]*tracked) []*tracked {
	var live []*tracked
	for range 64 {
		above := lastPID[gone.PPID]
		if above == nil || above == gone || above.Start > gone.Start {
			break
		}
		if t := v.procs[above.Key]; t != nil {
			live = append(live, t)
		}
		gone = above
	}
	return live
}

func (w *Watch) credit(v *view, t *tracked, n uint64, unsure bool, now time.Time) {
	a := w.accounts[t.group]
	if a == nil {
		a = &account{}
		w.accounts[t.group] = a
	}
	if t.env.Project != "" {
		a.project = t.env.Project
	}
	if day := now.Format(time.DateOnly); a.day != day {
		a.day, a.dayUsed, a.dayTold = day, 0, false
	}
	a.dayUsed += n
	a.wroteAt = now
	from := source{t.job, t.Name, unsure}
	at := now.Truncate(sliceLength)
	if len(a.slices) == 0 || !a.slices[len(a.slices)-1].at.Equal(at) {
		a.slices = append(a.slices, slice{at, map[source]uint64{}})
	}
	a.slices[len(a.slices)-1].by[from] += n
	if a.sinceStop != nil {
		a.sinceStop[from] += n
	}
	if t.job != (Key{}) {
		c := w.commands[t.job]
		root := v.procs[t.job]
		if root == nil {
			root = w.known[t.job]
		}
		if root != nil {
			c.text = commandText(root.args)
		}
		c.seen = now
		w.commands[t.job] = c
	}
}

func (a *account) trim(now time.Time, window time.Duration) {
	drop := 0
	for drop < len(a.slices) && now.Sub(a.slices[drop].at) > window {
		drop++
	}
	a.slices = a.slices[drop:]
}

func (a *account) sums() map[source]uint64 {
	sums := map[source]uint64{}
	for _, s := range a.slices {
		for from, n := range s.by {
			sums[from] += n
		}
	}
	return sums
}

func total(sums map[source]uint64) uint64 {
	var n uint64
	for _, v := range sums {
		n += v
	}
	return n
}

func (w *Watch) judge(v *view, touched map[group]bool, now time.Time) []Event {
	var events []Event
	for g, a := range w.accounts {
		a.trim(now, w.Limits.Window)
		if !a.stoppedAt.IsZero() && now.Sub(a.stoppedAt) > w.Limits.Window {
			a.stoppedAt, a.sinceStop = time.Time{}, nil
		}
		// Keep an account with a restored allowance alive even before its tab writes again.
		if len(a.slices) == 0 && a.stoppedAt.IsZero() && !now.Before(a.allowedUntil) && a.day != now.Format(time.DateOnly) {
			delete(w.accounts, g)
			continue
		}
		sums := a.sums()
		used := total(sums)
		if used < w.Limits.Warn/2 {
			a.warned = false
		}
		if used < w.Limits.Stop/2 {
			a.over = false
		}
		if !touched[g] {
			continue
		}
		if e, ok := w.judgeOne(v, g, a, sums, used, now); ok {
			events = append(events, e)
		}
		if a.dayUsed >= w.Limits.Day && !a.dayTold {
			a.dayTold = true
			e := w.event(EventDay, v, g, a, sums)
			e.Bytes, e.Minutes = a.dayUsed, 0
			events = append(events, e)
		}
	}
	return events
}

func (w *Watch) judgeOne(v *view, g group, a *account, sums map[source]uint64, used uint64, now time.Time) (Event, bool) {
	blocked := a.sinceStop != nil
	switch {
	case g.kind == KindAgent && now.Before(a.allowedUntil):
	case blocked && total(a.sinceStop) >= w.Limits.Again:
		e := w.stopTop(v, g, a, a.sinceStop, now)
		e.Again = true
		return e, true
	case !blocked && used >= w.Limits.Stop && !a.over:
		a.warned, a.over = true, true
		if g.kind != KindAgent {
			return w.event(EventOver, v, g, a, sums), true
		}
		return w.stopTop(v, g, a, sums, now), true
	}
	if used >= w.Limits.Warn && !a.warned {
		a.warned = true
		return w.event(EventWarn, v, g, a, sums), true
	}
	return Event{}, false
}

// Stops the command that wrote most and puts the tab on its small allowance, also when the command already ended.
func (w *Watch) stopTop(v *view, g group, a *account, sums map[source]uint64, now time.Time) Event {
	e := w.event(EventOver, v, g, a, sums)
	if job, ok := v.topJob(g, sums); ok && w.stop(job) {
		e.Type = EventStop
	}
	a.stoppedAt, a.sinceStop = now, map[source]uint64{}
	return e
}

func top(sums map[source]uint64) (Key, string) {
	jobs := map[Key]uint64{}
	for from, n := range sums {
		jobs[from.job] += n
	}
	job := largestKey(jobs)
	name := topName(sums, func(from source) bool { return from.job == job && !from.unsure })
	if name == "" {
		name = topName(sums, func(from source) bool { return from.job == job })
	}
	return job, name
}

// Each round of a loop typed at the prompt is a job of its own, so a Shell tab's program is summed over all of them.
// The shell's own count also holds children no look caught, so it only names the shell when no command was seen
// writing. Empty when nothing was.
func topShellProgram(sums map[source]uint64) string {
	name := topName(sums, func(from source) bool { return from.job != (Key{}) && !from.unsure })
	if name == "" {
		name = topName(sums, func(from source) bool { return from.job == (Key{}) })
	}
	return name
}

func topName(sums map[source]uint64, counts func(source) bool) string {
	names := map[string]uint64{}
	for from, n := range sums {
		if counts(from) {
			names[from.name] += n
		}
	}
	name, most := "", uint64(0)
	for n, bytes := range names {
		if bytes > most || (bytes == most && n < name) {
			name, most = n, bytes
		}
	}
	return name
}

func largestKey(jobs map[Key]uint64) Key {
	var best Key
	var most uint64
	for job, n := range jobs {
		if n > most || (n == most && job.PID < best.PID) {
			best, most = job, n
		}
	}
	return best
}

// The command that wrote most, when it is one that can be stopped and something of it still runs.
func (v *view) topJob(g group, sums map[source]uint64) (Key, bool) {
	job, _ := top(sums)
	return job, v.runs(g, job)
}

// The agent's or the shell's own writes have no job, so they never count as something running that can be stopped.
func (v *view) runs(g group, job Key) bool {
	if job == (Key{}) {
		return false
	}
	for _, t := range v.procs {
		if t.group == g && t.job == job {
			return true
		}
	}
	return false
}

func (w *Watch) event(kind string, v *view, g group, a *account, sums map[source]uint64) Event {
	job, name := top(sums)
	if g.kind == KindShell {
		name = topShellProgram(sums)
	}
	e := Event{Type: kind, Kind: g.kind, Group: g.id, Project: a.project, Bytes: total(sums),
		Minutes: int(w.Limits.Window.Minutes()), Command: w.commands[job].text, Program: clean(name, 60)}
	if g.kind == KindAgent {
		e.Tab = g.id
	}
	var writer *tracked
	for _, t := range v.procs {
		if t.group == g && t.job == job && t.Name == name && (writer == nil || t.last > writer.last) {
			writer = t
		}
	}
	if writer != nil {
		e.File = clean(w.Reader.OpenFile(writer.PID, v.starter(writer)), 300)
	}
	return e
}

// starter is the pid of the process that started t's command, such as the agent, or 0 when it is gone.
func (v *view) starter(t *tracked) int {
	for range 64 {
		above := v.parent(t)
		if above == nil {
			return 0
		}
		if above.group != t.group || above.job != t.job {
			return above.PID
		}
		t = above
	}
	return 0
}

// A stop looks again after each round, since a process may start another before it is frozen.
const stopRounds = 50

// stop freezes every process of the job first and kills them only once a look finds no new one, so a loop cannot start
// its next writer in between. The agent, lemongrass and every other command are never members.
func (w *Watch) stop(job Key) bool {
	frozen := map[Key]bool{}
	for range stopRounds {
		v, err := w.look()
		if err != nil {
			break
		}
		fresh := false
		for key, t := range v.procs {
			if t.job != job || t.agent || v.own[t] || t.PID <= 1 || frozen[key] {
				continue
			}
			frozen[key] = true
			fresh = true
			if err := w.Reader.Freeze(t.PID); err != nil {
				w.Logf("disk watch: pausing process %d: %v", t.PID, err)
			}
			w.remember(t)
		}
		if !fresh {
			break
		}
	}
	killed := false
	for key := range frozen {
		if err := w.Reader.Kill(key.PID); err != nil {
			w.Logf("disk watch: stopping process %d: %v", key.PID, err)
			continue
		}
		killed = true
	}
	return killed
}

// Keeps a process first seen during a stop known by its job, with its writes still to be counted by the next tick.
func (w *Watch) remember(t *tracked) {
	if w.known[t.Key] == nil {
		kept := *t
		kept.last = 0
		w.known[t.Key] = &kept
	}
}
