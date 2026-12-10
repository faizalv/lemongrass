// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import type { MailboxOpenTarget, Notice, NoticeEvent } from '../../preload/types'

export type HeaderPulseTier = 'continuous' | 'brief' | 'none'

// Two 2.8s gentle breathing cycles before settling.
export const BRIEF_PULSE_MS = 5_600

const CONTINUOUS_EVENTS = new Set<NoticeEvent>(['mailbox-letter', 'mailbox-reply'])

const BRIEF_EVENTS = new Set<NoticeEvent>([
  'task-idle',
  'task-close-due',
  'tab-large-idle',
  'turn-ended',
  'tab-prompting',
  'conflict-submitted',
  'mailbox-notice'
])

export function noticePulseTier(event: NoticeEvent): HeaderPulseTier {
  if (CONTINUOUS_EVENTS.has(event)) return 'continuous'
  if (BRIEF_EVENTS.has(event)) return 'brief'
  return 'none'
}

export interface HeaderPulseInputs {
  waitingAsks: number
  pendingApprovals: number
  mailboxUnreadCount: number
  mailboxNoticePending: boolean
  mailboxOpen: boolean
  mailboxPulseAcked: boolean
  briefActive: boolean
}

// Continuous outranks brief: waiting decisions and unacknowledged unread mail breathe until acted
// on or opened, while reminders and agent notices breathe briefly and low-level notices stay still.
export function resolveHeaderPulse(inputs: HeaderPulseInputs): HeaderPulseTier {
  if (inputs.waitingAsks > 0 || inputs.pendingApprovals > 0) return 'continuous'
  const mailboxWaiting =
    (inputs.mailboxUnreadCount > 0 || inputs.mailboxNoticePending) &&
    !inputs.mailboxOpen &&
    !inputs.mailboxPulseAcked
  if (mailboxWaiting) return 'continuous'
  if (inputs.briefActive) return 'brief'
  return 'none'
}

export function mailboxTargetForNotice(
  item: Pick<Notice, 'event' | 'subject' | 'detail'>
): MailboxOpenTarget | null {
  if (item.event === 'mailbox-letter' || item.event === 'mailbox-reply') {
    return {
      section: 'letters',
      projectId: item.detail || undefined,
      mailId: item.subject || undefined
    }
  }
  if (item.event === 'mailbox-notice') {
    return {
      section: 'contacts',
      grantId: item.subject || undefined
    }
  }
  return null
}
