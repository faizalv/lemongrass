// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package diskwatch

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type fakeProc struct {
	Proc
	env  Env
	args []string
}

type fakeReader struct {
	procs    map[int]*fakeProc
	collects bool
	frozen   []int
	killed   []int
	onFreeze func(pid int)
}

func (f *fakeReader) List() ([]Proc, error) {
	var out []Proc
	for _, p := range f.procs {
		out = append(out, p.Proc)
	}
	return out, nil
}
func (f *fakeReader) Env(pid int) Env          { return f.procs[pid].env }
func (f *fakeReader) Args(pid int) []string    { return f.procs[pid].args }
func (f *fakeReader) OpenFile(int, int) string { return "/data/out.bin" }
func (f *fakeReader) CollectsChildren() bool   { return f.collects }
func (f *fakeReader) Every() time.Duration     { return time.Second }
func (f *fakeReader) Freeze(pid int) error {
	f.frozen = append(f.frozen, pid)
	if f.onFreeze != nil {
		f.onFreeze(pid)
	}
	return nil
}
func (f *fakeReader) Kill(pid int) error {
	f.killed = append(f.killed, pid)
	delete(f.procs, pid)
	return nil
}

func (f *fakeReader) add(pid, ppid int, start uint64, env Env, args ...string) *fakeProc {
	p := &fakeProc{Proc: Proc{Key: Key{pid, start}, PPID: ppid, Name: programName(args[0]), Counted: true}, env: env, args: args}
	f.procs[pid] = p
	return p
}

var (
	testLimits = Limits{Window: 10 * time.Minute, Warn: 100, Stop: 300, Again: 10, Day: 1500, Allow: time.Hour}
	tabOne     = Env{Tab: "tab-one", Project: "/p"}
)

type bench struct {
	*testing.T
	r      *fakeReader
	w      *Watch
	now    time.Time
	events []Event
}

// A systemd user manager, the app and one Claude tab: pid 10 is the app, 100 the agent.
func newBench(t *testing.T, collects bool) *bench {
	b := &bench{T: t, r: &fakeReader{procs: map[int]*fakeProc{}, collects: collects}, now: time.Date(2026, 3, 4, 10, 0, 0, 0, time.Local)}
	b.w = New(b.r, testLimits, func(e Event) { b.events = append(b.events, e) }, t.Logf)
	b.w.self = 11
	b.r.add(2, 1, 1, Env{}, "systemd")
	b.r.add(10, 2, 10, Env{}, "electron")
	b.r.add(11, 10, 11, Env{}, "lgrassd")
	b.r.add(100, 10, 100, tabOne, "claude")
	b.tick(0)
	return b
}

func (b *bench) tick(after time.Duration) {
	b.Helper()
	b.now = b.now.Add(after)
	if err := b.w.Tick(b.now); err != nil {
		b.Fatal(err)
	}
}

func (b *bench) take() []Event {
	e := b.events
	b.events = nil
	return e
}

func (b *bench) used(g group) uint64 {
	if a := b.w.accounts[g]; a != nil {
		return total(a.sums())
	}
	return 0
}

var agentOne = group{KindAgent, "tab-one"}

func TestCountsAFinishedChildOnce(t *testing.T) {
	b := newBench(t, true)
	shell := b.r.add(200, 100, 200, tabOne, "bash", "-c", "loop")
	dd := b.r.add(201, 200, 201, tabOne, "dd")
	dd.Written = 40
	b.tick(time.Second)
	// dd writes 10 more and exits; its shell collects all 50.
	delete(b.r.procs, 201)
	shell.Written = 50
	b.tick(time.Second)
	if got := b.used(agentOne); got != 50 {
		t.Errorf("used = %d, want 50", got)
	}
}

func TestAWriterFinishedBetweenLooksIsCreditedToItsCommand(t *testing.T) {
	b := newBench(t, true)
	b.r.add(200, 100, 200, tabOne, "bash", "-c", "cargo bench").Written = 5
	b.tick(time.Second)
	delete(b.r.procs, 200)
	b.r.procs[100].Written = 65
	b.tick(time.Second)
	job, name := top(b.w.accounts[agentOne].sums())
	if job != (Key{200, 200}) || name != "bash" || b.used(agentOne) != 65 {
		t.Errorf("top = %v %s of %d, want the bash command with 65", job, name, b.used(agentOne))
	}
}

func TestAReparentedProcessStaysInItsTabAndCommand(t *testing.T) {
	b := newBench(t, true)
	b.r.add(200, 100, 200, tabOne, "bash", "-c", "nohup bench &")
	// The writer's own environment was cleared, so only its parent tells the tab.
	writer := b.r.add(201, 200, 201, Env{}, "bench")
	b.tick(time.Second)
	delete(b.r.procs, 200)
	writer.PPID, writer.Written = 2, 30
	b.tick(time.Second)
	if got := b.used(agentOne); got != 30 {
		t.Errorf("used = %d, want 30", got)
	}
	if job := b.w.known[writer.Key].job; job != (Key{200, 200}) {
		t.Errorf("job = %v, want the command that started it", job)
	}
}

func TestAReusedPidIsANewProcess(t *testing.T) {
	b := newBench(t, true)
	b.r.add(200, 100, 200, tabOne, "bash", "-c", "one").Written = 90
	b.tick(time.Second)
	delete(b.r.procs, 200)
	// The agent collected the first process, and an unrelated program then got its pid.
	b.r.procs[100].Written = 90
	b.r.add(200, 2, 900, Env{}, "gimp").Written = 7
	b.tick(time.Second)
	if got := b.used(agentOne); got != 90 {
		t.Errorf("tab used = %d, want 90", got)
	}
	if got := b.used(group{KindOutside, "200-900"}); got != 7 {
		t.Errorf("gimp used = %d, want 7", got)
	}
}

func TestAnUnreadableCounterKeepsTheLastValue(t *testing.T) {
	b := newBench(t, true)
	p := b.r.add(200, 100, 200, tabOne, "dd")
	p.Written = 40
	b.tick(time.Second)
	p.Written, p.Counted = 0, false
	b.tick(time.Second)
	p.Written, p.Counted = 45, true
	b.tick(time.Second)
	if got := b.used(agentOne); got != 45 {
		t.Errorf("used = %d, want 45", got)
	}
}

func TestWarnsOnceAndLeavesTheCommandRunning(t *testing.T) {
	b := newBench(t, false)
	p := b.r.add(200, 100, 200, tabOne, "/bin/bash", "-c", "shopt -u x && eval 'cargo bench --all' < /dev/null && pwd -P >| /tmp/x")
	p.Written = 120
	b.tick(time.Second)
	p.Written = 200
	b.tick(time.Second)
	events := b.take()
	if len(events) != 1 {
		t.Fatalf("events = %+v, want one warning", events)
	}
	want := Event{Type: EventWarn, Kind: KindAgent, Group: "tab-one", Tab: "tab-one", Project: "/p", Bytes: 120,
		Minutes: 10, Command: "cargo bench --all", Program: "bash", File: "/data/out.bin"}
	if events[0] != want {
		t.Errorf("event = %+v\nwant    %+v", events[0], want)
	}
	if len(b.r.killed) != 0 {
		t.Errorf("killed %v on a warning", b.r.killed)
	}
}

func TestStopsTheWholeCommandAndNothingElse(t *testing.T) {
	b := newBench(t, false)
	b.r.add(200, 100, 200, tabOne, "bash", "-c", "loop")
	b.r.add(201, 200, 201, tabOne, "dd")
	b.r.add(202, 200, 202, tabOne, "tee")
	b.r.add(300, 100, 300, tabOne, "bash", "-c", "npm run dev")
	b.r.add(301, 300, 301, tabOne, "node", "server.js")
	b.tick(time.Second)
	// The loop starts its next writer in the moment before it is paused.
	b.r.onFreeze = func(pid int) {
		if pid == 200 {
			b.r.add(203, 200, 203, tabOne, "dd")
		}
	}
	b.r.procs[201].Written = 400
	b.tick(time.Second)
	events := b.take()
	if len(events) != 1 || events[0].Type != EventStop || events[0].Program != "dd" {
		t.Fatalf("events = %+v, want one stop naming dd", events)
	}
	slices.Sort(b.r.killed)
	if !slices.Equal(b.r.killed, []int{200, 201, 202, 203}) {
		t.Errorf("killed %v, want the loop with everything it started", b.r.killed)
	}
}

func TestATabStaysOnASmallAllowanceAfterAStop(t *testing.T) {
	b := newBench(t, false)
	b.r.add(200, 100, 200, tabOne, "one").Written = 400
	b.tick(time.Second)
	b.take()

	again := b.r.add(210, 100, 210, tabOne, "two")
	again.Written = 9
	b.tick(time.Second)
	if e := b.take(); len(e) != 0 {
		t.Fatalf("events = %+v, want none below the allowance", e)
	}
	again.Written = 12
	b.tick(time.Second)
	if e := b.take(); len(e) != 1 || e[0].Type != EventStop || !e[0].Again {
		t.Fatalf("events = %+v, want the relaunch stopped", e)
	}

	b.tick(11 * time.Minute)
	b.r.add(220, 100, 220, tabOne, "three").Written = 50
	b.tick(time.Second)
	if e := b.take(); len(e) != 0 {
		t.Errorf("events = %+v, want none after ten quiet minutes", e)
	}
}

func TestAllowLiftsTheStopForAWhile(t *testing.T) {
	b := newBench(t, false)
	b.r.add(200, 100, 200, tabOne, "one").Written = 400
	b.tick(time.Second)
	b.take()
	if _, ok := b.w.Allow("nobody", b.now); ok {
		t.Fatal("Allow should reject an unknown group")
	}
	until, ok := b.w.Allow("tab-one", b.now)
	if !ok || !until.Equal(b.now.Add(b.w.Limits.Allow)) {
		t.Fatalf("Allow = (%v, %v), want (%v, true)", until, ok, b.now.Add(b.w.Limits.Allow))
	}
	p := b.r.add(210, 100, 210, tabOne, "two")
	p.Written = 500
	b.tick(time.Second)
	if len(b.r.killed) != 1 {
		t.Fatalf("killed %v, want only the first command", b.r.killed)
	}
	b.tick(61 * time.Minute)
	b.take()
	p.Written += 400
	b.tick(time.Second)
	if e := b.take(); len(e) != 1 || e[0].Type != EventStop {
		t.Errorf("events = %+v, want a stop once the allowance ran out", e)
	}
}

func TestAllowRefusesUnstoppedExpiredOrAlreadyAllowed(t *testing.T) {
	b := newBench(t, false)
	// Below stop limit: Allow must refuse.
	b.r.add(200, 100, 200, tabOne, "one").Written = 50
	b.tick(time.Second)
	if _, ok := b.w.Allow("tab-one", b.now); ok {
		t.Fatal("Allow accepted a tab that was never stopped")
	}

	// Shell tab over limit: Allow is only for agent tabs.
	shellEnv := Env{Shell: true}
	b.r.add(300, 10, 300, shellEnv, "bash")
	b.r.add(301, 300, 301, shellEnv, "dd").Written = 400
	b.tick(time.Second)
	if _, ok := b.w.Allow("300-300", b.now); ok {
		t.Fatal("Allow accepted a Shell tab")
	}

	// Stopped tab whose 10-minute stop window already elapsed: Allow must refuse.
	b.r.procs[200].Written = 400
	b.tick(time.Second)
	b.take()
	b.tick(11 * time.Minute)
	if _, ok := b.w.Allow("tab-one", b.now); ok {
		t.Fatal("Allow accepted a tab after its stop window expired")
	}

	// Stopped tab allowed once: a second Allow immediately afterwards must refuse.
	b.r.add(210, 100, 210, tabOne, "two").Written = 400
	b.tick(time.Second)
	b.take()
	if _, ok := b.w.Allow("tab-one", b.now); !ok {
		t.Fatal("first Allow on active stop failed")
	}
	if _, ok := b.w.Allow("tab-one", b.now); ok {
		t.Fatal("second Allow succeeded with no active stop")
	}
}

func TestAllowancesSurviveWatchRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "disk-allowances.json")
	b := newBench(t, false)
	if err := b.w.LoadAllowances(path, b.now); err != nil {
		t.Fatalf("LoadAllowances: %v", err)
	}
	b.r.add(200, 100, 200, tabOne, "one").Written = 400
	b.tick(time.Second)
	b.take()
	until, ok := b.w.Allow("tab-one", b.now)
	if !ok {
		t.Fatal("Allow failed on stopped tab")
	}

	// Simulate a daemon restart with a fresh Watch instance loading the same file.
	restarted := newBench(t, false)
	restarted.now = b.now.Add(10 * time.Minute)
	if err := restarted.w.LoadAllowances(path, restarted.now); err != nil {
		t.Fatalf("LoadAllowances after restart: %v", err)
	}
	// Tick once before any writes to verify judge does not evict the restored allowance.
	restarted.tick(time.Second)
	p := restarted.r.add(220, 100, 220, tabOne, "heavy")
	p.Written = 500
	restarted.tick(time.Second)
	if len(restarted.r.killed) != 0 {
		t.Fatalf("killed %v, want restored allowance to stay active until %v", restarted.r.killed, until)
	}

	// Once past the expiry time, a fresh restart must not restore the expired allowance.
	afterExpiry := newBench(t, false)
	afterExpiry.now = until.Add(time.Minute)
	if err := afterExpiry.w.LoadAllowances(path, afterExpiry.now); err != nil {
		t.Fatalf("LoadAllowances after expiry: %v", err)
	}
	afterExpiry.r.add(230, 100, 230, tabOne, "heavy2").Written = 500
	afterExpiry.tick(time.Second)
	if len(afterExpiry.r.killed) != 1 {
		t.Fatalf("killed %v, want stop once restored allowance expired", afterExpiry.r.killed)
	}
}

func TestTheAgentItselfIsNeverStopped(t *testing.T) {
	b := newBench(t, false)
	b.r.procs[100].Written = 400
	b.tick(time.Second)
	if e := b.take(); len(e) != 1 || e[0].Type != EventOver || len(b.r.killed) != 0 {
		t.Errorf("events = %+v, killed %v, want only a report", e, b.r.killed)
	}
}

func TestAnAgentStartedThroughAWrapperIsNotACommand(t *testing.T) {
	b := newBench(t, false)
	two := Env{Tab: "tab-two"}
	b.r.add(400, 10, 400, two, "node", "/usr/lib/node_modules/.bin/codex")
	b.r.add(401, 400, 401, two, "/opt/codex/codex")
	b.r.add(402, 401, 402, two, "bash", "-lc", "make")
	b.tick(time.Second)
	b.r.procs[402].Written = 400
	b.tick(time.Second)
	if !slices.Equal(b.r.killed, []int{402}) {
		t.Errorf("killed %v, want only the command", b.r.killed)
	}
}

func TestADetachedCommandThatOutlivesItsAgentIsStillStopped(t *testing.T) {
	b := newBench(t, false)
	p := b.r.add(200, 100, 200, tabOne, "bench")
	b.tick(time.Second)
	delete(b.r.procs, 100)
	p.PPID = 2
	b.tick(time.Second)
	p.Written = 400
	b.tick(time.Second)
	if !slices.Equal(b.r.killed, []int{200}) {
		t.Errorf("killed %v, want the leftover command", b.r.killed)
	}
}

func TestWhatTheHumanStartedIsReportedAndStopsOnlyOnRequest(t *testing.T) {
	b := newBench(t, false)
	shell := Env{Shell: true}
	b.r.add(500, 10, 500, shell, "zsh")
	b.r.add(501, 500, 501, shell, "cp")
	b.r.add(600, 2, 600, Env{}, "gimp")
	b.tick(time.Second)
	b.r.procs[501].Written, b.r.procs[600].Written = 400, 400
	b.tick(time.Second)
	events := b.take()
	if len(events) != 2 || events[0].Type != EventOver || events[1].Type != EventOver || len(b.r.killed) != 0 {
		t.Fatalf("events = %+v, killed %v, want two reports", events, b.r.killed)
	}
	if got, err := b.w.StopNow("500-500", b.now); got != StopKilled || err != nil {
		t.Fatalf("StopNow = %v, %v", got, err)
	}
	if !slices.Equal(b.r.killed, []int{501}) {
		t.Errorf("killed %v, want the copy and not its shell", b.r.killed)
	}
	if got, _ := b.w.StopNow("600-600", b.now); got != StopNothing {
		t.Errorf("StopNow = %v for a program outside lemongrass", got)
	}
}

func TestStoppingALoopTypedAtThePromptAsksForAnInterrupt(t *testing.T) {
	b := newBench(t, false)
	shell := Env{Shell: true}
	b.r.add(500, 10, 500, shell, "bash")
	b.r.add(550, 500, 550, shell, "htop").Written = 1
	b.tick(time.Second)
	for i := range 8 {
		delete(b.r.procs, 600+i-1)
		b.r.add(600+i, 500, uint64(600+i), shell, "cp").Written = 50
		b.tick(time.Second)
	}
	if got, err := b.w.StopNow("500-500", b.now); got != StopInterrupt || err != nil || len(b.r.killed) != 0 {
		t.Errorf("StopNow = %v, %v, killed %v, want an interrupt and nothing killed", got, err, b.r.killed)
	}
	if got, _ := b.w.StopNow("500-500", b.now.Add(time.Minute)); got != StopNothing {
		t.Errorf("StopNow = %v once the shell went quiet, want nothing", got)
	}
}

// A loop of dd and sleep at the prompt: most looks catch the sleep, whose dd already ended and was collected by the shell.
func TestALoopIsNotBlamedOnACommandThatWroteNothing(t *testing.T) {
	for _, c := range []struct {
		name   string
		caught bool
		want   string
	}{{"writer caught once", true, "dd"}, {"writer never caught", false, ""}} {
		t.Run(c.name, func(t *testing.T) {
			b := newBench(t, true)
			env := Env{Shell: true}
			shell := b.r.add(500, 10, 500, env, "bash")
			b.r.add(600, 500, 600, env, "sleep")
			b.tick(time.Second)
			if c.caught {
				delete(b.r.procs, 600)
				b.r.add(601, 500, 601, env, "dd").Written = 40
				b.tick(time.Second)
				delete(b.r.procs, 601)
				shell.Written = 50
				b.r.add(602, 500, 602, env, "sleep")
				b.tick(time.Second)
				delete(b.r.procs, 602)
			} else {
				delete(b.r.procs, 600)
			}
			shell.Written += 300
			b.tick(time.Second)
			events := b.take()
			if len(events) == 0 {
				t.Fatal("no event")
			}
			if e := events[len(events)-1]; e.Type != EventOver || e.Program != c.want || e.Bytes != shell.Written {
				t.Errorf("event = %+v, want %d bytes through %q", e, shell.Written, c.want)
			}
		})
	}
}

// A killed command's processes are collected apart: its shell by the agent, the orphaned writer by the session manager.
// What both had written was counted while they ran, so nothing may be counted again, in whatever order they are settled.
func TestAKilledCommandIsNotCountedAgain(t *testing.T) {
	for range 30 {
		b := newBench(t, true)
		b.r.add(200, 100, 200, tabOne, "bash", "loop.sh").Written = 40
		b.r.add(201, 200, 201, tabOne, "python3").Written = 25
		b.tick(time.Second)
		delete(b.r.procs, 200)
		delete(b.r.procs, 201)
		b.r.procs[100].Written = 40
		b.r.procs[2].Written = 25
		b.tick(time.Second)
		if got := b.used(agentOne); got != 65 {
			t.Fatalf("the tab used %d, want the 65 it wrote", got)
		}
		if got := b.used(group{KindOutside, "2-1"}); got != 0 {
			t.Fatalf("the session manager is blamed for %d", got)
		}
	}
}

func TestAScriptIsNotNamedForWhatItsChildrenWrote(t *testing.T) {
	b := newBench(t, true)
	script := b.r.add(200, 100, 200, tabOne, "bash", "loop.sh")
	b.r.add(201, 200, 201, tabOne, "python3").Written = 20
	b.tick(time.Second)
	delete(b.r.procs, 201)
	b.r.add(202, 200, 202, tabOne, "sleep")
	script.Written = 90
	b.tick(time.Second)
	delete(b.r.procs, 202)
	script.Written = 150
	b.tick(time.Second)
	if e := b.take(); len(e) != 1 || e[0].Program != "python3" || e[0].Bytes != 150 {
		t.Errorf("events = %+v, want one for 150 bytes through python3", e)
	}
}

// An app started from a tab carries that tab's id, and so does everything it runs without an id of its own.
func TestLemongrassStartedFromATabIsNeverStopped(t *testing.T) {
	b := newBench(t, false)
	b.r.procs[10].PPID = 200
	b.r.procs[10].env, b.r.procs[11].env = tabOne, tabOne
	b.r.procs[10].Start, b.r.procs[11].Start = 210, 211
	b.r.add(200, 100, 200, tabOne, "bash", "-c", "make dev")
	b.r.procs[100].PPID = 2
	b.tick(time.Second)
	for _, pid := range []int{10, 11, 200} {
		b.r.procs[pid].Written = 400
	}
	b.tick(time.Second)
	if len(b.r.killed) != 0 {
		t.Errorf("killed %v, want nothing of lemongrass", b.r.killed)
	}
}

func TestDayTotalIsToldOnceADay(t *testing.T) {
	b := newBench(t, false)
	p := b.r.add(200, 100, 200, tabOne, "slow")
	b.tick(time.Second)
	days := 0
	for range 40 {
		p.Written += 90
		b.tick(11 * time.Minute)
		for _, e := range b.take() {
			if e.Type == EventDay {
				days++
				if e.Bytes < 1500 {
					t.Errorf("day event at %d bytes", e.Bytes)
				}
			}
		}
	}
	if days != 1 {
		t.Errorf("told %d times, want once", days)
	}
}

func TestCommandTextIsWhatTheAgentTyped(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"/bin/bash", "-c", `shopt -u x && eval 'awk '"'"'{print $1}'"'"' f' < /dev/null && pwd -P >| /tmp/x`}, "awk '{print $1}' f"},
		{[]string{"/bin/bash", "-c", `eval 'echo '\''hi'\''' < /dev/null`}, "echo 'hi'"},
		{[]string{"bash", "-lc", "make\n  bench"}, "make bench"},
		{[]string{"/usr/bin/rsync", "-a", "x", "y"}, "rsync -a x y"},
	} {
		if got := commandText(c.args); got != c.want {
			t.Errorf("commandText(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}
