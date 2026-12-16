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
  preUnlockVault,
  switchPrdToPreview
} from './common.mjs'

const SHELL_TAB_ID = 'tab-claude-retry'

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
          type: 'split',
          id: 'split-main',
          direction: 'row',
          sizes: [0.54, 0.46],
          children: [
            {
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
            },
            {
              type: 'leaf',
              id: 'pane-doc',
              activeTabId: 'tab-prd',
              tabs: [{ id: 'tab-prd', kind: 'doc', path: 'scratchpad/invoice-retry/prd.md' }]
            }
          ]
        }
      }
    },
    tabTitles: { [SHELL_TAB_ID]: 'Fix invoice retry' },
    tabOwners: {
      [ACME_PROJECT.id]: { [SHELL_TAB_ID]: 'invoice-retry' },
      [ACME_PROJECT.path]: { [SHELL_TAB_ID]: 'invoice-retry' }
    },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles(false) },
    connections: {
      'billing-staging': ['invoices', 'retry_jobs', 'customers', 'payments'],
      'analytics-ro': ['events', 'daily_rollups']
    }
  }

  return runScenario({
    name: 'db-ask-channel',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), SHELL_TAB_ID, { timeout: 10_000 })
      await wait(450)
      await switchPrdToPreview(page, wait)
      await preUnlockVault(page, wait, SHELL_TAB_ID, ACME_PROJECT.path)

      // Refocus terminal pane and boot real idle Claude Code TUI.
      await page.locator('.xterm-screen').first().click()
      await wait(200)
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

      // 1. Human asks Claude to check staging retry_jobs -> Claude requests a scoped DB channel via lgrass ask db.
      await tui.typeAndSubmit(
        'Check staging retry_jobs for duplicate rows before we write the migration.',
        { charMs: 24, pauseBeforeEnterMs: 240 }
      )
      await tui.think('Working…', 300)
      const askTool = await tui.startTool(
        'Bash',
        'lgrass ask db --tables invoices,retry_jobs --ops SELECT --ttl 10m --reason "Check duplicate retry jobs on staging"',
        {
          label: 'Waiting for database channel approval…',
          output: [{ text: 'Waiting for human decision in Lemongrass…', tone: 'amber' }]
        }
      )

      await page.evaluate(
        ({ tabId, cwd }) => {
          window.__demo.pushAsk({
            id: 'ask-9f2a',
            type: 'db',
            tab_id: tabId,
            cwd,
            created_at: new Date().toISOString(),
            state: 'waiting',
            blocking: true,
            tables: ['invoices', 'retry_jobs'],
            operations: ['SELECT'],
            reason: 'Check duplicate retry jobs on staging.'
          })
          window.__demo.setTabState(cwd, tabId, 'waiting')
        },
        { tabId: SHELL_TAB_ID, cwd: ACME_PROJECT.path }
      )

      await wait(1400)

      // 2. Zoom into top-right bell (pulsing with badge 1) and open Notification Center.
      const bell = page.locator('button[aria-label^="Notifications"]').first()
      await camera.focus(bell, { scale: 1.9, durationMs: 540 })
      await click(bell, 540)
      await wait(1100)

      // 3. Click the waiting request row -> zoom back out for the Database channel request modal.
      const waitingRow = page.locator('.center[aria-label="Notifications"] .row.waiting').first()
      await click(waitingRow, 460)
      await page.locator('.ask-lead').waitFor({ state: 'visible', timeout: 10_000 })
      camera.reset({ durationMs: 540 })
      await wait(1050)

      // 4. Pick connection `billing-staging` (table chips validate from red to green) -> Approve.
      const pickerBtn = page.getByRole('button', { name: 'Pick a connection' }).first()
      await click(pickerBtn, 480)
      await wait(420)

      const stagingOpt = page.getByText('billing-staging', { exact: true }).first()
      await click(stagingOpt, 440)
      await wait(950)

      const approveBtn = page.getByRole('button', { name: /^Approve$/ }).first()
      await click(approveBtn, 460)
      await wait(450)

      // 5. Ask tool resolves green with ch_8k2p -> agent queries staging and ticks the PRD checkbox live!
      await page.evaluate(
        ({ tabId, cwd }) => window.__demo.setTabState(cwd, tabId, 'working'),
        { tabId: SHELL_TAB_ID, cwd: ACME_PROJECT.path }
      )
      await tui.finishTool(askTool, [
        { text: 'Granted channel: ch_8k2p (read-only: invoices, retry_jobs · 10m)', tone: 'green' }
      ])
      await wait(260)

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
        'Edit',
        'biblio/scratchpad/invoice-retry/prd.md',
        ['Checked off staging verification in Phase 1'],
        { runMs: 220 }
      )

      // Tick the PRD checkbox live in the right pane beside the terminal!
      await page.evaluate(
        ({ cwd, content }) =>
          window.__demo.updateBiblioFile(cwd, 'scratchpad/invoice-retry/prd.md', content),
        {
          cwd: ACME_PROJECT.path,
          content: baseBiblioFiles(true)['scratchpad/invoice-retry/prd.md']
        }
      )

      await tui.reply(
        'Confirmed 2 duplicate rows in staging `retry_jobs` (`inv_00482` and `inv_00519`) using `ch_8k2p`, and checked off Phase 1 verification in `prd.md`. Ready to write the migration.',
        { pauseAfterMs: 1500 }
      )
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
