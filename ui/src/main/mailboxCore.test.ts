// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import * as net from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import {
  applyUnreadIds,
  callIpcJson,
  createReconnectController,
  dropProjectFromConfig,
  issueLocalReader,
  loadMailboxConfig,
  mergeUnreadCounts,
  migrateNodeConfigIfNeeded,
  noticeForLinkHint,
  noticeForMailboxHint,
  noticeInputForLinkHint,
  noticeInputForMailboxHint,
  projectLocalReaders,
  removeLocalReader,
  revokeLocalReader,
  rotateLocalReader,
  sanitizeDevice,
  sanitizeLinkReader,
  sanitizeLinkStatus,
  sanitizeLocalStatus,
  sanitizeSyncProgress,
  sanitizeSyncStatus,
  updateLocalReader
} from './mailboxCore.ts'

function tempStore(): string {
  return mkdtempSync(join(tmpdir(), 'lgmailbox-'))
}

test('migrateNodeConfigIfNeeded keeps tokens and tunnel while dropping shares and never clobbers mailbox.json', () => {
  const dir = tempStore()
  const legacy = {
    projects: [{ alias: 'alpha', projectId: 'p-1' }],
    grants: [
      {
        id: 'g-1',
        label: 'Sam',
        shares: [{ alias: 'alpha', books: ['guide'], tasks: [], laws: [], handovers: [] }],
        expiresAt: '2027-01-01T00:00:00Z',
        revoked: false,
        createdAt: '2026-10-01T00:00:00Z',
        tokenHash: 'abcdef123456'
      }
    ],
    tunnel: {
      provider: 'ngrok',
      authtoken: 'secret-ngrok-token',
      domain: 'demo.ngrok.app',
      until: '0001-01-01T00:00:00Z'
    }
  }
  writeFileSync(join(dir, 'node.json'), JSON.stringify(legacy, null, 2), { mode: 0o600 })

  assert.equal(migrateNodeConfigIfNeeded(dir), true)
  const migratedRaw = JSON.parse(readFileSync(join(dir, 'mailbox.json'), 'utf-8')) as Record<
    string,
    unknown
  >
  const grants = migratedRaw.grants as Record<string, unknown>[]
  assert.equal(grants.length, 1)
  assert.equal(grants[0].id, 'g-1')
  assert.equal(grants[0].tokenHash, 'abcdef123456')
  assert.equal('shares' in grants[0], false)
  assert.equal((migratedRaw.tunnel as Record<string, unknown>).authtoken, 'secret-ngrok-token')
  if (process.platform !== 'win32') {
    assert.equal(statSync(join(dir, 'mailbox.json')).mode & 0o777, 0o600)
  }

  // Subsequent migration must be a no-op and never overwrite mailbox.json.
  writeFileSync(
    join(dir, 'mailbox.json'),
    JSON.stringify({
      projects: [],
      grants: [],
      tunnel: { provider: 'local', until: '0001-01-01T00:00:00Z' }
    }),
    { mode: 0o600 }
  )
  assert.equal(migrateNodeConfigIfNeeded(dir), false)
  assert.equal(loadMailboxConfig(dir).tunnel.provider, 'local')
})

test('local reader issue, update, rotate, revoke, remove and dropProject work without exposing token hashes', () => {
  const dir = tempStore()
  const issued = issueLocalReader(dir, 'Alex', undefined, 14)
  assert.equal(issued.transport, 'ngrok')
  assert.ok(issued.token.startsWith('lgn_'))

  const before = loadMailboxConfig(dir)
  assert.equal(before.grants.length, 1)
  const originalHash = before.grants[0].tokenHash
  assert.ok(originalHash.length === 64)

  const projected = projectLocalReaders(before.grants, {
    running: true,
    lastUsed: { [issued.id]: '2026-12-10T01:00:00Z' },
    readerStats: { [issued.id]: { heldCount: 2, replyBytes: 512 } }
  })
  assert.equal(projected.length, 1)
  assert.equal('tokenHash' in projected[0], false)
  assert.equal('token' in projected[0], false)
  assert.equal(projected[0].heldCount, 2)
  assert.equal(projected[0].replyBytes, 512)

  updateLocalReader(dir, issued.id, 'Alex Updated', '2027-06-01T00:00:00Z')
  assert.equal(loadMailboxConfig(dir).grants[0].label, 'Alex Updated')

  const rotated = rotateLocalReader(dir, issued.id)
  assert.equal(rotated.id, issued.id)
  assert.notEqual(rotated.token, issued.token)
  assert.notEqual(loadMailboxConfig(dir).grants[0].tokenHash, originalHash)

  revokeLocalReader(dir, issued.id)
  assert.equal(loadMailboxConfig(dir).grants[0].revoked, true)
  assert.throws(() => rotateLocalReader(dir, issued.id), /revoked/)

  removeLocalReader(dir, issued.id)
  assert.equal(loadMailboxConfig(dir).grants.length, 0)

  const cfg = loadMailboxConfig(dir)
  cfg.projects.push({ alias: 'proj-a', projectId: 'id-a' })
  writeFileSync(join(dir, 'mailbox.json'), JSON.stringify(cfg), { mode: 0o600 })
  assert.equal(dropProjectFromConfig(dir, 'id-a'), true)
  assert.equal(loadMailboxConfig(dir).projects.length, 0)
})

test('sanitizers strictly strip private keys, session tokens, and post-issue reader tokens', () => {
  const linkStatus = sanitizeLinkStatus({
    configured: true,
    serverUrl: 'https://link.sankasten.com',
    accountId: 'acct1234',
    deviceId: 'dev1234',
    deviceName: 'Workstation',
    readerUrl: 'https://link.sankasten.com/acct1234/mcp',
    connected: true,
    connecting: false,
    private_key: 'SUPER_SECRET_ED25519_KEY',
    privateKey: 'SUPER_SECRET_ED25519_KEY',
    session_token: 'SUPER_SECRET_SESSION',
    sessionToken: 'SUPER_SECRET_SESSION',
    unreadCount: 3,
    unreadByProject: { p1: 3 },
    servedPostcodes: ['abcd1234'],
    notices: []
  })
  const serialized = JSON.stringify(linkStatus)
  assert.equal(serialized.includes('SUPER_SECRET'), false)
  assert.equal(linkStatus.accountId, 'acct1234')
  assert.equal(linkStatus.connected, true)

  const reader = sanitizeLinkReader({
    id: 'gr-1',
    label: 'Reviewer',
    createdAt: '2026-12-01T00:00:00Z',
    expiresAt: '2027-01-01T00:00:00Z',
    token: 'slk_should_never_leak',
    tokenHash: 'hash_should_never_leak'
  })
  assert.ok(reader)
  assert.equal('token' in reader, false)
  assert.equal('tokenHash' in reader, false)

  const device = sanitizeDevice({
    id: 'dev-1',
    name: 'Laptop',
    createdAt: '2026-12-01T00:00:00Z',
    isCurrent: true,
    privateKey: 'leak'
  })
  assert.ok(device)
  assert.equal('privateKey' in device, false)
})

test('reconnect controller pokes immediately on wake or online and debounces rapid bursts', async () => {
  let pokes = 0
  let clock = 1000
  const ctrl = createReconnectController(
    async () => {
      pokes++
    },
    1500,
    () => clock
  )

  assert.equal(await ctrl.trigger(), true)
  assert.equal(pokes, 1)

  clock = 1500
  assert.equal(await ctrl.trigger(), false)
  assert.equal(pokes, 1)

  clock = 2600
  assert.equal(await ctrl.trigger(), true)
  assert.equal(pokes, 2)
})

test('hint notification mappers emit fixed safe copy with zero dashes and ignore non-alert hints', () => {
  const notices = [
    noticeForMailboxHint({ kind: 'reply', project_id: 'p1', mail_id: 'm1' }, 'Demo App'),
    noticeForMailboxHint({ kind: 'many_addresses', grant_id: 'g1' }),
    noticeForLinkHint({ kind: 'mail', project_id: 'p1', mail_id: 'm2' }, 'Demo App'),
    noticeForLinkHint({ kind: 'reply', project_id: 'p1', mail_id: 'm3' })
  ]
  for (const n of notices) {
    assert.ok(n)
    assert.equal(n.channel, 'mailbox:open')
    assert.equal(n.title.includes('--'), false)
    assert.equal(n.title.includes('—'), false)
    assert.equal(n.body.includes('--'), false)
    assert.equal(n.body.includes('—'), false)
  }
  assert.equal(notices[0]?.body, 'An external MCP contact sent a reply in Demo App.')
  assert.equal(notices[1]?.payload?.section, 'contacts')
  assert.equal(notices[2]?.body, 'A new letter arrived in Demo App.')
  assert.equal(notices[3]?.body, 'A reply arrived in your Mailbox.')
  assert.equal(noticeForLinkHint({ kind: 'receipt' }), null)
  assert.equal(
    noticeForLinkHint({ kind: 'sync_progress', project_id: 'p1', phase: 'uploading' }),
    null
  )
  assert.equal(noticeForLinkHint({ kind: 'status' }), null)
  assert.equal(noticeForMailboxHint({ kind: 'unknown' }), null)
})

test('noticeInputForLinkHint and noticeInputForMailboxHint emit non-overwriting Mailbox events with project context', () => {
  const letter1 = noticeInputForLinkHint(
    { kind: 'mail', project_id: 'p1', mail_id: 'm1' },
    '/work/demo-alpha'
  )
  const letter2 = noticeInputForLinkHint(
    { kind: 'mail', project_id: 'p1', mail_id: 'm2' },
    '/work/demo-alpha'
  )
  assert.deepEqual(letter1, {
    event: 'mailbox-letter',
    key: 'mailbox-letter:p1:m1',
    projectPath: '/work/demo-alpha',
    subject: 'm1',
    detail: 'p1'
  })
  assert.notEqual(letter1?.key, letter2?.key)

  const linkReply = noticeInputForLinkHint(
    { kind: 'reply', project_id: 'p2', mail_id: 'r1' },
    '/work/demo-beta'
  )
  assert.deepEqual(linkReply, {
    event: 'mailbox-reply',
    key: 'mailbox-reply:p2:r1',
    projectPath: '/work/demo-beta',
    subject: 'r1',
    detail: 'p2'
  })

  const localReply = noticeInputForMailboxHint(
    { kind: 'reply', project_id: 'p2', mail_id: 'r2' },
    '/work/demo-beta'
  )
  assert.equal(localReply?.event, 'mailbox-reply')
  assert.equal(localReply?.key, 'mailbox-reply:p2:r2')

  const tokenNotice = noticeInputForMailboxHint({ kind: 'many_addresses', grant_id: 'g9' })
  assert.deepEqual(tokenNotice, {
    event: 'mailbox-notice',
    key: 'mailbox-notice:g9',
    subject: 'g9',
    detail: 'many_addresses'
  })

  assert.equal(noticeInputForLinkHint({ kind: 'sync_progress', project_id: 'p1' }), null)
  assert.equal(noticeInputForLinkHint({ kind: 'receipt' }), null)
})

test('sanitizeSyncProgress, sanitizeSyncStatus, and sanitizeLinkStatus handle live progress cleanly', () => {
  const fromHint = sanitizeSyncProgress({
    project_id: 'p1',
    phase: 'uploading',
    done: 12,
    total: 45,
    updatedAt: '2026-12-10T11:00:00Z'
  })
  assert.deepEqual(fromHint, {
    projectId: 'p1',
    phase: 'uploading',
    done: 12,
    total: 45,
    error: undefined,
    updatedAt: '2026-12-10T11:00:00Z'
  })

  assert.equal(sanitizeSyncProgress({ project_id: 'p1', phase: 'bogus' }), undefined)

  const syncStatus = sanitizeSyncStatus(
    {
      projectId: 'p1',
      attached: true,
      objectId: 'obj1',
      localBase: 3,
      syncing: true,
      progress: {
        projectId: 'p1',
        phase: 'pulling',
        done: 2,
        total: 5,
        updatedAt: '2026-12-10T11:01:00Z'
      }
    },
    'p1'
  )
  assert.equal(syncStatus.syncing, true)
  assert.equal(syncStatus.progress?.phase, 'pulling')
  assert.equal(syncStatus.progress?.done, 2)
  assert.equal(syncStatus.progress?.total, 5)

  const linkStatus = sanitizeLinkStatus({
    configured: true,
    connected: true,
    syncProgress: {
      p1: {
        projectId: 'p1',
        phase: 'uploading',
        done: 3,
        total: 10,
        updatedAt: '2026-12-10T11:02:00Z'
      }
    }
  })
  assert.equal(linkStatus.syncProgress?.p1.phase, 'uploading')
  assert.equal(linkStatus.syncProgress?.p1.total, 10)
})

test('callIpcJson exchanges newline-delimited JSON without half-closing and surfaces daemon errors', async () => {
  const dir = tempStore()
  const sockPath = join(dir, 'test.sock')
  const server = net.createServer((conn) => {
    let buf = ''
    conn.on('data', (chunk) => {
      buf += chunk.toString('utf-8')
      if (!buf.includes('\n')) return
      const req = JSON.parse(buf.trim()) as { op: string }
      if (req.op === 'reconnect') conn.end(JSON.stringify({ ok: true, poked: true }) + '\n')
      else conn.end(JSON.stringify({ ok: false, error: 'link: bad op' }) + '\n')
    })
  })
  await new Promise<void>((resolve) => server.listen(sockPath, resolve))

  const connect = (): Promise<net.Socket> =>
    new Promise((resolve, reject) => {
      const s = net.createConnection(sockPath)
      s.once('connect', () => resolve(s))
      s.once('error', reject)
    })

  try {
    const okResp = await callIpcJson<{ poked?: boolean }>(connect, 'link', { op: 'reconnect' })
    assert.equal(okResp.poked, true)

    await assert.rejects(callIpcJson(connect, 'link', { op: 'invalid' }), /link: bad op/)
  } finally {
    server.close()
  }
})

test('device_delete IPC sends device_id and surfaces server conflict errors', async () => {
  const dir = tempStore()
  const sockPath = join(dir, 'device-delete.sock')
  const seen: { op?: string; device_id?: string }[] = []
  const server = net.createServer((conn) => {
    let buf = ''
    conn.on('data', (chunk) => {
      buf += chunk.toString('utf-8')
      if (!buf.includes('\n')) return
      const req = JSON.parse(buf.trim()) as { op?: string; device_id?: string }
      seen.push(req)
      if (req.op === 'device_delete' && req.device_id === 'revoked000000001') {
        conn.end(JSON.stringify({ ok: true }) + '\n')
      } else {
        conn.end(
          JSON.stringify({ ok: false, error: 'link: device must be revoked before deletion' }) +
            '\n'
        )
      }
    })
  })
  await new Promise<void>((resolve) => server.listen(sockPath, resolve))

  const connect = (): Promise<net.Socket> =>
    new Promise((resolve, reject) => {
      const s = net.createConnection(sockPath)
      s.once('connect', () => resolve(s))
      s.once('error', reject)
    })

  try {
    const okResp = await callIpcJson<{ ok?: boolean }>(connect, 'link', {
      op: 'device_delete',
      device_id: 'revoked000000001'
    })
    assert.equal(okResp.ok, true)
    assert.deepEqual(seen[0], { op: 'device_delete', device_id: 'revoked000000001' })

    await assert.rejects(
      callIpcJson(connect, 'link', { op: 'device_delete', device_id: 'active0000000002' }),
      /revoked before deletion/
    )
  } finally {
    server.close()
  }
})

test('mergeUnreadCounts and applyUnreadIds combine local and Link unread state', () => {
  const local = sanitizeLocalStatus({
    running: true,
    unreadCount: 1,
    unreadByProject: { p1: 1 }
  })
  const link = sanitizeLinkStatus({
    configured: true,
    connected: true,
    unreadCount: 2,
    unreadByProject: { p1: 1, p2: 1 }
  })
  const merged = mergeUnreadCounts(local, link)
  assert.equal(merged.unreadCount, 3)
  assert.deepEqual(merged.unreadByProject, { p1: 2, p2: 1 })

  const updated = applyUnreadIds(
    [
      {
        projectId: 'p1',
        mailId: 'm1',
        transport: 'link',
        kind: 'letter',
        from: 'peer',
        fromLabel: 'Peer',
        sentAt: '',
        receivedAt: '',
        title: 'Hi',
        type: '',
        intent: '',
        parts: [],
        unread: false
      },
      {
        projectId: 'p1',
        mailId: 'm2',
        transport: 'ngrok',
        kind: 'letter',
        from: 'reader',
        fromLabel: 'Reader',
        sentAt: '',
        receivedAt: '',
        title: 'Reply',
        type: '',
        intent: '',
        parts: [],
        unread: true
      }
    ],
    { p1: ['m1'] }
  )
  assert.equal(updated[0].unread, true)
  assert.equal(updated[1].unread, true)
})
