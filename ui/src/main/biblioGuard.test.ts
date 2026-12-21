// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { isBiblioFixed } from './biblioGuard.ts'

test('the category folders and the root are protected, in any spelling', () => {
  for (const path of [
    '',
    '.',
    'books',
    'books/',
    './laws',
    'handover',
    'scratchpad',
    'scratchpad/archive',
    'scratchpad//archive/',
    'scratchpad/task/..',
    'books/../laws'
  ])
    assert.equal(isBiblioFixed(path), true, path)
})

test('the index files are protected', () => {
  for (const path of ['handover/whiteboard.md', './laws/summary.md', 'handover//whiteboard.md'])
    assert.equal(isBiblioFixed(path), true, path)
})

test('entries inside the categories are not protected', () => {
  for (const path of [
    'books/toc.md',
    'scratchpad/task',
    'scratchpad/archive/task',
    'laws/rule.md',
    'handover/some-task.md'
  ])
    assert.equal(isBiblioFixed(path), false, path)
})

test('pastes and drops write only into a live scratchpad task or a toolbox item', async () => {
  const { isBiblioWriteTarget } = await import('../preload/biblioWriteTarget.ts')
  for (const dir of [
    'scratchpad/task',
    'scratchpad/task/images',
    'scratchpad/task/',
    'toolbox/item',
    'toolbox/item/sub'
  ]) {
    assert.equal(isBiblioWriteTarget(dir), true, dir)
  }
  for (const dir of [
    '',
    'scratchpad',
    'scratchpad/archive',
    'scratchpad/archive/old-task',
    'toolbox',
    'books',
    'books/vision',
    'laws',
    'handover',
    'scratchpad/task/../../books',
    'scratchpad/./task',
    'threads/x'
  ]) {
    assert.equal(isBiblioWriteTarget(dir), false, dir)
  }
})
