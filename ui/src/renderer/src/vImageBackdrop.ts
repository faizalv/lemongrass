// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { watch, type Directive } from 'vue'
import { appearance } from './appearance'
import { pickBackdrop, visibleLuminances, type Backdrop, type Rgb } from './imageBackdrop'

// Draws the adaptive transparency backdrop behind every image the app shows. Templates use the
// v-image-backdrop directive; HTML rendered as a string, like the markdown reader's, calls
// syncImageBackdrops on its container after each render.

const SAMPLE_SIZE = 64
const CHECKER_SIZE = '16px 16px'
const CACHE_LIMIT = 300

// Sampling decodes the image once more, so the result is kept per URL; a rewritten file gets a new
// URL through its version parameter and is sampled again.
const samples = new Map<string, Promise<Float64Array | null>>()
const attached = new Set<HTMLImageElement>()
const shown = new WeakMap<HTMLImageElement, Backdrop | null>()
const listening = new WeakSet<HTMLImageElement>()

let colorCanvas: CanvasRenderingContext2D | null = null

// Images from the app's own schemes are served through Electron's protocol.handle, whose responses
// a canvas may read from the app page without CORS headers. Any read that still fails leaves the
// image without a backdrop.
function sample(src: string): Promise<Float64Array | null> {
  const cached = samples.get(src)
  if (cached) return cached
  const pending = new Promise<Float64Array | null>((resolve) => {
    const image = new Image()
    image.decoding = 'async'
    image.onload = () => {
      try {
        const canvas = document.createElement('canvas')
        canvas.width = SAMPLE_SIZE
        canvas.height = SAMPLE_SIZE
        const context = canvas.getContext('2d', { willReadFrequently: true })
        if (!context) return resolve(null)
        context.drawImage(image, 0, 0, SAMPLE_SIZE, SAMPLE_SIZE)
        resolve(visibleLuminances(context.getImageData(0, 0, SAMPLE_SIZE, SAMPLE_SIZE).data))
      } catch {
        resolve(null)
      }
    }
    image.onerror = () => resolve(null)
    image.src = src
  })
  samples.set(src, pending)
  if (samples.size > CACHE_LIMIT) samples.delete(samples.keys().next().value as string)
  return pending
}

// Any CSS color, including the oklch tokens, resolved to sRGB bytes by painting one pixel.
function toRgb(color: string): Rgb | null {
  colorCanvas ??= document.createElement('canvas').getContext('2d', { willReadFrequently: true })
  if (!colorCanvas) return null
  colorCanvas.clearRect(0, 0, 1, 1)
  colorCanvas.fillStyle = color
  colorCanvas.fillRect(0, 0, 1, 1)
  const [r, g, b, a] = colorCanvas.getImageData(0, 0, 1, 1).data
  return a === 0 ? null : [r, g, b]
}

// The color that shows through the image's transparent areas: the nearest ancestor background.
function surfaceBehind(img: HTMLElement): Rgb | null {
  for (let el = img.parentElement; el; el = el.parentElement) {
    const rgb = toRgb(getComputedStyle(el).backgroundColor)
    if (rgb) return rgb
  }
  return null
}

function css([r, g, b]: Rgb): string {
  return `rgb(${r} ${g} ${b})`
}

function paint(img: HTMLImageElement): void {
  const backdrop = shown.get(img)
  if (!backdrop) {
    img.style.removeProperty('background-color')
    img.style.removeProperty('background-image')
    img.style.removeProperty('background-size')
    return
  }
  const alt = css(backdrop.alt)
  img.style.backgroundColor = css(backdrop.base)
  img.style.backgroundImage = `conic-gradient(${alt} 25%, transparent 0 50%, ${alt} 0 75%, transparent 0)`
  img.style.backgroundSize = CHECKER_SIZE
}

async function measure(img: HTMLImageElement): Promise<void> {
  const src = img.currentSrc || img.src
  if (!src || !img.complete || img.naturalWidth === 0) return
  const lums = await sample(src)
  if ((img.currentSrc || img.src) !== src || !attached.has(img)) return
  const surface = surfaceBehind(img)
  shown.set(img, surface ? pickBackdrop(lums, surface) : null)
  paint(img)
}

function onLoad(event: Event): void {
  void measure(event.currentTarget as HTMLImageElement)
}

export function attachImageBackdrop(img: HTMLImageElement): void {
  attached.add(img)
  if (!listening.has(img)) {
    img.addEventListener('load', onLoad)
    listening.add(img)
  }
  void measure(img)
}

export function detachImageBackdrop(img: HTMLImageElement): void {
  attached.delete(img)
  img.removeEventListener('load', onLoad)
  listening.delete(img)
}

// Attaches every image inside a container whose HTML was just rendered and forgets the ones that
// left the page with the previous render.
export function syncImageBackdrops(container: HTMLElement): void {
  for (const img of attached) if (!img.isConnected) detachImageBackdrop(img)
  for (const img of container.querySelectorAll('img')) {
    if (!attached.has(img)) attachImageBackdrop(img)
  }
}

// The surface behind an image changes with the theme, so every shown image is measured again; the
// pixel sample itself is cached and not redone.
watch(
  () => appearance.scheme,
  () => {
    for (const img of attached) {
      if (img.isConnected) void measure(img)
      else detachImageBackdrop(img)
    }
  },
  { flush: 'post' }
)

export const vImageBackdrop: Directive<HTMLImageElement> = {
  mounted: (img) => attachImageBackdrop(img),
  // Vue rewrites or drops the style attribute when an image's own style binding changes, such as
  // the gallery's zoom transform, so the backdrop is painted again after each update.
  updated: (img) => paint(img),
  unmounted: (img) => detachImageBackdrop(img)
}
