// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import * as path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))

export const DOCS_DEMOS_DIR = path.resolve(__dirname, '../../../docs/public/demos')
export const DOCS_IMAGES_DIR = path.resolve(__dirname, '../../../docs/images')

export const ACME_PROJECT = {
  id: 'proj-acme-billing',
  name: 'acme-billing',
  path: '/workspace/acme-billing',
  trusted: true,
  hue: 'amber'
}

export const ACME_WEB_PROJECT = {
  id: 'proj-acme-web',
  name: 'acme-web',
  path: '/workspace/acme-web',
  trusted: true,
  hue: 'violet'
}

const BASE_BOOK_MS = Date.UTC(2026, 11, 14, 15, 30, 0)

export function baseBiblioTree() {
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
            createdMs: Date.UTC(2026, 10, 12, 10, 0, 0),
            modifiedMs: BASE_BOOK_MS,
            children: [
              {
                name: 'retry_policy.md',
                path: 'books/billing_worker/retry_policy.md',
                type: 'file',
                createdMs: Date.UTC(2026, 10, 12, 10, 0, 0),
                modifiedMs: BASE_BOOK_MS
              }
            ]
          }
        ]
      },
      { name: 'toolbox', path: 'toolbox', type: 'dir', children: [] },
      {
        name: 'handover',
        path: 'handover',
        type: 'dir',
        children: [
          { name: 'whiteboard.md', path: 'handover/whiteboard.md', type: 'file' },
          { name: 'invoice-retry.md', path: 'handover/invoice-retry.md', type: 'file' }
        ]
      },
      {
        name: 'laws',
        path: 'laws',
        type: 'dir',
        children: [{ name: 'summary.md', path: 'laws/summary.md', type: 'file' }]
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
          }
        ]
      }
    ]
  }
}

export function baseBiblioFiles(secondChecked = false) {
  const check2 = secondChecked ? 'x' : ' '
  return {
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
      'Confirm the staging duplicates, add a unique index on `retry_jobs`, and make `ScheduleRetry` idempotent.',
      '',
      '## Out of scope',
      '',
      '- Changing retry backoff intervals (`5m`, `30m`, `4h`), because retry cadence is unchanged.',
      '',
      '## Plans',
      '',
      'Solo: isolated to `internal/billing/retry.go` and one migration check.',
      '',
      '### Design decisions',
      '',
      '- Enforce `ux_retry_jobs_invoice_attempt` in Postgres and treat duplicate insert conflicts as a nil no-op.',
      '',
      '### Phase 1: Confirm production failure pattern',
      '',
      '- [x] Read `billing_worker/retry_policy.md` and inspect `retry.go`.',
      `- [${check2}] Check staging \`invoices\` and \`retry_jobs\` for duplicate rows via a read-only db channel.`,
      '- [ ] Add idempotency key constraint and unit test.',
      '- [ ] User approval'
    ].join('\n'),
    'scratchpad/invoice-retry/activities.md':
      '# activities\n\n- 2026-12-15: Opened task and verified retry worker behavior against `billing_worker/retry_policy.md`.\n',
    'handover/whiteboard.md': [
      '1. invoice-retry [billing,retry,migrations] -> invoice-retry.md'
    ].join('\n'),
    'handover/invoice-retry.md': [
      '# Fix duplicate invoice retries: handover',
      '',
      'Deduplicate invoice retry jobs across worker restarts. Design and phases: `biblio/scratchpad/invoice-retry/prd.md`.',
      '',
      '## Status (authoritative, the Log below is history only)',
      '',
      'Confirmed 2 duplicate rows in staging `retry_jobs` via read-only channel. Ready to add the unique index migration and idempotency test in `internal/billing/retry_test.go`.',
      '',
      '## Log (history only, not authoritative)',
      '',
      'See `biblio/scratchpad/invoice-retry/activities.md`.'
    ].join('\n'),
    'laws/summary.md': [
      '- Always verify SQL write statements with `--dry-run` before `--commit`.',
      '- Keep billing retry logic idempotent across worker restarts.'
    ].join('\n'),
    'books/toc.md': 'billing_worker [billing,retry,webhooks,idempotency]\n',
    'books/billing_worker/retry_policy.md': [
      '# Retry policy',
      '',
      'Failed payment webhooks back off at 5m, 30m, and 4h.',
      '',
      '## Invariant',
      '',
      'At most one pending job may exist per `(invoice_id, attempt_key)` across worker restarts.'
    ].join('\n')
  }
}

export function baseProjectFiles() {
  return {
    'internal/billing/retry.go': [
      'package billing',
      '',
      'import "context"',
      '',
      'type RetryStore interface {',
      '\tEnqueueOnce(ctx context.Context, invoiceID, attemptKey string) error',
      '}',
      '',
      'func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {',
      '\treturn store.EnqueueOnce(ctx, invoiceID, attemptKey)',
      '}'
    ].join('\n'),
    'internal/billing/retry_test.go': [
      'package billing',
      '',
      'import "testing"',
      '',
      'func TestScheduleRetryIdempotent(t *testing.T) {',
      '\t// Verifies duplicate webhook delivery schedules a single job.',
      '}'
    ].join('\n'),
    'cmd/worker/main.go': [
      'package main',
      '',
      'func main() {',
      '\t// Starts the billing webhook retry worker.',
      '}'
    ].join('\n')
  }
}

export async function switchPrdToPreview(page, wait) {
  const previewBtn = page.getByRole('radio', { name: 'Preview', exact: true })
  if (await previewBtn.isVisible()) {
    await previewBtn.click()
    await wait(250)
  }
}

export async function preUnlockVault(page, wait, tabId, projectPath) {
  await page.evaluate(
    ({ id, cwd }) => {
      window.__demo.pushAsk({
        id: 'warmup-unlock',
        type: 'db',
        tab_id: id,
        cwd,
        created_at: new Date().toISOString(),
        state: 'waiting',
        blocking: true,
        tables: ['invoices'],
        operations: ['SELECT'],
        reason: 'warmup'
      })
      window.__demo.openAsk('warmup-unlock')
    },
    { id: tabId, cwd: projectPath }
  )
  const pwInput = page.locator('input[placeholder="Vault passphrase"]')
  await pwInput.waitFor({ state: 'visible', timeout: 10_000 })
  await pwInput.fill('demo-passphrase')
  await page.getByRole('button', { name: 'Unlock' }).click()
  await page.locator('.ask-lead').waitFor({ state: 'visible', timeout: 10_000 })
  await page.keyboard.press('Escape')
  await page.evaluate(() => window.__demo.clearAsks())
  await wait(400)
}
