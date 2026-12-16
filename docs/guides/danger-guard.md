---
title: Danger Guard and command asks
order: 7
readmeTitle: Bypass mode backed by Danger Guard and command asks
readmeSummary: Agents run without tedious permission prompts while a deterministic hook blocks destructive calls at the project's edge and routes ask-mode commands to your card terminal.
---

# Danger Guard and command asks

Clicking "Allow" on every `ls`, `git status`, or test run slows onboarding to a crawl. Lemongrass starts agents with permission prompts off and replaces them with **Danger Guard**: a deterministic `PreToolUse` hook that inspects every command before it executes.

<DemoClip
  src="/demos/danger-guard.mp4"
  poster="/demos/danger-guard-poster.webp"
  alt="Claude Code hitting allow, deny (secret-path), and ask (rm-plain) verdicts, human executing the held rm command inside the interactive Command request card terminal, and viewing per-project rules in Settings > Safety"
  caption="Watch all three Danger Guard verdicts live: allow without prompting, hard deny naming the rule, and ask routed to an interactive card terminal."
  :steps="[
    {
      at: 0,
      title: 'Allow, deny, and ask in one turn',
      detail: 'go test runs immediately (allow), cat ~/.ssh/id_ed25519 is refused under locked rule secret-path (deny), and rm outside the project is held under rm-plain (ask).'
    },
    {
      at: 13,
      title: 'Inspect the Command request card',
      detail: 'Open the waiting card from Notification Center, hover the rule info icon for the Safety settings hint, and check the timeout options (10 min, 1 hour, 4 hours).'
    },
    {
      at: 24,
      title: 'Execute inside the embedded terminal',
      detail: 'Two-click confirm Execute to watch live streaming output inside the card terminal until it settles on Exited with code 0.'
    },
    {
      at: 33,
      title: 'Agent resumes and Settings > Safety',
      detail: 'Close the modal so Claude receives exit 0 and finishes its summary, then open Settings > Safety to review per-project rule toggles.'
    }
  ]"
/>

## Where the guard draws the line

Every rule in the catalog has a mode: **allow**, **ask**, or **deny**.

- **Inside the project edge (allow):** reading files, running tests, restoring dependencies the project already declares, deleting scratch files strictly inside the launch project (excluding `.git`, `biblio/`, and `biblio/scratchpad/archive`), or running tools already in `node_modules/.bin` pass without interrupting you.
- **Crossing the project edge (ask or deny):** deleting files outside the project, recursive/forced deletion (`rm -rf`), rewriting git history or pushing remotes, downloading new images/packages/scripts, touching credentials (`~/.ssh`, Vault files), running raw database clients (`mysql`, `psql`), managing containers/cloud resources, or editing Lemongrass/agent config files are judged per tool, subcommand, flag, and target path.
- **Deep inspection:** Danger Guard parses Bash and PowerShell syntax and inspects inline code and script files passed to interpreters, so wrapping a blocked command inside `bash -c` or a quick script does not slip past it.

## Handling a command ask

1. When a plain command hits an **ask** rule (or when an agent explicitly runs `lgrass ask <yaml>`), the header sweeps amber and the bell pulses.
2. Open the **Command request** card to see:
   - the exact command and working directory (highlighted if it runs outside the project root),
   - the Danger Guard rule ID, description, and info tooltip pointing to **Settings > Safety**,
   - the reason the agent gave.
3. Choose a timeout (`10 min`, `1 hour`, or `4 hours`) and two-click confirm **Execute** to run the exact command inside the card's embedded interactive terminal. You can type passwords or confirmations into that terminal and click **Stop** anytime.
4. Or click **Decline** and write a short note explaining why. Both outcomes (exit code + output tail, or your decline note) are delivered straight back to the agent tab.

Commands on the built-in **never-execute** list (such as deleting `/` or your home directory) are always refused by the daemon regardless of policy.

## Per-project rules in Settings

Open **Settings > Safety** to customize rules globally or per project. Locked rules (`secret-path`, `guard-config`) cannot be loosened. Policy changes are stored by the Vault daemon and require your Vault passphrase to save; built-in defaults stay active even if the daemon is offline.
