// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { reactive } from 'vue'
import type { GitFileGroup, ProjectOpError } from '../../preload/types'

// What Cut or Copy put aside, for one project. Where the system file clipboard is built
// (systemFileClipboard.ts) Paste reads that instead, and this only marks cut rows, with absolute
// holding the paths written there; elsewhere it is the whole clipboard, kept in the renderer.
export interface TreeClipboard {
  projectPath: string | null
  mode: 'cut' | 'copy'
  paths: string[]
  absolute: string[]
}

export const explorerClipboard = reactive<TreeClipboard>({
  projectPath: null,
  mode: 'copy',
  paths: [],
  absolute: []
})

export function putOnClipboard(
  projectPath: string,
  mode: 'cut' | 'copy',
  paths: string[],
  absolute: string[] = []
): void {
  explorerClipboard.projectPath = projectPath
  explorerClipboard.mode = mode
  explorerClipboard.paths = paths
  explorerClipboard.absolute = absolute
}

export function clearClipboard(): void {
  explorerClipboard.projectPath = null
  explorerClipboard.paths = []
  explorerClipboard.absolute = []
}

// The Biblio tree's own: its paths are biblio-relative, so without the system clipboard they
// never paste into the Files tree or the other way round.
export const biblioClipboard = reactive<TreeClipboard>({
  projectPath: null,
  mode: 'copy',
  paths: [],
  absolute: []
})

export function putOnBiblioClipboard(
  projectPath: string,
  mode: 'cut' | 'copy',
  paths: string[],
  absolute: string[] = []
): void {
  biblioClipboard.projectPath = projectPath
  biblioClipboard.mode = mode
  biblioClipboard.paths = paths
  biblioClipboard.absolute = absolute
}

export function clearBiblioClipboard(): void {
  biblioClipboard.projectPath = null
  biblioClipboard.paths = []
  biblioClipboard.absolute = []
}

const OP_ERRORS: Record<ProjectOpError | 'protected' | 'notWritable', string> = {
  exists: 'A file or folder with that name is already there.',
  notFound: 'That file or folder no longer exists.',
  outside: 'That path is outside the project.',
  invalidName: 'That name cannot be used here.',
  intoItself: 'A folder cannot go into itself.',
  failed: 'The file operation failed.',
  protected: 'The biblio category folders stay where they are.',
  notWritable: 'Files go only into a scratchpad task or a toolbox item.'
}

export function opErrorText(error: ProjectOpError | 'protected' | 'notWritable'): string {
  return OP_ERRORS[error]
}

export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return `${value < 10 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`
}

// The git panel's letters and colors for a change, so the explorer reads the same way.
export const GIT_MARKS: Record<GitFileGroup, { letter: string; color: string; title: string }> = {
  conflicted: { letter: '!', color: 'var(--color-warning)', title: 'Conflicted' },
  changed: { letter: 'M', color: 'var(--color-info)', title: 'Modified' },
  renamed: { letter: 'R', color: 'var(--color-info)', title: 'Renamed' },
  stagedNew: { letter: 'A', color: 'var(--color-success)', title: 'Added' },
  unstagedNew: { letter: 'U', color: 'var(--color-error)', title: 'Untracked' },
  deleted: { letter: 'D', color: 'var(--color-deleted)', title: 'Deleted' }
}

// A folder shows the most pressing change below it.
const GIT_RANK: GitFileGroup[] = [
  'conflicted',
  'unstagedNew',
  'changed',
  'renamed',
  'stagedNew',
  'deleted'
]

// Git reports paths from the repository root; prefix is the project root's place in it ('' at
// the repository root, else 'sub/dir/'), so files outside the project drop out.
export function gitMarksByPath(
  files: { path: string; group: GitFileGroup }[],
  prefix = ''
): Map<string, GitFileGroup> {
  const marks = new Map<string, GitFileGroup>()
  const stronger = (a: GitFileGroup, b: GitFileGroup | undefined): boolean =>
    b === undefined || GIT_RANK.indexOf(a) < GIT_RANK.indexOf(b)
  for (const file of files) {
    if (!file.path.startsWith(prefix)) continue
    const path = file.path.slice(prefix.length)
    marks.set(path, file.group)
    for (let at = path.lastIndexOf('/'); at > 0; at = path.lastIndexOf('/', at - 1)) {
      const dir = path.slice(0, at)
      if (stronger(file.group, marks.get(dir))) marks.set(dir, file.group)
    }
  }
  return marks
}
