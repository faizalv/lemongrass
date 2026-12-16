// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { createTui } from '../tui.mjs'
import { ACME_PROJECT, DOCS_DEMOS_DIR, baseBiblioFiles, baseBiblioTree } from './common.mjs'

const SHELL_TAB_ID = 'tab-claude-client'

const HEALTH_BODY = JSON.stringify(
  {
    status: 'healthy',
    region: 'eu-west-1',
    version: '2.14.3',
    uptime_seconds: 842190
  },
  null,
  2
)

const RETRY_JOBS_BODY = JSON.stringify(
  {
    environment: 'staging',
    caller: 'qa-admin',
    pending_count: 2,
    jobs: [
      {
        id: 'job_01J9C1',
        invoice_id: 'inv_00482',
        attempt_key: 'wh_evt_88412',
        attempts: 1,
        next_run_at: '2026-12-15T16:05:00Z'
      },
      {
        id: 'job_01J9C2',
        invoice_id: 'inv_00519',
        attempt_key: 'wh_evt_88419',
        attempts: 2,
        next_run_at: '2026-12-15T16:30:00Z'
      }
    ]
  },
  null,
  2
)

export async function run(outDir = DOCS_DEMOS_DIR) {
  const fixture = {
    uiState: {
      lastProjectId: ACME_PROJECT.id,
      sidebarView: 'biblio',
      sidebarPane: 'files',
      sidebarPanel: 'none',
      sidebarFoldHeight: 540
    },
    projects: [ACME_PROJECT],
    layouts: {
      [ACME_PROJECT.id]: {
        focusedPaneId: 'pane-term',
        root: {
          type: 'leaf',
          id: 'pane-term',
          activeTabId: SHELL_TAB_ID,
          tabs: [
            {
              id: SHELL_TAB_ID,
              kind: 'shell',
              label: 'Claude Code',
              command: 'claude',
              cwd: ACME_PROJECT.path
            }
          ]
        }
      }
    },
    tabTitles: { [SHELL_TAB_ID]: 'Verify staging API' },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles() },
    resters: ['payments-api'],
    resterSummaries: [
      {
        Name: 'payments-api',
        Environments: [
          {
            Name: 'staging',
            BaseURL: 'https://staging.api.acme.example',
            Origin: 'https://staging.app.acme.example'
          }
        ]
      }
    ],
    resterRequests: [
      {
        id: 'req-plain-health',
        name: 'Public status check',
        rester: '',
        environment: '',
        user: '',
        method: 'GET',
        url: 'https://status.acme.example/health',
        headers: [],
        bodyKind: 'none',
        json: '',
        form: [],
        multipart: [],
        file: { path: '', size: 0, contentType: '' }
      },
      {
        id: 'req-staging-retries',
        name: 'List pending retry jobs',
        rester: 'payments-api',
        environment: 'staging',
        user: 'qa-admin',
        method: 'GET',
        url: '/v1/retry-jobs?status=pending',
        headers: [],
        bodyKind: 'none',
        json: '',
        form: [],
        multipart: [],
        file: { path: '', size: 0, contentType: '' }
      }
    ],
    resterResponses: {
      'GET https://status.acme.example/health': {
        status: 200,
        headers: {
          'Content-Type': ['application/json; charset=utf-8'],
          'Cache-Control': ['no-store']
        },
        body: HEALTH_BODY,
        binary: false,
        size: HEALTH_BODY.length,
        truncated: false,
        durationMs: 38,
        url: 'https://status.acme.example/health'
      },
      'GET /v1/retry-jobs?status=pending': {
        status: 200,
        headers: {
          'Content-Type': ['application/json; charset=utf-8'],
          'X-Request-Id': ['req_01J9Z9K1'],
          'X-Auth-Subject': ['qa-admin@acme.example']
        },
        body: RETRY_JOBS_BODY,
        binary: false,
        size: RETRY_JOBS_BODY.length,
        truncated: false,
        durationMs: 74,
        url: 'https://staging.api.acme.example/v1/retry-jobs?status=pending'
      }
    }
  }

  return runScenario({
    name: 'rester-client',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), SHELL_TAB_ID, { timeout: 10_000 })
      await wait(240)

      const tui = createTui({
        page,
        tabId: SHELL_TAB_ID,
        vendor: 'claude',
        cwd: ACME_PROJECT.path
      })
      await tui.boot()
      await wait(350)

      await markStart()
      await wait(600)

      // 1. Open Rester Client while Vault is LOCKED -> works immediately in Plain mode.
      const clientBtn = page.locator('button[aria-label*="Rester Client" i]').first()
      await camera.focus(clientBtn, { scale: 1.8, durationMs: 480 })
      await click(clientBtn, 460)
      camera.reset({ durationMs: 480 })
      await wait(700)

      // Send Plain request without unlocking Vault.
      const sendBtn = page.getByRole('button', { name: /^Send$/ }).first()
      await sendBtn.waitFor({ state: 'visible', timeout: 10_000 })
      await click(sendBtn, 460)
      await wait(1250)

      // 2. Open rester dropdown -> inline Vault unlock -> select payments-api · staging (loads saved requests).
      const targetPicker = page.locator('.target-picker button').first()
      await camera.focus(targetPicker, { scale: 1.65, durationMs: 480 })
      await click(targetPicker, 440)
      await wait(550)

      const inlinePw = page.locator('input[type="password"]').first()
      await inlinePw.waitFor({ state: 'visible', timeout: 8_000 })
      await click(inlinePw, 360)
      await page.keyboard.type('demo-passphrase', { delay: 40 })
      await wait(280)
      await click(page.getByRole('button', { name: /^Unlock$/ }).first(), 420)
      await wait(750)

      const stagingResterOpt = page.getByText('payments-api', { exact: false }).last()
      await click(stagingResterOpt, 440)
      camera.reset({ durationMs: 480 })
      await wait(650)

      const savedRetryReq = page.locator('.request-item').filter({ hasText: 'List pending retry jobs' }).first()
      if (await savedRetryReq.isVisible()) {
        await click(savedRetryReq, 400)
        await wait(400)
      }

      // 3. Send Vault-authenticated request as qa-admin -> inspect Tree, Headers, Run history, Flush token.
      await click(sendBtn, 460)
      await wait(1300)

      const headersRadio = page
        .locator('.response, .response-panel, .client-main')
        .getByRole('radio', { name: 'Headers', exact: true })
        .last()
      if (await headersRadio.isVisible()) {
        await click(headersRadio, 420)
        await wait(1050)
        const treeRadio = page
          .locator('.response, .response-panel, .client-main')
          .getByRole('radio', { name: 'Tree', exact: true })
          .last()
        if (await treeRadio.isVisible()) {
          await click(treeRadio, 420)
          await wait(700)
        }
      }

      const historyBtn = page.locator('.history button').first()
      if (await historyBtn.isVisible()) {
        await click(historyBtn, 420)
        await wait(1000)
        await page.keyboard.press('Escape')
        await wait(350)
      }

      const flushBtn = page.getByRole('button', { name: /^Flush token$/ }).first()
      await click(flushBtn, 440)
      await wait(1350)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
