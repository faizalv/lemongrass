// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// The biblio folders a paste or a drop may write into: a live scratchpad task and an existing
// toolbox item, at any depth. Books, laws and handovers are knowledge models are told to follow,
// and moving a chapter or a law also means updating books/toc.md or laws/summary.md, which only
// the models' write procedures do, so the tree never puts files there. Main enforces it and the
// renderer draws it, so both read this rule. It imports nothing, so node --test loads it.
export function isBiblioWriteTarget(relDir: string): boolean {
  if (typeof relDir !== 'string') return false
  const segments = relDir.split('/').filter(Boolean)
  if (segments.some((segment) => segment === '.' || segment === '..' || segment.includes('\\'))) {
    return false
  }
  const [category, folder] = segments
  if (folder === undefined) return false
  if (category === 'scratchpad') return folder !== 'archive'
  return category === 'toolbox'
}
