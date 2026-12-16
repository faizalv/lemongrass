// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { readFileSync, writeFileSync } from 'fs'
import { moveWhiteboardRow, type WhiteboardMoveResult } from '../preload/whiteboardRows.ts'

// Kept free of electron, so node --test can load it straight from source.

// Models edit the whiteboard too, so a move is refused when the file is no longer the text the
// human was looking at: the positions would name other rows.
export function moveWhiteboardRowIn(
  file: string,
  shown: string,
  from: number,
  to: number
): WhiteboardMoveResult {
  try {
    if (readFileSync(file, 'utf-8') !== shown) return { error: 'changed' }
    const content = moveWhiteboardRow(shown, from, to)
    if (content === null) return { error: 'failed' }
    writeFileSync(file, content, 'utf-8')
    return { content }
  } catch {
    return { error: 'failed' }
  }
}
