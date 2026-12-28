// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { BrowserWindow, ipcMain } from 'electron'
import type { DiskActionTarget, DiskAllowResult } from '../preload/types'
import { notify } from './appNotify'
import { diskNoticeInput, diskPopup, type DiskWritesRequest } from './diskNotice'
import { recordNoticeAction, recordNotification } from './notifications'
import { interruptShell } from './pty'
import { agentCall } from './vault'

// The disk watch runs in the agent daemon, which counts, stops and messages the agent on its own. The app only tells
// the human, and carries the two buttons back.

export function handleDiskWrites(
  request: DiskWritesRequest,
  getWindow: () => BrowserWindow | undefined
): { ok: boolean } {
  const input = diskNoticeInput(request)
  if (!input) return { ok: false }
  recordNotification(input)
  const window = getWindow()
  if (window && !window.isDestroyed()) {
    notify(window, {
      ...diskPopup(input),
      channel: 'notice:open-tab',
      payload: { tabId: input.tabId ?? '' }
    })
  }
  return { ok: true }
}

function noticeTarget(raw: unknown): { id: string; createdAt: number } | null {
  if (!raw || typeof raw !== 'object') return null
  const target = raw as DiskActionTarget
  if (
    typeof target.noticeId !== 'string' ||
    !target.noticeId ||
    typeof target.createdAt !== 'number' ||
    !Number.isFinite(target.createdAt)
  ) {
    return null
  }
  return { id: target.noticeId, createdAt: target.createdAt }
}

async function allow(group: unknown, rawTarget?: unknown): Promise<DiskAllowResult> {
  if (typeof group !== 'string' || !group) return { done: false }
  const reply = await agentCall<{ done?: boolean; until?: number }>('disk_allow', { group })
  const done = reply?.done === true
  const until =
    typeof reply?.until === 'number' && Number.isFinite(reply.until) ? reply.until : undefined
  const target = noticeTarget(rawTarget)
  if (target) {
    recordNoticeAction(
      target.id,
      target.createdAt,
      done
        ? { status: 'allowed', text: 'Allowed for an hour.', at: Date.now(), until }
        : { status: 'noop', text: 'This tab is no longer limited.', at: Date.now() }
    )
  }
  return until !== undefined ? { done, until } : { done }
}

// A loop typed at the prompt runs in the shell itself, so there the watch asks for Ctrl+C instead of killing. A Shell
// tab's group is named by its shell's pid and start time.
async function stop(group: unknown, rawTarget?: unknown): Promise<boolean> {
  if (typeof group !== 'string' || !group) return false
  const reply = await agentCall<{ result?: string }>('disk_stop', { group })
  const stopped =
    reply?.result === 'interrupt'
      ? interruptShell(Number(group.split('-')[0]))
      : reply?.result === 'killed'
  const target = noticeTarget(rawTarget)
  if (target) {
    recordNoticeAction(
      target.id,
      target.createdAt,
      stopped
        ? { status: 'stopped', text: 'Stopped.', at: Date.now() }
        : { status: 'noop', text: 'The command had already ended.', at: Date.now() }
    )
  }
  return stopped
}

export function registerDiskHandlers(): void {
  ipcMain.handle('disk:allow', (_event, group: unknown, target?: unknown) => allow(group, target))
  ipcMain.handle('disk:stop', (_event, group: unknown, target?: unknown) => stop(group, target))
}
