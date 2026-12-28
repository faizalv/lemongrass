// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { BrowserWindow, ipcMain } from 'electron'
import { homedir } from 'os'
import { join } from 'path'
import type { Notice, NoticeActionState, NoticeInput } from '../preload/types'
import type { AppNotice } from './appNotify'
import { applyActionToList, loadNotices, recordIntoList, saveNotices } from './notificationsCore'
import { findShellByTab } from './pty'

// The notification center's items. Waiting decisions are not stored here: the renderer shows them
// live from the ask count and the pending approvals, and an answered one becomes a history item.

const STORE_DIR = join(homedir(), '.lemongrass')
const STORE_FILE = join(STORE_DIR, 'notifications.json')
const APP_STARTED_AT = Date.now()

// Popups for these channels stand for a waiting decision, which the center already lists live.
const DECISION_CHANNELS = new Set(['ask:open', 'workgroup:open-approvals'])
// Popups for these channels are recorded directly with structured fields and unique keys:
// notice:open-tab by whoever raised it with its tab, mailbox:open by mailbox.ts with project context.
const SELF_RECORDED_CHANNELS = new Set(['notice:open-tab', 'mailbox:open'])

let items: Notice[] = []
let currentWindow: () => BrowserWindow | undefined = () => undefined

function save(): void {
  try {
    saveNotices(STORE_FILE, items)
  } catch (err) {
    console.error('notifications: saving the notification center failed:', err)
  }
}

function publish(): void {
  const window = currentWindow()
  if (window && !window.isDestroyed()) window.webContents.send('notifications:changed', items)
}

function withAgentSnapshot(input: NoticeInput): NoticeInput {
  if (input.agent) return input
  if (input.tabId) {
    const command = findShellByTab(input.tabId)?.command
    if (command) return { ...input, agent: command }
  }
  if (input.outcome === 'shell' && (input.event === 'disk-over' || input.event === 'disk-day')) {
    return { ...input, agent: 'shell' }
  }
  return input
}

export function recordNotification(input: NoticeInput): void {
  const { items: next, changed } = recordIntoList(items, withAgentSnapshot(input))
  if (!changed) return
  items = next
  save()
  publish()
}

export function recordNoticeAction(
  id: string,
  createdAt: number,
  state: NoticeActionState
): boolean {
  const { items: next, changed } = applyActionToList(items, id, createdAt, state)
  if (!changed) return false
  items = next
  save()
  publish()
  return true
}

// Every OS popup lands here, so dismissing the popup loses nothing.
export function recordNotice(notice: AppNotice): void {
  if (DECISION_CHANNELS.has(notice.channel) || SELF_RECORDED_CHANNELS.has(notice.channel)) return
  recordNotification({
    event: 'popup',
    key: `popup:${notice.title}:${notice.body}`,
    subject: notice.title,
    detail: notice.body
  })
}

function matches(ids: unknown): (item: Notice) => boolean {
  if (!Array.isArray(ids)) return () => true
  const wanted = new Set(ids.map(String))
  return (item) => wanted.has(item.id)
}

export function registerNotificationHandlers(getWindow: () => BrowserWindow | undefined): void {
  currentWindow = getWindow
  items = loadNotices(STORE_FILE)
  ipcMain.handle('notifications:list', (): Notice[] => items)
  ipcMain.handle('notifications:startedAt', (): number => APP_STARTED_AT)
  // A popup is raised by main only, so the renderer cannot add one.
  ipcMain.handle('notifications:add', (_event, input: NoticeInput): void => {
    if (input?.event === 'popup') return
    recordNotification(input)
  })
  // No ids means every item.
  ipcMain.handle('notifications:markRead', (_event, ids?: string[]): void => {
    const pick = matches(ids)
    items = items.map((item) => (pick(item) && !item.read ? { ...item, read: true } : item))
    save()
    publish()
  })
  ipcMain.handle('notifications:clear', (_event, ids?: string[]): void => {
    const pick = matches(ids)
    items = items.filter((item) => !pick(item))
    save()
    publish()
  })
}

// Passes a git action's result through, recording a failure for the center.
export function noteGitFailure<T extends { ok: boolean; error?: string }>(
  projectPath: string,
  operation: 'fetch' | 'push',
  result: T
): T {
  if (!result.ok) {
    recordNotification({
      event: 'git-failed',
      key: `git-failed:${operation}:${projectPath}`,
      projectPath,
      detail: operation,
      subject: (result.error ?? '').split('\n').find((line) => line.trim()) ?? ''
    })
  }
  return result
}
