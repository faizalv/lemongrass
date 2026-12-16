---
title: Git panel and conflict resolution
order: 9
readmeTitle: Agent-aware Git panel and model-assisted conflict resolver
readmeSummary: Hand merge or rebase conflicts to an agent tab with block-by-block Decisions review, or settle conflicts manually in the three-pane resolver, review diffs, and commit cleanly.
---

# Git panel and conflict resolution

Lemongrass ships a full Git panel beside your agent terminals so you can review what agents changed, commit selectively, manage branches and stashes, and settle merge or rebase conflicts either **with an agent tab in Decisions mode** or **manually in the three-pane resolver**.

## 1. Resolve conflicts with a model (core flow)

Instead of manually stitching complex merge markers across files, hand the conflict to an open Claude Code or Codex tab. Lemongrass opens **Decisions** mode where the agent proposes block-by-block resolutions, asks clarifying questions when intent is ambiguous, and waits for your single batch send.

<DemoClip
  src="/demos/git-conflict-model.mp4"
  poster="/demos/git-conflict-model-poster.webp"
  alt="Handing a two-file merge conflict to Claude Code with Resolve with agent, reviewing proposals and answering a clarifying question in Decisions view, batch sending with Send to agent (2), staging, and continuing the merge"
  caption="Hand the conflict to an agent tab, accept clear proposals, answer clarifying questions inline, batch-send your verdicts, and stage cleanly."
  :steps="[
    {
      at: 0,
      title: 'Hand the conflict to an agent tab',
      detail: 'From the Git panel showing 2 conflicted files, click Resolve with agent and two-click confirm handing the merge conflict to Fix invoice retry.'
    },
    {
      at: 7,
      title: 'Review Round 1 proposals and questions',
      detail: 'In Decisions view, inspect backoff.go (side-by-side branches, green Result, and reasoning), click Accept, and advance to the retry.go question.'
    },
    {
      at: 13,
      title: 'Answer inline and batch send',
      detail: 'Pick Return nil (idempotent no-op) and click Send to agent (2). backoff.go stages right away while retry.go returns to With the agent.'
    },
    {
      at: 21,
      title: 'Accept Round 2, Stage, and Continue',
      detail: 'Review the updated retry.go resolution, click Accept, click Stage so conflicts drop to 0, and click Continue in the Git panel.'
    }
  ]"
/>

## 2. Manual three-pane resolver, diff review, and commit

When you prefer to pick sides by hand (or override a single block), open the three-pane manual resolver (`leftRef`, editable `Result` in the middle, `rightRef`), settle each conflict block, review your final diffs, and commit directly from the Git panel.

<DemoClip
  src="/demos/git-conflict-manual.mp4"
  poster="/demos/git-conflict-manual-poster.webp"
  alt="Opening Resolve manually from the Git panel caret, taking and rejecting sides across two conflict blocks in the three-pane resolver, clicking Apply and Continue, inspecting retry.go diff, and committing"
  caption="Switch to manual three-pane resolution anytime, take or reject each side per block, apply and continue the merge, inspect diffs, and commit."
  :steps="[
    {
      at: 0,
      title: 'Open manual three-pane resolver',
      detail: 'Click the Other ways to resolve caret beside Resolve with agent and select Resolve manually.'
    },
    {
      at: 6,
      title: 'Decide both sides of each conflict block',
      detail: 'Take feat/invoice-retry (<<) and reject main (X) on Block 1 (2 open -> 1 open), then take main (>>) and reject feat/invoice-retry (X) on Block 2 so Apply activates.'
    },
    {
      at: 14,
      title: 'Apply and Continue merge',
      detail: 'Click Apply to save and stage backoff.go (No conflicts left in this project), then click Continue in the Git panel.'
    },
    {
      at: 18,
      title: 'Review side-by-side diff and Commit',
      detail: 'Open retry.go to review its +4 -1 diff, type a commit message, and click Commit to return to a clean working tree (main ↑1).'
    }
  ]"
/>

## How Git safety works in Lemongrass

- **Humans own git history:** Agents are blocked by default from running `git add`, `git commit`, or `git push` behind your back unless you approve a command ask or explicitly instruct them.
- **Decisions and Manual stay in sync:** You can switch between **Decisions** and **Manual** at any point using the segmented control at the top of the conflict tab without losing your middle edits or queued verdicts.
- **One batch send:** Accepting, rejecting, answering questions, or leaving line comments queues drafts locally until you press **Send to agent (n)** or **Stage**, waking the agent once instead of interrupting it mid-turn.
