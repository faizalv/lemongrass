// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { pathToFileURL } from 'node:url'
import { runScenario } from '../runner.mjs'
import { createTui } from '../tui.mjs'
import {
  ACME_PROJECT,
  ACME_WEB_PROJECT,
  DOCS_DEMOS_DIR,
  baseBiblioFiles,
  baseBiblioTree,
  switchPrdToPreview
} from './common.mjs'

const AGY_TAB = 'tab-agy-sibling'

export async function run(outDir = DOCS_DEMOS_DIR) {
  const nowSec = Math.floor(Date.now() / 1000)
  const fixture = {
    uiState: {
      lastProjectId: ACME_PROJECT.id,
      sidebarView: 'biblio',
      sidebarPane: 'files',
      sidebarPanel: 'none',
      sidebarFoldHeight: 540
    },
    projects: [
      { ...ACME_PROJECT, hue: 'amber' },
      { ...ACME_WEB_PROJECT, hue: 'violet' }
    ],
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
              activeTabId: AGY_TAB,
              tabs: [
                {
                  id: AGY_TAB,
                  kind: 'shell',
                  label: 'Antigravity',
                  command: 'agy',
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
    tabTitles: { [AGY_TAB]: 'Billing + Web invoice status' },
    tabOwners: {
      [ACME_PROJECT.id]: { [AGY_TAB]: 'invoice-retry' },
      [ACME_PROJECT.path]: { [AGY_TAB]: 'invoice-retry' }
    },
    usageContexts: {
      tabs: {
        [AGY_TAB]: {
          used: 24_000,
          limit: 200_000,
          seen_at: nowSec - 15
        }
      },
      turns: {}
    },
    biblioTrees: {
      [ACME_PROJECT.path]: baseBiblioTree(),
      [ACME_WEB_PROJECT.path]: {
        toc: { name: 'toc.md', path: 'books/toc.md', type: 'file' },
        children: [
          {
            name: 'books',
            path: 'books',
            type: 'dir',
            children: [
              {
                name: 'checkout_ui',
                path: 'books/checkout_ui',
                type: 'dir',
                children: [
                  {
                    name: 'invoice_banner.md',
                    path: 'books/checkout_ui/invoice_banner.md',
                    type: 'file'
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
            children: [{ name: 'whiteboard.md', path: 'handover/whiteboard.md', type: 'file' }]
          },
          {
            name: 'laws',
            path: 'laws',
            type: 'dir',
            children: [{ name: 'summary.md', path: 'laws/summary.md', type: 'file' }]
          },
          { name: 'scratchpad', path: 'scratchpad', type: 'dir', children: [] }
        ]
      }
    },
    biblioFiles: {
      [ACME_PROJECT.path]: baseBiblioFiles(false),
      [ACME_WEB_PROJECT.path]: {
        'books/toc.md': 'checkout_ui [ui,invoices,banner,retry]\n',
        'books/checkout_ui/invoice_banner.md': [
          '# Invoice status banner',
          '',
          'Displays the `retry_state` returned by `acme-billing` on the customer billing page.',
          '',
          '## Copy rules',
          '',
          '- Show "Retrying automatically" while `retry_state === "scheduled"`.'
        ].join('\n'),
        'handover/whiteboard.md': '',
        'laws/summary.md': '- Match billing copy tokens from `checkout_ui/invoice_banner.md`.\n'
      }
    }
  }

  return runScenario({
    name: 'sibling-projects',
    fixture,
    outDir,
    async run({ page, camera, wait, markStart, click }) {
      await page.waitForSelector('.xterm-screen', { timeout: 15_000 })
      await page.waitForFunction((id) => window.__demo.hasPty(id), AGY_TAB, { timeout: 10_000 })
      await wait(450)
      await switchPrdToPreview(page, wait)

      await page.locator('.xterm-screen').first().click()
      await wait(200)
      const agyTui = createTui({
        page,
        tabId: AGY_TAB,
        vendor: 'antigravity',
        email: 'dev@acme.example',
        model: 'Gemini 4 Neon (High)',
        cwd: ACME_PROJECT.path
      })
      await agyTui.boot()
      await wait(350)

      await markStart()
      await wait(700)

      // 1. Zoom into top-left Project Switcher -> hover acme-web -> actions menu -> 2-click confirm Link to acme-billing.
      const switcherBtn = page.locator('.project-switcher .trigger').first()
      await camera.focus(switcherBtn, { scale: 1.8, durationMs: 540 })
      await click(switcherBtn, 520)
      await wait(650)

      const webRowItem = page
        .locator('.project-list .project-row')
        .filter({ hasText: /acme-web/i })
        .first()
      await webRowItem.hover()
      await wait(280)

      const actionsBtn = page.locator(`[data-actions-for="${ACME_WEB_PROJECT.id}"]`).first()
      await click(actionsBtn, 440)
      await wait(450)

      // AppConfirmButton inside the actions menu changes label on click 1; target by role="menuitem" position.
      const linkMenuItem = page.locator('[role="menu"] [role="menuitem"]').first()
      await linkMenuItem.waitFor({ state: 'visible', timeout: 8_000 })
      await click(linkMenuItem, 440)
      await wait(1250)
      await click(linkMenuItem, 300)
      camera.reset({ durationMs: 540 })

      // 2. LinkDialog opens showing tab heat ("Active recently" in jade) -> click Link.
      const confirmLink = page
        .locator('[role="dialog"]')
        .getByRole('button', { name: /^Link/ })
        .last()
      await confirmLink.waitFor({ state: 'visible', timeout: 10_000 })
      await wait(1400)
      await click(confirmLink, 480)
      await wait(750)

      // 3. Inside the SAME Antigravity CLI tab, human asks to update acme-web -> agent runs `lgrass project switch acme-web`.
      await agyTui.typeAndSubmit(
        'Update the checkout banner in acme-web to match the new retry_state copy.',
        { charMs: 22, pauseBeforeEnterMs: 240 }
      )
      await agyTui.think('Switching project…', 280)

      await agyTui.toolCall(
        'Bash',
        'lgrass project switch acme-web',
        [
          { text: 'Working project: acme-web (/workspace/acme-web)', tone: 'green' },
          { text: 'Prompt cache preserved · loaded acme-web laws and biblio status', tone: 'muted' }
        ],
        { runMs: 360 }
      )

      await page.evaluate(
        ({ tabId, webId }) => {
          window.__demo.setWorkingProject(tabId, webId)
        },
        { tabId: AGY_TAB, webId: ACME_WEB_PROJECT.id }
      )

      await agyTui.toolCall(
        'Read',
        '../acme-web/biblio/books/checkout_ui/invoice_banner.md',
        ['Read copy rules: show "Retrying automatically" while retry_state === "scheduled"'],
        { runMs: 260 }
      )
      await agyTui.toolCall(
        'Edit',
        '../acme-web/src/components/InvoiceBanner.vue',
        [{ text: 'Updated banner copy for retry_state === "scheduled"', tone: 'green' }],
        { runMs: 280 }
      )
      await agyTui.reply(
        'Switched working project to `acme-web` in place (prompt cache preserved) and updated `InvoiceBanner.vue` to match `checkout_ui/invoice_banner.md`.',
        { pauseAfterMs: 1100 }
      )

      // 4. Open Project Switcher -> pick sibling `acme-web` -> header shifts amber -> violet & sidebar switches to acme-web's biblio while open tabs stay untouched!
      await camera.focus(switcherBtn, { scale: 1.8, durationMs: 520 })
      if ((await switcherBtn.getAttribute('aria-expanded')) !== 'true') {
        await click(switcherBtn, 500)
        await wait(750)
      }
      const webRowBtn = page
        .locator('.project-list .project-row')
        .filter({ hasText: /acme-web/i })
        .locator('button')
        .first()
      await click(webRowBtn, 480)
      camera.reset({ durationMs: 540 })
      await wait(750)

      // Expand `books` in acme-web's biblio sidebar so viewer clearly sees `checkout_ui` while the Antigravity tab stays right there!
      const booksDir = page.locator('.sidebar').getByText('books', { exact: true }).first()
      if (await booksDir.isVisible()) {
        await click(booksDir, 440)
      }
      await wait(1600)
    }
  })
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const res = await run()
  console.log(JSON.stringify(res, null, 2))
  if (res.consoleErrors.length > 0 || res.pageErrors.length > 0) process.exitCode = 1
}
