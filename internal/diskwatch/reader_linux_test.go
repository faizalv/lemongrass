// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package diskwatch

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestReadsAProcFolder(t *testing.T) {
	root := t.TempDir()
	write := func(pid, name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, pid), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, pid, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("42", "stat", "42 (a (b) c) S 7 42 42 0 -1 4 0 0 0 0 0 0 0 0 20 0 1 0 987654 0 0")
	write("42", "io", "rchar: 5\nwchar: 9000\nread_bytes: 1\nwrite_bytes: 4096\ncancelled_write_bytes: 0\n")
	write("42", "environ", "HOME=/h\x00LGRASS_TAB_ID=tab-x\x00LGRASS_PROJECT_DIR=/p\x00")
	// It vanished after the folder was listed.
	if err := os.MkdirAll(filepath.Join(root, "43"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := &linuxReader{root: root, uid: uint32(os.Getuid())}
	procs, err := r.List()
	want := Proc{Key: Key{42, 987654}, PPID: 7, Name: "a (b) c", Written: 4096, Counted: true}
	if err != nil || len(procs) != 1 || procs[0] != want {
		t.Fatalf("List = %+v, %v, want %+v", procs, err, want)
	}
	if env := r.Env(42); env != (Env{Tab: "tab-x", Project: "/p"}) {
		t.Errorf("Env = %+v", env)
	}
	if env := r.Env(43); env != (Env{}) {
		t.Errorf("Env of a vanished process = %+v", env)
	}
}

// diskDir is a folder on a real disk, since memory-backed ones are not counted. The writes are kept to a few MB.
func diskDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/var/tmp", "lgrass-diskwatch-")
	if err != nil {
		t.Skip("no disk-backed temp folder: ", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitGone(pid int) bool {
	for range 100 {
		if !alive(pid) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// Real processes: a stand-in agent runs a loop that relaunches its writer, a detached writer, and a bystander.
func runTab(t *testing.T, script string) (agent *exec.Cmd, dir string, w *Watch, events *[]Event) {
	t.Helper()
	dir = diskDir(t)
	agent = exec.Command("bash", "-c", script)
	agent.Args[0] = "claude"
	agent.Dir = dir
	agent.Env = append(os.Environ(), "LGRASS_TAB_ID=diskwatch-test", "LGRASS_SHELL_TAB=")
	agent.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	limits := Limits{Window: time.Minute, Warn: 1 << 20, Stop: 3 << 20, Again: 1 << 20, Day: 1 << 40, Allow: time.Hour}
	events = &[]Event{}
	w = New(NewReader(), limits, func(e Event) {
		if e.Tab == "diskwatch-test" {
			*events = append(*events, e)
		}
	}, t.Logf)
	if err := w.Tick(time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	go agent.Wait()
	t.Cleanup(func() {
		procs, _ := w.Reader.List()
		for _, p := range procs {
			if w.Reader.Env(p.PID).Tab == "diskwatch-test" {
				syscall.Kill(p.PID, syscall.SIGKILL)
			}
		}
	})
	return agent, dir, w, events
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	pid := 0
	for range 100 {
		if data, err := os.ReadFile(path); err == nil {
			for _, c := range string(data) {
				if c >= '0' && c <= '9' {
					pid = pid*10 + int(c-'0')
				}
			}
			if pid > 0 {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no pid in %s", path)
	return 0
}

func tickUntilStop(t *testing.T, w *Watch, events *[]Event) Event {
	t.Helper()
	for range 100 {
		if err := w.Tick(time.Now()); err != nil {
			t.Fatal(err)
		}
		for _, e := range *events {
			if e.Type == EventStop {
				return e
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no stop, events %+v", *events)
	return Event{}
}

const writer = `dd if=/dev/zero of=out.bin bs=256k count=1 conv=fsync 2>/dev/null; sleep 0.1`

func TestStopsARealLoopAndSparesItsNeighbour(t *testing.T) {
	agent, dir, w, events := runTab(t, `
		bash -c 'echo $$ > loop.pid; while true; do `+writer+`; done' &
		bash -c 'echo $$ > neighbour.pid; while true; do sleep 1; done' &
		wait; sleep 60`)
	loop, neighbour := readPID(t, filepath.Join(dir, "loop.pid")), readPID(t, filepath.Join(dir, "neighbour.pid"))
	e := tickUntilStop(t, w, events)
	if !waitGone(loop) {
		t.Error("the loop still runs")
	}
	// The killed processes are collected after the stop, which must not read as new writes.
	told := len(*events)
	for range 4 {
		time.Sleep(50 * time.Millisecond)
		if err := w.Tick(time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if len(*events) != told {
		t.Errorf("told again after the stop: %+v", (*events)[told:])
	}
	if !alive(agent.Process.Pid) || !alive(neighbour) {
		t.Error("the agent or its other command was stopped")
	}
	// Each dd ends within a look, so its shell is named as the program and only the command tells what wrote.
	if !strings.Contains(e.Command, "dd if=/dev/zero") {
		t.Errorf("command = %q, want the loop's text", e.Command)
	}
}

func TestStopsARealDetachedLoop(t *testing.T) {
	agent, dir, w, events := runTab(t, `
		bash -c "setsid nohup bash -c 'echo \$\$ > loop.pid; while true; do `+writer+`; done' >/dev/null 2>&1 &"
		sleep 60`)
	loop := readPID(t, filepath.Join(dir, "loop.pid"))
	tickUntilStop(t, w, events)
	if !waitGone(loop) {
		t.Error("the detached loop still runs")
	}
	if !alive(agent.Process.Pid) {
		t.Error("the agent was stopped")
	}
}

// A loop typed at a real prompt: the watch asks for Ctrl+C, and pressing it ends the loop and keeps the shell.
func TestInterruptEndsALoopTypedInARealShell(t *testing.T) {
	dir := diskDir(t)
	shell := exec.Command("bash", "--norc", "-i")
	shell.Dir = dir
	shell.Env = append(os.Environ(), "LGRASS_TAB_ID=", "LGRASS_SHELL_TAB=1", "HISTFILE=")
	limits := Limits{Window: time.Minute, Warn: 1 << 40, Stop: 1 << 40, Again: 1 << 40, Day: 1 << 40, Allow: time.Hour}
	w := New(NewReader(), limits, func(Event) {}, t.Logf)
	if err := w.Tick(time.Now()); err != nil {
		t.Fatal(err)
	}
	tty, err := pty.Start(shell)
	if err != nil {
		t.Fatal(err)
	}
	go io.Copy(io.Discard, tty)
	t.Cleanup(func() {
		shell.Process.Kill()
		shell.Wait()
		tty.Close()
	})
	tty.WriteString("while true; do dd if=/dev/zero of=out.bin bs=256k count=1 conv=fsync 2>/dev/null; echo x >> rounds; sleep 0.1; done\n")

	procs, _ := w.Reader.List()
	id := ""
	for _, p := range procs {
		if p.PID == shell.Process.Pid {
			id = (&tracked{Proc: p}).id()
		}
	}
	result := StopNothing
	for range 20 {
		time.Sleep(100 * time.Millisecond)
		if err := w.Tick(time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if result, err = w.StopNow(id, time.Now()); result != StopInterrupt || err != nil {
		t.Fatalf("StopNow = %v, %v, want an interrupt", result, err)
	}
	tty.WriteString("\x03")
	time.Sleep(300 * time.Millisecond)
	rounds := func() int64 {
		info, err := os.Stat(filepath.Join(dir, "rounds"))
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	before := rounds()
	time.Sleep(600 * time.Millisecond)
	if after := rounds(); before == 0 || after != before {
		t.Errorf("the loop went from %d to %d after Ctrl+C", before, after)
	}
	if !alive(shell.Process.Pid) {
		t.Error("the shell was ended with its loop")
	}
}

func TestAFileInheritedFromTheStarterIsNotNamed(t *testing.T) {
	dir := diskDir(t)
	inherited, err := os.Create(filepath.Join(dir, "inherited"))
	if err != nil {
		t.Fatal(err)
	}
	defer inherited.Close()
	if _, err := inherited.Write(make([]byte, 4096)); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(dir, "own")
	cmd := exec.Command("bash", "-c", `exec 7>"$0"; echo ready; read -r _`, own)
	cmd.ExtraFiles = []*os.File{inherited}
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); cmd.Wait() }()
	if _, err := out.Read(make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	r := NewReader()
	if got := r.OpenFile(cmd.Process.Pid, 0); got != inherited.Name() {
		t.Errorf("without a starter = %q, want the larger inherited file", got)
	}
	if got := r.OpenFile(cmd.Process.Pid, os.Getpid()); got != own {
		t.Errorf("OpenFile = %q, want %q", got, own)
	}
}
