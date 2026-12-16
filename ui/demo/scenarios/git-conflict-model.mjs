// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { createTui } from '../tui.mjs'
import { ACME_PROJECT, DOCS_DEMOS_DIR, baseBiblioFiles, baseBiblioTree } from './common.mjs'

const CLAUDE_TAB = 'tab-claude-conflict'

const BACKOFF_MARKERS = [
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
  '}'
].join('\n')

const BACKOFF_RESOLVED = [
  'package billing',
  '',
  'func retryBackoff(attempt int) int {',
  '\tdelays := []int{60, 600, 3600, 14400}',
  '\tif attempt >= len(delays) {',
  '\t\treturn delays[len(delays)-1]',
  '\t}',
  '\treturn delays[attempt]',
  '}'
].join('\n')

const RETRY_MARKERS = [
  'package billing',
  '',
  'import "context"',
  '',
  'func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {',
  '<<<<<<< main',
  '\treturn ErrDuplicateJob',
  '=======',
  '\treturn nil',
  '>>>>>>> feat/invoice-retry',
  '}'
].join('\n')

const RETRY_RESOLVED = [
  'package billing',
  '',
  'import "context"',
  '',
  'func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {',
  '\treturn nil',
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
    tabTitles: { [CLAUDE_TAB]: 'Fix invoice retry' },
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
            conflictBlocks: 1
          },
          {
            path: 'internal/billing/retry.go',
            kind: 'conflicted',
            group: 'conflicted',
            staged: false,
            conflictBlocks: 1
          }
        ]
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
            text: 'package billing\n\nfunc retryBackoff(attempt int) int {\n\tdelays := []int{300, 1800}\n\tif attempt >= len(delays) {\n\t\treturn delays[len(delays)-1]\n\t}\n\treturn delays[attempt]\n}'
          },
          left: {
            state: 'text',
            text: 'package billing\n\nfunc retryBackoff(attempt int) int {\n\tdelays := []int{300, 1800, 14400}\n\tif attempt >= len(delays) {\n\t\treturn delays[len(delays)-1]\n\t}\n\treturn delays[attempt]\n}'
          },
          right: {
            state: 'text',
            text: 'package billing\n\nfunc retryBackoff(attempt int) int {\n\tdelays := []int{60, 600, 3600, 14400}\n\tif attempt >= len(delays) {\n\t\treturn delays[len(delays)-1]\n\t}\n\treturn delays[attempt]\n}'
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
                '}'
              ],
              disk: { start: 9, end: 13 }
            }
          ],
          finalNewline: true,
          working: BACKOFF_MARKERS,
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
                '}'
              ],
              disk: { start: 9, end: 13 }
            }
          ]
        },
        'internal/billing/retry.go': {
          status: 'ok',
          path: 'internal/billing/retry.go',
          operation: 'merge',
          leftRef: 'main',
          rightRef: 'feat/invoice-retry',
          base: {
            state: 'text',
            text: 'package billing\n\nimport "context"\n\nfunc ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {\n\treturn store.InsertJob(ctx, invoiceID, attemptKey)\n}'
          },
          left: {
            state: 'text',
            text: 'package billing\n\nimport "context"\n\nfunc ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {\n\treturn ErrDuplicateJob\n}'
          },
          right: {
            state: 'text',
            text: 'package billing\n\nimport "context"\n\nfunc ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {\n\treturn nil\n}'
          },
          chunks: [
            {
              kind: 'clean',
              lines: [
                'package billing',
                '',
                'import "context"',
                '',
                'func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {'
              ],
              disk: { start: 1, end: 5 }
            },
            {
              kind: 'conflict',
              left: ['\treturn ErrDuplicateJob'],
              base: ['\treturn store.InsertJob(ctx, invoiceID, attemptKey)'],
              right: ['\treturn nil'],
              disk: {
                start: 6,
                end: 10,
                left: { start: 7, end: 7 },
                base: null,
                right: { start: 9, end: 9 }
              }
            },
            {
              kind: 'clean',
              lines: ['}'],
              disk: { start: 11, end: 11 }
            }
          ],
          finalNewline: true,
          working: RETRY_MARKERS,
          workingChunks: [
            {
              kind: 'clean',
              lines: [
                'package billing',
                '',
                'import "context"',
                '',
                'func ScheduleRetry(ctx context.Context, store RetryStore, invoiceID, attemptKey string) error {'
              ],
              disk: { start: 1, end: 5 }
            },
            {
              kind: 'conflict',
              left: ['\treturn ErrDuplicateJob'],
              base: [],
              right: ['\treturn nil'],
              disk: {
                start: 6,
                end: 10,
                left: { start: 7, end: 7 },
                base: null,
                right: { start: 9, end: 9 }
              }
            },
            {
              kind: 'clean',
              lines: ['}'],
              disk: { start: 11, end: 11 }
            }
          ]
        }
      }
    }
  }

  return runScenario({
    name: 'git-conflict-model',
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
      await wait(800)

      // 1. Zoom to Git panel showing 2 conflicted files -> click golden "Resolve with agent" -> pick Claude tab.
      const resolveAgentBtn = page.getByRole('button', { name: /Resolve with agent/i }).first()
      await resolveAgentBtn.waitFor({ state: 'visible', timeout: 10_000 })
      await camera.focus(resolveAgentBtn, { scale: 1.75, durationMs: 540 })
      await click(resolveAgentBtn, 500)
      await wait(600)

      // ResolveWithMenu uses AppConfirmButton (1000ms arm delay): click 1 -> wait 1250ms -> click 2.
      const pickClaudeRow = page.locator('.resolve-menu .menu-row').first()
      await pickClaudeRow.waitFor({ state: 'visible', timeout: 8_000 })
      await click(pickClaudeRow, 460)
      await wait(1250)
      await click(pickClaudeRow, 320)
      camera.reset({ durationMs: 540 })

      // Agent begins resolving in the background while Decisions view shows the live working state.
      await page.evaluate(
        ({ cwd, tabId }) => window.__demo.setTabState(cwd, tabId, 'working'),
        { cwd: ACME_PROJECT.path, tabId: CLAUDE_TAB }
      )
      await wait(1400)

      // 2. Agent submits Round 1: Proposal on backoff.go + Clarifying Question on retry.go.
      await tui.toolCall(
        'Bash',
        'lgrass how git resolve',
        ['Loaded conflict resolution manual (decide, ask, submit)'],
        { runMs: 0 }
      )
      await tui.toolCall(
        'Bash',
        'lgrass git conflict submit',
        [
          { text: 'Proposed internal/billing/backoff.go block 1 (took feat/invoice-retry 60s..4h schedule)', tone: 'green' },
          { text: 'Asked question on internal/billing/retry.go block 1 (ErrDuplicateJob vs nil no-op)', tone: 'amber' }
        ],
        { runMs: 0 }
      )

      await page.evaluate(
        ({ cwd, tabId, backoffWorking }) => {
          window.__demo.setTabState(cwd, tabId, 'idle')
          window.__demo.updateGitConflict(cwd, 'internal/billing/backoff.go', {
            working: backoffWorking,
            workingChunks: null
          })
          window.__demo.pushWorkgroupMessage('conflict-thread-1', {
            tabId,
            label: 'Fix invoice retry',
            author: 'tab',
            kind: 'decision',
            body: 'Kept the new 60s initial retry step from feat/invoice-retry while preserving the 4h production cap (14400s).',
            data: { path: 'internal/billing/backoff.go', block: 1, options: [] }
          })
          window.__demo.pushWorkgroupMessage('conflict-thread-1', {
            tabId,
            label: 'Fix invoice retry',
            author: 'tab',
            kind: 'question',
            body: 'main returns ErrDuplicateJob on duplicate retries, while feat/invoice-retry returns nil as an idempotent no-op. Which behavior should webhook callers receive?',
            data: {
              path: 'internal/billing/retry.go',
              block: 1,
              options: ['Return nil (idempotent no-op)', 'Return ErrDuplicateJob']
            }
          })
          window.__demo.pushWorkgroupMessage('conflict-thread-1', {
            tabId,
            label: 'Fix invoice retry',
            author: 'tab',
            kind: 'submit',
            body: 'Round 1 ready.',
            data: null
          })
          window.__demo.emitConflictSubmitted(cwd, tabId, [
            'internal/billing/backoff.go',
            'internal/billing/retry.go'
          ])
          window.dispatchEvent(new Event('focus'))
        },
        { cwd: ACME_PROJECT.path, tabId: CLAUDE_TAB, backoffWorking: BACKOFF_RESOLVED }
      )
      await wait(1900)

      // 3. Human inspects Block 1 (backoff.go Proposal) and clicks Accept -> auto-advances to Block 2 (retry.go Question).
      const acceptBtn = page.getByRole('button', { name: /^Accept$/ }).first()
      await acceptBtn.waitFor({ state: 'visible', timeout: 10_000 })
      await click(acceptBtn, 500)
      await wait(1500)

      // 4. Human answers Block 2 by picking the model's option button -> clicks "Send to agent (2)" in ConflictDock.
      const optBtn = page.getByRole('button', { name: /Return nil/i }).first()
      await optBtn.waitFor({ state: 'visible', timeout: 8_000 })
      await click(optBtn, 480)
      await wait(950)

      const sendToAgentBtn = page.getByRole('button', { name: /Send to agent/i }).first()
      await sendToAgentBtn.waitFor({ state: 'visible', timeout: 8_000 })
      await click(sendToAgentBtn, 480)

      await page.evaluate(
        ({ cwd, tabId }) => window.__demo.setTabState(cwd, tabId, 'working'),
        { cwd: ACME_PROJECT.path, tabId: CLAUDE_TAB }
      )
      await wait(1400)

      // 5. Agent resolves retry.go Block 1 per human's answer and submits Round 2.
      await page.evaluate(
        ({ cwd, tabId, retryWorking }) => {
          window.__demo.setTabState(cwd, tabId, 'idle')
          window.__demo.updateGitConflict(cwd, 'internal/billing/retry.go', {
            working: retryWorking,
            workingChunks: null
          })
          window.__demo.pushWorkgroupMessage('conflict-thread-1', {
            tabId,
            label: 'Fix invoice retry',
            author: 'tab',
            kind: 'decision',
            body: 'Applied your choice: returning nil on duplicate retry keys so webhook replays remain idempotent.',
            data: { path: 'internal/billing/retry.go', block: 1, options: [] }
          })
          window.__demo.pushWorkgroupMessage('conflict-thread-1', {
            tabId,
            label: 'Fix invoice retry',
            author: 'tab',
            kind: 'submit',
            body: 'Round 2 ready.',
            data: null
          })
          window.__demo.emitConflictSubmitted(cwd, tabId, ['internal/billing/retry.go'])
          window.dispatchEvent(new Event('focus'))
        },
        { cwd: ACME_PROJECT.path, tabId: CLAUDE_TAB, retryWorking: RETRY_RESOLVED }
      )
      await wait(1600)

      // 6. Accept retry.go -> click Stage -> conflicts drop to 0 -> click Continue in Git panel.
      const acceptBtn2 = page.getByRole('button', { name: /^Accept$/ }).first()
      await acceptBtn2.waitFor({ state: 'visible', timeout: 10_000 })
      await click(acceptBtn2, 480)
      await wait(950)

      const stageBtn = page.getByRole('button', { name: /^Stage/ }).first()
      await stageBtn.waitFor({ state: 'visible', timeout: 8_000 })
      await click(stageBtn, 480)
      await wait(1200)

      const continueBtn = page.getByRole('button', { name: /^Continue$/ }).first()
      if (await continueBtn.isVisible()) {
        await camera.focus(continueBtn, { scale: 1.75, durationMs: 500 })
        await click(continueBtn, 480)
        camera.reset({ durationMs: 500 })
      }
      await wait(1700)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
