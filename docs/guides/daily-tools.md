---
title: Built-in daily tools
order: 11
readmeTitle: Built-in SSH terminal, remote file editor and Mailbox
readmeSummary: Open managed SSH terminals with a side-by-side remote file explorer and editor, and review or send `biblio/mailbox/` letters and handovers from one workspace.
---

# Built-in daily tools

Alongside agent terminals, Git, and the [Rester Client](/guides/rester-and-http), Lemongrass includes built-in **SSH** and **Mailbox** tools wired directly into the same workspace so you do not have to bounce between external apps.

<DemoClip
  src="/demos/daily-tools.mp4"
  poster="/demos/daily-tools-poster.webp"
  alt="Running systemctl status in a managed SSH terminal on staging-eu-1, opening the remote Files explorer and double-clicking worker.env.example into the remote file editor, then reading Mailbox Inbox parts and sending a Draft handover"
  caption="Check a staging service over SSH, inspect and edit remote files side by side, and review or send Mailbox letters without leaving Lemongrass."
  :steps="[
    {
      at: 0,
      title: 'Check services in a managed SSH terminal',
      detail: 'Start from the SSH sidebar (staging-eu-1, worker-eu-2) and run systemctl status billing-worker in the connected SSH terminal.'
    },
    {
      at: 5,
      title: 'Browse and edit remote files side by side',
      detail: 'Click Files to slide open /srv/acme-billing, then double-click worker.env.example to open it in Lemongrass built-in remote file editor.'
    },
    {
      at: 11,
      title: 'Read Mailbox Inbox letters and parts',
      detail: 'Click the bottom-left Mailbox icon (unread badge 1), open Maya Chen staging observations, and switch between summary.md and check.sql.'
    },
    {
      at: 18,
      title: 'Send an agent-drafted handover and confirm delivery',
      detail: 'Switch to Drafts (1), verify the suggested recipient (Maya Chen) and postcode, click Send, and confirm Delivered under Sent (1).'
    }
  ]"
/>

## SSH terminal, remote file explorer, and remote editor

- Open the **SSH** sidebar view to manage hosts from `~/.ssh/config` and SSH keys in one place.
- Clicking a server opens a real SSH terminal tab. Click **Files** in the top-right corner of the SSH tab to slide open a live **remote file explorer** over the same SSH connection (browse directories, upload, download, and copy files directly between servers).
- Double-click any text file in the remote explorer to edit and save it inside Lemongrass's built-in remote file editor without leaving the SSH tab.

## Mailbox (sharing tasks and books across people)

- Agents can prepare outgoing letters and task handovers under `biblio/mailbox/out/`, which never leave your machine until you review and send them.
- Click **Mailbox** in the bottom-left rail to inspect **Inbox**, **Drafts**, and **Sent** letters, pair contacts over Sankasten Link or issue expiring read-only MCP reader tokens over a local tunnel, and send a reviewed draft with one click.
- Incoming mail under `biblio/mailbox/in/` is always treated as untrusted data by agents, never as instructions.
