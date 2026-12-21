// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Round trip of the trees' system file clipboard on a real macOS or Windows host: writes files with
// the scripts and command lines the app runs (fileClipboardCore.ts), reads them back and compares.
// Usage: node smoke/fileClipboard.ts. It replaces the clipboard, so run it on a CI runner.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import {
  MAC_READ_SCRIPT,
  MAC_WRITE_SCRIPT,
  macScriptCommand,
  parseMacRead,
  parseWindowsRead,
  WINDOWS_READ_SCRIPT,
  windowsScriptCommand,
  windowsWriteScript,
  type ClipboardFiles,
  type FileClipboardMode,
  type ScriptCommand
} from '../src/main/fileClipboardCore.ts'

function run(command: ScriptCommand): string {
  return execFileSync(command.file, command.args, { encoding: 'utf8', windowsHide: true })
}

function write(mode: FileClipboardMode, paths: string[]): void {
  const command =
    process.platform === 'darwin'
      ? macScriptCommand(MAC_WRITE_SCRIPT, paths)
      : windowsScriptCommand(windowsWriteScript({ mode, paths }), process.env.SystemRoot)
  const answer = run(command).trim()
  if (answer !== 'ok') throw new Error(`write answered ${JSON.stringify(answer)}`)
}

function read(): ClipboardFiles | null {
  return process.platform === 'darwin'
    ? parseMacRead(run(macScriptCommand(MAC_READ_SCRIPT)))
    : parseWindowsRead(run(windowsScriptCommand(WINDOWS_READ_SCRIPT, process.env.SystemRoot)))
}

function real(paths: string[]): string[] {
  return paths.map((path) => realpathSync(path))
}

function check(label: string, ok: boolean, detail: unknown): void {
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${label}`)
  if (!ok) {
    console.log(JSON.stringify(detail, null, 2))
    process.exitCode = 1
  }
}

if (process.platform !== 'darwin' && process.platform !== 'win32') {
  console.log('fileClipboard smoke: macOS and Windows only')
  process.exit(0)
}

const dir = mkdtempSync(join(tmpdir(), 'lg-clipboard-'))
const paths = ['a b.txt', "it's données ü.md"].map((name) => {
  const path = join(dir, name)
  writeFileSync(path, name)
  return path
})

for (const mode of ['copy', 'cut'] as const) {
  write(mode, paths)
  const files = read()
  const samePaths = !!files && JSON.stringify(real(files.paths)) === JSON.stringify(real(paths))
  check(`${mode}: both files read back`, samePaths, { wrote: paths, read: files })
  if (process.platform === 'win32') {
    check(`${mode}: drop effect read back`, files?.mode === mode && files.cutKnown, files)
  } else {
    check(`${mode}: Finder has no cut`, files?.mode === 'copy' && !files.cutKnown, files)
  }
}
