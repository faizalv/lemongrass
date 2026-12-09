// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { contrast, luminance, pickBackdrop, visibleLuminances, type Rgb } from './imageBackdrop.ts'

const DARK_SURFACE: Rgb = [24, 24, 27]
const LIGHT_SURFACE: Rgb = [250, 250, 250]

// RGBA data of `count` pixels of one color and alpha, joined into one image.
function pixels(...runs: [Rgb, number, number][]): number[] {
  const data: number[] = []
  for (const [[r, g, b], alpha, count] of runs) {
    for (let i = 0; i < count; i++) data.push(r, g, b, alpha)
  }
  return data
}

test('an opaque image needs no backdrop', () => {
  assert.equal(visibleLuminances(pixels([[0, 0, 0], 255, 100])), null)
})

test('a fully transparent image has nothing to show', () => {
  assert.equal(visibleLuminances(pixels([[0, 0, 0], 0, 100])), null)
})

test('dark content that already stands out on a light surface gets none', () => {
  const lums = visibleLuminances(pixels([[0, 0, 0], 255, 20], [[0, 0, 0], 0, 80]))
  assert.equal(pickBackdrop(lums, LIGHT_SURFACE), null)
})

test('dark content on the dark theme gets a lighter backdrop that reaches the contrast target', () => {
  const lums = visibleLuminances(pixels([[17, 17, 17], 255, 20], [[0, 0, 0], 0, 80]))
  const backdrop = pickBackdrop(lums, DARK_SURFACE)
  assert.ok(backdrop)
  const base = luminance(backdrop.base)
  assert.ok(base > luminance(DARK_SURFACE))
  assert.ok(contrast(luminance([17, 17, 17]), base) >= 3)
  // Only as far from the surface as needed: not pushed all the way to white.
  assert.ok(base < luminance([255, 255, 255]))
})

test('light content on the light theme gets a darker backdrop', () => {
  const lums = visibleLuminances(pixels([[245, 245, 245], 255, 20], [[0, 0, 0], 0, 80]))
  const backdrop = pickBackdrop(lums, LIGHT_SURFACE)
  assert.ok(backdrop)
  assert.ok(luminance(backdrop.base) < luminance(LIGHT_SURFACE))
  assert.ok(contrast(luminance([245, 245, 245]), luminance(backdrop.base)) >= 3)
})

test('content from black to white settles on a middle tone that shows both', () => {
  const lums = visibleLuminances(
    pixels([[0, 0, 0], 255, 10], [[255, 255, 255], 255, 10], [[0, 0, 0], 0, 80])
  )
  const backdrop = pickBackdrop(lums, DARK_SURFACE)
  assert.ok(backdrop)
  const base = luminance(backdrop.base)
  assert.ok(contrast(0, base) >= 3)
  assert.ok(contrast(1, base) >= 3)
})

test('the two checker tones are close but not equal', () => {
  const lums = visibleLuminances(pixels([[17, 17, 17], 255, 20], [[0, 0, 0], 0, 80]))
  const backdrop = pickBackdrop(lums, DARK_SURFACE)
  assert.ok(backdrop)
  const ratio = contrast(luminance(backdrop.base), luminance(backdrop.alt))
  assert.ok(ratio > 1 && ratio < 1.5)
})
