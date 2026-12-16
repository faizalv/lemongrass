// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { createTui } from '../tui.mjs'
import { ACME_PROJECT, DOCS_DEMOS_DIR, baseBiblioFiles, baseBiblioTree } from './common.mjs'

const SHELL_TAB_ID = 'tab-claude-vault'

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
    tabTitles: { [SHELL_TAB_ID]: 'Fix invoice retry' },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles() },
    connections: {
      'billing-staging': ['invoices', 'retry_jobs', 'customers', 'payments'],
      'analytics-ro': ['events', 'daily_rollups']
    },
    connectionSSHHosts: { 'analytics-ro': 'staging-eu-1' },
    channels: [
      {
        ID: 'chan-db-1',
        Name: 'staging-retry-check',
        DBName: 'billing-staging',
        Scope: { Tables: ['invoices', 'retry_jobs'], Operations: ['select'] },
        ExpiresAt: new Date(Date.now() + 9 * 60 * 1000).toISOString(),
        Active: true
      }
    ],
    resters: ['payments-api'],
    resterSummaries: [
      {
        Name: 'payments-api',
        Environments: [
          {
            Name: 'staging',
            BaseURL: 'https://staging.api.acme.example',
            Origin: 'https://staging.app.acme.example'
          },
          {
            Name: 'production',
            BaseURL: 'https://api.acme.example',
            Origin: 'https://app.acme.example'
          }
        ]
      }
    ],
    resterRecords: {
      'payments-api': {
        Name: 'payments-api',
        Environments: [
          {
            Name: 'staging',
            BaseURL: 'https://staging.api.acme.example',
            Origin: 'https://staging.app.acme.example'
          },
          {
            Name: 'production',
            BaseURL: 'https://api.acme.example',
            Origin: 'https://app.acme.example'
          }
        ],
        API: {
          Enabled: true,
          Login: {
            Method: 'POST',
            Path: '/v1/auth/login',
            TokenPath: 'access_token',
            Placement: 'bearer'
          }
        },
        Web: { Enabled: true, Steps: [] },
        Users: [
          { Name: 'qa-admin', Environments: ['staging'], Tags: ['admin'] },
          { Name: 'readonly-bot', Environments: ['staging', 'production'], Tags: ['readonly'] }
        ]
      }
    },
    httpChannels: [
      {
        ID: 'hchan-1',
        Name: 'staging-api-check',
        Rester: 'payments-api',
        Environment: 'staging',
        Type: 'api',
        Scope: {
          Methods: ['GET', 'POST'],
          Exclusions: [{ Method: 'DELETE', PathPattern: '/v1/invoices/*' }]
        },
        WebScope: null,
        ExpiresAt: new Date(Date.now() + 14 * 60 * 1000).toISOString(),
        Active: true
      }
    ],
    asks: [
      {
        id: 'ask-hist-1',
        type: 'db',
        tab_id: SHELL_TAB_ID,
        cwd: ACME_PROJECT.path,
        created_at: new Date(Date.now() - 8 * 60 * 1000).toISOString(),
        state: 'answered',
        blocking: true,
        tables: ['invoices', 'retry_jobs'],
        operations: ['SELECT'],
        short_id: 'ch_8k2p',
        granted: { tables: ['invoices', 'retry_jobs'], operations: ['select'] },
        reason: 'Check staging invoices and retry_jobs for duplicate retry entries.'
      }
    ]
  }

  return runScenario({
    name: 'vault-setup',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), SHELL_TAB_ID, { timeout: 10_000 })
      await wait(260)

      const tui = createTui({
        page,
        tabId: SHELL_TAB_ID,
        vendor: 'claude',
        cwd: ACME_PROJECT.path
      })
      await tui.boot()
      await wait(400)

      await markStart()
      await wait(700)

      // 1. Zoom to bottom-left Vault rail icon (neutral dot = locked) and click it.
      const vaultBtn = page.locator('button[aria-label^="Vault"]').first()
      await camera.focus(vaultBtn, { scale: 1.8, durationMs: 520 })
      await wait(450)
      await click(vaultBtn, 480)
      camera.reset({ durationMs: 500 })
      await wait(850)

      // 2. Unlock Vault in place on VaultUnlockGate.
      const pwInput = page.locator('input[placeholder="Vault passphrase"]').first()
      await pwInput.waitFor({ state: 'visible', timeout: 10_000 })
      await click(pwInput, 440)
      await page.keyboard.type('demo-passphrase', { delay: 46 })
      await wait(360)
      const unlockBtn = page.getByRole('button', { name: /^Unlock$/ }).first()
      await click(unlockBtn, 440)
      await wait(1250)

      // 3. Tour Decisions (default view) -> Database (Connections & Channels) -> Rester (Resters & Channels).
      const dbNav = page.locator('.vault-nav').getByText('Database', { exact: true }).first()
      await click(dbNav, 460)
      await wait(1200)

      const dbChannelsTab = page
        .locator('.kind-pane')
        .filter({ hasText: 'Connections' })
        .getByRole('radio', { name: 'Channels', exact: true })
        .first()
      await click(dbChannelsTab, 460)
      await wait(1250)

      const resterNav = page.locator('.vault-nav').getByText('Rester', { exact: true }).first()
      await click(resterNav, 460)
      await wait(1200)

      const httpChannelsTab = page
        .locator('.kind-pane')
        .filter({ hasText: 'Resters' })
        .getByRole('radio', { name: 'Channels', exact: true })
        .first()
      await click(httpChannelsTab, 460)
      await wait(1250)

      // 4. Zoom to Lock button at bottom of Vault nav -> click Lock -> returns cleanly to VaultUnlockGate.
      const lockBtn = page.locator('.nav-lock button').first()
      await camera.focus(lockBtn, { scale: 1.75, durationMs: 500 })
      await wait(450)
      await click(lockBtn, 460)
      camera.reset({ durationMs: 500 })
      await wait(1350)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
