// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { moveWhiteboardRow } from '../preload/whiteboardRows.ts'
import { moveWhiteboardRowIn } from './whiteboardFile.ts'

const BOARD = '1. a [x,y] -> a.md\n2. b [blocked] -> b.md\n3. c -> c.md\n'

test('a row moves up or down and every row is numbered again', () => {
  assert.equal(
    moveWhiteboardRow(BOARD, 2, 0),
    '1. c -> c.md\n2. a [x,y] -> a.md\n3. b [blocked] -> b.md\n'
  )
  assert.equal(
    moveWhiteboardRow(BOARD, 0, 1),
    '1. b [blocked] -> b.md\n2. a [x,y] -> a.md\n3. c -> c.md\n'
  )
})

test('lines that are not rows keep their place', () => {
  const raw = '# Whiteboard\n\n1. a [x] -> a.md\na loose note\n7. b [y] -> b.md'
  assert.equal(
    moveWhiteboardRow(raw, 1, 0),
    '# Whiteboard\n\n1. b [y] -> b.md\na loose note\n2. a [x] -> a.md'
  )
})

test('line endings stay with the line, not the row', () => {
  assert.equal(
    moveWhiteboardRow('1. a [x] -> a.md\r\n2. b [y] -> b.md', 1, 0),
    '1. b [y] -> b.md\r\n2. a [x] -> a.md'
  )
})

test('a position without a row moves nothing', () => {
  for (const [from, to] of [
    [3, 0],
    [0, 3],
    [-1, 0],
    [0, 0.5]
  ])
    assert.equal(moveWhiteboardRow(BOARD, from, to), null)
})

test('a move is written, and refused when the file changed since it was shown', () => {
  const dir = mkdtempSync(join(tmpdir(), 'lg-whiteboard-'))
  const file = join(dir, 'whiteboard.md')
  try {
    writeFileSync(file, BOARD)
    const moved = '1. b [blocked] -> b.md\n2. a [x,y] -> a.md\n3. c -> c.md\n'
    assert.deepEqual(moveWhiteboardRowIn(file, BOARD, 1, 0), { content: moved })
    assert.equal(readFileSync(file, 'utf-8'), moved)
    assert.deepEqual(moveWhiteboardRowIn(file, BOARD, 1, 0), { error: 'changed' })
    assert.deepEqual(moveWhiteboardRowIn(file, moved, 9, 0), { error: 'failed' })
    assert.equal(readFileSync(file, 'utf-8'), moved)
    assert.deepEqual(moveWhiteboardRowIn(join(dir, 'none.md'), '', 0, 1), { error: 'failed' })
  } finally {
    rmSync(dir, { recursive: true })
  }
})
