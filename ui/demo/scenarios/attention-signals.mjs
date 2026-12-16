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

const CODEX_TAB = 'tab-codex-tests'
const AGY_TAB = 'tab-agy-audit'
const CLAUDE_TAB = 'tab-claude-retry'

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
              activeTabId: CODEX_TAB,
              tabs: [
                {
                  id: CODEX_TAB,
                  kind: 'shell',
                  label: 'Codex',
                  command: 'codex',
                  cwd: ACME_PROJECT.path
                },
                {
                  id: AGY_TAB,
                  kind: 'shell',
                  label: 'Antigravity',
                  command: 'agy',
                  cwd: ACME_PROJECT.path
                },
                {
                  id: CLAUDE_TAB,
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
    tabTitles: {
      [CODEX_TAB]: 'Run billing tests',
      [AGY_TAB]: 'Audit webhook handlers',
      [CLAUDE_TAB]: 'Fix invoice retry'
    },
    tabOwners: {
      [ACME_PROJECT.id]: { [CLAUDE_TAB]: 'invoice-retry' },
      [ACME_PROJECT.path]: { [CLAUDE_TAB]: 'invoice-retry' }
    },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles(false) },
    connections: {
      'billing-staging': ['invoices', 'retry_jobs', 'customers', 'payments'],
      'analytics-ro': ['events', 'daily_rollups']
    }
  }

  return runScenario({
    name: 'attention-signals',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), CODEX_TAB, { timeout: 10_000 })
      await wait(450)
      await switchPrdToPreview(page, wait)
      await preUnlockVault(page, wait, CLAUDE_TAB, ACME_PROJECT.path)

      // Refocus terminal pane, boot real idle OpenAI Codex TUI, and mark background tabs working.
      await page.locator('.xterm-screen').first().click()
      await wait(200)
      const codexTui = createTui({
        page,
        tabId: CODEX_TAB,
        vendor: 'codex',
        cwd: ACME_PROJECT.path
      })
      await codexTui.boot()
      await page.evaluate(
        ({ cwd, agyTab, claudeTab }) => {
          window.__demo.setTabState(cwd, agyTab, 'working')
          window.__demo.setTabState(cwd, claudeTab, 'working')
        },
        { cwd: ACME_PROJECT.path, agyTab: AGY_TAB, claudeTab: CLAUDE_TAB }
      )
      await wait(350)

      await markStart()
      await wait(600)

      // 1. Human works in foreground OpenAI Codex tab while Antigravity and Claude work in background.
      await codexTui.typeAndSubmit('Run the billing retry unit tests and verify backoff jitter.', {
        charMs: 24,
        pauseBeforeEnterMs: 220
      })
      await codexTui.think('Running tests…', 320)
      await codexTui.toolCall(
        'Bash',
        'go test -v -run TestRetry ./internal/billing/...',
        [
          { text: '=== RUN   TestRetryScheduleBackoff', tone: 'muted' },
          { text: '--- PASS: TestRetryScheduleBackoff (0.04s)', tone: 'green' },
          { text: '=== RUN   TestRetryJitterBounds', tone: 'muted' },
          { text: '--- PASS: TestRetryJitterBounds (0.03s)', tone: 'green' },
          { text: 'PASS  ok  acme-billing/internal/billing  0.418s', tone: 'green' }
        ],
        { runMs: 420 }
      )

      // 2. Brief notice: background Antigravity tab finishes a 4-minute turn -> gentle brief header sweep + gray badge 1.
      await page.evaluate(
        ({ tabId, cwd }) => {
          window.__demo.setTabState(cwd, tabId, 'idle')
          window.__demo.pushNotice({
            event: 'turn-ended',
            key: `turn-ended:${tabId}`,
            projectPath: cwd,
            tabId,
            tabTitle: 'Audit webhook handlers',
            detail: '4'
          })
        },
        { tabId: AGY_TAB, cwd: ACME_PROJECT.path }
      )

      // Human stays undisturbed in Codex while the brief sweep breathes and settles (no amber ripple).
      await codexTui.reply(
        'Both `TestRetryScheduleBackoff` and `TestRetryJitterBounds` pass (`0.418s`).',
        { pauseAfterMs: 650 }
      )
      await codexTui.typeAndSubmit('Run the race detector on retry_test.go as well.', {
        charMs: 24,
        pauseBeforeEnterMs: 220
      })
      await codexTui.toolCall(
        'Bash',
        'go test -race -count=1 ./internal/billing/...',
        [{ text: 'ok  acme-billing/internal/billing  1.124s', tone: 'green' }],
        { runMs: 900 }
      )
      await codexTui.reply('Race detector is clean across `internal/billing`.', {
        pauseAfterMs: 2700
      })

      // 3. Blocking decision: background Claude tab files lgrass ask db -> continuous amber sweep + pulsing bell + amber badge 2.
      await page.evaluate(
        ({ tabId, cwd }) => {
          window.__demo.pushAsk({
            id: 'ask-attn-1',
            type: 'db',
            tab_id: tabId,
            cwd,
            created_at: new Date().toISOString(),
            state: 'waiting',
            blocking: true,
            tables: ['invoices', 'retry_jobs'],
            operations: ['SELECT'],
            reason: 'Check staging duplicate retry_jobs before writing migration.'
          })
          window.__demo.setTabState(cwd, tabId, 'waiting')
        },
        { tabId: CLAUDE_TAB, cwd: ACME_PROJECT.path }
      )
      await wait(2400)

      // 4. Zoom into pulsing top-right bell and open Notification Center (WAITING FOR YOU + ACTIVITY).
      const bell = page.locator('button[aria-label^="Notifications"]').first()
      await camera.focus(bell, { scale: 1.85, durationMs: 560 })
      await click(bell, 540)
      await wait(2100)

      // 5. Click waiting decision row -> zoom out to Database channel request modal -> pick connection -> Approve.
      const waitingRow = page.locator('.center[aria-label="Notifications"] .row.waiting').first()
      await click(waitingRow, 480)
      await page.locator('.ask-lead').waitFor({ state: 'visible', timeout: 10_000 })
      camera.reset({ durationMs: 540 })
      await wait(1050)

      const connPicker = page.getByRole('button', { name: 'Pick a connection' }).first()
      await click(connPicker, 460)
      await wait(400)
      await click(page.getByText('billing-staging', { exact: true }).first(), 420)
      await wait(850)
      await click(page.getByRole('button', { name: /^Approve$/ }).first(), 460)
      await page.evaluate(
        ({ tabId, cwd }) => window.__demo.setTabState(cwd, tabId, 'working'),
        { tabId: CLAUDE_TAB, cwd: ACME_PROJECT.path }
      )
      await wait(1050)

      // 6. Re-open Notification Center to confirm waiting section cleared, answered entry moved to Activity, then Mark all read.
      await camera.focus(bell, { scale: 1.8, durationMs: 520 })
      await click(bell, 460)
      await wait(1500)

      const markAllBtn = page.getByRole('button', { name: 'Mark all read' }).first()
      if (await markAllBtn.isVisible()) {
        await click(markAllBtn, 460)
        await wait(900)
      }
      await page.keyboard.press('Escape')
      camera.reset({ durationMs: 520 })
      await wait(950)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
