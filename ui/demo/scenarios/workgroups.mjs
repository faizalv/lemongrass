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
  switchPrdToPreview
} from './common.mjs'

const LEADER_TAB = 'tab-claude-leader'
const THINKER_1_TAB = 'a1b20101-0000-4000-8000-000000000001'
const THINKER_2_TAB = 'a1b20102-0000-4000-8000-000000000002'

export async function run(outDir = DOCS_DEMOS_DIR) {
  const fixture = {
    uiState: {
      lastProjectId: ACME_PROJECT.id,
      sidebarView: 'biblio',
      sidebarPane: 'files',
      sidebarPanel: 'none',
      sidebarFoldHeight: 540
    },
    accounts: [{ name: 'work-team', dir: '/home/dev/.claude-work' }],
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
              activeTabId: LEADER_TAB,
              tabs: [
                {
                  id: LEADER_TAB,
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
    tabTitles: { [LEADER_TAB]: 'Billing refactor leader' },
    tabOwners: {
      [ACME_PROJECT.id]: { [LEADER_TAB]: 'invoice-retry' },
      [ACME_PROJECT.path]: { [LEADER_TAB]: 'invoice-retry' }
    },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles(false) }
  }

  return runScenario({
    name: 'workgroups',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), LEADER_TAB, { timeout: 10_000 })
      await wait(450)
      await switchPrdToPreview(page, wait)

      // Refocus left terminal pane and boot clean idle Claude Code TUI for the leader.
      await page.locator('.xterm-screen').first().click()
      await wait(200)
      const leaderTui = createTui({
        page,
        tabId: LEADER_TAB,
        vendor: 'claude',
        cwd: ACME_PROJECT.path
      })
      await leaderTui.boot()
      await wait(350)

      await markStart()
      await wait(550)

      // 1. Human asks to implement the PRD; Leader inspects it and offers a 2-thinker workgroup.
      await leaderTui.typeAndSubmit(
        'Implement the SQL migration and Go retry worker fix from invoice-retry/prd.md.',
        { charMs: 22, pauseBeforeEnterMs: 220 }
      )
      await leaderTui.toolCall(
        'Read',
        'biblio/scratchpad/invoice-retry/prd.md',
        ['Read 38 lines (Phase 1: migration + Go idempotency + tests)'],
        { runMs: 240 }
      )
      await leaderTui.reply(
        'This spans the SQL migration and the Go retry worker. I can open a 2-thinker workgroup (Claude for `migrations/042_retry_idempotency.sql`, Codex for `internal/billing/retry.go` + tests). Should I create it?',
        { pauseAfterMs: 900 }
      )

      // 2. Human agrees -> Leader runs lgrass how leader create and lgrass workgroup create.
      await leaderTui.typeAndSubmit('yes, go ahead with the workgroup', {
        charMs: 26,
        pauseBeforeEnterMs: 220
      })
      await leaderTui.toolCall(
        'Bash',
        'lgrass how leader create',
        ['Loaded leader workgroup guide (file ownership, startup commands, approval gate)'],
        { runMs: 260 }
      )
      const wgTool = await leaderTui.startTool('Bash', 'lgrass workgroup create workgroup.yaml', {
        label: 'Waiting for workgroup approval…',
        output: [{ text: 'Proposal sent for invoice-retry-wg. Waiting for human approval…', tone: 'amber' }]
      })

      await page.evaluate(
        ({ leaderTabId, projectPath }) => {
          window.__demo.pushWorkgroupPending({
            requestId: 'wg-req-1',
            projectPath,
            groupName: 'invoice-retry-wg',
            leaderTabId,
            leaderLabel: 'Billing refactor leader',
            members: [
              {
                label: 'Migration thinker',
                vendor: 'claude',
                model: 'sonnet',
                commands: ['lgrass how thinker start'],
                skills: [],
                prompt:
                  'Own `migrations/042_retry_idempotency.sql`. Inspect existing indexes on `retry_jobs` and post your plan in the group thread before editing.'
              },
              {
                label: 'Worker tests thinker',
                vendor: 'codex',
                model: 'gpt-5.4',
                commands: ['lgrass how thinker start'],
                skills: [],
                prompt:
                  'Own `internal/billing/retry.go` and `retry_test.go`. Coordinate the unique constraint name with Migration thinker in the thread before editing.'
              }
            ],
            createdAt: Date.now()
          })
          window.__demo.setTabState(projectPath, leaderTabId, 'waiting')
        },
        { leaderTabId: LEADER_TAB, projectPath: ACME_PROJECT.path }
      )
      await wait(1350)

      // 3. Zoom to top-left Workgroup rail button (red approval dot) -> open approval modal.
      const wgRailBtn = page.locator('.sidebar-rail button[aria-label^="Workgroup"]').first()
      await camera.focus(wgRailBtn, { scale: 1.8, durationMs: 540 })
      await click(wgRailBtn, 520)
      await wait(650)

      const pendingBtn = page.locator('.wg-row.waiting').first()
      await click(pendingBtn, 460)
      await page.getByRole('button', { name: /^Approve$/ }).waitFor({ state: 'visible', timeout: 10_000 })
      camera.reset({ durationMs: 540 })
      await wait(950)

      // Pick Claude account `work-team` for Migration thinker and expand Worker tests thinker to review its prompt.
      const workTeamRadio = page.getByRole('radio', { name: 'work-team', exact: true })
      if (await workTeamRadio.isVisible()) {
        await click(workTeamRadio, 440)
        await wait(550)
      }

      const secondSummary = page.locator('[role="dialog"] details.member summary.member-head').nth(1)
      if (await secondSummary.isVisible()) {
        await click(secondSummary, 440)
        await wait(950)
      }

      const approveBtn = page.getByRole('button', { name: /^Approve$/ })
      await click(approveBtn, 460)
      await wait(650)

      // Leader's create command finishes; wait for both thinker PTYs to spawn and boot authentic TUIs.
      await page.evaluate(
        ({ cwd, leaderId }) => window.__demo.setTabState(cwd, leaderId, 'working'),
        { cwd: ACME_PROJECT.path, leaderId: LEADER_TAB }
      )
      await leaderTui.finishTool(wgTool, [
        { text: 'Approved workgroup invoice-retry-wg (2 thinkers spawned)', tone: 'green' }
      ])

      await page.waitForFunction(
        ({ t1, t2 }) => window.__demo.hasPty(t1) && window.__demo.hasPty(t2),
        { t1: THINKER_1_TAB, t2: THINKER_2_TAB },
        { timeout: 10_000 }
      )

      // Seed the initial planning exchange in the shared thread.
      await page.evaluate(
        ({ t1, t2 }) => {
          window.__demo.pushWorkgroupMessage('wg-thread-1', {
            tabId: t1,
            label: 'Migration thinker',
            body: `Plan: add UNIQUE (invoice_id, attempt_key) named ux_retry_jobs_invoice_attempt on retry_jobs with backfill dedupe. !>>${t2.slice(0, 8)}<<! please match this constraint name.`
          })
          window.__demo.pushWorkgroupMessage('wg-thread-1', {
            tabId: t2,
            label: 'Worker tests thinker',
            body: 'Confirmed ux_retry_jobs_invoice_attempt. Plan: treat Postgres 23505 as an idempotent nil no-op in EnqueueOnce and add a worker-restart regression test.'
          })
        },
        { t1: THINKER_1_TAB, t2: THINKER_2_TAB }
      )

      // Focus the right pane first so opening invoice-retry-wg opens the Workgroup pane beside the agent terminals.
      const prdTab = page.locator('.tab').filter({ hasText: 'invoice-retry / prd' }).first()
      if (await prdTab.isVisible()) {
        await click(prdTab, 360)
        await wait(220)
      }

      const liveGroupBtn = page.locator('.wg-row').filter({ hasText: /invoice-retry-wg/i }).first()
      await click(liveGroupBtn, 480)
      await page.locator('.workgroup-pane').waitFor({ state: 'visible', timeout: 10_000 })
      await wait(1100)

      // 4. Inspect Migration thinker (Claude Code, work-team) on the left beside the live Workgroup thread on the right.
      const member1Row = page.locator('.workgroup-pane .member-row').filter({ hasText: 'Migration thinker' }).first()
      await click(member1Row, 460)
      await wait(250)

      const migrationTui = createTui({
        page,
        tabId: THINKER_1_TAB,
        vendor: 'claude',
        model: 'Sonnet 4.6 · Claude Team (work-team)',
        cwd: ACME_PROJECT.path
      })
      await migrationTui.boot()
      await migrationTui.toolCall(
        'Bash',
        'lgrass how thinker start',
        ['Joined invoice-retry-wg as Migration thinker (own migrations/042_retry_idempotency.sql)'],
        { runMs: 220 }
      )
      await migrationTui.toolCall(
        'Bash',
        `lgrass thread post wg-thread-1 "Plan: add ux_retry_jobs_invoice_attempt ... !>>${THINKER_2_TAB.slice(0, 8)}<<!"`,
        [{ text: 'Posted message #2 to thread wg-thread-1 (woke Worker tests thinker)', tone: 'green' }],
        { runMs: 240 }
      )
      await wait(700)

      // Switch to Worker tests thinker (OpenAI Codex) via the Workgroup member list so viewer sees Codex TUI too!
      const member2Row = page
        .locator('.workgroup-pane .member-row')
        .filter({ hasText: 'Worker tests thinker' })
        .first()
      await click(member2Row, 460)
      await wait(250)

      const workerTui = createTui({
        page,
        tabId: THINKER_2_TAB,
        vendor: 'codex',
        modelShort: 'gpt-5.4 high',
        cwd: ACME_PROJECT.path
      })
      await workerTui.boot()
      await workerTui.toolCall(
        'Bash',
        'lgrass how thinker start',
        ['Joined invoice-retry-wg as Worker tests thinker (own internal/billing/retry.go, retry_test.go)'],
        { runMs: 220 }
      )
      await workerTui.toolCall(
        'Bash',
        'lgrass thread post wg-thread-1 "Confirmed ux_retry_jobs_invoice_attempt. Plan: handle Postgres 23505..."',
        [{ text: 'Posted message #3 to thread wg-thread-1', tone: 'green' }],
        { runMs: 240 }
      )

      // Leader approves both plans and thinkers finish and report back in the shared thread.
      await page.evaluate(
        ({ leaderId, t1, t2 }) => {
          window.__demo.pushWorkgroupMessage('wg-thread-1', {
            tabId: leaderId,
            label: 'Billing refactor leader',
            body: 'Both plans look solid and non-overlapping. Go ahead.'
          })
          window.__demo.pushWorkgroupMessage('wg-thread-1', {
            tabId: t1,
            label: 'Migration thinker',
            body: 'Done: wrote migrations/042_retry_idempotency.sql with ux_retry_jobs_invoice_attempt and verified rollback.'
          })
          window.__demo.pushWorkgroupMessage('wg-thread-1', {
            tabId: t2,
            label: 'Worker tests thinker',
            body: 'Done: updated internal/billing/retry.go and retry_test.go. go test ./internal/billing/... passes.'
          })
        },
        { leaderId: LEADER_TAB, t1: THINKER_1_TAB, t2: THINKER_2_TAB }
      )

      await workerTui.toolCall(
        'Edit',
        'internal/billing/retry.go',
        ['Handled Postgres 23505 on ux_retry_jobs_invoice_attempt as nil no-op'],
        { runMs: 260 }
      )
      await workerTui.reply(
        'Updated `retry.go` and `retry_test.go` and reported completion in the group thread.',
        { pauseAfterMs: 1200 }
      )

      // 5. Switch back to Leader tab via Workgroup pane -> verify full tests -> disband workgroup -> close task.
      const leaderRow = page
        .locator('.workgroup-pane .member-row')
        .filter({ hasText: 'Billing refactor leader' })
        .first()
      await click(leaderRow, 460)
      await wait(350)

      await leaderTui.toolCall(
        'Bash',
        'go test -v ./internal/billing/...',
        [{ text: 'PASS  ok  acme-billing/internal/billing  0.415s', tone: 'green' }],
        { runMs: 360 }
      )
      await leaderTui.toolCall(
        'Bash',
        'lgrass workgroup disband 1',
        [{ text: 'Disbanded workgroup invoice-retry-wg (tabs stay open, thread stays readable)', tone: 'green' }],
        { runMs: 320 }
      )
      await page.evaluate((cwd) => window.__demo.disbandWorkgroup(cwd, 1), ACME_PROJECT.path)

      await leaderTui.toolCall(
        'Bash',
        'lgrass how task close invoice-retry',
        [
          { text: 'Updated biblio/books/billing_worker/retry_policy.md', tone: 'green' },
          { text: 'Archived biblio/scratchpad/invoice-retry -> scratchpad/archive/invoice-retry', tone: 'green' }
        ],
        { runMs: 360 }
      )
      await leaderTui.reply(
        'All tests pass (`0.415s`), workgroup `invoice-retry-wg` is disbanded with its thread preserved, and `invoice-retry` is closed and archived.',
        { pauseAfterMs: 3600 }
      )
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
