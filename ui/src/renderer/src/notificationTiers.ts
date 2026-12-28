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
  'disk-stopped',
  'disk-over',
  'disk-day',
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

// How long an important request may wait unanswered after the human last looked at the center
// before the bell pulses again.
export const BELL_REARM_MS = 60_000

// Attention keys are `<kind>:<id>`. Kinds listed here block an agent until answered, so their
// bell pulse comes back after BELL_REARM_MS; other kinds stay acknowledged until a new one arrives.
const IMPORTANT_KINDS = new Set(['ask', 'approval'])

export function isImportantKey(key: string): boolean {
  return IMPORTANT_KINDS.has(key.slice(0, key.indexOf(':')))
}

export interface BellPulseInputs {
  // Everything waiting that colors the badge amber, one key per item.
  attentionKeys: string[]
  // The keys waiting when the human last closed the center.
  seenKeys: ReadonlySet<string>
  // When the center was last closed, or null when it has not been opened yet.
  closedAt: number | null
  centerOpen: boolean
  now: number
}

// The bell pulses for anything the human has not seen in the center, and again for a seen
// important request left unanswered past BELL_REARM_MS.
export function resolveBellPulse(inputs: BellPulseInputs): boolean {
  if (inputs.centerOpen || inputs.attentionKeys.length === 0) return false
  if (inputs.attentionKeys.some((key) => !inputs.seenKeys.has(key))) return true
  if (inputs.closedAt === null) return true
  return inputs.now - inputs.closedAt >= BELL_REARM_MS && inputs.attentionKeys.some(isImportantKey)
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
