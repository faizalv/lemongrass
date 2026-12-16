// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

//go:build !windows

package guard

import "testing"

func TestClipboardReadPowerShell(t *testing.T) {
	psJudgeReady(t)
	root, home, _ := rmProject(t)
	for ps, want := range map[string]string{
		"Get-Clipboard":                   "clipboard-read",
		"gcb":                             "clipboard-read",
		"Get-Clipboard -Raw | Out-String": "clipboard-read",
		"Set-Clipboard -Value hi":         "",
		"scb hi":                          "",
	} {
		verdict := psDecide(Input{Tool: "PowerShell", Command: ps, Cwd: root, Home: home, ProjectRoot: root}, Policy{})
		if got := ruleOf(verdict); got != want {
			t.Errorf("%q = %q (%s), want %q", ps, got, psDetail(verdict), want)
		}
	}
}
