// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { createTui } from '../tui.mjs'
import {
  ACME_PROJECT,
  DOCS_IMAGES_DIR,
  baseBiblioFiles,
  baseBiblioTree,
  baseProjectFiles,
  preUnlockVault,
  switchPrdToPreview
} from './common.mjs'

const CLAUDE_TAB = 'tab-overview-claude'
const SSH_TAB = 'tab-overview-ssh'
const RESTER_TAB = 'tab-overview-rester'

export async function run(outDir = DOCS_IMAGES_DIR) {
  const fixture = {
    uiState: {
      lastProjectId: ACME_PROJECT.id,
      sidebarView: 'biblio',
      sidebarPane: 'files',
      sidebarPanel: 'git',
      sidebarFoldHeight: 540
    },
    projects: [ACME_PROJECT],
    layouts: {
      [ACME_PROJECT.id]: {
        focusedPaneId: 'pane-claude',
        root: {
          type: 'split',
          id: 'split-root',
          direction: 'column',
          sizes: [0.54, 0.46],
          children: [
            {
              type: 'split',
              id: 'split-top',
              direction: 'row',
              sizes: [0.46, 0.54],
              children: [
                {
                  type: 'leaf',
                  id: 'pane-prd',
                  activeTabId: 'tab-prd',
                  tabs: [{ id: 'tab-prd', kind: 'doc', path: 'scratchpad/invoice-retry/prd.md' }]
                },
                {
                  type: 'leaf',
                  id: 'pane-claude',
                  activeTabId: CLAUDE_TAB,
                  tabs: [
                    {
                      id: CLAUDE_TAB,
                      kind: 'shell',
                      label: 'Claude Code',
                      command: 'claude',
                      cwd: ACME_PROJECT.path
                    }
                  ]
                }
              ]
            },
            {
              type: 'split',
              id: 'split-bottom',
              direction: 'row',
              sizes: [0.5, 0.5],
              children: [
                {
                  type: 'leaf',
                  id: 'pane-ssh',
                  activeTabId: SSH_TAB,
                  tabs: [{ id: SSH_TAB, kind: 'sshServer', alias: 'staging-eu-1' }]
                },
                {
                  type: 'leaf',
                  id: 'pane-rester',
                  activeTabId: RESTER_TAB,
                  tabs: [{ id: RESTER_TAB, kind: 'resterClient' }]
                }
              ]
            }
          ]
        }
      }
    },
    tabTitles: { [CLAUDE_TAB]: 'Fix invoice retry' },
    tabOwners: {
      [ACME_PROJECT.id]: { [CLAUDE_TAB]: 'invoice-retry' },
      [ACME_PROJECT.path]: { [CLAUDE_TAB]: 'invoice-retry' }
    },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles(true) },
    projectFiles: { [ACME_PROJECT.path]: baseProjectFiles() },
    gitStatus: {
      [ACME_PROJECT.path]: {
        isRepo: true,
        branch: 'feat/invoice-retry',
        detached: false,
        upstream: 'origin/feat/invoice-retry',
        ahead: 1,
        behind: 0,
        hasCommits: true,
        pushTarget: 'origin/feat/invoice-retry',
        operation: null,
        operationRefs: null,
        files: [
          { path: 'internal/billing/retry.go', kind: 'modified', group: 'changed', staged: true },
          { path: 'internal/billing/retry_test.go', kind: 'added', group: 'stagedNew', staged: true }
        ]
      }
    },
    resters: ['payments-api'],
    resterSummaries: [
      {
        Name: 'payments-api',
        Environments: [{ Name: 'staging', BaseURL: 'https://staging.api.acme.example', Origin: '' }]
      }
    ],
    resterRequests: [
      {
        id: 'req-invoices',
        name: 'List pending retry jobs',
        rester: 'payments-api',
        environment: 'staging',
        user: 'qa-admin',
        method: 'GET',
        url: '/v1/invoices/retries?status=pending',
        headers: [],
        bodyKind: 'none',
        json: '',
        form: [],
        multipart: [],
        file: { path: '', size: 0, contentType: '' }
      }
    ],
    resterResponses: {
      default: {
        status: 200,
        headers: { 'content-type': ['application/json; charset=utf-8'] },
        body: JSON.stringify(
          {
            environment: 'staging',
            items: [
              { invoice_id: 'inv_00482', attempts: 2, state: 'pending' },
              { invoice_id: 'inv_00519', attempts: 2, state: 'pending' }
            ],
            total: 2
          },
          null,
          2
        ),
        binary: false,
        size: 162,
        truncated: false,
        durationMs: 64,
        url: 'https://staging.api.acme.example/v1/invoices/retries?status=pending'
      }
    },
    sshHosts: [{ alias: 'staging-eu-1', hostname: '10.42.8.14', user: 'deploy', port: 22, managed: true }],
    sshHome: { 'staging-eu-1': '/srv/acme-billing' },
    sshFiles: {
      'staging-eu-1': {
        '/srv/acme-billing': [
          { name: 'releases', dir: true, link: false, size: 4096, mode: 'drwxr-xr-x', mtime: Date.now() - 3600_000 },
          { name: 'logs', dir: true, link: false, size: 4096, mode: 'drwxr-xr-x', mtime: Date.now() - 1200_000 },
          { name: 'worker.env.example', dir: false, link: false, size: 612, mode: '-rw-r--r--', mtime: Date.now() - 7200_000 },
          { name: 'docker-compose.yml', dir: false, link: false, size: 1480, mode: '-rw-r--r--', mtime: Date.now() - 86400_000 }
        ]
      }
    }
  }

  return runScenario({
    name: 'overview',
    width: 1440,
    height: 860,
    fixture,
    outDir,
    async run({ page, wait, click, typePty, screenshot }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), CLAUDE_TAB, { timeout: 10_000 })
      await page.waitForFunction(() => window.__demo.hasPty('ssh:staging-eu-1'), { timeout: 10_000 })
      await wait(450)
      await switchPrdToPreview(page, wait)
      await preUnlockVault(page, wait, CLAUDE_TAB, ACME_PROJECT.path)

      const tui = createTui({
        page,
        tabId: CLAUDE_TAB,
        vendor: 'claude',
        cwd: ACME_PROJECT.path
      })
      await tui.boot()
      await tui.typeAndSubmit('Check staging retry_jobs with ch_8k2p and add the idempotency fix.', {
        charMs: 0,
        pauseBeforeEnterMs: 0
      })
      await tui.toolCall(
        'Bash',
        'lgrass db ch_8k2p --sql "SELECT invoice_id, COUNT(*) n FROM retry_jobs GROUP BY 1 HAVING COUNT(*) > 1"',
        [
          { text: 'inv_00482 | 2', tone: 'green' },
          { text: 'inv_00519 | 2', tone: 'green' }
        ],
        { runMs: 0 }
      )
      await tui.toolCall(
        'Bash',
        'go test -v ./internal/billing/...',
        [{ text: 'PASS  ok  acme-billing/internal/billing  0.412s', tone: 'green' }],
        { runMs: 0 }
      )
      await tui.reply(
        'Added `ux_retry_jobs_invoice_attempt` and restart-replay tests. Ready for review.',
        { pauseAfterMs: 0 }
      )

      await typePty(
        'ssh:staging-eu-1',
        [
          '\x1b[32mdeploy@staging-eu-1\x1b[0m:\x1b[34m/srv/acme-billing\x1b[0m$ systemctl status billing-worker --no-pager\r\n',
          '● billing-worker.service - Acme Billing Retry Worker\r\n',
          '     Active: \x1b[32mactive (running)\x1b[0m since Tue 2026-12-15 11:04:12 UTC\r\n'
        ],
        0
      )

      const filesToggle = page.locator('.files-toggle').first()
      if (await filesToggle.isVisible()) {
        await click(filesToggle, 120)
        await wait(350)
      }

      const sendBtn = page.getByRole('button', { name: /^Send$/ }).first()
      if (await sendBtn.isVisible()) {
        await click(sendBtn, 150)
        await wait(500)
      }

      // Hide demo cursor off-screen before capturing the clean static landing-page screenshot.
      await page.evaluate(() => window.__demoCursor.set(-200, -200))
      await wait(350)
      await screenshot('overview')
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
