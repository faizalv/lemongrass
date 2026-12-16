// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { createTui } from '../tui.mjs'
import { ACME_PROJECT, DOCS_DEMOS_DIR } from './common.mjs'

const SHELL_TAB_ID = 'tab-claude-biblio'

const WRITTEN_BILLING = Date.UTC(2026, 10, 12, 10, 0, 0)
const UPDATED_BILLING = Date.UTC(2026, 11, 14, 15, 30, 0)
const WRITTEN_WEBHOOK = Date.UTC(2026, 10, 18, 9, 0, 0)
const UPDATED_WEBHOOK = Date.UTC(2026, 11, 10, 11, 15, 0)

function populatedBiblioTree() {
  return {
    toc: { name: 'toc.md', path: 'books/toc.md', type: 'file' },
    children: [
      {
        name: 'books',
        path: 'books',
        type: 'dir',
        children: [
          {
            name: 'billing_worker',
            path: 'books/billing_worker',
            type: 'dir',
            createdMs: WRITTEN_BILLING,
            modifiedMs: UPDATED_BILLING,
            children: [
              {
                name: 'retry_policy.md',
                path: 'books/billing_worker/retry_policy.md',
                type: 'file',
                createdMs: WRITTEN_BILLING,
                modifiedMs: UPDATED_BILLING
              },
              {
                name: 'backoff_schedule.md',
                path: 'books/billing_worker/backoff_schedule.md',
                type: 'file',
                createdMs: WRITTEN_BILLING,
                modifiedMs: Date.UTC(2026, 11, 4, 14, 0, 0)
              }
            ]
          },
          {
            name: 'webhook_ingest',
            path: 'books/webhook_ingest',
            type: 'dir',
            createdMs: WRITTEN_WEBHOOK,
            modifiedMs: UPDATED_WEBHOOK,
            children: [
              {
                name: 'delivery_flow.md',
                path: 'books/webhook_ingest/delivery_flow.md',
                type: 'file',
                createdMs: WRITTEN_WEBHOOK,
                modifiedMs: UPDATED_WEBHOOK
              },
              {
                name: 'signature_check.md',
                path: 'books/webhook_ingest/signature_check.md',
                type: 'file',
                createdMs: WRITTEN_WEBHOOK,
                modifiedMs: Date.UTC(2026, 10, 29, 16, 45, 0)
              }
            ]
          }
        ]
      },
      {
        name: 'toolbox',
        path: 'toolbox',
        type: 'dir',
        children: [
          {
            name: 'check-stuck-jobs',
            path: 'toolbox/check-stuck-jobs',
            type: 'dir',
            children: [
              { name: 'about.md', path: 'toolbox/check-stuck-jobs/about.md', type: 'file' },
              { name: 'query.sql', path: 'toolbox/check-stuck-jobs/query.sql', type: 'file' }
            ]
          }
        ]
      },
      {
        name: 'handover',
        path: 'handover',
        type: 'dir',
        children: [
          { name: 'whiteboard.md', path: 'handover/whiteboard.md', type: 'file' },
          { name: 'invoice-retry.md', path: 'handover/invoice-retry.md', type: 'file' },
          { name: 'sepa-settlement-lag.md', path: 'handover/sepa-settlement-lag.md', type: 'file' }
        ]
      },
      {
        name: 'laws',
        path: 'laws',
        type: 'dir',
        children: [
          { name: 'summary.md', path: 'laws/summary.md', type: 'file' },
          {
            name: 'dry_run_before_commit.md',
            path: 'laws/dry_run_before_commit.md',
            type: 'file'
          },
          {
            name: 'idempotent_webhooks.md',
            path: 'laws/idempotent_webhooks.md',
            type: 'file'
          }
        ]
      },
      {
        name: 'scratchpad',
        path: 'scratchpad',
        type: 'dir',
        children: [
          {
            name: 'invoice-retry',
            path: 'scratchpad/invoice-retry',
            type: 'dir',
            children: [
              { name: 'prd.md', path: 'scratchpad/invoice-retry/prd.md', type: 'file' },
              { name: 'activities.md', path: 'scratchpad/invoice-retry/activities.md', type: 'file' }
            ]
          },
          {
            name: 'archive',
            path: 'scratchpad/archive',
            type: 'dir',
            children: [
              {
                name: '2026-11-webhook-hmac',
                path: 'scratchpad/archive/2026-11-webhook-hmac',
                type: 'dir',
                children: [
                  {
                    name: 'prd.md',
                    path: 'scratchpad/archive/2026-11-webhook-hmac/prd.md',
                    type: 'file'
                  }
                ]
              }
            ]
          }
        ]
      }
    ]
  }
}

function populatedBiblioFiles() {
  return {
    'books/toc.md': [
      'billing_worker [billing,retry,webhooks,idempotency]',
      'webhook_ingest [webhooks,hmac,security,ingest]'
    ].join('\n'),
    'books/billing_worker/retry_policy.md': [
      '# Retry policy',
      '',
      'Failed payment webhooks back off at `5m`, `30m`, and `4h` before moving to the dead-letter queue.',
      '',
      '## Invariant',
      '',
      'At most one pending job may exist per `(invoice_id, attempt_key)` across worker restarts, enforced by `store.EnqueueOnce` and `ux_retry_jobs_invoice_attempt`.',
      '',
      '## Transient vs terminal responses',
      '',
      '- HTTP `408`, `429`, and `5xx` responses are transient and must enqueue a retry.',
      '- HTTP `400` and `401` responses are terminal and alert the billing channel.'
    ].join('\n'),
    'books/billing_worker/backoff_schedule.md': [
      '# Backoff schedule',
      '',
      'Retry delays apply 15% jitter so burst failures after an upstream outage do not stampede.'
    ].join('\n'),
    'books/webhook_ingest/delivery_flow.md': [
      '# Delivery flow',
      '',
      'Stripe and SEPA payment webhooks hit `/v1/webhooks/payments`, verify the HMAC header, and dispatch failed payment events into the retry worker queue.'
    ].join('\n'),
    'books/webhook_ingest/signature_check.md': [
      '# Webhook HMAC verification',
      '',
      'Verify `X-Acme-Signature` against the raw request body before JSON decoding.'
    ].join('\n'),
    'toolbox/check-stuck-jobs/about.md': [
      '[billing,retryJobs,postgres] SQL query and runbook to list retry jobs stuck in processing longer than 15 minutes.',
      '',
      '## Usage',
      '',
      '1. Request a read-only DB channel scoped to `retry_jobs` via `lgrass ask db`.',
      '2. Run `query.sql` against `billing-staging` or production read replica.',
      '3. Requeue rows whose worker lease expired without a matching ledger entry.'
    ].join('\n'),
    'toolbox/check-stuck-jobs/query.sql': [
      'SELECT id, invoice_id, attempts, leased_at',
      'FROM retry_jobs',
      "WHERE state = 'processing' AND leased_at < NOW() - INTERVAL '15 minutes'",
      'ORDER BY leased_at ASC;'
    ].join('\n'),
    'handover/whiteboard.md': [
      '1. invoice-retry [billing,retry,migrations] -> invoice-retry.md',
      '2. sepa-settlement-lag [webhooks,sepa,blocked] -> sepa-settlement-lag.md'
    ].join('\n'),
    'handover/invoice-retry.md': [
      '# Fix duplicate invoice retries: handover',
      '',
      'Deduplicate invoice retry jobs across worker restarts. Design and phases: `biblio/scratchpad/invoice-retry/prd.md`. Book: `biblio/books/billing_worker/retry_policy.md`.',
      '',
      '## Status (authoritative, the Log below is history only)',
      '',
      'Confirmed 2 duplicate rows in staging `retry_jobs` via read-only channel. Ready to add the unique index migration (`ux_retry_jobs_invoice_attempt`) and restart-replay test in `internal/billing/retry_test.go`. Nothing is blocked.',
      '',
      '## Log (history only, not authoritative)',
      '',
      'See `biblio/scratchpad/invoice-retry/activities.md`.'
    ].join('\n'),
    'handover/sepa-settlement-lag.md': [
      '# SEPA settlement webhook lag: handover',
      '',
      'Investigate delayed SEPA settlement callbacks that miss the 4h retry window. Design and phases: `biblio/scratchpad/sepa-settlement-lag/prd.md`.',
      '',
      '## Status (authoritative, the Log below is history only)',
      '',
      'Blocked on bank sandbox credentials for testing delayed settlement notifications.',
      '',
      '## Log (history only, not authoritative)',
      '',
      'See `biblio/scratchpad/sepa-settlement-lag/activities.md`.'
    ].join('\n'),
    'laws/summary.md': [
      '# Laws summary',
      '',
      'One line per standing rule for `acme-billing`. Open the linked file only when the line is not enough.',
      '',
      '- Always verify SQL write statements with `--dry-run` before `--commit`. -- biblio/laws/dry_run_before_commit.md',
      '- Keep billing webhook handlers idempotent across worker restarts. -- biblio/laws/idempotent_webhooks.md'
    ].join('\n'),
    'laws/dry_run_before_commit.md': [
      '# Always dry-run database writes',
      '',
      'Always verify SQL write statements with `--dry-run` before `--commit`.',
      '',
      '**Why:** Staging and production share schema names; inspecting the rolled-back row count catches missing predicates before data changes.',
      '**How to apply:** Run `lgrass db <short-id> --sql "..." --dry-run`, confirm the affected row count matches expectations, then run `--commit`.'
    ].join('\n'),
    'laws/idempotent_webhooks.md': [
      '# Keep webhook handlers idempotent',
      '',
      'Every webhook handler must tolerate duplicate delivery without creating duplicate ledger entries.'
    ].join('\n'),
    'scratchpad/invoice-retry/prd.md': [
      '# Fix duplicate invoice retries',
      '',
      '## Problem',
      '',
      'Failed payment webhooks can enqueue two retry jobs for the same invoice when the worker restarts mid-batch.',
      '',
      '## Expectation',
      '',
      'Replaying a failed webhook after a worker restart keeps at most one pending job per `(invoice_id, attempt_key)`.',
      '',
      '## Objective',
      '',
      'Add a unique index on `retry_jobs` and make `ScheduleRetry` idempotent across restarts.',
      '',
      '## Out of scope',
      '',
      '- Changing backoff intervals (`5m`, `30m`, `4h`), because retry cadence is unchanged.',
      '',
      '## Plans',
      '',
      'Solo: isolated to one migration and `internal/billing/retry.go`.',
      '',
      '### Design decisions',
      '',
      '- Enforce `ux_retry_jobs_invoice_attempt` in Postgres and treat conflict `23505` as a nil no-op.',
      '',
      '### Phase 1: Deduplicate retry inserts',
      '',
      '- [x] Read `billing_worker/retry_policy.md` and confirm staging duplicates.',
      '- [ ] Add `ux_retry_jobs_invoice_attempt` migration and switch `ScheduleRetry` to `EnqueueOnce`.',
      '- [ ] Add restart-replay test in `internal/billing/retry_test.go` and run `go test`.',
      '- [ ] User approval'
    ].join('\n'),
    'scratchpad/invoice-retry/activities.md':
      '# activities\n\n- 2026-12-15: Opened task and verified staging duplicates.\n',
    'scratchpad/archive/2026-11-webhook-hmac/prd.md': [
      '# Rotate webhook HMAC header verification',
      '',
      '## Plans',
      '',
      '- [x] Support dual active signing secrets during key rotation.',
      '- [x] User approval'
    ].join('\n')
  }
}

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
        focusedPaneId: 'pane-main',
        root: {
          type: 'leaf',
          id: 'pane-main',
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
    tabTitles: { [SHELL_TAB_ID]: 'Billing workspace' },
    biblioTrees: { [ACME_PROJECT.path]: populatedBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: populatedBiblioFiles() }
  }

  return runScenario({
    name: 'working-with-biblio',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click, rightClick }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), SHELL_TAB_ID, { timeout: 10_000 })
      await wait(300)

      const tui = createTui({
        page,
        tabId: SHELL_TAB_ID,
        vendor: 'claude',
        cwd: ACME_PROJECT.path
      })
      await tui.boot()
      await wait(400)

      await markStart()
      await wait(650)

      // 1. Table of Content -> Move to new pane (Right) -> open Retry policy chapter from the card.
      const tocBtn = page.getByText('Table of Content', { exact: true }).first()
      await camera.focus(tocBtn, { scale: 1.65, durationMs: 480 })
      await click(tocBtn, 440)
      camera.reset({ durationMs: 460 })
      await wait(450)

      const colsBeforeSplit = await page.evaluate((id) => window.__demo.getPtySize(id).cols, SHELL_TAB_ID)
      const tocTab = page.locator('.tab').filter({ hasText: /Table of Content|toc/i }).first()
      await rightClick(tocTab, 420)
      await wait(280)
      const moveRightBtn = page.locator('.tab-menu button', { hasText: 'Right' }).first()
      await moveRightBtn.waitFor({ state: 'visible', timeout: 6_000 })
      await click(moveRightBtn, 360)
      await page
        .waitForFunction(
          ({ id, prev }) => window.__demo.getPtySize(id).cols < prev,
          { id: SHELL_TAB_ID, prev: colsBeforeSplit },
          { timeout: 3_000 }
        )
        .catch(() => undefined)
      await wait(140)
      await tui.rerender({ clear: true })
      await wait(1150)

      // Click Retry policy chapter right inside the Billing worker book card.
      const retryChapterBtn = page.locator('.chapter-row').filter({ hasText: 'Retry policy' }).first()
      await retryChapterBtn.waitFor({ state: 'visible', timeout: 6_000 })
      await click(retryChapterBtn, 480)
      await wait(1150)

      // 2. Toolbox (expand toolbox -> check-stuck-jobs -> about).
      const toolboxDir = page.locator('.tree-item-main').filter({ hasText: /^toolbox$/ }).first()
      await camera.focus(toolboxDir, { scale: 1.65, durationMs: 460 })
      await click(toolboxDir, 400)
      await wait(260)
      const toolItem = page.locator('.tree-item-main').filter({ hasText: 'check-stuck-jobs' }).first()
      await click(toolItem, 380)
      await wait(260)
      const aboutFile = page.locator('.tree-item.file').filter({ hasText: /^about$/ }).first()
      await click(aboutFile, 400)
      camera.reset({ durationMs: 460 })
      await wait(1050)

      // 3. Handover (WhiteboardViewer with inline status expand -> open invoice-retry from card).
      const handoverDir = page.locator('.tree-item-main').filter({ hasText: /^handover$/ }).first()
      await camera.focus(handoverDir, { scale: 1.65, durationMs: 460 })
      await click(handoverDir, 400)
      await wait(260)
      const whiteboardFile = page.locator('.tree-item.file').filter({ hasText: /^Whiteboard$/i }).first()
      await click(whiteboardFile, 400)
      camera.reset({ durationMs: 460 })
      await wait(850)

      // Expand inline status on rank 1, then click the card to open the full handover.
      const showStatusBtn = page.locator('button[aria-label="Show status"]').first()
      await showStatusBtn.waitFor({ state: 'visible', timeout: 6_000 })
      await click(showStatusBtn, 420)
      await wait(950)
      const firstHandoverCard = page.locator('.whiteboard .entry-main').first()
      await click(firstHandoverCard, 420)
      await wait(950)

      // 4. Laws (Summary + dry_run_before_commit).
      const lawsDir = page.locator('.tree-item-main').filter({ hasText: /^laws$/ }).first()
      await camera.focus(lawsDir, { scale: 1.65, durationMs: 460 })
      await click(lawsDir, 400)
      await wait(260)
      const lawSummary = page.locator('.tree-item.file').filter({ hasText: /^Summary$/i }).first()
      await click(lawSummary, 400)
      camera.reset({ durationMs: 460 })
      await wait(950)
      const lawRule = page.locator('.tree-item.file').filter({ hasText: 'dry_run_before_commit' }).first()
      await click(lawRule, 420)
      await wait(1050)

      // 5. Scratchpad (active PRD + Split/Preview toggle + checkbox toggle + archive).
      const scratchpadDir = page.locator('.tree-item-main').filter({ hasText: /^scratchpad$/ }).first()
      await camera.focus(scratchpadDir, { scale: 1.65, durationMs: 460 })
      await click(scratchpadDir, 400)
      await wait(260)
      const taskDir = page.locator('.tree-item-main').filter({ hasText: /^invoice-retry$/ }).first()
      await click(taskDir, 380)
      await wait(260)
      const prdFile = page.locator('.tree-item.file').filter({ hasText: /^prd$/ }).first()
      await click(prdFile, 400)
      camera.reset({ durationMs: 460 })
      await wait(800)

      // Toggle Preview -> toggle a checkbox live in place -> switch back to Split briefly -> Preview.
      const previewRadio = page.getByRole('radio', { name: 'Preview', exact: true })
      if (await previewRadio.isVisible()) {
        await click(previewRadio, 420)
        await wait(650)
      }
      const openTaskBox = page.locator('.md-check[data-task-line]').nth(1)
      if (await openTaskBox.isVisible()) {
        await click(openTaskBox, 440)
        await wait(650)
      }
      const splitRadio = page.getByRole('radio', { name: 'Split', exact: true })
      if (await splitRadio.isVisible()) {
        await click(splitRadio, 420)
        await wait(750)
        await click(previewRadio, 400)
        await wait(450)
      }

      // Expand scratchpad/archive to show permanent history.
      const archiveDir = page.locator('.tree-item-main').filter({ hasText: /^archive$/ }).first()
      await camera.focus(archiveDir, { scale: 1.65, durationMs: 440 })
      await click(archiveDir, 400)
      await wait(550)

      // 6. Click `+` on scratchpad row to create a new bug-report scratchpad.
      await camera.focus(scratchpadDir, { scale: 1.8, durationMs: 480 })
      await scratchpadDir.hover()
      await wait(300)
      const addScratchBtn = page.locator('button[aria-label="Add scratchpad"]').first()
      await addScratchBtn.waitFor({ state: 'visible', timeout: 6_000 })
      await click(addScratchBtn, 440)
      camera.reset({ durationMs: 460 })
      await wait(450)

      const titleInput = page.locator('input[placeholder="Title"]').first()
      await titleInput.waitFor({ state: 'visible', timeout: 8_000 })
      await click(titleInput, 360)
      await page.keyboard.type('webhook-502-retry-drop', { delay: 32 })
      await wait(240)

      const modalTextarea = page.locator('.modal textarea, [role="dialog"] textarea').first()
      await modalTextarea.waitFor({ state: 'visible', timeout: 6_000 })
      await click(modalTextarea, 360)
      // MarkdownEditor auto-continues numbered lists on Enter, so step 2 omits "2. ".
      await page.keyboard.type(
        '# Bug: 502 webhook responses drop retry job\n\n## Steps to reproduce\n1. Trigger a failed payment webhook while upstream returns HTTP 502.\nInspect `retry_jobs` after worker dispatch.\n\n## Expected\nReschedule with 5m backoff instead of marking the job done.',
        { delay: 14 }
      )
      await wait(500)

      const createBtn = page.getByRole('button', { name: /^Create$/ }).first()
      await click(createBtn, 460)
      await wait(950)

      // 7. Focus Claude Code in the left pane and hand it the newly created bug report.
      const termScreen = page.locator('.xterm-screen').first()
      await click(termScreen, 400)
      await wait(240)
      await tui.typeAndSubmit('Debug biblio/scratchpad/webhook-502-retry-drop/notes.md', {
        charMs: 24,
        pauseBeforeEnterMs: 240
      })
      await tui.think('Working…', 340)
      await tui.toolCall(
        'Bash',
        'lgrass how work debug webhook-502-retry-drop',
        ['New debug webhook-502-retry-drop: read biblio/books/toc.md first, write debug.md'],
        { runMs: 220 }
      )
      await tui.toolCall(
        'Read',
        'biblio/scratchpad/webhook-502-retry-drop/notes.md',
        ['Read 9 lines · HTTP 502 marks job done instead of scheduling 5m retry'],
        { runMs: 200 }
      )
      await tui.toolCall(
        'Read',
        'biblio/books/toc.md',
        [
          { text: 'billing_worker [billing,retry,webhooks,idempotency]', tone: 'cyan' },
          { text: 'webhook_ingest [webhooks,hmac,security,ingest]', tone: 'cyan' }
        ],
        { runMs: 180 }
      )
      await tui.toolCall(
        'Read',
        'biblio/books/billing_worker/retry_policy.md',
        ['Read 14 lines · 5xx responses are transient and must enqueue a retry'],
        { runMs: 200 }
      )
      await tui.toolCall(
        'Read',
        'internal/webhook/dispatcher.go',
        ['Read 74 lines · switch only retries 429 and 503; 502 falls into terminal default'],
        { runMs: 220 }
      )
      await tui.reply(
        'Found the fault in `internal/webhook/dispatcher.go`: only `429` and `503` enqueue a retry, so `502` falls into the terminal branch despite `retry_policy.md` specifying all `5xx`. Ready to log `debug.md` and patch the classifier.',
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
