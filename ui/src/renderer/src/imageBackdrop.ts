// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Picks a checkerboard backdrop for an image whose transparent areas let the theme surface show
// through and hide its content, such as dark line art on the dark theme. Kept free of Vue and DOM
// imports so node --test can run it straight from source.

export type Rgb = readonly [number, number, number]

export interface Backdrop {
  base: Rgb
  alt: Rgb
}

// Below this share of see-through pixels an image is treated as opaque and needs no backdrop.
const MIN_TRANSPARENT_SHARE = 0.02
// A pixel at least half opaque counts as content the eye has to find against the backdrop.
const VISIBLE_ALPHA = 128
// WCAG's minimum contrast for graphics, reached by this share of the visible pixels.
const TARGET_CONTRAST = 3
const TARGET_SHARE = 0.9
const STEPS = 50
// How far the second checker tone sits from the first: enough to read as a pattern, not to compete.
const CHECKER_SHIFT = 0.06

const WHITE: Rgb = [255, 255, 255]
const BLACK: Rgb = [0, 0, 0]

function channel(value: number): number {
  const c = value / 255
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
}

export function luminance(color: Rgb): number {
  return 0.2126 * channel(color[0]) + 0.7152 * channel(color[1]) + 0.0722 * channel(color[2])
}

export function contrast(a: number, b: number): number {
  return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)
}

// The luminance of every visible pixel in RGBA data, or null when the image is opaque enough that
// nothing behind it shows.
export function visibleLuminances(data: ArrayLike<number>): Float64Array | null {
  const total = Math.floor(data.length / 4)
  if (total === 0) return null
  let transparent = 0
  const lums: number[] = []
  for (let i = 0; i + 3 < data.length; i += 4) {
    const alpha = data[i + 3]
    if (alpha < 250) transparent++
    if (alpha >= VISIBLE_ALPHA) lums.push(luminance([data[i], data[i + 1], data[i + 2]]))
  }
  if (transparent / total < MIN_TRANSPARENT_SHARE || lums.length === 0) return null
  return Float64Array.from(lums)
}

function passingShare(lums: Float64Array, background: number): number {
  let passing = 0
  for (const lum of lums) if (contrast(lum, background) >= TARGET_CONTRAST) passing++
  return passing / lums.length
}

function mix(from: Rgb, to: Rgb, t: number): Rgb {
  return [
    Math.round(from[0] + (to[0] - from[0]) * t),
    Math.round(from[1] + (to[1] - from[1]) * t),
    Math.round(from[2] + (to[2] - from[2]) * t)
  ]
}

function checker(base: Rgb): Backdrop {
  return { base, alt: mix(base, luminance(base) > 0.18 ? BLACK : WHITE, CHECKER_SHIFT) }
}

// Null when the surface already shows the content. Otherwise the backdrop nearest the surface,
// moved toward white or black, at which enough of the content reaches the target contrast; when
// no step gets there, as with content spanning dark to light, the step that shows the most of it.
export function pickBackdrop(lums: Float64Array | null, surface: Rgb): Backdrop | null {
  if (!lums || lums.length === 0) return null
  if (passingShare(lums, luminance(surface)) >= TARGET_SHARE) return null
  let best: { base: Rgb; share: number } | null = null
  for (let step = 1; step <= STEPS; step++) {
    const t = step / STEPS
    const lighter = mix(surface, WHITE, t)
    const darker = mix(surface, BLACK, t)
    const lighterShare = passingShare(lums, luminance(lighter))
    const darkerShare = passingShare(lums, luminance(darker))
    const pick =
      lighterShare >= darkerShare
        ? { base: lighter, share: lighterShare }
        : { base: darker, share: darkerShare }
    if (pick.share >= TARGET_SHARE) return checker(pick.base)
    if (!best || pick.share > best.share) best = pick
  }
  return best ? checker(best.base) : null
}
