// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// How the scratchpad editor turns a dropped or pasted media file into markdown: a file already in
// biblio/ is referenced where it is, anything else is copied into the task and, when it is a raster
// image, compressed first. It imports nothing, so node --test loads it.

// The long edge a copied raster image is scaled down to, and the WebP quality it is encoded at.
export const MAX_IMAGE_EDGE = 2560
export const WEBP_QUALITY = 0.85

// Animated GIFs would lose their animation and SVGs are vector and small, so only these are re-encoded.
const COMPRESSIBLE = new Set(['image/png', 'image/jpeg', 'image/webp'])

export function isCompressible(mime: string): boolean {
  return COMPRESSIBLE.has(mime)
}

// The size an image is drawn at: unchanged when its long edge already fits.
export function scaledSize(
  width: number,
  height: number,
  maxEdge = MAX_IMAGE_EDGE
): { width: number; height: number } {
  const edge = Math.max(width, height)
  if (edge <= maxEdge) return { width, height }
  const scale = maxEdge / edge
  return {
    width: Math.max(1, Math.round(width * scale)),
    height: Math.max(1, Math.round(height * scale))
  }
}

// A file:// URI as the host's path, or null when it is not one this host reads. Windows URIs carry
// the drive after a leading slash (file:///C:/x.png).
export function fileUrlToPath(url: string, windows: boolean): string | null {
  if (!url.startsWith('file://')) return null
  let rest = url.slice('file://'.length)
  if (rest.startsWith('localhost/')) rest = rest.slice('localhost'.length)
  if (!rest.startsWith('/')) return null
  let decoded: string
  try {
    decoded = decodeURIComponent(rest)
  } catch {
    return null
  }
  if (!windows) return decoded
  return /^\/[a-zA-Z]:\//.test(decoded) ? decoded.slice(1).replace(/\//g, '\\') : null
}

// A '/'-separated project-relative path as the host's absolute path.
export function projectFilePath(projectPath: string, relative: string, windows: boolean): string {
  const base = projectPath.replace(/[\\/]+$/, '')
  return windows ? `${base}\\${relative.replace(/\//g, '\\')}` : `${base}/${relative}`
}

// The path from a note's folder to another biblio file, both relative to biblio/, written so the
// markdown parser reads it as one link target and the reader decodes it back.
export function relativeFromNote(notePath: string, target: string): string {
  const from = notePath.split('/').slice(0, -1)
  const to = target.split('/')
  let shared = 0
  while (shared < from.length && shared < to.length - 1 && from[shared] === to[shared]) shared++
  const parts = [...from.slice(shared).map(() => '..'), ...to.slice(shared)]
  return parts.map(markdownSegment).join('/')
}

// Percent-encodes what would end a link target or be cut off by the reader: whitespace, brackets,
// and the `%`, `?` and `#` the reader decodes or splits on.
export function markdownSegment(segment: string): string {
  return segment.replace(
    /[\s()<>%?#]/g,
    (char) => `%${char.charCodeAt(0).toString(16).toUpperCase().padStart(2, '0')}`
  )
}
