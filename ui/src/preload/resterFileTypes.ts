// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Shared by main, which builds a file or multipart body, and the renderer's curl export, so an
// exported command names the same type the app sends. It mirrors the CLI's table
// (cmd/lgrass/resterbody.go), since a part type must not depend on which side built the body.

export const OCTET_STREAM = 'application/octet-stream'

const EXTENSION_TYPES: Record<string, string> = {
  '.xlsx': 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  '.xls': 'application/vnd.ms-excel',
  '.csv': 'text/csv',
  '.json': 'application/json',
  '.pdf': 'application/pdf',
  '.zip': 'application/zip',
  '.txt': 'text/plain',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg'
}

// The extension as node's extname reads it: from the last dot of the base name, unless the name
// starts with that dot.
function extensionOf(path: string): string {
  const base = path.split(/[\\/]/).pop() ?? ''
  const dot = base.lastIndexOf('.')
  return dot > 0 ? base.slice(dot) : ''
}

export function fileTypeFor(path: string): string {
  return EXTENSION_TYPES[extensionOf(path).toLowerCase()] ?? OCTET_STREAM
}
