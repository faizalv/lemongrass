// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { WHITEBOARD_ROW } from '../../preload/whiteboardRows.ts'

// Reads handover/whiteboard.md and the handover files it ranks. The row form is the one
// `lgrass how write handover` teaches and internal/how (keeper.go, taskclose.go) reads.

export interface WhiteboardRow {
  kind: 'row'
  rank: string
  slug: string
  tags: string[]
  blocked: boolean
  file: string
}

export type WhiteboardEntry = WhiteboardRow | { kind: 'text'; text: string }

export interface HandoverText {
  title: string
  summary: string
  status: string
}

const BLOCKED = 'blocked'

// A line that is neither a row nor a heading comes back as text, so a slip in the format shows
// instead of disappearing.
export function parseWhiteboard(raw: string): WhiteboardEntry[] {
  return raw
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line && !line.startsWith('#'))
    .map((line): WhiteboardEntry => {
      const match = WHITEBOARD_ROW.exec(line)
      if (!match) return { kind: 'text', text: line }
      const tags = (match[3] ?? '')
        .split(',')
        .map((tag) => tag.trim())
        .filter(Boolean)
      return {
        kind: 'row',
        rank: match[1],
        slug: match[2],
        tags: tags.filter((tag) => tag !== BLOCKED),
        blocked: tags.includes(BLOCKED),
        file: match[4]
      }
    })
}

export function titleFromSlug(slug: string): string {
  const spaced = slug.replace(/[-_]+/g, ' ').trim()
  return spaced.charAt(0).toUpperCase() + spaced.slice(1)
}

// The summary is the first sentence under the title: what follows it points at the PRD and the
// chapters, which are paths for a model to open.
export function parseHandover(raw: string, slug: string): HandoverText {
  const lines = raw.split('\n').map((line) => line.trimEnd())
  const titleAt = lines.findIndex((line) => line.startsWith('# '))
  const title =
    titleAt === -1
      ? ''
      : lines[titleAt]
          .slice(2)
          .replace(/[\s:,–—-]*\bhandover\s*$/i, '')
          .trim()

  const intro: string[] = []
  for (const line of lines.slice(titleAt + 1)) {
    if (line.startsWith('#')) break
    if (line) intro.push(line.trim())
    else if (intro.length) break
  }

  const statusAt = lines.findIndex((line) => /^## Status\b/i.test(line))
  const body = statusAt === -1 ? [] : lines.slice(statusAt + 1)
  const end = body.findIndex((line) => line.startsWith('## '))

  return {
    title: title || titleFromSlug(slug),
    summary: firstSentence(intro.join(' ')),
    status: (end === -1 ? body : body.slice(0, end)).join('\n').trim()
  }
}

// A stop inside a code span, such as a file name, ends nothing.
function firstSentence(text: string): string {
  let inCode = false
  for (let i = 0; i < text.length; i++) {
    if (text[i] === '`') inCode = !inCode
    else if (!inCode && '.!?'.includes(text[i]) && (text[i + 1] ?? ' ') === ' ')
      return text.slice(0, i + 1)
  }
  return text
}

// Splits a line into plain and code parts, for showing inline code without rendering markdown.
export function codeParts(text: string): { text: string; code: boolean }[] {
  return text
    .split(/(`[^`]+`)/)
    .filter(Boolean)
    .map((part) =>
      /^`[^`]+`$/.test(part) ? { text: part.slice(1, -1), code: true } : { text: part, code: false }
    )
}

// Handover files in the folder that no row ranks.
export function unlistedHandovers(entries: WhiteboardEntry[], files: string[]): string[] {
  const listed = new Set(entries.map((entry) => (entry.kind === 'row' ? entry.file : '')))
  return files.filter((file) => file !== 'whiteboard.md' && !listed.has(file))
}
