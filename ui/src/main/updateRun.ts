// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { execFile } from 'child_process'
import { readFile } from 'fs/promises'
import { basename } from 'path'

function failureMessage(stdout: string, stderr: string, fallback: string): string {
  return [stderr.trim(), stdout.trim()].filter(Boolean).join('\n') || fallback
}

// Rejects with stderr/stdout as the message and the exit code on the error, so a caller can tell a
// dismissed password prompt or rpm -Kv NOKEY output from another failure.
export function run(command: string, args: string[], env?: NodeJS.ProcessEnv): Promise<void> {
  return new Promise((resolve, reject) => {
    execFile(command, args, { encoding: 'utf8', env }, (failure, stdout, stderr) => {
      if (!failure) return resolve()
      reject(
        Object.assign(new Error(failureMessage(stdout, stderr, failure.message)), {
          code: failure.code
        })
      )
    })
  })
}

// Like run, and calls onExec once the process replaces itself with another program, seen as a change of
// its /proc comm. pkexec execs its target in the same process once the password is accepted, so this
// is the only outside sign that the prompt is over. Linux only.
export function runUntilExec(
  command: string,
  args: string[],
  onExec: () => void,
  intervalMs = 200
): Promise<void> {
  return new Promise((resolve, reject) => {
    let exited = false
    let timer: NodeJS.Timeout | null = null
    const child = execFile(command, args, { encoding: 'utf8' }, (failure, stdout, stderr) => {
      exited = true
      if (timer) clearTimeout(timer)
      if (!failure) return resolve()
      reject(
        Object.assign(new Error(failureMessage(stdout, stderr, failure.message)), {
          code: failure.code
        })
      )
    })
    const pid = child.pid
    if (pid === undefined) return
    // Compared against the started program's name, not a first read, so an exec that happens before
    // the first poll, as when polkit still holds a recent authorization, is seen too. The kernel cuts
    // comm to 15 bytes.
    const started = basename(command).slice(0, 15)
    const poll = async (): Promise<void> => {
      if (exited) return
      let comm: string
      try {
        comm = (await readFile(`/proc/${pid}/comm`, 'utf8')).trim()
      } catch {
        return
      }
      if (exited) return
      if (comm !== started) {
        onExec()
        return
      }
      timer = setTimeout(() => void poll(), intervalMs)
    }
    void poll()
  })
}
