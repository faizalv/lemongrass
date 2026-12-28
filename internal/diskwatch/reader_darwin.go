// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package diskwatch

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// From XNU's proc_info.h and resource.h: the call number and flavor behind libproc's proc_pid_rusage, and the size and
// disk write offset of struct rusage_info_v2.
const (
	procInfoPidRusage = 9
	rusageInfoV2      = 2
	rusageV2Size      = 160
	rusageV2Written   = 152
)

type darwinReader struct{ uid uint32 }

func NewReader() Reader { return &darwinReader{uid: uint32(os.Getuid())} }

func (r *darwinReader) CollectsChildren() bool { return false }
func (r *darwinReader) Every() time.Duration   { return time.Second }

func (r *darwinReader) List() ([]Proc, error) {
	infos, err := unix.SysctlKinfoProcSlice("kern.proc.uid", int(r.uid))
	if err != nil {
		return nil, fmt.Errorf("diskwatch: %w", err)
	}
	procs := make([]Proc, 0, len(infos))
	for i := range infos {
		k := &infos[i]
		p := Proc{
			Key:  Key{int(k.Proc.P_pid), uint64(k.Proc.P_starttime.Nano() / 1000)},
			PPID: int(k.Eproc.Ppid),
			Name: unix.ByteSliceToString(k.Proc.P_comm[:]),
		}
		p.Written, p.Counted = diskWritten(p.PID)
		procs = append(procs, p)
	}
	return procs, nil
}

func diskWritten(pid int) (uint64, bool) {
	var buf [rusageV2Size]byte
	_, _, errno := unix.Syscall6(unix.SYS_PROC_INFO, procInfoPidRusage, uintptr(pid), rusageInfoV2, 0,
		uintptr(unsafe.Pointer(&buf[0])), 0)
	if errno != 0 {
		return 0, false
	}
	return binary.LittleEndian.Uint64(buf[rusageV2Written:]), true
}

// KERN_PROCARGS2 is the argument count, the executable path, padding, the arguments, then the environment. macOS leaves
// the environment out for its own protected binaries, which then belong to their parent's tab.
func procArgs(pid int) (args, env []string) {
	data, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(data) < 4 {
		return nil, nil
	}
	argc := int(binary.LittleEndian.Uint32(data))
	rest := data[4:]
	end := bytes.IndexByte(rest, 0)
	if end < 0 {
		return nil, nil
	}
	rest = bytes.TrimLeft(rest[end:], "\x00")
	for len(rest) > 0 {
		end := bytes.IndexByte(rest, 0)
		if end < 0 {
			end = len(rest)
		}
		word := string(rest[:end])
		rest = rest[min(end+1, len(rest)):]
		if len(args) < argc {
			args = append(args, word)
		} else if word != "" {
			env = append(env, word)
		}
	}
	return args, env
}

func (r *darwinReader) Env(pid int) Env {
	_, env := procArgs(pid)
	return envFromList(env)
}

func (r *darwinReader) Args(pid int) []string {
	args, _ := procArgs(pid)
	return args
}

// lsof ships with macOS. With -F it prints one field per line: f starts a file, a is its access mode, t its type, s its
// size and n its path.
func (r *darwinReader) OpenFile(pid, starter int) string {
	inherited := map[string]bool{}
	if starter != 0 {
		for _, line := range strings.Split(openFiles(starter), "\n") {
			if name, ok := strings.CutPrefix(line, "n"); ok {
				inherited[name] = true
			}
		}
	}
	return largestWritten(openFiles(pid), inherited)
}

// Empty on failure. lsof reports an error for a single unreadable file, so what it printed still counts.
func openFiles(pid int) string {
	out, _ := exec.Command("/usr/sbin/lsof", "-a", "-p", strconv.Itoa(pid), "-d", "0-9999", "-Ffatsn").Output()
	return string(out)
}

func (r *darwinReader) Freeze(pid int) error { return unix.Kill(pid, unix.SIGSTOP) }
func (r *darwinReader) Kill(pid int) error   { return unix.Kill(pid, unix.SIGKILL) }

func largestWritten(out string, inherited map[string]bool) string {
	best, bestSize := "", int64(-1)
	var access, kind string
	size := int64(0)
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		switch value := line[1:]; line[0] {
		case 'f':
			access, kind, size = "", "", 0
		case 'a':
			access = value
		case 't':
			kind = value
		case 's':
			size, _ = strconv.ParseInt(value, 10, 64)
		case 'n':
			if (access == "w" || access == "u") && kind == "REG" && size > bestSize && !inherited[value] {
				best, bestSize = value, size
			}
		}
	}
	return best
}
