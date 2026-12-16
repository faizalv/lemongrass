// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// The rows of handover/whiteboard.md, read by the renderer's viewer and rewritten by main when the
// human reorders them, so a row's position means the same to both. It imports nothing, so
// node --test loads it from either side's source.

// Matched against a trimmed line: the number, the slug, the tags and the handover file.
export const WHITEBOARD_ROW = /^(\d+)\.\s+(\S+)\s+(?:\[([^\]]*)\]\s+)?->\s*(\S+)$/

// What a move reports back: the file as it is now, or why nothing was written.
export type WhiteboardMoveResult = { content: string } | { error: 'changed' | 'failed' }

// Moves the row at one position to another, both counted from 0 among the rows, and numbers the
// rows 1, 2, 3 again. Rows only trade the lines rows stand on, so headings, notes and blank lines
// stay where they are. Null when a position names no row.
export function moveWhiteboardRow(raw: string, from: number, to: number): string | null {
  const lines = raw.split('\n')
  const slots = lines.flatMap((line, i) => (WHITEBOARD_ROW.test(line.trim()) ? [i] : []))
  if (!(from in slots) || !(to in slots)) return null
  const rows = slots.map((slot) => lines[slot])
  const [moved] = rows.splice(from, 1)
  rows.splice(to, 0, moved)
  slots.forEach((slot, i) => {
    // Every line keeps its own ending, since the last one may have none.
    const ending = lines[slot].endsWith('\r') ? '\r' : ''
    lines[slot] = rows[i].replace(/\r$/, '').replace(/^(\s*)\d+/, `$1${i + 1}`) + ending
  })
  return lines.join('\n')
}
