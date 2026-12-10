// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { reactive } from 'vue'
import type { MailboxOpenTarget, MailboxSyncCheck } from '../../preload/types'

export type MailboxPhase = 'checking' | 'connecting' | 'connected' | 'off'
export type MailboxSection = 'letters' | 'readers' | 'contacts' | 'sync' | 'transports'

// App-wide Mailbox state so the side toolbar badge, status dot, project-open sync hints, and modal
// all read one reactive source.
export const mailboxStatus = reactive({
  phase: 'checking' as MailboxPhase,
  linkConnected: false,
  ngrokRunning: false,
  unreadCount: 0,
  unreadByProject: {} as Record<string, number>,
  aheadByProject: {} as Record<string, MailboxSyncCheck>,
  modalOpen: false,
  initialSection: 'letters' as MailboxSection,
  targetProjectId: null as string | null,
  targetMailId: null as string | null,
  targetGrantId: null as string | null
})

let timer: ReturnType<typeof setTimeout> | undefined
let started = false

export async function refreshMailboxStatus(): Promise<void> {
  clearTimeout(timer)
  try {
    const state = await window.api.mailbox.state()
    mailboxStatus.linkConnected = state.linkStatus.connected
    mailboxStatus.ngrokRunning = state.localStatus.running
    mailboxStatus.unreadCount = state.unreadCount
    mailboxStatus.unreadByProject = { ...state.unreadByProject }
    if (state.linkStatus.connected || state.localStatus.running) {
      mailboxStatus.phase = 'connected'
    } else if (state.linkStatus.connecting || state.localStatus.connecting) {
      mailboxStatus.phase = 'connecting'
    } else {
      mailboxStatus.phase = 'off'
    }
  } catch {
    mailboxStatus.phase = 'off'
    mailboxStatus.linkConnected = false
    mailboxStatus.ngrokRunning = false
  }
  timer = setTimeout(refreshMailboxStatus, mailboxStatus.phase === 'connecting' ? 2_000 : 15_000)
}

export function startMailboxStatus(): void {
  if (started) return
  started = true
  void refreshMailboxStatus()
  window.api.mailbox.onChanged(() => void refreshMailboxStatus())
  window.api.mailbox.onOpen((target) => openMailboxModal(target))
  window.addEventListener('online', () => {
    void window.api.mailbox.networkOnline().catch(() => undefined)
  })
}

export function openMailboxModal(target?: MailboxOpenTarget): void {
  mailboxStatus.initialSection = target?.section ?? 'letters'
  mailboxStatus.targetProjectId = target?.projectId ?? null
  mailboxStatus.targetMailId = target?.mailId ?? null
  mailboxStatus.targetGrantId = target?.grantId ?? null
  mailboxStatus.modalOpen = true
}

export function closeMailboxModal(): void {
  mailboxStatus.modalOpen = false
  void refreshMailboxStatus()
}

// Lightweight check run on project open so the sidebar can show a server-is-ahead hint.
export async function checkProjectSyncAhead(projectId: string): Promise<void> {
  if (!projectId) return
  try {
    const check = await window.api.mailbox.syncCheck(projectId)
    mailboxStatus.aheadByProject[projectId] = check
  } catch {
    delete mailboxStatus.aheadByProject[projectId]
  }
}

export function setProjectSyncAhead(projectId: string, check: MailboxSyncCheck | null): void {
  if (!check) delete mailboxStatus.aheadByProject[projectId]
  else mailboxStatus.aheadByProject[projectId] = check
}
