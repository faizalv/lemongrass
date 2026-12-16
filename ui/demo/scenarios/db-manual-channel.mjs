// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { createTui } from '../tui.mjs'
import {
  ACME_PROJECT,
  DOCS_DEMOS_DIR,
  baseBiblioFiles,
  baseBiblioTree,
  preUnlockVault
} from './common.mjs'

const SHELL_TAB_ID = 'tab-claude-db'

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
    tabTitles: { [SHELL_TAB_ID]: 'Inspect staging retries' },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles() },
    sshHosts: [
      { alias: 'staging-eu-1', hostname: '10.42.8.5', user: 'deploy', port: '22', managed: true }
    ],
    connections: {
      'analytics-ro': ['events', 'daily_rollups']
    },
    channels: [
      {
        ID: 'chan-old-1',
        Name: 'old-audit-check',
        DBName: 'analytics-ro',
        Scope: { Tables: ['events'], Operations: ['select'] },
        ExpiresAt: new Date(Date.now() - 60 * 1000).toISOString(),
        Active: false
      }
    ]
  }

  return runScenario({
    name: 'db-manual-channel',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), SHELL_TAB_ID, { timeout: 10_000 })
      await preUnlockVault(page, wait, SHELL_TAB_ID, ACME_PROJECT.path)

      const tui = createTui({
        page,
        tabId: SHELL_TAB_ID,
        vendor: 'claude',
        cwd: ACME_PROJECT.path
      })
      await tui.boot()
      await wait(350)

      await markStart()
      await wait(550)

      // 1. Open Vault > Database > Connections.
      const vaultBtn = page.locator('button[aria-label^="Vault"]').first()
      await camera.focus(vaultBtn, { scale: 1.8, durationMs: 500 })
      await click(vaultBtn, 460)
      camera.reset({ durationMs: 480 })
      await wait(500)

      const dbNav = page.locator('.vault-nav').getByText('Database', { exact: true }).first()
      await click(dbNav, 460)
      await wait(550)

      // 2. Add database connection with optional SSH tunnel + Test connection -> Save.
      const newConnBtn = page.getByRole('button', { name: /\+ New connection/i }).first()
      await click(newConnBtn, 460)
      await wait(400)

      await click(page.locator('#conn-name'), 340)
      await page.keyboard.type('billing-staging', { delay: 30 })

      const sshCheck = page.getByText('Use SSH tunnel', { exact: true }).first()
      await click(sshCheck, 380)
      await wait(280)

      const sshPicker = page.getByRole('button', { name: /Pick a host from/i }).first()
      await click(sshPicker, 400)
      await wait(280)
      await click(page.getByText('staging-eu-1', { exact: true }).last(), 360)
      await wait(320)

      const enginePicker = page.locator('.inline-section').getByRole('button', { name: /^MySQL$/ }).first()
      await click(enginePicker, 380)
      await wait(240)
      await click(page.getByText('Postgres', { exact: true }).last(), 340)
      await wait(240)

      await click(page.locator('#conn-host'), 320)
      await page.keyboard.type('10.42.8.20', { delay: 26 })
      await click(page.locator('#conn-database'), 300)
      await page.keyboard.type('billing', { delay: 30 })
      await click(page.locator('#conn-user'), 300)
      await page.keyboard.type('readonly', { delay: 30 })
      await click(page.locator('#conn-password'), 300)
      await page.keyboard.type('demo-secret', { delay: 26 })
      await wait(280)

      const testBtn = page.getByRole('button', { name: /^Test connection$/ }).first()
      await click(testBtn, 420)
      await wait(700)

      const saveBtn = page.getByRole('button', { name: /^Save$/ }).first()
      await click(saveBtn, 420)
      await wait(750)

      // 3. Switch to Channels -> create scoped read-only channel on invoices & retry_jobs.
      const channelsTab = page
        .locator('.kind-pane')
        .filter({ hasText: 'Connections' })
        .getByRole('radio', { name: 'Channels', exact: true })
        .first()
      await click(channelsTab, 440)
      await wait(450)

      const newChanBtn = page.getByRole('button', { name: /\+ New channel/i }).first()
      await click(newChanBtn, 440)
      await wait(380)

      await click(page.locator('#new-channel-name'), 340)
      await page.keyboard.type('staging-retry-check', { delay: 30 })

      const connPicker = page
        .locator('.inline-section .field-block')
        .filter({ hasText: /^Connection/ })
        .locator('button')
        .first()
      await click(connPicker, 400)
      await wait(280)
      await click(page.getByText('billing-staging', { exact: true }).last(), 360)
      await wait(400)

      const ttlInput = page.locator('#new-channel-ttl')
      await click(ttlInput, 320)
      await page.keyboard.press('Control+a')
      await page.keyboard.type('10', { delay: 40 })
      await wait(200)

      const tablesTrigger = page.getByRole('button', { name: /Select tables/i }).first()
      await click(tablesTrigger, 400)
      await wait(320)
      await click(page.getByText('invoices', { exact: true }).last(), 320)
      await wait(200)
      await click(page.getByText('retry_jobs', { exact: true }).last(), 320)
      await wait(240)
      // Close table popover by clicking form title.
      await click(page.locator('.inline-section-title').first(), 300)
      await wait(240)

      const selectOp = page.locator('.checkbox-grid').getByText('select', { exact: true }).first()
      await click(selectOp, 340)
      await wait(320)

      await click(page.getByRole('button', { name: /^Create$/ }).first(), 420)
      await wait(800)

      // 4. Copy amber short id ch_8k2p and hand it to Claude manually.
      const shortIdPill = page.locator('.channel-code').filter({ hasText: 'ch_8k2p' }).first()
      await shortIdPill.waitFor({ state: 'visible', timeout: 8_000 })
      await camera.focus(shortIdPill, { scale: 1.75, durationMs: 460 })
      await click(shortIdPill, 420)
      await wait(550)
      camera.reset({ durationMs: 460 })

      const claudeTab = page.locator('.tab').filter({ hasText: 'Inspect staging retries' }).first()
      await click(claudeTab, 460)
      await wait(450)

      await tui.typeAndSubmit('Use db channel ch_8k2p to check duplicate retry_jobs on staging.', {
        charMs: 24,
        pauseBeforeEnterMs: 240
      })
      await tui.think('Querying via channel ch_8k2p…', 340)
      await tui.toolCall(
        'Bash',
        'lgrass db ch_8k2p --sql "SELECT invoice_id, COUNT(*) n FROM retry_jobs GROUP BY 1 HAVING COUNT(*) > 1"',
        [
          { text: 'invoice_id | n', tone: 'text' },
          { text: '-----------+--', tone: 'muted' },
          { text: 'inv_00482  | 2', tone: 'green' },
          { text: 'inv_00519  | 2', tone: 'green' }
        ],
        { runMs: 360 }
      )
      await tui.toolCall(
        'Bash',
        'lgrass db ch_8k2p --sql "SELECT email FROM customers LIMIT 5"',
        [
          {
            text: 'vault: table customers is outside channel scope (allowed: invoices, retry_jobs)',
            tone: 'red'
          }
        ],
        { runMs: 300, status: 'error' }
      )
      await tui.reply(
        'Found 2 duplicate invoices in staging `retry_jobs` (`inv_00482` and `inv_00519`, 2 rows each). Access to `customers` was blocked by Vault as expected.',
        { pauseAfterMs: 1300 }
      )

      // 5. Switch back to Vault -> Rotate open channel -> Remove expired channel.
      const vaultTab = page.locator('.tab').filter({ hasText: 'Vault' }).first()
      await click(vaultTab, 460)
      await wait(550)

      const rotateBtn = page.getByRole('button', { name: /^Rotate$/ }).first()
      await click(rotateBtn, 440)
      await wait(450)
      const confirmRotateBtn = page.locator('.inline-form').getByRole('button', { name: /^Rotate$/ }).first()
      await confirmRotateBtn.waitFor({ state: 'visible', timeout: 6_000 })
      await click(confirmRotateBtn, 420)
      await wait(950)

      const oldRow = page.locator('.channel-row').filter({ hasText: 'old-audit-check' }).first()
      const removeBtn = oldRow.locator('.channel-actions button').last()
      await click(removeBtn, 420)
      await wait(1250)
      await click(removeBtn, 420)
      await wait(1250)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
