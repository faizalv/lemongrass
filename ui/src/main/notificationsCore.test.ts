// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import assert from 'node:assert/strict'
import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { applyActionToList, loadNotices, recordIntoList, saveNotices } from './notificationsCore.ts'

test('agent snapshot and actionState survive save and reload across a restart', () => {
  const dir = mkdtempSync(join(tmpdir(), 'lg-notices-'))
  const file = join(dir, 'notifications.json')
  const t0 = 1_700_000_000_000
  const { items: afterRecord } = recordIntoList(
    [],
    {
      event: 'disk-stopped',
      key: 'disk-stopped:tab-1',
      tabId: 'tab-1',
      tabTitle: 'Fix export worker',
      agent: 'claude',
      subject: 'python3 bench.py',
      detail: '31 GB',
      outcome: 'agent',
      group: 'tab-1'
    },
    t0,
    () => 'n-1'
  )

  const until = t0 + 3_600_000
  const { items: afterAction, changed } = applyActionToList(afterRecord, 'n-1', t0, {
    status: 'allowed',
    text: 'Allowed for an hour.',
    at: t0 + 10_000,
    until
  })
  assert.equal(changed, true)
  assert.equal(afterAction[0].read, true)

  saveNotices(file, afterAction)
  const reloaded = loadNotices(file, t0 + 60_000)
  assert.equal(reloaded.length, 1)
  assert.equal(reloaded[0].agent, 'claude')
  assert.deepEqual(reloaded[0].actionState, {
    status: 'allowed',
    text: 'Allowed for an hour.',
    at: t0 + 10_000,
    until
  })
})

test('a repeated keyed notice clears prior actionState and ignores stale action updates', () => {
  const t0 = 1_700_000_000_000
  const { items: first } = recordIntoList(
    [],
    {
      event: 'disk-stopped',
      key: 'disk-stopped:tab-1',
      tabId: 'tab-1',
      agent: 'codex',
      group: 'tab-1'
    },
    t0,
    () => 'n-1'
  )
  const { items: acted } = applyActionToList(first, 'n-1', t0, {
    status: 'allowed',
    text: 'Allowed for an hour.',
    at: t0 + 5_000,
    until: t0 + 3_600_000
  })
  assert.ok(acted[0].actionState)

  const t1 = t0 + 4_000_000
  const { items: repeated } = recordIntoList(
    acted,
    {
      event: 'disk-stopped',
      key: 'disk-stopped:tab-1',
      tabId: 'tab-1',
      agent: 'codex',
      group: 'tab-1'
    },
    t1,
    () => 'n-2'
  )
  assert.equal(repeated.length, 1)
  assert.equal(repeated[0].id, 'n-1')
  assert.equal(repeated[0].createdAt, t1)
  assert.equal(repeated[0].actionState, undefined)

  // A stale click carrying t0 must not overwrite the fresh t1 occurrence.
  const { items: afterStale, changed } = applyActionToList(repeated, 'n-1', t0, {
    status: 'stopped',
    text: 'Stopped.',
    at: t1 + 1_000
  })
  assert.equal(changed, false)
  assert.equal(afterStale[0].actionState, undefined)
})
