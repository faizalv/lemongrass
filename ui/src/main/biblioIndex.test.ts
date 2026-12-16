// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { biblioIndexLabel, byIndexFirst, isBiblioIndex } from '../preload/biblioIndex.ts'

test('the index file sorts above the files and folders beside it', () => {
  const sorted = (parent: string, names: string[]): string[] =>
    [...names].sort((a, b) => byIndexFirst(parent, a, b) || a.localeCompare(b))
  assert.deepEqual(sorted('handover', ['archive', 'a.md', 'whiteboard.md', 'z.md']), [
    'whiteboard.md',
    'a.md',
    'archive',
    'z.md'
  ])
  assert.deepEqual(sorted('laws', ['a.md', 'summary.md']), ['summary.md', 'a.md'])
})

test('only the index files of their own folder count', () => {
  assert.equal(biblioIndexLabel('handover/whiteboard.md'), 'Whiteboard')
  assert.equal(biblioIndexLabel('laws/summary.md'), 'Summary')
  for (const path of ['handover/summary.md', 'scratchpad/x/whiteboard.md', 'toString'])
    assert.equal(isBiblioIndex(path), false, path)
})
