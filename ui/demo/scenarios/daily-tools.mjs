// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { ACME_PROJECT, DOCS_DEMOS_DIR, baseBiblioFiles, baseBiblioTree } from './common.mjs'

const SSH_TAB = 'tab-ssh-staging'

export async function run(outDir = DOCS_DEMOS_DIR) {
  const fixture = {
    uiState: {
      lastProjectId: ACME_PROJECT.id,
      sidebarView: 'biblio',
      sidebarPane: 'ssh',
      sidebarPanel: 'none',
      sidebarFoldHeight: 540
    },
    projects: [ACME_PROJECT],
    layouts: {
      [ACME_PROJECT.id]: {
        focusedPaneId: 'pane-ssh',
        root: {
          type: 'leaf',
          id: 'pane-ssh',
          activeTabId: SSH_TAB,
          tabs: [{ id: SSH_TAB, kind: 'sshServer', alias: 'staging-eu-1' }]
        }
      }
    },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles(false) },
    sshHosts: [
      {
        alias: 'staging-eu-1',
        hostname: '10.42.8.14',
        user: 'deploy',
        port: 22,
        managed: true
      },
      {
        alias: 'worker-eu-2',
        hostname: '10.42.8.15',
        user: 'deploy',
        port: 22,
        managed: true
      }
    ],
    sshKeys: [
      {
        path: '/home/dev/.ssh/id_ed25519',
        type: 'ed25519',
        comment: 'dev@acme.example',
        inAgent: true
      }
    ],
    sshHome: { 'staging-eu-1': '/srv/acme-billing' },
    sshFiles: {
      'staging-eu-1': {
        '/srv/acme-billing': [
          {
            name: 'releases',
            dir: true,
            link: false,
            size: 4096,
            mode: 'drwxr-xr-x',
            mtime: Date.now() - 3600_000
          },
          {
            name: 'logs',
            dir: true,
            link: false,
            size: 4096,
            mode: 'drwxr-xr-x',
            mtime: Date.now() - 1200_000
          },
          {
            name: 'worker.env.example',
            dir: false,
            link: false,
            size: 612,
            mode: '-rw-r--r--',
            mtime: Date.now() - 7200_000
          },
          {
            name: 'docker-compose.yml',
            dir: false,
            link: false,
            size: 1480,
            mode: '-rw-r--r--',
            mtime: Date.now() - 86400_000
          }
        ]
      }
    },
    sshFileContents: {
      'staging-eu-1': {
        '/srv/acme-billing/worker.env.example': [
          '# Acme Billing Retry Worker (staging-eu-1)',
          'WORKER_CONCURRENCY=8',
          'RETRY_BACKOFF_SCHEDULE=60s,600s,3600s,14400s',
          'IDEMPOTENCY_INDEX=ux_retry_jobs_invoice_attempt',
          'LOG_LEVEL=info'
        ].join('\n')
      }
    },
    mailbox: {
      state: {
        tunnel: { provider: 'local', authtokenSet: false, domain: '', localPort: 0 },
        localStatus: {
          running: false,
          connecting: false,
          postcodes: [],
          notices: [],
          unreadCount: 0,
          unreadByProject: {}
        },
        linkStatus: {
          configured: true,
          serverUrl: 'https://link.sankasten.com',
          accountId: 'acc-dev',
          accountName: 'alex@acme.example',
          deviceId: 'dev-1',
          deviceName: 'workstation',
          connected: true,
          connecting: false,
          unreadCount: 1,
          unreadByProject: { [ACME_PROJECT.id]: 1 },
          servedPostcodes: ['acme-billing'],
          notices: []
        },
        localReaders: [],
        linkReaders: [],
        projects: [
          {
            projectId: ACME_PROJECT.id,
            name: 'acme-billing',
            alias: 'acme-billing',
            path: ACME_PROJECT.path
          }
        ],
        unreadCount: 1,
        unreadByProject: { [ACME_PROJECT.id]: 1 },
        hostname: 'workstation'
      },
      contacts: [
        {
          peer: 'peer-maya',
          email: 'maya@acme.example',
          name: 'Maya Chen',
          paired: true,
          addedAt: new Date().toISOString()
        }
      ],
      contactPostcodes: { 'peer-maya': [{ id: 'pc-billing', label: 'acme-billing' }] },
      postcodes: [
        {
          id: 'pc-self',
          label: 'acme-billing',
          sharedWith: ['peer-maya'],
          projectId: ACME_PROJECT.id
        }
      ],
      inbox: [
        {
          projectId: ACME_PROJECT.id,
          mailId: 'mail-in-1',
          transport: 'link',
          fromAccount: 'peer-maya',
          fromLabel: 'Maya Chen',
          fromPostcode: 'acme-billing',
          toPostcode: 'acme-billing',
          receivedAt: new Date(Date.now() - 18 * 60 * 1000).toISOString(),
          title: 'Staging webhook replay observations',
          type: 'note',
          intent: 'Notes from staging replay window before your migration lands.',
          unread: true,
          parts: [
            {
              name: 'summary.md',
              kind: 'text',
              mediaType: 'text/markdown',
              summary: 'Observed 2 duplicate jobs during restart window',
              size: 420
            },
            {
              name: 'check.sql',
              kind: 'text',
              mediaType: 'text/plain',
              summary: 'Staging duplicate query',
              size: 128
            }
          ]
        }
      ],
      parts: {
        'summary.md': [
          '# Staging webhook replay observations',
          '',
          'During the 11:00 UTC restart window we saw 2 duplicate `retry_jobs` for `inv_00482` and `inv_00519`.',
          'Ready for your unique index handover whenever tests are green.'
        ].join('\n'),
        'check.sql': [
          'SELECT invoice_id, COUNT(*) AS duplicates',
          'FROM retry_jobs',
          'GROUP BY invoice_id',
          'HAVING COUNT(*) > 1;'
        ].join('\n')
      },
      drafts: [
        {
          projectId: ACME_PROJECT.id,
          draftId: 'draft-handover-1',
          type: 'handover',
          to: 'Maya Chen',
          title: 'Invoice retry migration handover',
          intent: 'Share staging duplicate count and migration checklist before release.',
          parts: [
            {
              name: 'body.md',
              kind: 'text',
              mediaType: 'text/markdown',
              summary: 'Migration plan and staging check',
              size: 1240
            }
          ],
          entities: [{ kind: 'task', name: 'invoice-retry' }],
          valid: true
        }
      ],
      sent: []
    }
  }

  return runScenario({
    name: 'daily-tools',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click, moveTo, typePty }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction(() => window.__demo.hasPty('ssh:staging-eu-1'), { timeout: 10_000 })
      await wait(450)

      // Boot onto a realistic connected Linux SSH prompt on staging-eu-1.
      const prompt = '\x1b[32mdeploy@staging-eu-1\x1b[0m:\x1b[34m/srv/acme-billing\x1b[0m$ '
      await typePty(
        'ssh:staging-eu-1',
        [
          '\x1b[2mConnected to staging-eu-1 (10.42.8.14) via ed25519 · dev@acme.example\x1b[0m\r\n',
          prompt
        ],
        0
      )
      await wait(350)

      await markStart()
      await wait(550)

      // 1. Live SSH command checking the billing worker service status.
      const cmd = 'systemctl status billing-worker --no-pager'
      for (let i = 0; i < cmd.length; i += 2) {
        await page.evaluate(
          ({ ch }) => window.__demo.pushPty('ssh:staging-eu-1', ch),
          { ch: cmd.slice(i, i + 2) }
        )
        await wait(28)
      }
      await wait(220)
      await typePty(
        'ssh:staging-eu-1',
        [
          '\r\n',
          '\x1b[32m●\x1b[0m billing-worker.service - Acme Billing Retry Worker\r\n',
          '     Loaded: loaded (/etc/systemd/system/billing-worker.service; enabled)\r\n',
          '     Active: \x1b[1;32mactive (running)\x1b[0m since Tue 2026-12-15 11:04:12 UTC; 1 day 11h ago\r\n',
          '   Main PID: 18422 (billing-worker)\r\n',
          '     Memory: 42.8M\r\n',
          '\r\n',
          prompt
        ],
        75
      )
      await wait(800)

      // 2. Open remote Files explorer drawer beside the SSH terminal.
      const filesToggle = page.locator('.files-toggle').first()
      await filesToggle.waitFor({ state: 'visible', timeout: 8_000 })
      await click(filesToggle, 500)
      await wait(950)

      // 3. Double-click worker.env.example to open Lemongrass's built-in remote file editor.
      const envRow = page.getByText('worker.env.example', { exact: true }).first()
      await envRow.waitFor({ state: 'visible', timeout: 8_000 })
      await moveTo(envRow, 460)
      await envRow.dblclick()
      await wait(1850)

      // 4. Zoom to bottom-left Mailbox icon (unread badge 1) -> Inbox -> read part -> Drafts -> Send -> Sent.
      const mailboxBtn = page.locator('.sidebar-rail button[aria-label^="Mailbox"]').first()
      await camera.focus(mailboxBtn, { scale: 1.85, durationMs: 540 })
      await click(mailboxBtn, 520)
      camera.reset({ durationMs: 540 })
      await wait(1000)

      // Open the Inbox letter from Maya Chen (auto-opens summary.md), then click the second part (check.sql).
      const dialog = page.locator('[role="dialog"]').first()
      await dialog.waitFor({ state: 'visible', timeout: 8_000 })
      const inboxLetter = dialog
        .locator('.letter-item')
        .filter({ hasText: 'Staging webhook replay observations' })
        .first()
      await inboxLetter.waitFor({ state: 'visible', timeout: 8_000 })
      await click(inboxLetter, 460)
      await wait(1100)

      const secondPartBtn = dialog.locator('.parts-bar button').nth(1)
      if (await secondPartBtn.isVisible()) {
        await click(secondPartBtn, 440)
        await wait(1100)
      }

      // Switch to Drafts -> review agent-drafted handover to Maya Chen -> Send.
      const draftsRadio = dialog.getByRole('radio', { name: /Drafts/i }).first()
      await draftsRadio.waitFor({ state: 'visible', timeout: 8_000 })
      await click(draftsRadio, 460)
      await wait(1200)

      const sendDraftBtn = dialog.getByRole('button', { name: /^Send$/i }).first()
      await sendDraftBtn.waitFor({ state: 'visible', timeout: 8_000 })
      await click(sendDraftBtn, 460)
      await wait(950)

      // Switch to Sent to confirm delivered status.
      const sentRadio = dialog.getByRole('radio', { name: /Sent/i }).first()
      await sentRadio.waitFor({ state: 'visible', timeout: 8_000 })
      await click(sentRadio, 460)
      await wait(1750)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
