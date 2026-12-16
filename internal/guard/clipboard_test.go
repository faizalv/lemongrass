// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package guard

import "testing"

// TestClipboardReadPaths holds a clipboard read to clipboard-read however the agent reaches it: a PowerShell tool call,
// a pwsh command line from bash, or a subprocess in inline Python.
func TestClipboardReadPaths(t *testing.T) {
	root, home, _ := rmProject(t)
	cases := []struct {
		tool, command, want string
	}{
		{"Bash", `pwsh -c Get-Clipboard`, "clipboard-read"},
		{"Bash", `powershell -NoProfile -Command "Get-Clipboard -Raw"`, "clipboard-read"},
		{"Bash", `python3 -c 'import subprocess; print(subprocess.run(["wl-paste"], capture_output=True).stdout)'`, "clipboard-read"},
		{"Bash", `python3 -c 'import subprocess; subprocess.run(["wl-copy", "hi"])'`, ""},
		{"Bash", `pwsh -c 'Set-Clipboard hi'`, ""},
	}
	for _, tc := range cases {
		verdict := Decide(Input{Tool: tc.tool, Command: tc.command, Cwd: root, Home: home, ProjectRoot: root}, Policy{})
		if got := ruleOf(verdict); got != tc.want {
			t.Errorf("%s %q = %q, want %q", tc.tool, tc.command, got, tc.want)
		}
	}
}
