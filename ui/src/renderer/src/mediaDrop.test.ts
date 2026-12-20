// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  fileUrlToPath,
  isCompressible,
  projectFilePath,
  relativeFromNote,
  scaledSize
} from './mediaDrop.ts'

test('relativeFromNote climbs out of the task to a toolbox item', () => {
  assert.equal(
    relativeFromNote('scratchpad/some-task/notes.md', 'toolbox/shots/images/a.png'),
    '../../toolbox/shots/images/a.png'
  )
})

test('relativeFromNote stays inside a shared folder', () => {
  assert.equal(
    relativeFromNote('scratchpad/some-task/notes.md', 'scratchpad/some-task/images/a.png'),
    'images/a.png'
  )
  assert.equal(
    relativeFromNote('scratchpad/some-task/sub/x.md', 'scratchpad/some-task/b.mp4'),
    '../b.mp4'
  )
})

test('relativeFromNote encodes what would break a link target', () => {
  assert.equal(
    relativeFromNote('scratchpad/t/notes.md', 'toolbox/my item/shot (1)#2.png'),
    '../../toolbox/my%20item/shot%20%281%29%232.png'
  )
})

test('scaledSize keeps small images and scales the long edge down', () => {
  assert.deepEqual(scaledSize(800, 600), { width: 800, height: 600 })
  assert.deepEqual(scaledSize(6000, 4000), { width: 2560, height: 1707 })
  assert.deepEqual(scaledSize(1000, 5120), { width: 500, height: 2560 })
})

test('only raster formats that keep their look are compressed', () => {
  assert.equal(isCompressible('image/png'), true)
  assert.equal(isCompressible('image/jpeg'), true)
  assert.equal(isCompressible('image/webp'), true)
  assert.equal(isCompressible('image/gif'), false)
  assert.equal(isCompressible('image/svg+xml'), false)
})

test('fileUrlToPath reads host paths', () => {
  assert.equal(fileUrlToPath('file:///home/someone/a%20b.png', false), '/home/someone/a b.png')
  assert.equal(fileUrlToPath('file:///C:/Users/x/a.png', true), 'C:\\Users\\x\\a.png')
  assert.equal(fileUrlToPath('file:///home/x.png', true), null)
  assert.equal(fileUrlToPath('https://x/a.png', false), null)
})

test('projectFilePath joins the host way', () => {
  assert.equal(projectFilePath('/p/proj/', 'biblio/a.png', false), '/p/proj/biblio/a.png')
  assert.equal(projectFilePath('C:\\p\\proj', 'biblio/a.png', true), 'C:\\p\\proj\\biblio\\a.png')
})
