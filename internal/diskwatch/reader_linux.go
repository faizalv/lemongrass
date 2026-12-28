// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package diskwatch

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const tmpfsMagic = 0x01021994

type linuxReader struct {
	root string
	uid  uint32
}

func NewReader() Reader { return &linuxReader{root: "/proc", uid: uint32(os.Getuid())} }

func (r *linuxReader) CollectsChildren() bool { return true }
func (r *linuxReader) Every() time.Duration   { return 5 * time.Second }

func (r *linuxReader) file(pid int, name string) string {
	return filepath.Join(r.root, strconv.Itoa(pid), name)
}

func (r *linuxReader) List() ([]Proc, error) {
	dir, err := os.Open(r.root)
	if err != nil {
		return nil, fmt.Errorf("diskwatch: %w", err)
	}
	names, err := dir.Readdirnames(-1)
	dir.Close()
	if err != nil {
		return nil, fmt.Errorf("diskwatch: %w", err)
	}
	var procs []Proc
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		var st syscall.Stat_t
		if syscall.Stat(filepath.Join(r.root, name), &st) != nil || st.Uid != r.uid {
			continue
		}
		stat, err := os.ReadFile(r.file(pid, "stat"))
		if err != nil {
			continue
		}
		p, ok := parseStat(pid, string(stat))
		if !ok {
			continue
		}
		if io, err := os.ReadFile(r.file(pid, "io")); err == nil {
			p.Written, p.Counted = parseIO(string(io))
		}
		procs = append(procs, p)
	}
	return procs, nil
}

// The command name sits in parentheses and may itself hold spaces or parentheses, so fields are read after the last one.
func parseStat(pid int, line string) (Proc, bool) {
	open, end := strings.IndexByte(line, '('), strings.LastIndexByte(line, ')')
	if open < 0 || end < open {
		return Proc{}, false
	}
	fields := strings.Fields(line[end+1:])
	if len(fields) < 20 {
		return Proc{}, false
	}
	ppid, err1 := strconv.Atoi(fields[1])
	start, err2 := strconv.ParseUint(fields[19], 10, 64)
	if err1 != nil || err2 != nil {
		return Proc{}, false
	}
	return Proc{Key: Key{pid, start}, PPID: ppid, Name: line[open+1 : end]}, true
}

// write_bytes counts what the process sent toward a block device, so a memory-backed folder adds nothing.
func parseIO(text string) (uint64, bool) {
	for _, line := range strings.Split(text, "\n") {
		if v, ok := strings.CutPrefix(line, "write_bytes: "); ok {
			n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

func (r *linuxReader) list(pid int, name string) []string {
	data, err := os.ReadFile(r.file(pid, name))
	if err != nil || len(data) == 0 {
		return nil
	}
	return strings.Split(string(bytes.TrimRight(data, "\x00")), "\x00")
}

func (r *linuxReader) Env(pid int) Env       { return envFromList(r.list(pid, "environ")) }
func (r *linuxReader) Args(pid int) []string { return r.list(pid, "cmdline") }

func (r *linuxReader) openPaths(pid int) map[string]bool {
	paths := map[string]bool{}
	entries, _ := os.ReadDir(r.file(pid, "fd"))
	for _, e := range entries {
		if target, err := os.Readlink(filepath.Join(r.file(pid, "fd"), e.Name())); err == nil {
			paths[target] = true
		}
	}
	return paths
}

func (r *linuxReader) OpenFile(pid, starter int) string {
	entries, err := os.ReadDir(r.file(pid, "fd"))
	if err != nil {
		return ""
	}
	inherited := map[string]bool{}
	if starter != 0 {
		inherited = r.openPaths(starter)
	}
	best, size := "", int64(-1)
	for _, e := range entries {
		link := filepath.Join(r.file(pid, "fd"), e.Name())
		info, err := os.Stat(link)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= size || !r.writable(pid, e.Name()) {
			continue
		}
		var fs syscall.Statfs_t
		if syscall.Statfs(link, &fs) != nil || fs.Type == tmpfsMagic {
			continue
		}
		if target, err := os.Readlink(link); err == nil && !inherited[target] {
			best, size = target, info.Size()
		}
	}
	return best
}

func (r *linuxReader) writable(pid int, fd string) bool {
	data, err := os.ReadFile(filepath.Join(r.file(pid, "fdinfo"), fd))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "flags:"); ok {
			flags, err := strconv.ParseInt(strings.TrimSpace(v), 8, 64)
			return err == nil && flags&syscall.O_ACCMODE != syscall.O_RDONLY
		}
	}
	return false
}

func (r *linuxReader) Freeze(pid int) error { return syscall.Kill(pid, syscall.SIGSTOP) }
func (r *linuxReader) Kill(pid int) error   { return syscall.Kill(pid, syscall.SIGKILL) }
