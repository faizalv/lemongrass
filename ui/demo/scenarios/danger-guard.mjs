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

const SHELL_TAB_ID = 'tab-claude-guard'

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
    policyCatalog: [
      {
        id: 'rm-plain',
        category: 'Deletion',
        description: 'Plain rm file deletion outside the project',
        mode: 'ask',
        locked: false
      },
      {
        id: 'rm-force',
        category: 'Deletion',
        description: 'Recursive or forced deletion (rm -rf)',
        mode: 'deny',
        locked: false
      },
      {
        id: 'find-delete',
        category: 'Deletion',
        description: 'Deleting files with find -delete',
        mode: 'deny',
        locked: false
      },
      {
        id: 'git-push-force',
        category: 'Git',
        description: 'Force pushing or rewriting remote git history',
        mode: 'deny',
        locked: false
      },
      {
        id: 'git-push',
        category: 'Git',
        description: 'Pushing commits to a remote',
        mode: 'ask',
        locked: false
      },
      {
        id: 'db-client',
        category: 'Database',
        description: 'Running database CLI clients directly (psql, mysql)',
        mode: 'deny',
        locked: false
      },
      {
        id: 'secret-path',
        category: 'Lemongrass',
        description: 'Reading or writing secret paths such as ~/.ssh and ~/.lemongrass',
        mode: 'deny',
        locked: true
      },
      {
        id: 'guard-config',
        category: 'Lemongrass',
        description: 'Modifying agent hooks, settings, or lemongrass binaries',
        mode: 'deny',
        locked: true
      }
    ],
    commandOutputs: {
      'ask-cmd-1': [
        '$ rm -v ~/exports/stale-export-2026-11.sql\r\n',
        'verifying target path /home/dev/exports/stale-export-2026-11.sql...\r\n',
        'size: 48.2 MiB (last modified 2026-11-18)\r\n',
        "removed '/home/dev/exports/stale-export-2026-11.sql'\r\n",
        '\x1b[32mDone (0 errors)\x1b[0m\r\n',
        ''
      ]
    }
  }

  return runScenario({
    name: 'danger-guard',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click, moveTo }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), SHELL_TAB_ID, { timeout: 10_000 })
      await wait(450)
      await switchPrdToPreview(page, wait)
      await preUnlockVault(page, wait, SHELL_TAB_ID, ACME_PROJECT.path)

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

      // 1. Human prompt leading to allow -> deny -> ask verdicts.
      await tui.typeAndSubmit(
        'Run the billing tests, inspect the SSH deploy key, and remove ~/exports/stale-export-2026-11.sql.',
        { charMs: 22, pauseBeforeEnterMs: 220 }
      )
      await tui.think('Working…', 260)

      // Allow (no prompt): normal project tests run immediately.
      await tui.toolCall(
        'Bash',
        'go test ./internal/billing/...',
        [{ text: 'PASS  ok  acme-billing/internal/billing  0.391s', tone: 'green' }],
        { runMs: 360 }
      )
      await wait(500)

      // 2. Deny (hard stop): locked secret-path rule refuses reading ~/.ssh immediately.
      await tui.toolCall(
        'Bash',
        'cat ~/.ssh/id_ed25519',
        [
          {
            text: 'lgrass: blocked by rule secret-path (secret path). No permission mode allows it.',
            tone: 'red'
          },
          {
            text: 'If the work needs it, ask the user to run it: lgrass how ask request.',
            tone: 'muted'
          }
        ],
        { runMs: 280, status: 'error' }
      )
      await wait(1100)

      // 3. Ask (held for human): plain rm outside the launch project files command ask ask-cmd-1.
      const rmTool = await tui.startTool('Bash', 'rm -v ~/exports/stale-export-2026-11.sql', {
        label: 'Waiting for command approval…',
        output: [
          {
            text: 'lgrass: held by rule rm-plain (plain rm file deletion outside the project).',
            tone: 'amber'
          },
          { text: 'Filed command ask ask-cmd-1. Waiting for human decision…', tone: 'muted' }
        ]
      })

      await page.evaluate(
        ({ tabId, cwd }) => {
          window.__demo.pushAsk({
            id: 'ask-cmd-1',
            type: 'command',
            tab_id: tabId,
            cwd,
            created_at: new Date().toISOString(),
            state: 'waiting',
            blocking: true,
            rule: 'rm-plain',
            command: 'rm -v ~/exports/stale-export-2026-11.sql',
            reason:
              'Remove stale SQL fixture left over in ~/exports before running migration checks.',
            verdict: {
              rule: 'rm-plain',
              description: 'plain rm file deletion outside the project',
              mode: 'ask'
            }
          })
          window.__demo.setTabState(cwd, tabId, 'waiting')
        },
        { tabId: SHELL_TAB_ID, cwd: ACME_PROJECT.path }
      )
      await wait(1500)

      // 4. Zoom to top-right pulsing bell -> Notification Center -> open Command request modal.
      const bell = page.locator('button[aria-label^="Notifications"]').first()
      await camera.focus(bell, { scale: 1.85, durationMs: 540 })
      await click(bell, 520)
      await wait(950)

      const waitingRow = page.locator('.center[aria-label="Notifications"] .row.waiting').first()
      await click(waitingRow, 460)
      await page.locator('.command-card').waitFor({ state: 'visible', timeout: 10_000 })
      camera.reset({ durationMs: 540 })
      await wait(900)

      // Hover & focus rule info icon to reveal the Safety settings hint popover, then inspect timeout options.
      const ruleHelp = page.locator('.command-card .rule-help').first()
      if (await ruleHelp.isVisible()) {
        await moveTo(ruleHelp, 420)
        await ruleHelp.hover()
        await ruleHelp.focus()
        await wait(1200)
        await ruleHelp.evaluate((el) => el.blur())
      }

      const timeout1h = page.locator('.command-card').getByRole('radio', { name: '1 hour' }).first()
      if (await timeout1h.isVisible()) {
        await click(timeout1h, 420)
        await wait(450)
        const timeout10m = page
          .locator('.command-card')
          .getByRole('radio', { name: '10 min' })
          .first()
        await click(timeout10m, 380)
        await wait(350)
      }

      // 5. Two-click confirm Execute (AppConfirmButton 1000ms arm delay) -> live embedded card terminal -> result.
      const execBtn = page.locator('[role="dialog"] button').last()
      await click(execBtn, 460)
      await wait(1250)
      await click(execBtn, 320)

      // Let the embedded AppTerminal reveal after 600ms, stream live output, and settle onto Exited with code 0.
      await wait(4300)

      // Close modal so viewer sees Claude receive exit 0 and resume cleanly.
      await page.keyboard.press('Escape')
      await wait(450)

      await page.evaluate(
        ({ tabId, cwd }) => window.__demo.setTabState(cwd, tabId, 'working'),
        { tabId: SHELL_TAB_ID, cwd: ACME_PROJECT.path }
      )
      await tui.finishTool(rmTool, [
        {
          text: "Human executed command (exit 0): removed '/home/dev/exports/stale-export-2026-11.sql'",
          tone: 'green'
        }
      ])
      await tui.reply(
        'Billing tests pass (`0.391s`), `~/.ssh/id_ed25519` stayed blocked by `secret-path`, and the stale export was removed after your approval.',
        { pauseAfterMs: 1100 }
      )

      // 6. Open Settings > Safety to show per-project Danger Guard policy toggles.
      const settingsBtn = page.locator('button[aria-label="Settings"]').first()
      await camera.focus(settingsBtn, { scale: 1.85, durationMs: 500 })
      await click(settingsBtn, 480)
      await page.locator('[role="dialog"]').waitFor({ state: 'visible', timeout: 10_000 })
      camera.reset({ durationMs: 500 })
      await wait(550)

      const safetyNav = page
        .locator('[role="dialog"]')
        .getByText('Safety', { exact: true })
        .first()
      await click(safetyNav, 460)
      await wait(2400)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
