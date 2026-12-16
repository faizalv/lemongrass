// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// The files that index the folder they sit in, with the name the tree shows for them. Main lists
// and guards them and the renderer draws them, so both sides read this one list. books/toc.md is
// not here: the panel pins it above the tree. It imports nothing, so node --test loads it from
// either side's source.

export const WHITEBOARD_PATH = 'handover/whiteboard.md'

const INDEX_LABELS: Readonly<Record<string, string>> = {
  [WHITEBOARD_PATH]: 'Whiteboard',
  'laws/summary.md': 'Summary'
}

export function biblioIndexLabel(path: string): string | undefined {
  return Object.hasOwn(INDEX_LABELS, path) ? INDEX_LABELS[path] : undefined
}

export function isBiblioIndex(path: string): boolean {
  return biblioIndexLabel(path) !== undefined
}

// A sort step that puts a folder's index file above everything else in it, its folders included.
export function byIndexFirst(parent: string, a: string, b: string): number {
  return Number(isBiblioIndex(`${parent}/${b}`)) - Number(isBiblioIndex(`${parent}/${a}`))
}
