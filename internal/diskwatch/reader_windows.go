// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package diskwatch

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	ntdll                = windows.NewLazySystemDLL("ntdll.dll")
	getProcessIoCounters = kernel32.NewProc("GetProcessIoCounters")
	ntSuspendProcess     = ntdll.NewProc("NtSuspendProcess")
)

// A process may hand over a damaged length, so no more than this is ever read from it.
const maxBlock = 1 << 20

type windowsReader struct{}

func NewReader() Reader { return windowsReader{} }

func (windowsReader) CollectsChildren() bool { return false }
func (windowsReader) Every() time.Duration   { return time.Second }

// A process of another user or an elevated one cannot be opened and is left out.
func (windowsReader) List() ([]Proc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("diskwatch: %w", err)
	}
	defer windows.CloseHandle(snap)
	var procs []Proc
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		p := Proc{
			Key:  Key{PID: int(entry.ProcessID)},
			PPID: int(entry.ParentProcessID),
			Name: windows.UTF16ToString(entry.ExeFile[:]),
		}
		if measure(&p) {
			procs = append(procs, p)
		}
	}
	return procs, nil
}

// The counter holds every write the process made, pipes included, since Windows gives a user no disk-only figure.
func measure(p *Proc) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION, false, uint32(p.PID))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return false
	}
	p.Start = uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)
	var io windows.IO_COUNTERS
	if ok, _, _ := getProcessIoCounters.Call(uintptr(h), uintptr(unsafe.Pointer(&io))); ok != 0 {
		p.Written, p.Counted = io.WriteTransferCount, true
	}
	return true
}

// Reads the process's parameter block out of its memory, the only place Windows keeps a running process's environment.
func parameters(pid int, use func(h windows.Handle, p *windows.RTL_USER_PROCESS_PARAMETERS)) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	var info windows.PROCESS_BASIC_INFORMATION
	if windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&info),
		uint32(unsafe.Sizeof(info)), nil) != nil || info.PebBaseAddress == nil {
		return
	}
	var peb windows.PEB
	if !readMemory(h, uintptr(unsafe.Pointer(info.PebBaseAddress)), unsafe.Pointer(&peb), unsafe.Sizeof(peb)) {
		return
	}
	var params windows.RTL_USER_PROCESS_PARAMETERS
	if !readMemory(h, uintptr(unsafe.Pointer(peb.ProcessParameters)), unsafe.Pointer(&params), unsafe.Sizeof(params)) {
		return
	}
	use(h, &params)
}

func readMemory(h windows.Handle, addr uintptr, into unsafe.Pointer, size uintptr) bool {
	var read uintptr
	return addr != 0 && windows.ReadProcessMemory(h, addr, (*byte)(into), size, &read) == nil && read == size
}

func readText(h windows.Handle, addr, size uintptr) string {
	if size < 2 || size > maxBlock {
		return ""
	}
	text := make([]uint16, size/2)
	if !readMemory(h, addr, unsafe.Pointer(&text[0]), uintptr(len(text))*2) {
		return ""
	}
	return string(utf16.Decode(text))
}

func (windowsReader) Env(pid int) Env {
	var env Env
	parameters(pid, func(h windows.Handle, p *windows.RTL_USER_PROCESS_PARAMETERS) {
		env = envFromList(strings.Split(readText(h, uintptr(p.Environment), p.EnvironmentSize), "\x00"))
	})
	return env
}

func (windowsReader) Args(pid int) []string {
	var args []string
	parameters(pid, func(h windows.Handle, p *windows.RTL_USER_PROCESS_PARAMETERS) {
		line := readText(h, uintptr(unsafe.Pointer(p.CommandLine.Buffer)), uintptr(p.CommandLine.Length))
		if parsed, err := windows.DecomposeCommandLine(line); err == nil {
			args = parsed
		}
	})
	return args
}

// Listing another process's open files needs rights an ordinary user lacks, so the message goes without the file.
func (windowsReader) OpenFile(int, int) string { return "" }

func (windowsReader) Freeze(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_SUSPEND_RESUME, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if status, _, _ := ntSuspendProcess.Call(uintptr(h)); status != 0 {
		return windows.NTStatus(status)
	}
	return nil
}

func (windowsReader) Kill(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}
