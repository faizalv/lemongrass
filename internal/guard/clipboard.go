// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package guard

import "strings"

// clipboardReadRule keeps an agent from reading the clipboard, which holds whatever the human copied, such as a
// curl command the Rester Client exported with a live token. Writing to the clipboard passes, since it leaks nothing.
var clipboardReadRule = rule{ID: "clipboard-read", Category: catCredentials, Description: "reading the clipboard, which may hold a credential the user copied", Mode: ModeDeny, Forms: []form{
	{Tools: []string{"wl-paste", "pbpaste", "termux-clipboard-get"}, Unless: []string{"-h", "--help", "-v", "--version"}},
	{Tools: []string{"win32yank", "win32yank.exe"}, Flags: []string{"-o"}},
	{Tools: []string{"xclip"}, Match: func(call shellCall, _ matchEnv) (string, bool) { return matched(xclipReads(call.Args)) }},
	{Tools: []string{"xsel"}, Match: func(call shellCall, _ matchEnv) (string, bool) { return matched(xselReads(call.Args)) }},
	// Clipboard history managers hand out past entries too, so any of their reads counts.
	{Tools: []string{"cliphist", "gpaste-client"}},
	{Tools: []string{"copyq"}, Args: []string{"read", "clipboard", "selection", "eval", "-e", "source", "exporttab"}},
	{Tools: []string{"qdbus", "qdbus6", "qdbus-qt5", "dbus-send", "gdbus", "busctl"}, Match: func(call shellCall, _ matchEnv) (string, bool) {
		for _, arg := range call.Args {
			if strings.Contains(strings.ToLower(arg), "getclipboard") {
				return "Matched: " + call.Name + " asking Klipper for the clipboard.", true
			}
		}
		return "", false
	}},
	{Tools: []string{"get-clipboard"}},
}}

// xclipReads reports an xclip call that prints the selection. xclip takes single-dash options that may be cut to any
// unambiguous prefix, so -o, -ou and -out all read, while the o inside -selection is not a flag of its own.
func xclipReads(args []string) bool {
	for _, arg := range args {
		if len(arg) >= 2 && strings.HasPrefix("-out", arg) {
			return true
		}
	}
	return false
}

// xselReads reports an xsel call that prints the selection: -o, or no option that sets, clears or watches it, since
// xsel prints whenever its output is not a terminal, as in every agent call.
func xselReads(args []string) bool {
	if hasShortFlag(args, "o") || hasLongFlag(args, "--output") {
		return true
	}
	if hasShortFlag(args, "iafcdkxh") || hasLongFlag(args, "--input", "--append", "--follow", "--clear", "--delete", "--keep", "--exchange", "--help", "--version") {
		return false
	}
	return true
}
