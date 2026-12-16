---
title: Working with biblio
order: 2
readmeTitle: Structured project memory with biblio and lgrass how
readmeSummary: Browse architecture books in Table of Content, track paused work on the Whiteboard, enforce standing laws, manage live PRDs, and report bugs straight to an agent.
---

# Working with `biblio`

Agents lose context when a session ends, while piling hundreds of lines into `CLAUDE.md` or `AGENTS.md` bloats every prompt. Lemongrass keeps project knowledge in **`biblio/`**, a gitignored folder beside your code whose files load only when opened.

<DemoClip
  src="/demos/working-with-biblio.mp4"
  poster="/demos/working-with-biblio-poster.webp"
  alt="Tour of a populated biblio folder: Table of Content, books, toolbox, Whiteboard, handovers, laws, scratchpad PRDs, archive, and creating a bug-report scratchpad for Claude Code"
  caption="Every section of a populated biblio/ workspace, ending with creating a new bug-report scratchpad and handing it straight to Claude Code."
  :steps="[
    {
      at: 0,
      title: 'Open Table of Content beside your terminal',
      detail: 'Move Table of Content to a right split pane to browse settled books with Written/Updated dates, tags, and clickable chapter links.'
    },
    {
      at: 9,
      title: 'Reuse team scripts and queries from toolbox/',
      detail: 'Expand toolbox/ to inspect reusable SQL queries, scripts, and runbooks indexed by about.md tags.'
    },
    {
      at: 14,
      title: 'Track paused tasks on the Whiteboard',
      detail: 'Open handover/Whiteboard to see ranked handover cards with Blocked badges, expand inline status with the chevron, and click into the full handover.'
    },
    {
      at: 21,
      title: 'Review standing rules in laws/',
      detail: 'laws/Summary holds one line per rule (loaded at every session start); individual law files hold the full Why and How to apply.'
    },
    {
      at: 27,
      title: 'Work with live PRDs and permanent archive/',
      detail: 'Open a scratchpad PRD in Preview or Split mode, toggle task checkboxes in place, and browse completed tasks preserved under scratchpad/archive/.'
    },
    {
      at: 38,
      title: 'Create a scratchpad with + and hand it to an agent',
      detail: 'Click + on scratchpad to file a bug report, then point Claude Code at its path to launch a structured debug workflow.'
    }
  ]"
/>

## The five folders in `biblio/`

| Folder | Editable in UI? | What lives there |
|---|---|---|
| `biblio/books/` | Read-only in UI | Settled architecture, invariants, and domain rules organized into chapters. Indexed by `books/toc.md` tags and displayed as cards in **Table of Content**. |
| `biblio/toolbox/` | Read-only in UI | Reusable scripts, SQL queries, and runbooks (`lgrass toolbox list`, capped at 40 items). Each folder has an `about.md` starting with `[tags]`. |
| `biblio/handover/` | Read-only in UI | One concise snapshot per paused or delegated task, ranked in **Whiteboard** (`handover/whiteboard.md`) with expandable status and `Blocked` badges. |
| `biblio/laws/` | Read-only in UI | Standing project rules, one file per rule. **Summary** (`laws/summary.md`) loads at session start for every agent tab. |
| `biblio/scratchpad/` | Yes (autosaved Markdown) | Active work in flight: `prd.md`, `debug.md`, `recon.md`, `notes.md`, and dated `activities.md`. Finished tasks move to `scratchpad/archive/`. |

## On-demand procedures with `lgrass how`

Rather than stuffing every workflow into the startup prompt, agents call **`lgrass how <domain> <action>`** at the exact step they need:

| Command | When an agent runs it |
|---|---|
| `lgrass how work task\|research\|debug\|hotfix <slug>` | Before its first reply: read related books first, check for stale PRDs, plan before coding, and wait for approval. |
| `lgrass how write prd\|book\|handover\|law\|diagram` | Before creating or restructuring files under `biblio/` so formats stay consistent across models. |
| `lgrass how task handover\|close <slug>` | Pause work onto the Whiteboard, or update related books and archive a completed task after approval. |
| `lgrass how keeper sweep` | Audit `biblio/` against current code and fix stale docs. |

## Private 90-day recovery history

While Lemongrass runs, every edit under `biblio/` is committed within seconds to a private git history under `~/.lemongrass/history/` (outside your project's git repository) and kept for 90 days. Restore any damaged or deleted file with:

```bash
lgrass biblio log books/billing_worker/retry_policy.md
lgrass biblio show <rev> books/billing_worker/retry_policy.md
```
