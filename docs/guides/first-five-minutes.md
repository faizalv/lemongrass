---
title: First 5 minutes
order: 1
readmeTitle: End-to-end onboarding from fresh install to first commit
readmeSummary: Add and trust a repo, initialize biblio, let a recon tab spawn project books live, hand a task to a fresh tab with instant context, review evidence, and commit.
---

# First 5 minutes

This walkthrough takes a brand-new Lemongrass install from zero projects to a shipped, verified commit. Watch the clip straight through, or click any step below the player to jump directly to that moment.

<DemoClip
  src="/demos/first-five-minutes.mp4"
  poster="/demos/first-five-minutes-poster.webp"
  alt="Fresh install onboarding: add and trust a project, initialize biblio, spawn books during recon, run a cold task session with split-pane PRD and evidence review, and commit in Git"
  caption="Click any step to seek the walkthrough, or click the video to expand fullscreen."
  :steps="[
    {
      at: 0,
      title: 'Add and trust your repository',
      detail: 'Pick a local folder from the startup screen and confirm trust so agent hooks, orientation, and 90-day biblio history activate.'
    },
    {
      at: 5,
      title: 'Initialize biblio/ beside the code',
      detail: 'Click Set up biblio to create books/, toolbox/, handover/, laws/, and scratchpad/. Table of Content starts empty.'
    },
    {
      at: 11,
      title: 'Run a recon tab and watch books spawn live',
      detail: 'Launch Claude Code beside Table of Content. The agent runs lgrass how work research, writes recon notes, and creates two books that appear live in Table of Content.'
    },
    {
      at: 31,
      title: 'Start a cold task session with instant context',
      detail: 'Close the recon tab and launch a fresh tab. It reads books/toc.md and retry_policy.md right away (no repo rescan) and writes a structured PRD.'
    },
    {
      at: 42,
      title: 'Split the PRD beside the terminal and say go ahead',
      detail: 'Right-click the PRD tab to move it to the right pane, review the plan, and reply go ahead. The agent edits code, runs tests, and ticks checkboxes live.'
    },
    {
      at: 52,
      title: 'Review evidence in Gallery and close the task',
      detail: 'Open the captured evidence image in the built-in Gallery viewer, reply approved, and let lgrass how task close update the book and archive the scratchpad.'
    },
    {
      at: 62,
      title: 'Inspect the diff and commit from the Git panel',
      detail: 'Open the bottom-left Git rail, review the side-by-side diff, write a commit message, and commit cleanly without leaving the window.'
    }
  ]"
/>

## Try it on your own repository

1. **Add and trust your repo:** Click **Add project** (or use the project switcher in the top-left header) and confirm **Trust**. Each project gets its own accent hue and monogram.
2. **Initialize `biblio/`:** Click **Set up biblio** in the left **Biblio** panel (or run `lgrass biblio init`). `biblio/` is automatically added to `.gitignore`.
3. **Seed your first books:** Click **`+`** in any pane header to launch **Claude Code**, **Codex**, or **Antigravity**, and ask it to recon one core area of your codebase and write a book under `biblio/books/`.
4. **Work side by side:** Right-click any open document tab and choose **Move to new pane > Right** to keep your `prd.md` or `Table of Content` visible beside your terminal while the agent works.
5. **Jump anywhere fast:** Press `Shift` twice (`Shift Shift`) to open **Search Everywhere** across tracked source files and `biblio/` notes (`Enter` opens here, `Shift+Enter` opens in a split).

## What happens under the hood

- **Real terminals, structured hooks:** Every agent tab runs the unmodified vendor CLI inside `xterm.js` over `node-pty`. Status indicators, notifications, and safety checks come from vendor hook events, never from scraping terminal text.
- **Prompt cache stays hot:** Tabs in the same project share a compact startup orientation plus `biblio/laws/summary.md`. Detailed procedures live inside `lgrass how <domain> <action>` and load only when needed.
- **Per-tab accounts:** If you configure extra Claude or Codex accounts in **Settings > Accounts**, pick which account a tab uses in the **New shell** modal; resumed tabs stay pinned to the account they started with.
