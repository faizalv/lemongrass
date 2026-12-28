// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { BrowserWindow, ipcMain } from 'electron'
import { notify } from './appNotify'
import { diskNoticeInput, diskPopup, type DiskWritesRequest } from './diskNotice'
import { recordNotification } from './notifications'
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

async function allow(group: unknown): Promise<boolean> {
  if (typeof group !== 'string' || !group) return false
  const reply = await agentCall<{ done?: boolean }>('disk_allow', { group })
  return reply?.done === true
}

// A loop typed at the prompt runs in the shell itself, so there the watch asks for Ctrl+C instead of killing. A Shell
// tab's group is named by its shell's pid and start time.
async function stop(group: unknown): Promise<boolean> {
  if (typeof group !== 'string' || !group) return false
  const reply = await agentCall<{ result?: string }>('disk_stop', { group })
  if (reply?.result === 'interrupt') return interruptShell(Number(group.split('-')[0]))
  return reply?.result === 'killed'
}

export function registerDiskHandlers(): void {
  ipcMain.handle('disk:allow', (_event, group: unknown) => allow(group))
  ipcMain.handle('disk:stop', (_event, group: unknown) => stop(group))
}
