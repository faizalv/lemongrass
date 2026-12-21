// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { reactive } from 'vue'
import {
  biblioClipboard,
  clearBiblioClipboard,
  clearClipboard,
  explorerClipboard,
  putOnBiblioClipboard,
  putOnClipboard,
  type TreeClipboard
} from './explorerOps'
import type { FileClipboardFiles, FileClipboardTree, ProjectOpError } from '../../preload/types'

// The trees' Copy, Cut and Paste use the system clipboard where main builds its file format, so
// files cross to and from the desktop file manager. Elsewhere they keep the in-app clipboard.
const PLATFORM = window.electron.process.platform
export const systemClipboardSupported =
  PLATFORM === 'linux' || PLATFORM === 'darwin' || PLATFORM === 'win32'

// What the system clipboard holds, reread when a menu opens, so Paste is enabled for files copied
// in another app, and when the window regains focus, so a cut marker drops once another app
// replaced or pasted the cut. On macOS and Windows each read runs a script, so focus rereads only
// while a cut is marked.
export const systemFiles = reactive<FileClipboardFiles>({
  mode: 'copy',
  paths: [],
  cutKnown: true,
  projectPaths: []
})

function samePaths(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((path, index) => path === b[index])
}

function isMarkedCut(store: TreeClipboard): boolean {
  return store.mode === 'cut' && store.projectPath !== null
}

// Finder and the URI list cannot say cut, so a cut lemongrass wrote there is known by its paths.
function holdsOwnCut(files: FileClipboardFiles): boolean {
  return [explorerClipboard, biblioClipboard].some(
    (store) => isMarkedCut(store) && samePaths(store.absolute, files.paths)
  )
}

// A row stays muted as cut only while the system clipboard still holds that very cut, since
// another app can replace it or paste it at any time.
function dropStaleCut(store: TreeClipboard, clear: () => void): void {
  if (!isMarkedCut(store)) return
  if (systemFiles.mode === 'cut' && samePaths(systemFiles.paths, store.absolute)) return
  clear()
}

// The files with mode 'cut' wherever the clipboard or lemongrass's own cut says so.
export async function refreshSystemFiles(projectPath = ''): Promise<FileClipboardFiles> {
  if (!systemClipboardSupported) return systemFiles
  const read = await window.api.fileClipboard.read(projectPath)
  const files: FileClipboardFiles = {
    ...read,
    mode: read.mode === 'cut' || (!read.cutKnown && holdsOwnCut(read)) ? 'cut' : 'copy'
  }
  Object.assign(systemFiles, files)
  dropStaleCut(explorerClipboard, clearClipboard)
  dropStaleCut(biblioClipboard, clearBiblioClipboard)
  return files
}

if (systemClipboardSupported) {
  window.addEventListener('focus', () => {
    if (PLATFORM === 'linux' || isMarkedCut(explorerClipboard) || isMarkedCut(biblioClipboard)) {
      void refreshSystemFiles()
    }
  })
}

// Puts tree rows on the clipboard. Returns an error to show, or null.
export async function putTreeFiles(
  projectPath: string,
  tree: FileClipboardTree,
  mode: 'cut' | 'copy',
  paths: string[]
): Promise<ProjectOpError | null> {
  const put = tree === 'biblio' ? putOnBiblioClipboard : putOnClipboard
  if (!systemClipboardSupported) {
    put(projectPath, mode, paths)
    return null
  }
  const result = await window.api.fileClipboard.write(projectPath, tree, paths, mode)
  if ('error' in result && result.error === 'unsupported') put(projectPath, mode, paths)
  if ('error' in result) return result.error === 'unsupported' ? null : result.error
  // A write in one tree replaces what the other tree had put there.
  if (tree === 'biblio') clearClipboard()
  else clearBiblioClipboard()
  put(projectPath, mode, paths, result.paths)
  Object.assign(systemFiles, { mode, paths: result.paths, cutKnown: true, projectPaths: [] })
  return null
}

// After a cut is pasted, its rows are no longer cut and the system clipboard lets it go.
export async function finishCut(files: FileClipboardFiles): Promise<void> {
  if (files.mode !== 'cut') return
  await window.api.fileClipboard.clearCut(files.paths)
  await refreshSystemFiles()
}
