// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { randomUUID } from 'crypto'
import { existsSync, mkdirSync, readFileSync, renameSync, writeFileSync } from 'fs'
import { dirname } from 'path'
import type {
  Notice,
  NoticeActionState,
  NoticeEvent,
  NoticeInput,
  NoticeKind
} from '../preload/types'

export const MAX_ITEMS = 200
export const MAX_AGE_MS = 7 * 24 * 60 * 60 * 1000
const MAX_TEXT = 300
const MAX_AGENT = 32

export const NOTICE_KINDS: Record<NoticeEvent, NoticeKind> = {
  'approval-answered': 'history',
  'ask-answered': 'history',
  'turn-ended': 'agent',
  'tab-prompting': 'agent',
  'task-close-due': 'agent',
  'task-idle': 'agent',
  'tab-large-idle': 'agent',
  'conflict-submitted': 'agent',
  'disk-stopped': 'agent',
  'disk-over': 'app',
  'disk-day': 'app',
  'update-available': 'app',
  'dep-problem': 'app',
  'vault-locked': 'app',
  'git-failed': 'app',
  'mailbox-letter': 'app',
  'mailbox-reply': 'app',
  'mailbox-notice': 'app',
  popup: 'app'
}

const ACTION_STATUSES = new Set<NoticeActionState['status']>(['allowed', 'stopped', 'noop'])

export function pruneNotices(list: Notice[], now = Date.now()): Notice[] {
  const cutoff = now - MAX_AGE_MS
  return list.filter((item) => item.createdAt >= cutoff).slice(0, MAX_ITEMS)
}

function cleanText(value: unknown, limit = MAX_TEXT): string | undefined {
  if (typeof value !== 'string') return undefined
  const trimmed = value.trim()
  return trimmed ? trimmed.slice(0, limit) : undefined
}

export function cleanActionState(value: unknown): NoticeActionState | undefined {
  if (!value || typeof value !== 'object') return undefined
  const raw = value as Partial<NoticeActionState>
  if (!raw.status || !ACTION_STATUSES.has(raw.status)) return undefined
  const text = cleanText(raw.text)
  if (!text || typeof raw.at !== 'number' || !Number.isFinite(raw.at)) return undefined
  const state: NoticeActionState = { status: raw.status, text, at: raw.at }
  if (typeof raw.until === 'number' && Number.isFinite(raw.until)) state.until = raw.until
  return state
}

export function cleanNoticeInput(input: NoticeInput): NoticeInput | null {
  if (!input || !(input.event in NOTICE_KINDS)) return null
  return {
    event: input.event,
    key: cleanText(input.key),
    projectPath: cleanText(input.projectPath),
    tabId: cleanText(input.tabId),
    tabTitle: cleanText(input.tabTitle),
    agent: cleanText(input.agent, MAX_AGENT),
    subject: cleanText(input.subject),
    detail: cleanText(input.detail),
    outcome: cleanText(input.outcome),
    group: cleanText(input.group),
    read: input.read === true
  }
}

export function loadNotices(filePath: string, now = Date.now()): Notice[] {
  if (!existsSync(filePath)) return []
  try {
    const parsed = JSON.parse(readFileSync(filePath, 'utf-8'))
    if (!Array.isArray(parsed)) return []
    const valid: Notice[] = []
    for (const raw of parsed) {
      if (
        !raw ||
        typeof raw !== 'object' ||
        typeof raw.id !== 'string' ||
        !(raw.event in NOTICE_KINDS) ||
        typeof raw.createdAt !== 'number'
      ) {
        continue
      }
      const actionState = cleanActionState(raw.actionState)
      const notice: Notice = {
        ...raw,
        kind: NOTICE_KINDS[raw.event as NoticeEvent],
        read: raw.read === true,
        agent: cleanText(raw.agent, MAX_AGENT)
      }
      if (actionState) notice.actionState = actionState
      else delete notice.actionState
      valid.push(notice)
    }
    return pruneNotices(valid, now)
  } catch {
    return []
  }
}

// Written to a temporary file and renamed, so a crash mid-write never leaves half a file.
export function saveNotices(filePath: string, list: Notice[]): void {
  const dir = dirname(filePath)
  if (!existsSync(dir)) mkdirSync(dir, { recursive: true })
  const temp = `${filePath}.tmp`
  writeFileSync(temp, JSON.stringify(list))
  renameSync(temp, filePath)
}

export function recordIntoList(
  list: Notice[],
  input: NoticeInput,
  now = Date.now(),
  newId: () => string = randomUUID
): { items: Notice[]; changed: boolean } {
  const fields = cleanNoticeInput(input)
  if (!fields) return { items: list, changed: false }
  const existing = fields.key ? list.find((item) => item.key === fields.key) : undefined
  if (existing && input.once === true) return { items: list, changed: false }
  // A repeated keyed notice represents a new occurrence, so any prior actionState is dropped.
  const item: Notice = {
    ...fields,
    id: existing?.id ?? newId(),
    kind: NOTICE_KINDS[fields.event],
    createdAt: now,
    read: fields.read === true
  }
  return {
    items: pruneNotices([item, ...list.filter((other) => other !== existing)], now),
    changed: true
  }
}

// Persists an action result only when the notice's createdAt still matches, so a stale click
// cannot overwrite a newer repeated occurrence of the same keyed notice.
export function applyActionToList(
  list: Notice[],
  id: string,
  createdAt: number,
  state: NoticeActionState
): { items: Notice[]; changed: boolean } {
  const cleaned = cleanActionState(state)
  if (!cleaned) return { items: list, changed: false }
  let changed = false
  const next = list.map((item) => {
    if (item.id !== id || item.createdAt !== createdAt) return item
    changed = true
    return { ...item, read: true, actionState: cleaned }
  })
  return { items: next, changed }
}
