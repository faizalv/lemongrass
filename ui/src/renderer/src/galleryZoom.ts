// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Zoom and pan of the gallery's stage image, kept free of Vue and Electron imports so node --test
// can run it straight from source.

// `scale` is relative to the image's fitted size; `x` and `y` move it in CSS pixels. The image is
// scaled around its own center, so every offset here is measured from that center.
export interface ZoomView {
  scale: number
  x: number
  y: number
}

export const FIT_VIEW: Readonly<ZoomView> = { scale: 1, x: 0, y: 0 }
export const MIN_SCALE = 0.25
export const MAX_SCALE = 32

// A mouse notch arrives as about 100 pixels and a trackpad pinch as a few, so the factor grows
// with the delta: a notch zooms by about a fifth and a pinch follows the fingers smoothly.
export function wheelFactor(deltaY: number, deltaMode: number): number {
  const pixels = deltaMode === 1 ? deltaY * 16 : deltaMode === 2 ? deltaY * 400 : deltaY
  return Math.exp(-pixels * 0.002)
}

// Zooms by `factor` keeping the image point under the cursor where it is; `offsetX` and `offsetY`
// are the cursor's distance from the untransformed image center. At fit size or smaller the image
// has nothing to pan to, so it is centered again.
export function zoomAt(view: ZoomView, factor: number, offsetX: number, offsetY: number): ZoomView {
  const scale = Math.min(MAX_SCALE, Math.max(MIN_SCALE, view.scale * factor))
  if (scale <= 1) return { scale, x: 0, y: 0 }
  const ratio = scale / view.scale
  return {
    scale,
    x: offsetX - ratio * (offsetX - view.x),
    y: offsetY - ratio * (offsetY - view.y)
  }
}

export function isFit(view: ZoomView): boolean {
  return view.scale === 1 && view.x === 0 && view.y === 0
}
