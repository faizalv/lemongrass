// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  claudeMcpAddCommand,
  conflictKindLabel,
  formatBytes,
  ipcErrorMessage,
  letterTypeLabel,
  mcpServerName,
  readerStatusLabel
} from './mailboxFormat.ts'

test('claudeMcpAddCommand formats ready-to-paste commands for Link and ngrok transports', () => {
  const linkCmd = claudeMcpAddCommand(
    'Design Review',
    'link',
    'slk_abc123',
    'https://link.sankasten.com/acct1/mcp'
  )
  assert.equal(
    linkCmd,
    'claude mcp add --transport http lgrass-design-review https://link.sankasten.com/acct1/mcp --header "Authorization: Bearer slk_abc123"'
  )

  const ngrokCmd = claudeMcpAddCommand(
    'Sam',
    'ngrok',
    'lgn_xyz789',
    'https://demo.ngrok.app'
  )
  assert.equal(
    ngrokCmd,
    'claude mcp add --transport http lgrass-sam https://demo.ngrok.app/mcp --header "Authorization: Bearer lgn_xyz789"'
  )

  const fallbackNgrok = claudeMcpAddCommand('', 'ngrok', 'lgn_xyz', '')
  assert.equal(
    fallbackNgrok,
    'claude mcp add --transport http lgrass-mailbox MAILBOX_URL/mcp --header "Authorization: Bearer lgn_xyz"'
  )
})

test('format helpers keep UI labels clear and dash free', () => {
  assert.equal(mcpServerName('  Team Alpha! '), 'lgrass-team-alpha')
  assert.equal(formatBytes(512), '512 B')
  assert.equal(formatBytes(2048), '2.0 KB')
  assert.equal(formatBytes(55 * 1024 * 1024), '55.0 MB')
  assert.equal(letterTypeLabel('handover'), 'Handover')
  assert.equal(letterTypeLabel('question'), 'Question')
  assert.equal(letterTypeLabel(''), 'Letter')
  assert.equal(conflictKindLabel('content'), 'Content')
  assert.equal(conflictKindLabel('binary'), 'Binary')
  assert.equal(conflictKindLabel('delete-modify'), 'Delete and modify')
  assert.equal(
    ipcErrorMessage(new Error("Error invoking remote method 'mailbox:sendDraft': Error: mailbox: missing handover.md")),
    'mailbox: missing handover.md'
  )
  const now = Date.parse('2026-12-10T00:00:00Z')
  assert.equal(readerStatusLabel(false, '2027-01-01T00:00:00Z', now), 'Active')
  assert.equal(readerStatusLabel(false, '2026-12-01T00:00:00Z', now), 'Expired')
  assert.equal(readerStatusLabel(true, '2027-01-01T00:00:00Z', now), 'Revoked')
})
