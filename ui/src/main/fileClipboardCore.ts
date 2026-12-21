// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { isAbsolute, posix, win32 } from 'path'
import { fileURLToPath, pathToFileURL } from 'url'

// The formats file managers exchange files through, and the scripts that reach them where
// Electron's clipboard cannot. Kept free of electron so node --test loads it.

// Linux: GNOME's format carries copy or cut; the URI list is the freedesktop one KDE reads.
export const GNOME_FILES_FORMAT = 'x-special/gnome-copied-files'
export const URI_LIST_FORMAT = 'text/uri-list'

export type FileClipboardMode = 'copy' | 'cut'

// cutKnown is false when the format read cannot say cut, as the URI list and macOS cannot; a cut
// lemongrass itself wrote is then recognized by its paths.
export interface ClipboardFiles {
  mode: FileClipboardMode
  paths: string[]
  cutKnown: boolean
}

// Electron writes one raw format per write, each replacing the last, so a desktop gets the one
// format its file manager reads. Under KDE a cut therefore pastes as a copy.
export function writeFormatFor(desktop: string | undefined): string {
  const names = (desktop ?? '').toLowerCase().split(':')
  return names.includes('kde') ? URI_LIST_FORMAT : GNOME_FILES_FORMAT
}

export function encodeFiles(
  format: string,
  files: { mode: FileClipboardMode; paths: string[] }
): string {
  const uris = files.paths.map((path) => pathToFileURL(path).href)
  if (format === URI_LIST_FORMAT) return uris.map((uri) => `${uri}\r\n`).join('')
  return [files.mode, ...uris].join('\n')
}

function pathOfURI(line: string): string | null {
  if (!line.startsWith('file:')) return null
  try {
    const path = fileURLToPath(line)
    return isAbsolute(path) ? path : null
  } catch {
    return null
  }
}

function lines(text: string): string[] {
  return text
    .replace(/\0+$/, '')
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)
}

// Null when the text holds no local file, as for a remote URI or anything that is not a file list.
export function parseGnomeFiles(text: string): ClipboardFiles | null {
  const [head, ...rest] = lines(text)
  if (head !== 'copy' && head !== 'cut') return null
  const paths = rest.map(pathOfURI).filter((path): path is string => path !== null)
  return paths.length ? { mode: head, paths, cutKnown: true } : null
}

export function parseURIList(text: string): ClipboardFiles | null {
  const paths = lines(text)
    .filter((line) => !line.startsWith('#'))
    .map(pathOfURI)
    .filter((path): path is string => path !== null)
  return paths.length ? { mode: 'copy', paths, cutKnown: false } : null
}

// Each platform's own absolute test, so the parsers read the same under node --test on Linux.
function stringPaths(value: unknown, absolute: (path: string) => boolean): string[] {
  const list = Array.isArray(value) ? value : [value]
  return list.filter(
    (path): path is string => typeof path === 'string' && path !== '' && absolute(path)
  )
}

// macOS: JavaScript for Automation through osascript, since Electron's clipboard writes one item
// and Finder takes several files only as several file URL items. Each file is its own
// NSPasteboardItem holding its URL string. Several items written this way sometimes keep only the
// first once osascript exits, which the trees never meet since they write one row per Copy or Cut.
// The bridge returns counts as strings, hence Number(). Finder has no cut for files, so nothing
// marks one. The paths arrive as arguments, never inside the script text.
export const MAC_WRITE_SCRIPT = `ObjC.import('AppKit')
function run(argv) {
  const items = $.NSMutableArray.array
  for (const path of argv) {
    const item = $.NSPasteboardItem.alloc.init
    item.setStringForType($.NSURL.fileURLWithPath(path).absoluteString, 'public.file-url')
    items.addObject(item)
  }
  const board = $.NSPasteboard.generalPasteboard
  board.clearContents
  const written = board.writeObjects(items)
  const count = Number(board.pasteboardItems.count)
  return written && count === argv.length ? 'ok' : 'failed ' + count + '/' + argv.length
}`

export const MAC_READ_SCRIPT = `ObjC.import('AppKit')
function run() {
  const board = $.NSPasteboard.generalPasteboard
  const options = $({ NSPasteboardURLReadingFileURLsOnlyKey: true })
  const urls = board.readObjectsForClassesOptions($([$.NSURL]), options)
  const paths = []
  if (urls && !urls.isNil()) {
    const count = Number(urls.count)
    for (let i = 0; i < count; i++) paths.push(urls.objectAtIndex(i).path.js)
  }
  return JSON.stringify(paths)
}`

export function parseMacRead(stdout: string): ClipboardFiles | null {
  let value: unknown
  try {
    value = JSON.parse(stdout.trim())
  } catch {
    return null
  }
  const paths = stringPaths(value, posix.isAbsolute)
  return paths.length ? { mode: 'copy', paths, cutKnown: false } : null
}

// Windows: Windows PowerShell's .NET clipboard, since Electron cannot write CF_HDROP. Explorer
// reads copy or cut from Preferred DropEffect, 5 (copy and link) for a copy and 2 for a cut. The
// request and the answer travel as UTF-8 JSON in base64, so no path is ever quoted into the script
// and the console's code page never touches a name. SetDataObject with copy true keeps the data
// after the process exits. The clipboard needs a single-threaded apartment, so it runs with -STA.
function base64UTF8(text: string): string {
  return Buffer.from(text, 'utf8').toString('base64')
}

export function windowsWriteScript(files: { mode: FileClipboardMode; paths: string[] }): string {
  const request = base64UTF8(JSON.stringify({ mode: files.mode, paths: files.paths }))
  return `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$request = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('${request}')) | ConvertFrom-Json
$files = New-Object System.Collections.Specialized.StringCollection
foreach ($path in @($request.paths)) { [void]$files.Add([string]$path) }
$data = New-Object System.Windows.Forms.DataObject
$data.SetFileDropList($files)
$effect = if ($request.mode -eq 'cut') { 2 } else { 5 }
$data.SetData('Preferred DropEffect', (New-Object System.IO.MemoryStream(,[byte[]]@($effect, 0, 0, 0))))
[System.Windows.Forms.Clipboard]::SetDataObject($data, $true)
'ok'`
}

export const WINDOWS_READ_SCRIPT = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$paths = @()
$mode = 'copy'
$cutKnown = $false
if ([System.Windows.Forms.Clipboard]::ContainsFileDropList()) {
  $paths = @([System.Windows.Forms.Clipboard]::GetFileDropList())
  $stream = [System.Windows.Forms.Clipboard]::GetData('Preferred DropEffect')
  if ($stream -is [System.IO.Stream]) {
    $bytes = New-Object byte[] 4
    [void]$stream.Read($bytes, 0, 4)
    $cutKnown = $true
    if (($bytes[0] -band 2) -and -not ($bytes[0] -band 1)) { $mode = 'cut' }
  }
}
$json = ConvertTo-Json -Compress -InputObject @{ paths = $paths; mode = $mode; cutKnown = $cutKnown }
[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($json))`

export function parseWindowsRead(stdout: string): ClipboardFiles | null {
  let value: { paths?: unknown; mode?: unknown; cutKnown?: unknown }
  try {
    value = JSON.parse(Buffer.from(stdout.trim(), 'base64').toString('utf8'))
  } catch {
    return null
  }
  const paths = stringPaths(value?.paths, win32.isAbsolute)
  if (!paths.length) return null
  return {
    mode: value.mode === 'cut' ? 'cut' : 'copy',
    paths,
    cutKnown: value.cutKnown === true
  }
}

// powershell.exe -EncodedCommand takes the script as UTF-16LE in base64.
export function encodePowerShell(script: string): string {
  return Buffer.from(script, 'utf16le').toString('base64')
}

export interface ScriptCommand {
  file: string
  args: string[]
}

export function macScriptCommand(script: string, args: string[] = []): ScriptCommand {
  return { file: '/usr/bin/osascript', args: ['-l', 'JavaScript', '-e', script, ...args] }
}

// Named by its full path, so a powershell.exe planted earlier on PATH is never run.
export function windowsScriptCommand(
  script: string,
  systemRoot: string | undefined
): ScriptCommand {
  const root = systemRoot || 'C:\\Windows'
  return {
    file: `${root}\\System32\\WindowsPowerShell\\v1.0\\powershell.exe`,
    args: [
      '-NoProfile',
      '-NonInteractive',
      '-STA',
      '-ExecutionPolicy',
      'Bypass',
      '-EncodedCommand',
      encodePowerShell(script)
    ]
  }
}
