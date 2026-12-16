// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { createTui } from '../tui.mjs'
import { ACME_PROJECT, DOCS_DEMOS_DIR, baseBiblioFiles, baseBiblioTree } from './common.mjs'

const CLAUDE_TAB = 'tab-claude-manual'

const CONFLICT_TWO_BLOCKS = [
  'package billing',
  '',
  'func retryBackoff(attempt int) int {',
  '<<<<<<< main',
  '\tdelays := []int{300, 1800, 14400}',
  '=======',
  '\tdelays := []int{60, 600, 3600, 14400}',
  '>>>>>>> feat/invoice-retry',
  '\tif attempt >= len(delays) {',
  '\t\treturn delays[len(delays)-1]',
  '\t}',
  '\treturn delays[attempt]',
  '}',
  '',
  'func maxAttempts() int {',
  '<<<<<<< main',
  '\treturn 5',
  '=======',
  '\treturn 3',
  '>>>>>>> feat/invoice-retry',
  '}'
].join('\n')

export async function run(outDir = DOCS_DEMOS_DIR) {
  const fixture = {
    uiState: {
      lastProjectId: ACME_PROJECT.id,
      sidebarView: 'files',
      sidebarPane: 'files',
      sidebarPanel: 'git',
      sidebarFoldHeight: 540
    },
    projects: [ACME_PROJECT],
    layouts: {
      [ACME_PROJECT.id]: {
        focusedPaneId: 'pane-term',
        root: {
          type: 'leaf',
          id: 'pane-term',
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
      }
    },
    tabTitles: { [CLAUDE_TAB]: 'Merge invoice retry' },
    tabOwners: {
      [ACME_PROJECT.id]: { [CLAUDE_TAB]: 'invoice-retry' },
      [ACME_PROJECT.path]: { [CLAUDE_TAB]: 'invoice-retry' }
    },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles(false) },
    projectEntries: {
      [ACME_PROJECT.path]: {
        '': [
          { name: 'cmd', path: 'cmd', type: 'dir' },
          { name: 'internal', path: 'internal', type: 'dir' },
          { name: 'migrations', path: 'migrations', type: 'dir' },
          { name: 'go.mod', path: 'go.mod', type: 'file' },
          { name: 'README.md', path: 'README.md', type: 'file' }
        ]
      }
    },
    gitStatus: {
      [ACME_PROJECT.path]: {
        isRepo: true,
        branch: 'main',
        detached: false,
        upstream: 'origin/main',
        ahead: 0,
        behind: 0,
        hasCommits: true,
        pushTarget: 'origin/main',
        operation: 'merge',
        operationRefs: { from: 'feat/invoice-retry', onto: 'main' },
        files: [
          {
            path: 'internal/billing/backoff.go',
            kind: 'conflicted',
            group: 'conflicted',
            staged: false,
            conflictBlocks: 2
          },
          {
            path: 'internal/billing/retry.go',
            kind: 'modified',
            group: 'changed',
            staged: true
          }
        ]
      }
    },
    gitDiffs: {
      [ACME_PROJECT.path]: {
        'internal/billing/retry.go': {
          status: 'ok',
          added: 4,
          removed: 1,
          hunks: [
            {
              header:
                '@@ -6,7 +6,10 @@ func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID string) error {',
              rows: [
                {
                  left: {
                    number: 6,
                    text: 'func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID string) error {',
                    type: 'context'
                  },
                  right: {
                    number: 6,
                    text: 'func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {',
                    type: 'add'
                  }
                },
                {
                  left: { number: 7, text: '\treturn store.Enqueue(ctx, invoiceID)', type: 'del' },
                  right: { number: 7, text: '\tif attemptKey == "" {', type: 'add' }
                },
                {
                  left: null,
                  right: { number: 8, text: '\t\treturn ErrMissingAttemptKey', type: 'add' }
                },
                {
                  left: null,
                  right: { number: 9, text: '\t}', type: 'add' }
                },
                {
                  left: null,
                  right: {
                    number: 10,
                    text: '\treturn store.EnqueueOnce(ctx, invoiceID, attemptKey)',
                    type: 'add'
                  }
                },
                {
                  left: { number: 8, text: '}', type: 'context' },
                  right: { number: 11, text: '}', type: 'context' }
                }
              ]
            }
          ]
        }
      }
    },
    gitConflicts: {
      [ACME_PROJECT.path]: {
        'internal/billing/backoff.go': {
          status: 'ok',
          path: 'internal/billing/backoff.go',
          operation: 'merge',
          leftRef: 'main',
          rightRef: 'feat/invoice-retry',
          base: {
            state: 'text',
            text: 'package billing\n\nfunc retryBackoff(attempt int) int {\n\tdelays := []int{300, 1800}\n\tif attempt >= len(delays) {\n\t\treturn delays[len(delays)-1]\n\t}\n\treturn delays[attempt]\n}\n\nfunc maxAttempts() int {\n\treturn 4\n}'
          },
          left: {
            state: 'text',
            text: 'package billing\n\nfunc retryBackoff(attempt int) int {\n\tdelays := []int{300, 1800, 14400}\n\tif attempt >= len(delays) {\n\t\treturn delays[len(delays)-1]\n\t}\n\treturn delays[attempt]\n}\n\nfunc maxAttempts() int {\n\treturn 5\n}'
          },
          right: {
            state: 'text',
            text: 'package billing\n\nfunc retryBackoff(attempt int) int {\n\tdelays := []int{60, 600, 3600, 14400}\n\tif attempt >= len(delays) {\n\t\treturn delays[len(delays)-1]\n\t}\n\treturn delays[attempt]\n}\n\nfunc maxAttempts() int {\n\treturn 3\n}'
          },
          chunks: [
            {
              kind: 'clean',
              lines: ['package billing', '', 'func retryBackoff(attempt int) int {'],
              disk: { start: 1, end: 3 }
            },
            {
              kind: 'conflict',
              left: ['\tdelays := []int{300, 1800, 14400}'],
              base: ['\tdelays := []int{300, 1800}'],
              right: ['\tdelays := []int{60, 600, 3600, 14400}'],
              disk: {
                start: 4,
                end: 8,
                left: { start: 5, end: 5 },
                base: null,
                right: { start: 7, end: 7 }
              }
            },
            {
              kind: 'clean',
              lines: [
                '\tif attempt >= len(delays) {',
                '\t\treturn delays[len(delays)-1]',
                '\t}',
                '\treturn delays[attempt]',
                '}',
                '',
                'func maxAttempts() int {'
              ],
              disk: { start: 9, end: 15 }
            },
            {
              kind: 'conflict',
              left: ['\treturn 5'],
              base: ['\treturn 4'],
              right: ['\treturn 3'],
              disk: {
                start: 16,
                end: 20,
                left: { start: 17, end: 17 },
                base: null,
                right: { start: 19, end: 19 }
              }
            },
            {
              kind: 'clean',
              lines: ['}'],
              disk: { start: 21, end: 21 }
            }
          ],
          finalNewline: true,
          working: CONFLICT_TWO_BLOCKS,
          workingChunks: [
            {
              kind: 'clean',
              lines: ['package billing', '', 'func retryBackoff(attempt int) int {'],
              disk: { start: 1, end: 3 }
            },
            {
              kind: 'conflict',
              left: ['\tdelays := []int{300, 1800, 14400}'],
              base: [],
              right: ['\tdelays := []int{60, 600, 3600, 14400}'],
              disk: {
                start: 4,
                end: 8,
                left: { start: 5, end: 5 },
                base: null,
                right: { start: 7, end: 7 }
              }
            },
            {
              kind: 'clean',
              lines: [
                '\tif attempt >= len(delays) {',
                '\t\treturn delays[len(delays)-1]',
                '\t}',
                '\treturn delays[attempt]',
                '}',
                '',
                'func maxAttempts() int {'
              ],
              disk: { start: 9, end: 15 }
            },
            {
              kind: 'conflict',
              left: ['\treturn 5'],
              base: [],
              right: ['\treturn 3'],
              disk: {
                start: 16,
                end: 20,
                left: { start: 17, end: 17 },
                base: null,
                right: { start: 19, end: 19 }
              }
            },
            {
              kind: 'clean',
              lines: ['}'],
              disk: { start: 21, end: 21 }
            }
          ]
        }
      }
    }
  }

  return runScenario({
    name: 'git-conflict-manual',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), CLAUDE_TAB, { timeout: 10_000 })
      await wait(450)

      const tui = createTui({
        page,
        tabId: CLAUDE_TAB,
        vendor: 'claude',
        cwd: ACME_PROJECT.path
      })
      await tui.boot()
      await wait(350)

      await markStart()
      await wait(700)

      // 1. Open manual three-pane resolver via "Other ways to resolve" -> "Resolve manually".
      const otherWaysBtn = page.locator('button[aria-label="Other ways to resolve"]').first()
      await otherWaysBtn.waitFor({ state: 'visible', timeout: 10_000 })
      await camera.focus(otherWaysBtn, { scale: 1.75, durationMs: 520 })
      await click(otherWaysBtn, 460)
      await wait(500)

      const resolveManual = page
        .getByRole('menuitem', { name: /Resolve manually/i })
        .or(page.locator('button').filter({ hasText: /Resolve manually/i }))
        .first()
      await click(resolveManual, 460)
      camera.reset({ durationMs: 520 })
      await wait(1300)

      // 2. Settle both blocks in the three-pane resolver (take one side and reject the other so both sides are decided).
      // CodeMirror gutters render a hidden sizing spacer first, so filter to visible buttons.
      const takeRight1 = page
        .locator('button.cm-decide-button.take[aria-label="Take feat/invoice-retry"] >> visible=true')
        .first()
      await takeRight1.waitFor({ state: 'visible', timeout: 8_000 })
      await click(takeRight1, 500)
      await wait(500)

      const rejectLeft1 = page
        .locator('button.cm-decide-button.reject[aria-label="Reject main"] >> visible=true')
        .first()
      await click(rejectLeft1, 460)
      await wait(850)

      const takeLeft2 = page
        .locator('button.cm-decide-button.take[aria-label="Take main"] >> visible=true')
        .last()
      await takeLeft2.waitFor({ state: 'visible', timeout: 8_000 })
      await click(takeLeft2, 500)
      await wait(500)

      const rejectRight2 = page
        .locator('button.cm-decide-button.reject[aria-label="Reject feat/invoice-retry"] >> visible=true')
        .last()
      await click(rejectRight2, 460)
      await wait(950)

      // 3. Click Apply to save and stage backoff.go -> Continue merge in Git panel.
      const applyBtn = page.getByRole('button', { name: /^Apply$/ }).first()
      await applyBtn.waitFor({ state: 'visible', timeout: 8_000 })
      await click(applyBtn, 480)
      await wait(1100)

      const continueBtn = page.getByRole('button', { name: /^Continue$/ }).first()
      if (await continueBtn.isVisible()) {
        await camera.focus(continueBtn, { scale: 1.75, durationMs: 480 })
        await click(continueBtn, 460)
        camera.reset({ durationMs: 480 })
        await wait(950)
      }

      // 4. Inspect modified retry.go side-by-side diff -> zoom gently on commit box -> type commit message -> Commit.
      const diffRow = page.locator('.file-row').filter({ hasText: 'retry.go' }).first()
      if (await diffRow.isVisible()) {
        await click(diffRow, 480)
        await wait(1300)
      }

      const commitMsg = page
        .locator('textarea[placeholder*="Commit"], textarea[placeholder*="message"]')
        .first()
      if (await commitMsg.isVisible()) {
        await camera.focus(commitMsg, { scale: 1.55, durationMs: 480 })
        await click(commitMsg, 420)
        await page.keyboard.type('merge: resolve billing backoff schedule', { delay: 36 })
        await wait(450)
        await click(page.getByRole('button', { name: /^Commit$/ }).first(), 460)
        camera.reset({ durationMs: 480 })
        await wait(1500)
      }
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
