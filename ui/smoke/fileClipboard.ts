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
import { sameFilePaths } from '../src/preload/sameFilePaths.ts'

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

function matches(files: ClipboardFiles | null, paths: string[]): boolean {
  return !!files && sameFilePaths(real(files.paths), real(paths))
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

// The trees write one row per Copy or Cut, so that is what must pass. Several files written by
// osascript, which exits right after, sometimes keep only the first item on macOS, so there the
// several-file write is only reported, with two ways of making it stick to compare.
function roundTrip(label: string, mode: FileClipboardMode, wrote: string[]): boolean {
  write(mode, wrote)
  const files = read()
  const ok = matches(files, wrote)
  check(`${label} ${mode}: read back`, ok, { wrote, read: files })
  if (process.platform === 'win32') {
    check(
      `${label} ${mode}: drop effect read back`,
      files?.mode === mode && !!files?.cutKnown,
      files
    )
  } else {
    check(`${label} ${mode}: Finder has no cut`, files?.mode === 'copy' && !files?.cutKnown, files)
  }
  return ok
}

for (const mode of ['copy', 'cut'] as const) {
  paths.forEach((path, index) => roundTrip(`file ${index + 1}`, mode, [path]))
}

if (process.platform === 'win32') {
  for (const mode of ['copy', 'cut'] as const) roundTrip('both files', mode, paths)
}

if (process.platform === 'darwin') {
  const MAC_COUNTS_SCRIPT = `ObjC.import('AppKit')
function run() {
  const board = $.NSPasteboard.generalPasteboard
  const options = $({ NSPasteboardURLReadingFileURLsOnlyKey: true })
  const urls = board.readObjectsForClassesOptions($([$.NSURL]), options)
  const list = board.propertyListForType('NSFilenamesPboardType')
  return JSON.stringify({
    items: Number(board.pasteboardItems.count),
    urls: urls && !urls.isNil() ? Number(urls.count) : 0,
    filenames: list && !list.isNil() ? Number(list.count) : 0
  })
}`
  const variants: Record<string, string> = {
    shipped: MAC_WRITE_SCRIPT,
    pauseBeforeExit: MAC_WRITE_SCRIPT.replace(
      '  return written && count',
      '  delay(0.5)\n  return written && count'
    ),
    filenamesList: `ObjC.import('AppKit')
function run(argv) {
  const board = $.NSPasteboard.generalPasteboard
  board.clearContents
  board.setPropertyListForType($(argv), 'NSFilenamesPboardType')
  return 'ok'
}`
  }
  for (const [name, script] of Object.entries(variants)) {
    const results: string[] = []
    for (let i = 0; i < 6; i++) {
      run(macScriptCommand(script, paths))
      results.push(run(macScriptCommand(MAC_COUNTS_SCRIPT)).trim())
    }
    console.log(`info variant ${name} after exit: ${results.join(' ')}`)
  }
}
