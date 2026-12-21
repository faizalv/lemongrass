// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { isPathDrag } from './pathDrag'

// Files dragged in from the desktop. A sidebar row's own drag carries the path type as well, so
// it is never taken for one. During dragover only the types are readable, not the files.
export function isOSFileDrag(event: DragEvent): boolean {
  return (event.dataTransfer?.types.includes('Files') ?? false) && !isPathDrag(event)
}

// The dropped files' paths on disk. An item with none, such as an image dragged out of a web
// page, is left out.
export function droppedPaths(event: DragEvent): string[] {
  return [...(event.dataTransfer?.files ?? [])]
    .map((file) => window.api.biblio.pathForFile(file))
    .filter((path) => !!path)
}
