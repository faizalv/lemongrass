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

// What the general pasteboard holds, item by item, printed when a read does not match.
const MAC_ITEMS_SCRIPT = `ObjC.import('AppKit')
function run() {
  const board = $.NSPasteboard.generalPasteboard
  const items = board.pasteboardItems
  const out = { changeCount: board.changeCount, items: [] }
  for (let i = 0; i < Number(items.count); i++) {
    const types = items.objectAtIndex(i).types
    const names = []
    for (let j = 0; j < Number(types.count); j++) names.push(types.objectAtIndex(j).js)
    out.items.push(names)
  }
  return JSON.stringify(out)
}`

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

function pause(ms: number): void {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms)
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

// Ways of writing several files, compared by the items each leaves on the pasteboard, so a
// failing write can be traced. Only reported, never failing the run.
const MAC_WRITE_VARIANTS: Record<string, string> = {
  bridgedArray: `ObjC.import('AppKit')
function run(argv) {
  const board = $.NSPasteboard.generalPasteboard
  board.clearContents
  board.writeObjects($(argv.map((path) => $.NSURL.fileURLWithPath(path))))
  return JSON.stringify({ argc: argv.length, items: board.pasteboardItems.count })
}`,
  mutableArrayOfURLs: `ObjC.import('AppKit')
function run(argv) {
  const urls = $.NSMutableArray.array
  for (const path of argv) urls.addObject($.NSURL.fileURLWithPath(path))
  const board = $.NSPasteboard.generalPasteboard
  board.clearContents
  board.writeObjects(urls)
  return JSON.stringify({ argc: argv.length, items: board.pasteboardItems.count })
}`,
  shipped: MAC_WRITE_SCRIPT
}

if (process.platform === 'darwin') {
  for (const [name, script] of Object.entries(MAC_WRITE_VARIANTS)) {
    for (let i = 0; i < 3; i++) {
      const inside = run(macScriptCommand(script, paths)).trim()
      const after = run(macScriptCommand(MAC_ITEMS_SCRIPT)).trim()
      console.log(`variant ${name}: inside ${inside}, after exit ${after}`)
    }
  }
}

for (const mode of ['copy', 'cut'] as const) {
  write(mode, paths)
  const pasteboard = process.platform === 'darwin' ? run(macScriptCommand(MAC_ITEMS_SCRIPT)) : ''
  const files = read()
  const later: (string[] | null)[] = []
  if (!matches(files, paths)) {
    for (let i = 0; i < 4; i++) {
      pause(500)
      later.push(read()?.paths ?? null)
    }
  }
  check(`${mode}: both files read back`, matches(files, paths), {
    wrote: paths,
    read: files,
    pasteboard: pasteboard.trim(),
    readsEvery500ms: later
  })
  if (process.platform === 'win32') {
    check(`${mode}: drop effect read back`, files?.mode === mode && files.cutKnown, files)
  } else {
    check(`${mode}: Finder has no cut`, files?.mode === 'copy' && !files.cutKnown, files)
  }
}
