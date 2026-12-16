---
title: Attention signals
order: 6
readmeTitle: Clear attention signals and Notification Center
readmeSummary: Tell blocking decisions apart from routine agent updates at a glance with the header sweep, pulsing bell, and Notification Center.
---

# Attention signals

When you run several agents in parallel, you should not have to keep checking every terminal to see who is stuck. Lemongrass separates updates that can wait from decisions that block an agent.

<DemoClip
  src="/demos/attention-signals.mp4"
  poster="/demos/attention-signals-poster.webp"
  alt="Foreground OpenAI Codex tab undisturbed by a brief Antigravity turn-ended notice, then continuous amber sweep and pulsing bell for Claude's blocking database channel ask, triaged in Notification Center"
  caption="A brief sweep announces a completed background turn and settles on its own; a continuous amber sweep and pulsing bell mean an agent is blocked waiting for you."
  :steps="[
    {
      at: 0,
      title: 'Work undisturbed in foreground Codex',
      detail: 'OpenAI Codex runs billing retry tests in the foreground while Antigravity and Claude Code run in background tabs.'
    },
    {
      at: 6,
      title: 'Brief notice settles on its own',
      detail: 'Antigravity finishes a 4-minute turn, triggering a brief header sweep and gray badge 1 with no bell ripple. The header calms again while Codex keeps running race tests.'
    },
    {
      at: 13,
      title: 'Blocking decision starts continuous sweep',
      detail: 'Claude files lgrass ask db, starting the continuous amber header sweep, rippling bell rings, and amber badge 2.'
    },
    {
      at: 16,
      title: 'Triage in Notification Center',
      detail: 'Open the pulsing bell to see Waiting for you pinned at the top above Activity.'
    },
    {
      at: 21,
      title: 'Approve, clear signals, and check Activity',
      detail: 'Pick billing-staging so table chips validate green, click Approve to stop the sweep immediately, confirm the granted decision moved into Activity, and click Mark all read.'
    }
  ]"
/>

## Two visual tiers

| Signal | What it looks like | What it means |
|---|---|---|
| **Brief notice** | Two gentle sweeps across the header bar plus a gray unread badge on the bell | Non-blocking event: an agent finished a long turn (`3+` minutes), a merge conflict round was submitted, a task reminder fired, or an app update is ready. |
| **Blocking decision** | Continuous amber sweep across the header bar, rippling amber bell, and amber badge | An agent is paused waiting on you for a database/API channel (`lgrass ask`), a guarded command run, or a workgroup approval. Unread Mailbox mail also sweeps continuously until opened. |

## Operating Notification Center

1. Click the **bell icon** in the top-right corner to open Notification Center.
2. **Waiting for you** sits pinned at the top with every open decision, naming the agent vendor, the highlighted tab title, and the project.
3. Click any waiting row to open its decision dialog directly over whatever view you are looking at (even from another project or tab).
4. Below the waiting section, **Activity** lists past answers, completed turns, and app events. Clicking an agent event jumps straight to that tab, and **Mark all read** clears the gray unread badge.

## Privacy and model-written text

Tab titles and workgroup names are written by models, so Lemongrass highlights them inside the app rather than sending them into OS desktop popups. Desktop notifications only announce that a decision is waiting.
