// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { NoticeEvent } from '../../preload/types.ts'
import {
  BELL_REARM_MS,
  BRIEF_PULSE_MS,
  mailboxTargetForNotice,
  noticePulseTier,
  resolveBellPulse,
  resolveHeaderPulse,
  type BellPulseInputs,
  type HeaderPulseInputs
} from './notificationTiers.ts'

function baseInputs(overrides: Partial<HeaderPulseInputs> = {}): HeaderPulseInputs {
  return {
    waitingAsks: 0,
    pendingApprovals: 0,
    mailboxUnreadCount: 0,
    mailboxNoticePending: false,
    mailboxOpen: false,
    mailboxPulseAcked: false,
    briefActive: false,
    ...overrides
  }
}

test('noticePulseTier classifies every NoticeEvent into continuous, brief, or none', () => {
  const continuous: NoticeEvent[] = ['mailbox-letter', 'mailbox-reply']
  const brief: NoticeEvent[] = [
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
  ]
  const none: NoticeEvent[] = [
    'vault-locked',
    'update-available',
    'dep-problem',
    'git-failed',
    'approval-answered',
    'ask-answered',
    'popup'
  ]

  for (const event of continuous) assert.equal(noticePulseTier(event), 'continuous', event)
  for (const event of brief) assert.equal(noticePulseTier(event), 'brief', event)
  for (const event of none) assert.equal(noticePulseTier(event), 'none', event)
  assert.ok(BRIEF_PULSE_MS >= 5_000 && BRIEF_PULSE_MS <= 6_000)
})

test('resolveHeaderPulse handles waiting decisions, Mailbox open/clear stop, and brief fallback', () => {
  assert.equal(resolveHeaderPulse(baseInputs()), 'none')

  // Waiting decisions always breathe continuously, even if Mailbox is open.
  assert.equal(resolveHeaderPulse(baseInputs({ waitingAsks: 1, mailboxOpen: true })), 'continuous')
  assert.equal(
    resolveHeaderPulse(baseInputs({ pendingApprovals: 1, mailboxOpen: true })),
    'continuous'
  )

  // Unread Mailbox mail breathes continuously until Mailbox opens or unread clears.
  assert.equal(resolveHeaderPulse(baseInputs({ mailboxUnreadCount: 2 })), 'continuous')
  assert.equal(resolveHeaderPulse(baseInputs({ mailboxNoticePending: true })), 'continuous')
  assert.equal(resolveHeaderPulse(baseInputs({ mailboxUnreadCount: 2, mailboxOpen: true })), 'none')
  assert.equal(
    resolveHeaderPulse(baseInputs({ mailboxUnreadCount: 2, mailboxPulseAcked: true })),
    'none'
  )

  // Brief reminders breathe when no continuous tier is active, and yield to continuous when active.
  assert.equal(resolveHeaderPulse(baseInputs({ briefActive: true })), 'brief')
  assert.equal(
    resolveHeaderPulse(baseInputs({ briefActive: true, mailboxUnreadCount: 1 })),
    'continuous'
  )
  assert.equal(
    resolveHeaderPulse(
      baseInputs({ briefActive: true, mailboxUnreadCount: 1, mailboxPulseAcked: true })
    ),
    'brief'
  )
})

test('mailboxTargetForNotice maps Mailbox events to click-through navigation targets', () => {
  assert.deepEqual(
    mailboxTargetForNotice({ event: 'mailbox-letter', subject: 'mail-1', detail: 'proj-1' }),
    { section: 'letters', projectId: 'proj-1', mailId: 'mail-1' }
  )
  assert.deepEqual(
    mailboxTargetForNotice({ event: 'mailbox-reply', subject: 'reply-2', detail: 'proj-2' }),
    { section: 'letters', projectId: 'proj-2', mailId: 'reply-2' }
  )
  assert.deepEqual(
    mailboxTargetForNotice({
      event: 'mailbox-notice',
      subject: 'grant-9',
      detail: 'many_addresses'
    }),
    { section: 'contacts', grantId: 'grant-9' }
  )
  assert.equal(mailboxTargetForNotice({ event: 'popup', subject: 'x', detail: 'y' }), null)
  assert.equal(mailboxTargetForNotice({ event: 'git-failed', subject: 'x', detail: 'push' }), null)
})

function bellInputs(overrides: Partial<BellPulseInputs> = {}): BellPulseInputs {
  return {
    attentionKeys: [],
    seenKeys: new Set(),
    closedAt: null,
    centerOpen: false,
    now: 1_000_000,
    ...overrides
  }
}

test('resolveBellPulse pulses for unseen attention and stops while the center is open', () => {
  assert.equal(resolveBellPulse(bellInputs()), false)
  assert.equal(resolveBellPulse(bellInputs({ attentionKeys: ['notice:a:1'] })), true)
  assert.equal(resolveBellPulse(bellInputs({ attentionKeys: ['ask:7'], centerOpen: true })), false)
})

test('resolveBellPulse stays quiet for seen items and pulses at once for a new one', () => {
  const now = 1_000_000
  const seen = bellInputs({
    attentionKeys: ['notice:a:1'],
    seenKeys: new Set(['notice:a:1']),
    closedAt: now - 5 * BELL_REARM_MS,
    now
  })
  // A seen reminder or mail never re-arms on time alone.
  assert.equal(resolveBellPulse(seen), false)
  assert.equal(resolveBellPulse({ ...seen, attentionKeys: ['notice:a:1', 'approval:r2'] }), true)
})

test('resolveBellPulse re-arms a seen important request after BELL_REARM_MS', () => {
  const closedAt = 1_000_000
  const inputs = bellInputs({
    attentionKeys: ['ask:7', 'notice:a:1'],
    seenKeys: new Set(['ask:7', 'notice:a:1']),
    closedAt
  })
  assert.equal(resolveBellPulse({ ...inputs, now: closedAt + BELL_REARM_MS - 1 }), false)
  assert.equal(resolveBellPulse({ ...inputs, now: closedAt + BELL_REARM_MS }), true)
  // Once the important request is answered, the remaining seen reminder stays quiet.
  assert.equal(
    resolveBellPulse({
      ...inputs,
      attentionKeys: ['notice:a:1'],
      now: closedAt + 2 * BELL_REARM_MS
    }),
    false
  )
})
