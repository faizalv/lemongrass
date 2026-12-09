// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Which files the app shows as an image or plays as a video. Main's listers and file schemes and
// the renderer's open routing all read it, so a file the renderer sends to the gallery is one main
// will list and serve. It imports nothing, so node --test loads it from either side's source.

export type MediaKind = 'image' | 'video'

const IMAGE_MIME: Readonly<Record<string, string>> = {
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.webp': 'image/webp',
  // Shown only through <img>, which never runs an SVG's scripts or loads what it links to.
  '.svg': 'image/svg+xml'
}

// Only what Chromium's player decodes, so a video kind never opens a player that cannot play it.
const VIDEO_MIME: Readonly<Record<string, string>> = {
  '.mp4': 'video/mp4',
  '.webm': 'video/webm'
}

// The lowercased extension with its dot, read like node's path.extname on either separator, so a
// name that only starts with a dot, such as `.png`, has none.
function extensionOf(path: string): string {
  const slash = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'))
  const dot = path.lastIndexOf('.')
  return dot > slash + 1 ? path.slice(dot).toLowerCase() : ''
}

export function imageMimeOf(path: string): string | undefined {
  return IMAGE_MIME[extensionOf(path)]
}

export function videoMimeOf(path: string): string | undefined {
  return VIDEO_MIME[extensionOf(path)]
}

// SVG is text, so a file read returns its source; only the gallery and the image schemes draw it.
export function isTextImage(path: string): boolean {
  return extensionOf(path) === '.svg'
}

export function mediaKindOf(path: string): MediaKind | null {
  if (imageMimeOf(path)) return 'image'
  if (videoMimeOf(path)) return 'video'
  return null
}
