// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { execFile } from 'child_process'
import { findShellByTab } from './pty'

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/
const LGRASS_TIMEOUT_MS = 5_000
// The line and its Enter go in separate writes with a pause between, for every vendor: an agent CLI that receives both in one write can keep the Enter as part of the input instead of submitting it.
const SUBMIT_DELAY_MS = 50
const PASTE_START = '\x1b[200~'
const PASTE_END = '\x1b[201~'

export interface NudgeReply {
  ok: boolean
  typed?: boolean
  reason?: string
  error?: string
}

function composeNudge(lgrassdPath: string, cwd: string, tabId: string): Promise<string> {
  return new Promise((resolve, reject) => {
    execFile(
      lgrassdPath,
      ['nudge', tabId],
      { cwd, encoding: 'utf8', timeout: LGRASS_TIMEOUT_MS, windowsHide: true },
      (failure, stdout) => (failure ? reject(failure) : resolve(stdout))
    )
  })
}

function printable(text: string): string {
  return [...text]
    .map((ch) => (ch.charCodeAt(0) < 32 || ch.charCodeAt(0) === 127 ? ' ' : ch))
    .join('')
    .trim()
}

// Decides whether a nudge for a tab is held rather than typed. Set by main at startup; it reads the
// tab's cache state, which this module does not import so it stays testable on its own.
let holdNudge: (tabId: string) => boolean = () => false

export function setNudgeHold(hold: (tabId: string) => boolean): void {
  holdNudge = hold
}

// The request carries only a tab id, so the typed line always comes from lgrass's own ledger and no caller can type text of its own choosing.
// A held nudge stays unread, so it is retyped later or reaches the model with the human's next prompt.
export async function handleNudge(lgrassdPath: string | null, tabId: string): Promise<NudgeReply> {
  if (!lgrassdPath) return { ok: false, error: 'lgrassd is not installed' }
  if (!UUID.test(tabId)) return { ok: false, error: 'the tab id is not valid' }
  const shell = findShellByTab(tabId)
  if (!shell) return { ok: false, error: 'no open tab has that id' }
  if (shell.humanIsTyping()) return { ok: true, typed: false, reason: 'typing' }
  // A typed line would make the agent resend its whole context at full price; the human decides.
  if (holdNudge(tabId)) return { ok: true, typed: false, reason: 'cold' }

  const text = printable(await composeNudge(lgrassdPath, shell.cwd, tabId))
  if (!text) return { ok: true, typed: false, reason: 'nothing pending' }
  await submitLine(shell, text)
  return { ok: true, typed: true }
}

async function submit(
  shell: NonNullable<ReturnType<typeof findShellByTab>>,
  text: string
): Promise<void> {
  shell.type(text)
  await new Promise((resolve) => setTimeout(resolve, SUBMIT_DELAY_MS))
  shell.type('\r')
}

// Codex takes text that arrives this fast for a paste and turns an Enter soon after it into a line break. An explicit
// paste has a clear end, so there the Enter submits without a pause long enough to see.
function submitLine(
  shell: NonNullable<ReturnType<typeof findShellByTab>>,
  line: string
): Promise<void> {
  return submit(shell, shell.command === 'codex' ? PASTE_START + line + PASTE_END : line)
}

const TYPING_WAIT_MS = 30_000
const TYPING_POLL_MS = 500

// Types a line composed by main itself into a tab, waiting while the human types there. Callers pass only text built from ids, never model-written text.
export async function typeSystemLine(tabId: string, text: string): Promise<boolean> {
  const deadline = Date.now() + TYPING_WAIT_MS
  for (;;) {
    const shell = findShellByTab(tabId)
    if (!shell) return false
    if (!shell.humanIsTyping()) {
      await submitLine(shell, printable(text))
      return true
    }
    if (Date.now() > deadline) return false
    await new Promise((resolve) => setTimeout(resolve, TYPING_POLL_MS))
  }
}

// Keeps line breaks and tabs and drops every other control character, ESC included, so the text
// cannot end the bracketed paste early or send keys of its own.
export function pasteable(text: string): string {
  return [...text.replace(/\r\n?/g, '\n')]
    .filter((ch) => {
      const code = ch.charCodeAt(0)
      return (
        ch === '\n' || ch === '\t' || (code >= 32 && code !== 127 && !(code >= 128 && code < 160))
      )
    })
    .join('')
    .trim()
}

export type PasteOutcome = 'typed' | 'closed' | 'typing' | 'empty'

// Types the human's own multi-line prompt into a tab as one bracketed paste followed by Enter, so
// Claude and Codex take it as a single prompt instead of submitting at the first line break.
export async function pastePrompt(tabId: string, text: string): Promise<PasteOutcome> {
  const shell = findShellByTab(tabId)
  if (!shell) return 'closed'
  if (shell.humanIsTyping()) return 'typing'
  const body = pasteable(text)
  if (!body) return 'empty'
  await submit(shell, PASTE_START + body + PASTE_END)
  return 'typed'
}
