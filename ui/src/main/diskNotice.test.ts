// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import assert from 'node:assert/strict'
import { test } from 'node:test'
import { diskNoticeInput, diskPopup, gigabytes } from './diskNotice.ts'

const stopped = {
  tab_id: 'tab-one',
  project_path: '/p',
  disk: {
    type: 'stop',
    kind: 'agent',
    group: 'tab-one',
    program: 'engine',
    command: 'cargo bench',
    bytes: 31.4e9,
    minutes: 10
  }
}

test('a stop names the tab, the command and the amount, and keeps the group for the buttons', () => {
  assert.deepEqual(diskNoticeInput(stopped), {
    event: 'disk-stopped',
    key: 'disk-stopped:tab-one',
    projectPath: '/p',
    tabId: 'tab-one',
    subject: 'cargo bench',
    detail: '31 GB',
    outcome: 'agent',
    group: 'tab-one'
  })
})

test('what the human started is named by its program', () => {
  const input = diskNoticeInput({
    disk: { ...stopped.disk, type: 'over', kind: 'outside', group: '6-6' }
  })
  assert.equal(input?.subject, 'engine')
  assert.equal(input?.event, 'disk-over')
})

test('a shell tab notice carries the shell agent marker', () => {
  const input = diskNoticeInput({
    disk: { ...stopped.disk, type: 'over', kind: 'shell', group: '123-456' }
  })
  assert.equal(input?.agent, 'shell')
  assert.equal(input?.outcome, 'shell')
})

test('a request with an unknown type or kind or no group is refused', () => {
  assert.equal(diskNoticeInput({}), null)
  assert.equal(diskNoticeInput({ disk: { ...stopped.disk, type: 'warn' } }), null)
  assert.equal(diskNoticeInput({ disk: { ...stopped.disk, kind: 'other' } }), null)
  assert.equal(diskNoticeInput({ disk: { ...stopped.disk, group: '' } }), null)
})

test('a popup never carries the command or the program', () => {
  for (const type of ['stop', 'over', 'day']) {
    for (const kind of ['agent', 'shell', 'outside']) {
      const input = diskNoticeInput({ ...stopped, disk: { ...stopped.disk, type, kind } })
      assert.ok(input)
      const { title, body } = diskPopup(input)
      assert.match(body, /31 GB/)
      assert.doesNotMatch(title + body, /cargo|engine/)
    }
  }
})

test('amounts keep one decimal below 10 GB', () => {
  assert.equal(gigabytes(1.26e9), '1.3 GB')
  assert.equal(gigabytes(150.9e9), '150 GB')
})
