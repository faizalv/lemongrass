// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import { codeParts, parseHandover, parseWhiteboard, unlistedHandovers } from './whiteboard.ts'

const BOARD = [
  '# Whiteboard',
  '',
  '1. retry-policy [worker,queue] -> retry-policy.md',
  '2. mail-import [blocked, mail] -> mail-import.md',
  '3. untagged -> untagged.md',
  'ask about the rest'
].join('\n')

test('rows keep their order, and blocked leaves the tags', () => {
  const entries = parseWhiteboard(BOARD)
  assert.equal(entries.length, 4)
  assert.deepEqual(entries[1], {
    kind: 'row',
    rank: '2',
    slug: 'mail-import',
    tags: ['mail'],
    blocked: true,
    file: 'mail-import.md'
  })
  assert.equal(entries[2].kind === 'row' && entries[2].tags.length, 0)
})

test('a line that is not a row shows as text', () => {
  assert.deepEqual(parseWhiteboard(BOARD)[3], { kind: 'text', text: 'ask about the rest' })
})

test('a handover without a row is unlisted', () => {
  const files = ['whiteboard.md', 'retry-policy.md', 'mail-import.md', 'untagged.md', 'new.md']
  assert.deepEqual(unlistedHandovers(parseWhiteboard(BOARD), files), ['new.md'])
})

test('a handover gives its title, first sentence and status', () => {
  const raw = [
    '# Retry policy: handover',
    '',
    'Retries in `queue. worker` for v1.2 jobs,',
    'built. Design and phases: `biblio/scratchpad/retry-policy/prd.md`.',
    '',
    '## Status (authoritative, the Log below is history only)',
    '',
    'Resume at Phase 2.',
    '',
    '- one',
    '',
    '## Log (history only, not authoritative)',
    '',
    'See the log.'
  ].join('\n')
  assert.deepEqual(parseHandover(raw, 'retry-policy'), {
    title: 'Retry policy',
    summary: 'Retries in `queue. worker` for v1.2 jobs, built.',
    status: 'Resume at Phase 2.\n\n- one'
  })
})

test('the handover suffix goes whatever joins it to the title', () => {
  for (const heading of ['# Mail, handover', '# Mail -- handover', '# Mail: handover'])
    assert.equal(parseHandover(heading, 'x').title, 'Mail', heading)
  assert.equal(parseHandover('', 'mail-import').title, 'Mail import')
})

test('code spans are told apart from text', () => {
  assert.deepEqual(codeParts('Probe `agy` now'), [
    { text: 'Probe ', code: false },
    { text: 'agy', code: true },
    { text: ' now', code: false }
  ])
})
