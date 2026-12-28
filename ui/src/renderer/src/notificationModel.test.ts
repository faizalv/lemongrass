// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Notice } from '../../preload/types.ts'
import {
  agentLabel,
  categoryOf,
  copyOfNotice,
  formatClock,
  resolveDiskActionView
} from './notificationModel.ts'

function baseNotice(overrides: Partial<Notice>): Notice {
  return {
    id: 'n-1',
    kind: 'agent',
    event: 'disk-stopped',
    createdAt: 1_700_000_000_000,
    read: false,
    ...overrides
  }
}

test('categoryOf groups every notice into alert, agent, or app', () => {
  assert.equal(categoryOf('disk-stopped'), 'alert')
  assert.equal(categoryOf('disk-over'), 'alert')
  assert.equal(categoryOf('disk-day'), 'alert')
  assert.equal(categoryOf('git-failed'), 'alert')
  assert.equal(categoryOf('dep-problem'), 'alert')

  assert.equal(categoryOf('task-close-due'), 'agent')
  assert.equal(categoryOf('task-idle'), 'agent')
  assert.equal(categoryOf('tab-large-idle'), 'agent')
  assert.equal(categoryOf('turn-ended'), 'agent')
  assert.equal(categoryOf('tab-prompting'), 'agent')
  assert.equal(categoryOf('conflict-submitted'), 'agent')

  assert.equal(categoryOf('mailbox-letter'), 'app')
  assert.equal(categoryOf('update-available'), 'app')
  assert.equal(categoryOf('vault-locked'), 'app')
  assert.equal(categoryOf('ask-answered'), 'app')
  assert.equal(categoryOf('approval-answered'), 'app')
})

test('disk-stopped separates headline from mono command detail', () => {
  const copy = copyOfNotice(
    baseNotice({
      event: 'disk-stopped',
      subject: 'for i in $(seq 1 25); do dd if=/dev/zero of=out.bin; done',
      detail: '31 GB',
      outcome: 'agent'
    })
  )
  assert.deepEqual(copy.headline, [{ text: 'Stopped command after 31 GB written' }])
  assert.equal(copy.detail, 'for i in $(seq 1 25); do dd if=/dev/zero of=out.bin; done')
  assert.equal(copy.detailMono, true)
})

test('persisted allowance stays active across restart until its expiry time', () => {
  const t0 = 1_700_000_000_000
  const until = t0 + 3_600_000
  const item = baseNotice({
    event: 'disk-stopped',
    outcome: 'agent',
    group: 'tab-1',
    createdAt: t0,
    actionState: {
      status: 'allowed',
      text: 'Allowed for an hour.',
      at: t0 + 5_000,
      until
    }
  })

  // App restarted 10 minutes after the notice was raised: allowance is still live.
  const active = resolveDiskActionView({
    item,
    appStartedAt: t0 + 600_000,
    now: t0 + 900_000,
    tabClosed: false
  })
  assert.deepEqual(active, {
    kind: 'done',
    active: true,
    text: `Allowed until ${formatClock(until)}.`
  })

  // Past the expiry timestamp: flips to expired without re-offering the button.
  const expired = resolveDiskActionView({
    item,
    appStartedAt: t0 + 600_000,
    now: until + 60_000,
    tabClosed: false
  })
  assert.deepEqual(expired, {
    kind: 'expired',
    text: `Allowed until ${formatClock(until)} (expired).`
  })
})

test('unpressed disk buttons expire after a restart or when an agent tab closes', () => {
  const t0 = 1_700_000_000_000
  const agentItem = baseNotice({
    event: 'disk-stopped',
    outcome: 'agent',
    group: 'tab-1',
    createdAt: t0
  })
  const shellItem = baseNotice({
    event: 'disk-over',
    outcome: 'shell',
    group: '123-456',
    createdAt: t0
  })

  // Active in the same session.
  assert.deepEqual(
    resolveDiskActionView({
      item: agentItem,
      appStartedAt: t0 - 1_000,
      now: t0 + 1_000,
      tabClosed: false
    }),
    { kind: 'ready', label: 'Allow more for an hour' }
  )
  assert.deepEqual(
    resolveDiskActionView({
      item: shellItem,
      appStartedAt: t0 - 1_000,
      now: t0 + 1_000,
      tabClosed: false
    }),
    { kind: 'ready', label: 'Stop the command', confirm: 'Click again to stop it' }
  )

  // After app restart without being pressed: never re-offered.
  assert.deepEqual(
    resolveDiskActionView({
      item: agentItem,
      appStartedAt: t0 + 5_000,
      now: t0 + 10_000,
      tabClosed: false
    }),
    { kind: 'expired', text: 'Limit cleared when lemongrass restarted.' }
  )
  assert.deepEqual(
    resolveDiskActionView({
      item: shellItem,
      appStartedAt: t0 + 5_000,
      now: t0 + 10_000,
      tabClosed: false
    }),
    { kind: 'expired', text: 'Session ended before restart.' }
  )

  // Agent tab closed in the same session.
  assert.deepEqual(
    resolveDiskActionView({
      item: agentItem,
      appStartedAt: t0 - 1_000,
      now: t0 + 10_000,
      tabClosed: true
    }),
    { kind: 'expired', text: 'Tab was closed.' }
  )
})

test('agentLabel names vendors and notes closed agent tabs', () => {
  assert.equal(agentLabel('claude', false), 'Claude')
  assert.equal(agentLabel('codex', true), 'Codex (closed tab)')
  assert.equal(agentLabel('agy', false), 'Antigravity')
  assert.equal(agentLabel('shell', true), 'Shell tab')
  assert.equal(agentLabel(undefined, false), 'lemongrass')
})
