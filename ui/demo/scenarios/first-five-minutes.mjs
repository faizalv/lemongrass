// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { createTui } from '../tui.mjs'
import { ACME_PROJECT, DOCS_DEMOS_DIR, baseProjectFiles, switchPrdToPreview } from './common.mjs'

const NOW_MS = Date.UTC(2026, 11, 15, 16, 0, 0)

const RETRY_DIFF = {
  status: 'ok',
  added: 3,
  removed: 1,
  hunks: [
    {
      header: '@@ -4,5 +4,7 @@ func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {',
      rows: [
        {
          left: {
            number: 4,
            text: 'func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {',
            type: 'context'
          },
          right: {
            number: 4,
            text: 'func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {',
            type: 'context'
          }
        },
        {
          left: { number: 5, text: '\treturn store.InsertJob(ctx, invoiceID, attemptKey)', type: 'del' },
          right: {
            number: 5,
            text: '\t// Unique index ux_retry_jobs_invoice_attempt makes replays idempotent.',
            type: 'add'
          }
        },
        {
          left: null,
          right: { number: 6, text: '\treturn store.EnqueueOnce(ctx, invoiceID, attemptKey)', type: 'add' }
        },
        {
          left: { number: 6, text: '}', type: 'context' },
          right: { number: 7, text: '}', type: 'context' }
        }
      ]
    }
  ]
}

const PRD_INITIAL = [
  '# Fix duplicate invoice retries',
  '',
  '## Problem',
  '',
  'Failed payment webhooks enqueue duplicate retry jobs whenever the worker restarts mid-batch.',
  '',
  '## Expectation',
  '',
  'Replaying the same failed webhook after a worker restart keeps at most one pending retry job per `(invoice_id, attempt_key)`.',
  '',
  '## Objective',
  '',
  'Make `ScheduleRetry` idempotent across restarts and verify the restart replay behavior.',
  '',
  '## Out of scope',
  '',
  '- Changing retry backoff intervals (`5m`, `30m`, `4h`), because backoff cadence is unchanged.',
  '',
  '## Plans',
  '',
  'Solo: isolated to `internal/billing/retry.go` and `internal/billing/retry_test.go`.',
  '',
  '### Design decisions',
  '',
  '- Route inserts through `store.EnqueueOnce` backed by `ux_retry_jobs_invoice_attempt` and treat conflicts as a nil no-op.',
  '',
  '### Phase 1: Deduplicate retry inserts',
  '',
  '- [ ] Switch `ScheduleRetry` to `store.EnqueueOnce` backed by `ux_retry_jobs_invoice_attempt`.',
  '- [ ] Add restart-replay idempotency tests in `internal/billing/retry_test.go` and run `go test` + `go build -a ./...`.',
  '- [ ] Run restart replay verification and save evidence in `evidence/retry-verify.png`.',
  '- [ ] User approval'
].join('\n')

const PRD_DONE_PRE_APPROVAL = PRD_INITIAL
  .replace(
    '- [ ] Switch `ScheduleRetry` to `store.EnqueueOnce` backed by `ux_retry_jobs_invoice_attempt`.',
    '- [x] Switch `ScheduleRetry` to `store.EnqueueOnce` backed by `ux_retry_jobs_invoice_attempt`.'
  )
  .replace(
    '- [ ] Add restart-replay idempotency tests in `internal/billing/retry_test.go` and run `go test` + `go build -a ./...`.',
    '- [x] Add restart-replay idempotency tests in `internal/billing/retry_test.go` and run `go test` + `go build -a ./...`.'
  )
  .replace(
    '- [ ] Run restart replay verification and save evidence in `evidence/retry-verify.png`.',
    '- [x] Run restart replay verification and save evidence in `evidence/retry-verify.png`.'
  )

const PRD_APPROVED = PRD_DONE_PRE_APPROVAL.replace('- [ ] User approval', '- [x] User approval')

const RECON_DOC = [
  '# Billing retry worker and webhook ingest recon',
  '',
  'Incoming payment webhooks validate HMAC signatures in `internal/webhook/handler.go` before dispatching to `ScheduleRetry` in `internal/billing/retry.go`.',
  'On startup, `cmd/worker/main.go` re-reads pending webhooks and currently invokes `store.InsertJob` without an idempotency key.'
].join('\n')

const RETRY_POLICY_INITIAL = [
  '# Retry policy',
  '',
  'Failed payment webhooks back off at `5m`, `30m`, and `4h`.',
  '',
  '## Worker restart behavior',
  '',
  'On startup, `cmd/worker/main.go` re-reads pending webhooks. `ScheduleRetry` currently calls `store.InsertJob` without a uniqueness key on `(invoice_id, attempt_key)`.'
].join('\n')

const RETRY_POLICY_UPDATED = [
  '# Retry policy',
  '',
  'Failed payment webhooks back off at `5m`, `30m`, and `4h`.',
  '',
  '## Invariant',
  '',
  'At most one pending job may exist per `(invoice_id, attempt_key)` across worker restarts, enforced by `store.EnqueueOnce` and `ux_retry_jobs_invoice_attempt`.'
].join('\n')

const DELIVERY_FLOW_DOC = [
  '# Delivery flow',
  '',
  'Stripe and SEPA payment webhooks hit `/v1/webhooks/payments`, verify the HMAC header, and forward failed payment events into the retry worker queue.'
].join('\n')

const BOOK_BILLING_WORKER = {
  name: 'billing_worker',
  path: 'books/billing_worker',
  type: 'dir',
  createdMs: NOW_MS,
  modifiedMs: NOW_MS,
  children: [
    {
      name: 'retry_policy.md',
      path: 'books/billing_worker/retry_policy.md',
      type: 'file',
      createdMs: NOW_MS,
      modifiedMs: NOW_MS
    }
  ]
}

const BOOK_WEBHOOK_INGEST = {
  name: 'webhook_ingest',
  path: 'books/webhook_ingest',
  type: 'dir',
  createdMs: NOW_MS,
  modifiedMs: NOW_MS,
  children: [
    {
      name: 'delivery_flow.md',
      path: 'books/webhook_ingest/delivery_flow.md',
      type: 'file',
      createdMs: NOW_MS,
      modifiedMs: NOW_MS
    }
  ]
}

function makeBiblioTree({ booksChildren = [], scratchpadChildren = [] } = {}) {
  return {
    toc: { name: 'toc.md', path: 'books/toc.md', type: 'file' },
    children: [
      { name: 'books', path: 'books', type: 'dir', children: booksChildren },
      { name: 'toolbox', path: 'toolbox', type: 'dir', children: [] },
      {
        name: 'handover',
        path: 'handover',
        type: 'dir',
        children: [{ name: 'whiteboard.md', path: 'handover/whiteboard.md', type: 'file' }]
      },
      {
        name: 'laws',
        path: 'laws',
        type: 'dir',
        children: [{ name: 'summary.md', path: 'laws/summary.md', type: 'file' }]
      },
      { name: 'scratchpad', path: 'scratchpad', type: 'dir', children: scratchpadChildren }
    ]
  }
}

export async function run(outDir = DOCS_DEMOS_DIR) {
  const fixture = {
    uiState: {
      startup: 'projectSelector',
      sidebarView: 'biblio',
      sidebarPane: 'files',
      sidebarPanel: 'none',
      sidebarFoldHeight: 540
    },
    accounts: [{ name: 'work-team', dir: '/home/dev/.claude-work' }],
    projects: [],
    addProjectQueue: [
      {
        id: ACME_PROJECT.id,
        name: ACME_PROJECT.name,
        path: ACME_PROJECT.path,
        hue: ACME_PROJECT.hue
      }
    ],
    biblioTrees: {},
    biblioFiles: {},
    projectFiles: { [ACME_PROJECT.path]: baseProjectFiles() },
    gitDiffs: {
      [ACME_PROJECT.path]: {
        'internal/billing/retry.go': RETRY_DIFF
      }
    }
  }

  return runScenario({
    name: 'first-five-minutes',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click, rightClick }) {
      // 1. Fresh install (0 projects): Add project -> Trust modal.
      const addBtn = page.getByRole('button', { name: /^Add project$/ }).first()
      await addBtn.waitFor({ state: 'visible', timeout: 15_000 })
      await wait(400)

      await markStart()
      await wait(650)

      await camera.focus(addBtn, { scale: 1.5, durationMs: 500 })
      await click(addBtn, 480)
      camera.reset({ durationMs: 460 })

      const trustBtn = page.getByRole('button', { name: /^Trust$/ }).first()
      await trustBtn.waitFor({ state: 'visible', timeout: 10_000 })
      await wait(700)
      await click(trustBtn, 440)
      await wait(500)

      // 2. Empty biblio panel -> click "Set up biblio" -> show empty books/ status ("Nothing in books/ yet.").
      const setupBtn = page.getByRole('button', { name: /^Set up biblio$/ }).first()
      await setupBtn.waitFor({ state: 'visible', timeout: 10_000 })
      await camera.focus(setupBtn, { scale: 1.65, durationMs: 500 })
      await wait(400)
      await click(setupBtn, 460)
      await wait(550)

      // Open Table of Content and expand empty books/ folder so viewer sees 0 books before the first session.
      const tocBtn = page.getByText('Table of Content', { exact: true }).first()
      await tocBtn.waitFor({ state: 'visible', timeout: 8_000 })
      await click(tocBtn, 420)
      await wait(300)
      const booksDir = page.getByText('books', { exact: true }).first()
      await click(booksDir, 380)
      camera.reset({ durationMs: 480 })
      await wait(950)

      // 3. Launch Tab 1 (Recon) beside Table of Content -> watch books spawn live!
      const paneNewShellBtn = page.locator('button[aria-label="New shell"]').first()
      await paneNewShellBtn.waitFor({ state: 'visible', timeout: 10_000 })
      await click(paneNewShellBtn, 460)
      await wait(360)

      const claudePad = page.getByRole('option', { name: /Claude/i }).first()
      await claudePad.waitFor({ state: 'visible', timeout: 8_000 })
      await click(claudePad, 400)
      await wait(220)
      await click(page.getByRole('button', { name: /^Open$/ }).first(), 400)

      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction(() => window.__demo.listPtys().length >= 1, { timeout: 10_000 })
      const [reconTab] = await page.evaluate(() => window.__demo.listPtys())
      await page.evaluate(
        ({ id }) => window.__demo.setTabTitle(id, 'Recon billing worker'),
        { id: reconTab }
      )
      await wait(240)

      const reconTui = createTui({
        page,
        tabId: reconTab,
        vendor: 'claude',
        cwd: ACME_PROJECT.path
      })
      const reconColsBefore = await page.evaluate((id) => window.__demo.getPtySize(id).cols, reconTab)
      await reconTui.boot()
      await wait(240)

      // Move Table of Content to the right pane so viewer watches books spawn beside Claude Code!
      const tocTab = page.locator('.tab').filter({ hasText: /Table of Content|toc/i }).first()
      await rightClick(tocTab, 420)
      await wait(280)
      const moveTocRight = page.locator('.tab-menu button', { hasText: 'Right' }).first()
      await moveTocRight.waitFor({ state: 'visible', timeout: 6_000 })
      await click(moveTocRight, 360)
      await page
        .waitForFunction(
          ({ id, prev }) => window.__demo.getPtySize(id).cols < prev,
          { id: reconTab, prev: reconColsBefore },
          { timeout: 3_000 }
        )
        .catch(() => undefined)
      await wait(120)
      await reconTui.rerender({ clear: true })
      await wait(650)

      await reconTui.typeAndSubmit(
        'Recon the billing retry worker and webhook ingest, and document them in biblio/books.',
        { charMs: 22, pauseBeforeEnterMs: 240 }
      )
      await reconTui.think('Working…', 320)
      await reconTui.toolCall(
        'Bash',
        'lgrass how work research billing-recon',
        ['New research billing-recon: write recon.md, read biblio/books/toc.md first'],
        { runMs: 200 }
      )
      await reconTui.toolCall(
        'Read',
        'biblio/books/toc.md',
        ['Empty (0 books yet)'],
        { runMs: 170 }
      )
      await reconTui.toolCall(
        'Read',
        'internal/billing/retry.go',
        ['Read 84 lines · ScheduleRetry calls store.InsertJob without an idempotency key'],
        { runMs: 200 }
      )
      await reconTui.toolCall(
        'Read',
        'internal/webhook/handler.go',
        ['Read 62 lines · verifies HMAC and dispatches failed payment webhooks'],
        { runMs: 180 }
      )
      await reconTui.toolCall(
        'Write',
        'biblio/scratchpad/billing-recon/recon.md',
        ['Wrote 28 lines to biblio/scratchpad/billing-recon/recon.md'],
        { runMs: 190 }
      )
      await reconTui.toolCall(
        'Bash',
        'lgrass how write book',
        ['Start a new book folder, chapter, and toc line'],
        { runMs: 170 }
      )

      // Spawn Book 1 live inside Table of Content & expanded books/ tree!
      await reconTui.toolCall(
        'Write',
        'biblio/books/billing_worker/retry_policy.md',
        ['Wrote 24 lines to biblio/books/billing_worker/retry_policy.md'],
        { runMs: 200 }
      )
      await reconTui.toolCall(
        'Edit',
        'biblio/books/toc.md',
        [{ text: '+ billing_worker [billing,retry,webhooks,idempotency]', tone: 'cyan' }],
        { runMs: 180 }
      )
      await page.evaluate(
        ({ cwd, tree, files }) => window.__demo.setBiblioTree(cwd, tree, files),
        {
          cwd: ACME_PROJECT.path,
          tree: makeBiblioTree({ booksChildren: [BOOK_BILLING_WORKER] }),
          files: {
            'books/toc.md': 'billing_worker [billing,retry,webhooks,idempotency]\n',
            'books/billing_worker/retry_policy.md': RETRY_POLICY_INITIAL
          }
        }
      )
      await wait(700)

      // Spawn Book 2 live right below Book 1!
      await reconTui.toolCall(
        'Write',
        'biblio/books/webhook_ingest/delivery_flow.md',
        ['Wrote 18 lines to biblio/books/webhook_ingest/delivery_flow.md'],
        { runMs: 200 }
      )
      await reconTui.toolCall(
        'Edit',
        'biblio/books/toc.md',
        [{ text: '+ webhook_ingest [webhooks,hmac,ingest]', tone: 'cyan' }],
        { runMs: 180 }
      )

      const reconArchiveNode = {
        name: 'archive',
        path: 'scratchpad/archive',
        type: 'dir',
        children: [
          {
            name: 'billing-recon',
            path: 'scratchpad/archive/billing-recon',
            type: 'dir',
            children: [
              {
                name: 'recon.md',
                path: 'scratchpad/archive/billing-recon/recon.md',
                type: 'file'
              }
            ]
          }
        ]
      }
      const allBooks = [BOOK_BILLING_WORKER, BOOK_WEBHOOK_INGEST]
      const fullTocText = [
        'billing_worker [billing,retry,webhooks,idempotency]',
        'webhook_ingest [webhooks,hmac,ingest]',
        ''
      ].join('\n')

      await page.evaluate(
        ({ cwd, tree, files }) => window.__demo.setBiblioTree(cwd, tree, files),
        {
          cwd: ACME_PROJECT.path,
          tree: makeBiblioTree({ booksChildren: allBooks }),
          files: {
            'books/toc.md': fullTocText,
            'books/billing_worker/retry_policy.md': RETRY_POLICY_INITIAL,
            'books/webhook_ingest/delivery_flow.md': DELIVERY_FLOW_DOC
          }
        }
      )
      await wait(550)

      await reconTui.toolCall(
        'Bash',
        'lgrass how task close billing-recon',
        ['Close billing-recon (recon, light): archive to scratchpad/archive/billing-recon'],
        { runMs: 200 }
      )
      await reconTui.toolCall(
        'Bash',
        'mv biblio/scratchpad/billing-recon biblio/scratchpad/archive/billing-recon',
        [{ text: 'Archived billing-recon', tone: 'green' }],
        { runMs: 180 }
      )

      await page.evaluate(
        ({ cwd, tree, files }) => window.__demo.setBiblioTree(cwd, tree, files),
        {
          cwd: ACME_PROJECT.path,
          tree: makeBiblioTree({
            booksChildren: allBooks,
            scratchpadChildren: [reconArchiveNode]
          }),
          files: {
            'books/toc.md': fullTocText,
            'books/billing_worker/retry_policy.md': RETRY_POLICY_INITIAL,
            'books/webhook_ingest/delivery_flow.md': DELIVERY_FLOW_DOC,
            'scratchpad/archive/billing-recon/recon.md': RECON_DOC
          }
        }
      )

      await reconTui.reply(
        'Spawned `billing_worker` and `webhook_ingest` in `biblio/books/`, indexed both in `toc.md`, and archived `billing-recon`.',
        { pauseAfterMs: 1050 }
      )

      // Close Tab 1 so the viewer sees a brand-new cold session next while books remain persisted in Table of Content.
      const reconTabEl = page.locator('.tab').filter({ hasText: 'Recon billing worker' }).first()
      await reconTabEl.hover()
      await wait(240)
      const closeTabBtn = reconTabEl.locator('button[aria-label^="Close "]').first()
      await camera.focus(closeTabBtn, { scale: 1.65, durationMs: 450 })
      await click(closeTabBtn, 420)
      camera.reset({ durationMs: 450 })
      await wait(600)

      // 4. Launch Tab 2 (Cold task session) -> reads books/ immediately and writes closed-shape PRD.
      const paneNewShellBtn2 = page.locator('button[aria-label="New shell"]').first()
      await paneNewShellBtn2.waitFor({ state: 'visible', timeout: 10_000 })
      await click(paneNewShellBtn2, 460)
      await wait(320)
      const claudePad2 = page.getByRole('option', { name: /Claude/i }).first()
      await claudePad2.waitFor({ state: 'visible', timeout: 8_000 })
      await click(claudePad2, 380)
      await wait(220)
      await click(page.getByRole('button', { name: /^Open$/ }).first(), 380)

      await page.waitForFunction(
        (prev) => window.__demo.listPtys().some((id) => id !== prev),
        reconTab,
        { timeout: 10_000 }
      )
      const taskTab = await page.evaluate(
        (prev) => window.__demo.listPtys().find((id) => id !== prev),
        reconTab
      )
      await page.evaluate(
        ({ id }) => window.__demo.setTabTitle(id, 'Fix duplicate retries'),
        { id: taskTab }
      )
      await wait(240)

      const taskTui = createTui({
        page,
        tabId: taskTab,
        vendor: 'claude',
        cwd: ACME_PROJECT.path
      })
      await taskTui.boot()
      await wait(600)

      await taskTui.typeAndSubmit(
        'Failed webhooks enqueue duplicate retry jobs after worker restarts. Fix it and verify the restart replay.',
        { charMs: 22, pauseBeforeEnterMs: 240 }
      )
      await taskTui.think('Working…', 320)
      await taskTui.toolCall(
        'Bash',
        'lgrass how work task invoice-retry',
        ['New task invoice-retry: read biblio/books/toc.md first, write prd.md, wait for go'],
        { runMs: 200 }
      )
      await taskTui.toolCall(
        'Read',
        'biblio/books/toc.md',
        [
          { text: 'billing_worker [billing,retry,webhooks,idempotency]', tone: 'cyan' },
          { text: 'webhook_ingest [webhooks,hmac,ingest]', tone: 'cyan' }
        ],
        { runMs: 180 }
      )
      await taskTui.toolCall(
        'Read',
        'biblio/books/billing_worker/retry_policy.md',
        ['Read 24 lines · instant restart context from book (no repo rescan)'],
        { runMs: 210 }
      )
      await taskTui.toolCall(
        'Read',
        'internal/billing/retry.go',
        ['Read 84 lines · confirmed InsertJob lacks (invoice_id, attempt_key) dedup'],
        { runMs: 180 }
      )
      await taskTui.toolCall(
        'Write',
        'biblio/scratchpad/invoice-retry/prd.md',
        ['Wrote 34 lines (Problem, Expectation, Objective, Out of scope, Plans)'],
        { runMs: 220 }
      )
      await taskTui.toolCall(
        'Write',
        'biblio/scratchpad/invoice-retry/activities.md',
        ['Wrote 3 lines to biblio/scratchpad/invoice-retry/activities.md'],
        { runMs: 160 }
      )

      const invoiceRetryNode = {
        name: 'invoice-retry',
        path: 'scratchpad/invoice-retry',
        type: 'dir',
        children: [
          { name: 'prd.md', path: 'scratchpad/invoice-retry/prd.md', type: 'file' },
          { name: 'activities.md', path: 'scratchpad/invoice-retry/activities.md', type: 'file' }
        ]
      }
      await page.evaluate(
        ({ cwd, tree, files }) => window.__demo.setBiblioTree(cwd, tree, files),
        {
          cwd: ACME_PROJECT.path,
          tree: makeBiblioTree({
            booksChildren: allBooks,
            scratchpadChildren: [reconArchiveNode, invoiceRetryNode]
          }),
          files: {
            'scratchpad/invoice-retry/prd.md': PRD_INITIAL,
            'scratchpad/invoice-retry/activities.md':
              '# activities\n\n- 2026-12-15: Read `billing_worker/retry_policy.md` and drafted `prd.md`.\n'
          }
        }
      )

      await taskTui.reply(
        'Confirmed from `retry_policy.md` that `ScheduleRetry` calls `InsertJob` without a uniqueness guard. Drafted the plan in `biblio/scratchpad/invoice-retry/prd.md`. Reply when ready to proceed.',
        { pauseAfterMs: 600 }
      )

      // Expand scratchpad -> invoice-retry -> open prd.md -> move to right pane so terminal stays visible beside it!
      const scratchpadDir = page.getByText('scratchpad', { exact: true }).first()
      await camera.focus(scratchpadDir, { scale: 1.65, durationMs: 460 })
      await click(scratchpadDir, 400)
      await wait(280)
      const taskDir = page.getByText('invoice-retry', { exact: true }).first()
      await click(taskDir, 380)
      await wait(280)
      const prdRow = page.locator('.tree-item.file').filter({ hasText: 'prd' }).first()
      await click(prdRow, 400)
      camera.reset({ durationMs: 460 })
      await wait(360)

      await switchPrdToPreview(page, wait)
      await wait(280)

      // Right-click the prd tab -> "Move to new pane" -> "Right" for side-by-side workflow.
      const taskColsBefore = await page.evaluate((id) => window.__demo.getPtySize(id).cols, taskTab)
      const prdTab = page.locator('.tab').filter({ hasText: 'prd' }).first()
      await rightClick(prdTab, 420)
      await wait(300)
      const moveRightBtn = page.locator('.tab-menu button', { hasText: 'Right' }).first()
      await moveRightBtn.waitFor({ state: 'visible', timeout: 6_000 })
      await click(moveRightBtn, 360)
      await page
        .waitForFunction(
          ({ id, prev }) => window.__demo.getPtySize(id).cols < prev,
          { id: taskTab, prev: taskColsBefore },
          { timeout: 3_000 }
        )
        .catch(() => undefined)
      await wait(120)
      await taskTui.rerender({ clear: true })
      await wait(1050)

      // 5. Human types "go ahead" in left terminal -> agent implements, tests, builds, saves evidence, ticks PRD live!
      await taskTui.typeAndSubmit('go ahead', { charMs: 52, pauseBeforeEnterMs: 240 })
      await taskTui.think('Implementing Phase 1…', 360)
      await taskTui.toolCall(
        'Edit',
        'internal/billing/retry.go',
        ['Switched ScheduleRetry to store.EnqueueOnce (ux_retry_jobs_invoice_attempt)'],
        { runMs: 240 }
      )
      await taskTui.toolCall(
        'Edit',
        'internal/billing/retry_test.go',
        ['Added TestScheduleRetryIdempotentOnRestart and restart replay test'],
        { runMs: 220 }
      )
      await taskTui.toolCall(
        'Bash',
        'go test -v ./internal/billing/...',
        [
          { text: '--- PASS: TestScheduleRetryIdempotentOnRestart (0.01s)', tone: 'green' },
          { text: '--- PASS: TestWorkerRestartReplaysSinglePendingJob (0.02s)', tone: 'green' },
          { text: 'PASS  ok  acme-billing/internal/billing  0.412s', tone: 'green' }
        ],
        { runMs: 400 }
      )
      await taskTui.toolCall(
        'Bash',
        'go build -a ./...',
        [{ text: 'Build clean (exit 0)', tone: 'green' }],
        { runMs: 260 }
      )
      await taskTui.toolCall(
        'Bash',
        'go run ./cmd/verify-replay --out biblio/scratchpad/invoice-retry/evidence/retry-verify.png',
        [
          { text: '3 replayed webhooks -> 1 pending job (0 duplicates)', tone: 'green' },
          { text: 'Saved biblio/scratchpad/invoice-retry/evidence/retry-verify.png', tone: 'cyan' }
        ],
        { runMs: 340 }
      )
      await taskTui.toolCall(
        'Edit',
        'biblio/scratchpad/invoice-retry/prd.md',
        ['Marked all Phase 1 steps done (User approval left open)'],
        { runMs: 200 }
      )

      const invoiceRetryWithEvidence = {
        name: 'invoice-retry',
        path: 'scratchpad/invoice-retry',
        type: 'dir',
        children: [
          {
            name: 'evidence',
            path: 'scratchpad/invoice-retry/evidence',
            type: 'dir',
            children: [
              {
                name: 'retry-verify.png',
                path: 'scratchpad/invoice-retry/evidence/retry-verify.png',
                type: 'file'
              }
            ]
          },
          { name: 'prd.md', path: 'scratchpad/invoice-retry/prd.md', type: 'file' },
          { name: 'activities.md', path: 'scratchpad/invoice-retry/activities.md', type: 'file' }
        ]
      }
      await page.evaluate(
        ({ cwd, tree, files, media }) => window.__demo.setBiblioTree(cwd, tree, files, media),
        {
          cwd: ACME_PROJECT.path,
          tree: makeBiblioTree({
            booksChildren: allBooks,
            scratchpadChildren: [reconArchiveNode, invoiceRetryWithEvidence]
          }),
          files: { 'scratchpad/invoice-retry/prd.md': PRD_DONE_PRE_APPROVAL },
          media: { 'scratchpad/invoice-retry/evidence/retry-verify.png': true }
        }
      )
      await page.evaluate(
        ({ cwd }) =>
          window.__demo.setGitStatus(cwd, {
            isRepo: true,
            branch: 'main',
            detached: false,
            upstream: 'origin/main',
            ahead: 0,
            behind: 0,
            hasCommits: true,
            pushTarget: 'origin/main',
            operation: null,
            operationRefs: null,
            files: [
              { path: 'internal/billing/retry.go', kind: 'modified', group: 'changed', staged: false },
              {
                path: 'internal/billing/retry_test.go',
                kind: 'modified',
                group: 'changed',
                staged: false
              }
            ]
          }),
        { cwd: ACME_PROJECT.path }
      )

      await taskTui.reply(
        'Phase 1 is implemented, tested, and ticked in `prd.md`. Evidence saved to `biblio/scratchpad/invoice-retry/evidence/retry-verify.png`. Ready for your review.',
        { pauseAfterMs: 1000 }
      )

      // 6. Expand evidence -> click retry-verify.png -> opens in Gallery in right pane beside terminal.
      const evidenceDir = page.getByText('evidence', { exact: true }).first()
      await camera.focus(evidenceDir, { scale: 1.65, durationMs: 450 })
      await click(evidenceDir, 400)
      await wait(260)
      const evidenceRow = page
        .locator('.tree-item.file')
        .filter({ hasText: 'retry-verify.png' })
        .first()
      await click(evidenceRow, 400)
      camera.reset({ durationMs: 480 })
      await wait(2000)

      // Switch right pane back to prd so viewer sees User approval tick live.
      const prdTabAfter = page.locator('.tab').filter({ hasText: 'prd' }).first()
      if (await prdTabAfter.isVisible()) {
        await click(prdTabAfter, 400)
        await wait(350)
      }

      // 7. Human types "approved" -> agent ticks User approval, runs lgrass how task close, updates book & archives.
      await taskTui.typeAndSubmit('approved', { charMs: 52, pauseBeforeEnterMs: 240 })
      await taskTui.think('Closing task…', 300)
      await taskTui.toolCall(
        'Edit',
        'biblio/scratchpad/invoice-retry/prd.md',
        [{ text: 'Ticked User approval', tone: 'green' }],
        { runMs: 180 }
      )
      await page.evaluate(
        ({ cwd, rel, content }) => window.__demo.updateBiblioFile(cwd, rel, content),
        {
          cwd: ACME_PROJECT.path,
          rel: 'scratchpad/invoice-retry/prd.md',
          content: PRD_APPROVED
        }
      )
      await wait(320)

      await taskTui.toolCall(
        'Bash',
        'lgrass how task close invoice-retry',
        ['Close invoice-retry (build, light): update related chapters and archive task'],
        { runMs: 220 }
      )
      await taskTui.toolCall(
        'Edit',
        'biblio/books/billing_worker/retry_policy.md',
        ['Documented EnqueueOnce and ux_retry_jobs_invoice_attempt invariant'],
        { runMs: 200 }
      )
      await taskTui.toolCall(
        'Bash',
        'mv biblio/scratchpad/invoice-retry biblio/scratchpad/archive/invoice-retry',
        [{ text: 'Archived to biblio/scratchpad/archive/invoice-retry', tone: 'green' }],
        { runMs: 180 }
      )

      const archiveAfterClose = {
        name: 'archive',
        path: 'scratchpad/archive',
        type: 'dir',
        children: [
          {
            name: 'invoice-retry',
            path: 'scratchpad/archive/invoice-retry',
            type: 'dir',
            children: [
              {
                name: 'prd.md',
                path: 'scratchpad/archive/invoice-retry/prd.md',
                type: 'file'
              }
            ]
          },
          ...reconArchiveNode.children
        ]
      }
      await page.evaluate(
        ({ cwd, tree, files }) => window.__demo.setBiblioTree(cwd, tree, files),
        {
          cwd: ACME_PROJECT.path,
          tree: makeBiblioTree({
            booksChildren: allBooks,
            scratchpadChildren: [archiveAfterClose]
          }),
          files: {
            'scratchpad/invoice-retry/prd.md': PRD_APPROVED,
            'scratchpad/archive/invoice-retry/prd.md': PRD_APPROVED,
            'books/billing_worker/retry_policy.md': RETRY_POLICY_UPDATED
          }
        }
      )

      await taskTui.reply(
        'Updated `biblio/books/billing_worker/retry_policy.md` and archived `invoice-retry` under `biblio/scratchpad/archive/invoice-retry/`. Ready for you to commit.',
        { pauseAfterMs: 950 }
      )

      // 8. Zoom to bottom-left Git icon -> review diff beside terminal -> Commit.
      const gitBtn = page.locator('button[aria-label^="Git"]').first()
      await camera.focus(gitBtn, { scale: 1.75, durationMs: 480 })
      await click(gitBtn, 440)
      camera.reset({ durationMs: 480 })
      await wait(600)

      const diffFile = page.getByText('retry.go', { exact: false }).first()
      if (await diffFile.isVisible()) {
        await click(diffFile, 420)
        await wait(1150)
      }

      const commitMsg = page
        .locator('textarea[placeholder*="Commit"], textarea[placeholder*="message"]')
        .first()
      await commitMsg.waitFor({ state: 'visible', timeout: 8_000 })
      const commitBtn = page.getByRole('button', { name: /^Commit$/ }).first()
      await commitBtn.scrollIntoViewIfNeeded()
      await camera.focus(commitMsg, { scale: 1.5, durationMs: 460 })
      await click(commitMsg, 420)
      await page.keyboard.type('fix: deduplicate invoice retry jobs', { delay: 40 })
      await wait(420)

      await click(commitBtn, 440)
      await wait(600)
      camera.reset({ durationMs: 500 })
      await wait(1400)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
