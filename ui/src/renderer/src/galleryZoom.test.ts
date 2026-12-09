// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { FIT_VIEW, isFit, MAX_SCALE, MIN_SCALE, wheelFactor, zoomAt } from './galleryZoom.ts'

test('wheelFactor zooms in on scroll up, out on scroll down, and reads line deltas as pixels', () => {
  assert.ok(wheelFactor(-100, 0) > 1)
  assert.ok(wheelFactor(100, 0) < 1)
  assert.equal(wheelFactor(0, 0), 1)
  assert.equal(wheelFactor(3, 1), wheelFactor(48, 0))
})

test('zoomAt keeps the point under the cursor in place', () => {
  const start = { scale: 2, x: 10, y: -20 }
  const cursor = { x: 80, y: 40 }
  const imagePoint = (v: typeof start): [number, number] => [
    (cursor.x - v.x) / v.scale,
    (cursor.y - v.y) / v.scale
  ]
  const next = zoomAt(start, 1.5, cursor.x, cursor.y)
  assert.equal(next.scale, 3)
  const [ax, ay] = imagePoint(start)
  const [bx, by] = imagePoint(next)
  assert.ok(Math.abs(ax - bx) < 1e-9)
  assert.ok(Math.abs(ay - by) < 1e-9)
})

test('zoomAt clamps the scale and centers the image at fit size or smaller', () => {
  assert.equal(zoomAt(FIT_VIEW, 1000, 50, 50).scale, MAX_SCALE)
  assert.deepEqual(zoomAt({ scale: 3, x: 40, y: 40 }, 0.001, 50, 50), {
    scale: MIN_SCALE,
    x: 0,
    y: 0
  })
  assert.deepEqual(zoomAt({ scale: 2, x: 40, y: 40 }, 0.5, 50, 50), { scale: 1, x: 0, y: 0 })
})

test('isFit is true only for the fitted, centered view', () => {
  assert.equal(isFit(FIT_VIEW), true)
  assert.equal(isFit({ scale: 1, x: 5, y: 0 }), false)
  assert.equal(isFit({ scale: 2, x: 0, y: 0 }), false)
})
