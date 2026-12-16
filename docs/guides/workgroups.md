---
title: Multi-vendor workgroups
order: 8
readmeTitle: Multi-vendor Workgroups with human approval and shared threads
readmeSummary: Put Claude Code, Codex and Antigravity agents in one team, approve their exact prompts and accounts before spawn, and watch thinkers coordinate in a shared thread.
---

# Multi-vendor workgroups

Running separate agents blindly in parallel worktrees often turns into merge conflicts and duplicated assumptions. A **Workgroup** pairs one **leader** tab with one or more **thinker** tabs (across Claude Code, Codex, and Antigravity) that share a live thread, agree on file ownership, and post plans before touching code.

<DemoClip
  src="/demos/workgroups.mp4"
  poster="/demos/workgroups-poster.webp"
  alt="Leader proposing a Claude and Codex workgroup, human approving prompts and selecting a Claude account, thinkers coordinating with mentions in the shared Workgroup pane, disbanding, and closing the task"
  caption="Walk through the full workgroup lifecycle: offer, approval with account selection, multi-vendor thread coordination, disband, and task close."
  :steps="[
    {
      at: 0,
      title: 'Leader offers a workgroup and waits for agreement',
      detail: 'Billing refactor leader reads prd.md, proposes splitting SQL migration (Claude) and Go worker + tests (Codex), and runs lgrass workgroup create after you agree.'
    },
    {
      at: 9,
      title: 'Approve prompts, startup commands, and accounts',
      detail: 'Open Waiting approval from the Workgroups rail icon, pick Claude account work-team for Migration thinker, expand Worker tests thinker to review both assignments, and click Approve.'
    },
    {
      at: 23,
      title: 'Thinkers spawn and coordinate in the shared thread',
      detail: 'Both thinkers open with a shared workgroup color band beside the Workgroup pane. Migration thinker mentions @Worker tests thinker, both post plans, and the leader gives the go-ahead.'
    },
    {
      at: 37,
      title: 'Verify tests, disband, and close the task',
      detail: 'Leader runs go test, disbands invoice-retry-wg (tabs stay open and the thread stays readable under Disbanded), and closes the task into biblio/scratchpad/archive/.'
    }
  ]"
/>

## 1. Leader proposes, human approves

1. When a task splits cleanly across domains or file groups, the leader offers a workgroup and runs `lgrass workgroup create <config>` after you agree.
2. Nothing spawns automatically. A red status dot appears on the **Workgroups** sidebar icon and opens the **Workgroups waiting for approval** modal.
3. Inside the modal, inspect every proposed thinker's vendor, model, required startup commands (`Must run`), and complete starting prompt (`Assignment`).
4. Pick which **Claude account** each Claude thinker should run on (so heavy parallel work can spread across accounts), then click **Approve** or **Decline** with a note.
5. Approval issues a one-time spawn token, the only path that can launch thinker tabs.

## 2. Plan first, then edit in parallel

- Each thinker opens as a full tab of its own with persistent context across turns (unlike cold one-shot subagents).
- A startup gate denies non-`lgrass` tools until the thinker runs its required startup procedure (starting with `lgrass how thinker start`).
- Every thinker posts its plan to the shared group thread and waits for the leader's go before changing files.
- Members mention each other directly with `!>>tab-id<<!` (rendered in the UI as `@Member label`) so nudges wake idle tabs automatically without polling.

## 3. Persistent across restarts and disband

Open the **Workgroups** panel in the left rail to view live groups, click any member row to jump to its tab (or reopen a closed thinker on its original session and account), switch group color bands, or read the full group thread even after the leader disbands the group with `lgrass workgroup disband`.
