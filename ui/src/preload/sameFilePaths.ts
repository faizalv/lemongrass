// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Two file lists name the same files in the same order. macOS hands back names in decomposed
// Unicode (NFD) while the app writes what it listed, so names compare in one normal form. It
// imports nothing, so main, the renderer and node --test all load it.
export function sameFilePaths(a: string[], b: string[]): boolean {
  return (
    a.length === b.length &&
    a.every((path, index) => path.normalize('NFC') === b[index].normalize('NFC'))
  )
}
