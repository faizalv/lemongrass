// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { clipboard, ipcMain } from 'electron'
import { execFile } from 'child_process'
import { realpathSync } from 'fs'
import { basename, dirname, join, resolve, sep } from 'path'
import {
  encodeFiles,
  GNOME_FILES_FORMAT,
  macScriptCommand,
  MAC_READ_SCRIPT,
  MAC_WRITE_SCRIPT,
  parseGnomeFiles,
  parseMacRead,
  parseURIList,
  parseWindowsRead,
  URI_LIST_FORMAT,
  WINDOWS_READ_SCRIPT,
  windowsScriptCommand,
  windowsWriteScript,
  writeFormatFor,
  type ClipboardFiles,
  type FileClipboardMode,
  type ScriptCommand
} from './fileClipboardCore'
import { resolveEntry, toRelative } from './projectFilesCore'
import type {
  FileClipboardFiles,
  FileClipboardTree,
  FileClipboardWriteResult
} from '../preload/types'

// The trees' Copy, Cut and Paste go through the system clipboard in the file manager's own format,
// so files cross to and from Nautilus, Finder and Explorer. Linux goes through Electron's raw
// formats; on Wayland a write needs the window focused, which the click or key behind it always
// gives. macOS and Windows go through a script (fileClipboardCore.ts), since Electron can write
// neither several file URLs nor CF_HDROP.
const PLATFORM = process.platform
const SUPPORTED = PLATFORM === 'linux' || PLATFORM === 'darwin' || PLATFORM === 'win32'
const SCRIPT_TIMEOUT_MS = 15_000

const EMPTY: FileClipboardFiles = { mode: 'copy', paths: [], cutKnown: true, projectPaths: [] }

function runScript(command: ScriptCommand): Promise<string | null> {
  return new Promise((done) => {
    execFile(
      command.file,
      command.args,
      { timeout: SCRIPT_TIMEOUT_MS, windowsHide: true, maxBuffer: 16 * 1024 * 1024 },
      (error, stdout) => done(error ? null : stdout)
    )
  })
}

function windowsPowerShell(script: string): Promise<string | null> {
  return runScript(windowsScriptCommand(script, process.env.SystemRoot))
}

function macScript(script: string, args: string[] = []): Promise<string | null> {
  return runScript(macScriptCommand(script, args))
}

async function writeFiles(mode: FileClipboardMode, paths: string[]): Promise<boolean> {
  if (PLATFORM === 'darwin') return (await macScript(MAC_WRITE_SCRIPT, paths))?.trim() === 'ok'
  if (PLATFORM === 'win32') {
    return (await windowsPowerShell(windowsWriteScript({ mode, paths })))?.trim() === 'ok'
  }
  const format = writeFormatFor(process.env.XDG_CURRENT_DESKTOP)
  clipboard.writeBuffer(format, Buffer.from(encodeFiles(format, { mode, paths }), 'utf8'))
  return true
}

function treeRoot(projectPath: string, tree: FileClipboardTree): string | null {
  if (typeof projectPath !== 'string') return null
  try {
    return realpathSync(tree === 'biblio' ? join(projectPath, 'biblio') : projectPath)
  } catch {
    return null
  }
}

async function readFiles(): Promise<ClipboardFiles | null> {
  if (PLATFORM === 'darwin') {
    const stdout = await macScript(MAC_READ_SCRIPT)
    return stdout === null ? null : parseMacRead(stdout)
  }
  if (PLATFORM === 'win32') {
    const stdout = await windowsPowerShell(WINDOWS_READ_SCRIPT)
    return stdout === null ? null : parseWindowsRead(stdout)
  }
  const formats = clipboard.availableFormats()
  if (formats.includes(GNOME_FILES_FORMAT)) {
    const files = parseGnomeFiles(clipboard.readBuffer(GNOME_FILES_FORMAT).toString('utf8'))
    if (files) return files
  }
  if (formats.includes(URI_LIST_FORMAT)) {
    return parseURIList(clipboard.readBuffer(URI_LIST_FORMAT).toString('utf8'))
  }
  return null
}

// The project-relative path of an absolute one inside the project, biblio/ included, so the
// renderer can retarget the tabs of a file a paste moves. Only the folders above it are followed.
function projectPathOf(root: string | null, path: string): string | null {
  if (!root) return null
  let absolute: string
  try {
    absolute = join(realpathSync(dirname(resolve(path))), basename(path))
  } catch {
    return null
  }
  return absolute.startsWith(root + sep) ? toRelative(root, absolute) : null
}

function samePaths(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((path, index) => path === b[index])
}

export function registerFileClipboardHandlers(): void {
  ipcMain.handle(
    'fileClipboard:write',
    async (
      _event,
      projectPath: string,
      tree: FileClipboardTree,
      relPaths: string[],
      mode: 'copy' | 'cut'
    ): Promise<FileClipboardWriteResult> => {
      if (!SUPPORTED) return { error: 'unsupported' }
      if (mode !== 'copy' && mode !== 'cut') return { error: 'failed' }
      const root = treeRoot(projectPath, tree)
      if (!root || !Array.isArray(relPaths) || relPaths.length === 0) return { error: 'notFound' }
      const paths: string[] = []
      for (const relPath of relPaths) {
        const absolute = resolveEntry(root, relPath)
        if (!absolute) return { error: 'outside' }
        paths.push(absolute)
      }
      return (await writeFiles(mode, paths)) ? { ok: true, paths } : { error: 'failed' }
    }
  )

  ipcMain.handle('fileClipboard:read', async (_event, projectPath: string) => {
    if (!SUPPORTED) return EMPTY
    const files = await readFiles()
    if (!files) return EMPTY
    const root = treeRoot(projectPath, 'project')
    const result: FileClipboardFiles = {
      ...files,
      projectPaths: files.paths.map((path) => projectPathOf(root, path))
    }
    return result
  })

  // After a cut is pasted its paths are gone, so the clipboard is emptied, as file managers do,
  // but only while it still holds those paths.
  ipcMain.handle('fileClipboard:clearCut', async (_event, paths: string[]): Promise<void> => {
    if (!SUPPORTED || !Array.isArray(paths)) return
    const files = await readFiles()
    if (files && samePaths(files.paths, paths)) clipboard.clear()
  })
}
