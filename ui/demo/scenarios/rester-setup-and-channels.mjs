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

const SHELL_TAB_ID = 'tab-claude-rester'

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
    tabTitles: { [SHELL_TAB_ID]: 'Payments API check' },
    biblioTrees: { [ACME_PROJECT.path]: baseBiblioTree() },
    biblioFiles: { [ACME_PROJECT.path]: baseBiblioFiles() },
    resters: [],
    resterSummaries: [],
    resterRecords: {},
    httpChannels: [
      {
        ID: 'hchan-old-1',
        Name: 'old-webhook-debug',
        Rester: 'payments-api',
        Environment: 'staging',
        Type: 'api',
        Scope: { Methods: ['GET'], Exclusions: [] },
        WebScope: null,
        ExpiresAt: new Date(Date.now() - 120 * 1000).toISOString(),
        Active: false
      }
    ]
  }

  return runScenario({
    name: 'rester-setup-and-channels',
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
      await wait(500)

      // 1. Open Vault > Rester > Resters.
      const vaultBtn = page.locator('button[aria-label^="Vault"]').first()
      await camera.focus(vaultBtn, { scale: 1.8, durationMs: 480 })
      await click(vaultBtn, 460)
      camera.reset({ durationMs: 480 })
      await wait(450)

      const resterNav = page.locator('.vault-nav').getByText('Rester', { exact: true }).first()
      await click(resterNav, 460)
      await wait(500)

      // 2. Create Rester "payments-api" with API + Web sides.
      const newResterBtn = page.getByRole('button', { name: /\+ New rester/i }).first()
      await click(newResterBtn, 440)
      await wait(350)

      await click(page.locator('#rester-name'), 320)
      await page.keyboard.type('payments-api', { delay: 30 })
      await click(page.locator('#rester-env-name'), 320)
      await page.keyboard.type('staging', { delay: 30 })
      await click(page.locator('#rester-base-url'), 320)
      await page.keyboard.type('https://staging.api.acme.example', { delay: 18 })
      await click(page.locator('#rester-origin'), 320)
      await page.keyboard.type('https://staging.app.acme.example', { delay: 18 })

      const webCheck = page.locator('.radio-row').getByText('Web', { exact: true }).first()
      await click(webCheck, 340)
      await wait(280)

      await click(page.getByRole('button', { name: /^Create$/ }).first(), 420)
      await wait(750)

      // 3. Configure API login on the API AuthCard.
      const apiCardEdit = page
        .locator('.auth-card')
        .filter({ hasText: 'Signs a user in for HTTP calls' })
        .getByRole('button', { name: /^(Edit|Set up)$/ })
        .first()
      await click(apiCardEdit, 440)
      await wait(380)

      const loginEndpoint = page.locator('#api-login-endpoint')
      await click(loginEndpoint, 320)
      await loginEndpoint.fill('/v1/auth/login')
      const tokenPath = page.locator('#api-token-path')
      await click(tokenPath, 320)
      await tokenPath.fill('access_token')
      await wait(350)

      await click(page.locator('.auth-card').getByRole('button', { name: /^Save$/ }).first(), 420)
      await wait(650)

      // 4. Add User qa-admin with login fields & Test login.
      const addUserBtn = page.getByRole('button', { name: /\+ User/i }).first()
      await click(addUserBtn, 440)
      await wait(420)

      const dialog = page.locator('[role="dialog"]').first()
      await dialog.waitFor({ state: 'visible', timeout: 8_000 })

      await click(dialog.locator('#user-name'), 340)
      await page.keyboard.type('qa-admin', { delay: 30 })

      await click(dialog.locator('#user-tags'), 320)
      await page.keyboard.type('admin', { delay: 30 })

      const stagingUserCheck = dialog.locator('.radio-row').getByText('staging', { exact: true }).first()
      await click(stagingUserCheck, 340)
      await wait(220)

      const fieldRows = dialog.locator('.kv-row')
      if ((await fieldRows.count()) === 0) {
        await click(dialog.getByRole('button', { name: /\+ Field/i }).first(), 320)
        await wait(200)
      }
      await click(fieldRows.nth(0).locator('input[placeholder="field name"]'), 300)
      await page.keyboard.type('email', { delay: 28 })
      await click(fieldRows.nth(0).locator('input[placeholder="value"]'), 300)
      await page.keyboard.type('qa-admin@acme.example', { delay: 20 })

      await click(dialog.getByRole('button', { name: /\+ Field/i }).first(), 320)
      await wait(200)
      await click(fieldRows.nth(1).locator('input[placeholder="field name"]'), 300)
      await page.keyboard.type('password', { delay: 28 })
      await click(fieldRows.nth(1).locator('input[placeholder="value"]'), 300)
      await page.keyboard.type('demo-secret', { delay: 24 })
      await wait(280)

      const testLoginBtn = dialog.getByRole('button', { name: /Test login/i }).first()
      await click(testLoginBtn, 420)
      await wait(800)

      await click(dialog.getByRole('button', { name: /^Save$/ }).first(), 440)
      await wait(700)

      // 5. Configure Web browser login steps on the Web AuthCard.
      const webCardEdit = page
        .locator('.auth-card')
        .filter({ hasText: 'Web browser' })
        .getByRole('button', { name: /^(Edit|Set up)$/ })
        .first()
      await click(webCardEdit, 440)
      await wait(420)

      const addStepBtn = page.getByRole('button', { name: /\+ Step/i }).first()
      const stepRows = page.locator('.step-row')
      if ((await stepRows.count()) === 0) {
        await click(addStepBtn, 380)
        await wait(260)
      }
      const gotoInput = stepRows.nth(0).locator('input[placeholder*="URL or path"]').first()
      await click(gotoInput, 320)
      await page.keyboard.type('/login', { delay: 30 })

      await click(addStepBtn, 360)
      await wait(240)
      const step2Fill = stepRows.nth(1).getByRole('radio', { name: 'Fill', exact: true })
      await click(step2Fill, 340)
      await wait(220)
      await click(stepRows.nth(1).locator('input[placeholder*="Selector"]'), 320)
      await page.keyboard.type('#email', { delay: 28 })
      const pickFieldBtn = stepRows.nth(1).getByRole('button', { name: /Pick the user field/i }).first()
      if (await pickFieldBtn.isVisible()) {
        await click(pickFieldBtn, 340)
        await wait(240)
        await click(page.getByText('email', { exact: true }).last(), 320)
      }

      await click(addStepBtn, 360)
      await wait(240)
      const step3Click = stepRows.nth(2).getByRole('radio', { name: 'Click', exact: true })
      await click(step3Click, 340)
      await wait(220)
      await click(stepRows.nth(2).locator('input[placeholder*="Selector"]'), 320)
      await page.keyboard.type('button[type="submit"]', { delay: 22 })
      await wait(360)

      await click(page.locator('.auth-card').getByRole('button', { name: /^Save$/ }).first(), 440)
      await wait(750)

      // 6. Switch to Rester > Channels -> create manual HTTP channel -> Rotate -> Remove.
      const httpChannelsTab = page
        .locator('.kind-pane')
        .filter({ hasText: 'Resters' })
        .getByRole('radio', { name: 'Channels', exact: true })
        .first()
      await click(httpChannelsTab, 460)
      await wait(500)

      const newHttpChanBtn = page.getByRole('button', { name: /\+ New channel/i }).first()
      await click(newHttpChanBtn, 440)
      await wait(420)

      await click(page.locator('#new-http-channel-name'), 320)
      await page.keyboard.type('staging-api-check', { delay: 30 })

      const ttlInput = page.locator('#new-http-channel-ttl')
      await click(ttlInput, 300)
      await page.keyboard.press('Control+a')
      await page.keyboard.type('15', { delay: 40 })

      const getCheck = page.locator('.checkbox-grid').getByText('GET', { exact: true }).first()
      const postCheck = page.locator('.checkbox-grid').getByText('POST', { exact: true }).first()
      await click(getCheck, 320)
      await click(postCheck, 320)
      await wait(240)

      // Add an exclusion overriding POST on refunds.
      const addExclBtn = page.getByRole('button', { name: /\+ Exclusion/i }).first()
      await click(addExclBtn, 360)
      await wait(260)
      const exclRow = page.locator('.exclusion-row').first()
      const exclMethodBtn = exclRow.locator('button').first()
      await click(exclMethodBtn, 320)
      await wait(220)
      await click(page.getByText('POST', { exact: true }).last(), 320)
      await wait(200)
      await click(exclRow.locator('input[type="text"]'), 320)
      await page.keyboard.type('/v1/invoices/*/refund', { delay: 22 })
      await wait(320)

      await click(page.getByRole('button', { name: /^Create$/ }).first(), 440)
      await wait(850)

      // Rotate ch_4m9x -> ch_7r3q.
      const activeRow = page.locator('.channel-row').filter({ hasText: 'staging-api-check' }).first()
      const rotateBtn = activeRow.getByRole('button', { name: /^Rotate$/ }).first()
      await camera.focus(activeRow.locator('.channel-code').first(), { scale: 1.55, durationMs: 460 })
      await click(rotateBtn, 420)
      await wait(420)
      const confirmRotate = activeRow.locator('.inline-form').getByRole('button', { name: /^Rotate$/ }).first()
      await confirmRotate.waitFor({ state: 'visible', timeout: 6_000 })
      await click(confirmRotate, 420)
      camera.reset({ durationMs: 460 })
      await wait(950)

      // Remove old expired channel with two-click AppConfirmButton.
      const oldRow = page.locator('.channel-row').filter({ hasText: 'old-webhook-debug' }).first()
      const removeBtn = oldRow.locator('.channel-actions button').last()
      await click(removeBtn, 420)
      await wait(1250)
      await click(removeBtn, 420)
      await wait(1200)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
