# Lemongrass

Lemongrass runs coding agents in real terminals and gives them what a raw terminal does not: credentials they can use but never see, teammates they can message, a safety guard that holds with permission prompts off, and project rules that arrive at the start of every session.

It is an Electron app plus `lgrass`, a Go CLI that the agents call themselves. Claude Code, Codex and Antigravity are supported, and a pane can also open a plain shell. Lemongrass is licensed under the Mozilla Public License 2.0, see [LICENSE](LICENSE). Copyright belongs to The Lemongrass Authors, see [AUTHORS](AUTHORS).

![The Lemongrass app with a live biblio PRD, Claude Code terminal, Git panel, SSH terminal with remote file browser, and Rester client](docs/images/overview.webp)

## What it does

Each line links to its hands-on guide on [lemongrass.sankasten.com](https://lemongrass.sankasten.com).

<!-- guides:start -->
- **[End-to-end onboarding from fresh install to first commit.](https://lemongrass.sankasten.com/guides/first-five-minutes)** Add and trust a repo, initialize biblio, let a recon tab spawn project books live, hand a task to a fresh tab with instant context, review evidence, and commit.
- **[How Lemongrass works under the hood.](https://lemongrass.sankasten.com/guides/architecture)** Three diagrams of the machinery behind your tabs. The app, the agents, lgrassd and its vault daemon, lgrassconf, what is protected by default, and how a session's prompt, hooks and gate reach the app.
- **[Structured project memory with biblio and lgrass how.](https://lemongrass.sankasten.com/guides/working-with-biblio)** Browse architecture books in Table of Content, track paused work on the Whiteboard, enforce standing laws, manage live PRDs, and report bugs straight to an agent.
- **[Encrypted credential Vault with scoped channels.](https://lemongrass.sankasten.com/guides/vault)** Keep database passwords, API logins, and approval history encrypted in lgrassd, unlock on demand, inspect active channels, and lock back down in one click.
- **[Scoped database access with zero credentials in agent context.](https://lemongrass.sankasten.com/guides/database-channels)** Save database credentials behind optional SSH tunnels, open table- and operation-scoped channels manually or via lgrass ask db, and rotate or remove access anytime.
- **[Authenticated API and browser channels plus built-in Rester Client.](https://lemongrass.sankasten.com/guides/rester-and-http)** Define backend login flows and named users once in Vault, issue method- and path-scoped HTTP channels, and test endpoints directly in Rester Client.
- **[Clear attention signals and Notification Center.](https://lemongrass.sankasten.com/guides/attention-signals)** Tell blocking decisions apart from routine agent updates at a glance with the header sweep, pulsing bell, and Notification Center.
- **[Bypass mode backed by Danger Guard and command asks.](https://lemongrass.sankasten.com/guides/danger-guard)** Agents run without tedious permission prompts while a deterministic hook blocks destructive calls at the project's edge and routes ask-mode commands to your card terminal.
- **[Multi-vendor Workgroups with human approval and shared threads.](https://lemongrass.sankasten.com/guides/workgroups)** Put Claude Code, Codex and Antigravity agents in one team, approve their exact prompts and accounts before spawn, and watch thinkers coordinate in a shared thread.
- **[Agent-aware Git panel and model-assisted conflict resolver.](https://lemongrass.sankasten.com/guides/git-and-conflicts)** Hand merge or rebase conflicts to an agent tab with block-by-block Decisions review, or settle conflicts manually in the three-pane resolver, review diffs, and commit cleanly.
- **[Linked sibling projects with shared workspace and preserved prompt cache.](https://lemongrass.sankasten.com/guides/sibling-projects)** Link related repositories under one anchor project so agents switch working repos with `lgrass project switch` without dropping tabs or busting prompt cache.
- **[Built-in SSH terminal, remote file editor and Mailbox.](https://lemongrass.sankasten.com/guides/daily-tools)** Open managed SSH terminals with a side-by-side remote file explorer and editor, and review or send `biblio/mailbox/` letters and handovers from one workspace.
<!-- guides:end -->

## Status

Linux is the primary platform. macOS (arm64 and x64) and Windows x64 are released, but the apps are not notarized or code signed. Claude Code, Codex and Antigravity tabs all receive orientation, hooks, `lgrass ask`, and Vault channels. What is planned next is on the [roadmap](https://lemongrass.sankasten.com/roadmap).

## Install

- **Fedora and other rpm distributions:** add the official DNF repository (`sudo dnf config-manager addrepo --from-repofile=https://pkg.lemongrass.sankasten.com/rpm/lemongrass.repo`) and run `sudo dnf install lemongrass`. DNF 4 and direct rpm steps are on the [install page](https://lemongrass.sankasten.com/install#linux).
- **macOS:** run `curl -fsSL https://raw.githubusercontent.com/faizalv/lemongrass/main/scripts/install-mac.sh | bash` in Terminal. It installs the dmg for your chip and opens the app with no warning. To install the dmg by hand, follow the steps under [macOS](https://lemongrass.sankasten.com/install#macos).
- **Windows 10 or 11 (x64):** download `lemongrass-<version>-setup.exe` from the [latest release](https://github.com/faizalv/lemongrass/releases) and run it. It is not code signed, so Windows asks once: click More info, then Run anyway.

The app updates itself from Settings, Updates. Verifying a download, release candidates and uninstalling are in the [install page](https://lemongrass.sankasten.com/install).

## Build and develop

```
make build-linux   # the Go binaries and the Linux packages
make install       # builds and installs lgrass, lgrassd and lgrassconf
make dev           # builds the UI once and launches it
```

How the code is laid out, the build targets for each platform and the dev loop are in the [development docs](https://lemongrass.sankasten.com/development/architecture).

## Contributing

Pull requests target `main` and need the `license-check` job to pass. Run `make license` to stamp the license header on new files. A first pull request from a fork waits for a maintainer's approval before its checks run.

Anyone whose change is merged is welcome to add their name and email to [AUTHORS](AUTHORS) in the same pull request.

The design notes behind Lemongrass are kept outside the repository. If you need background on a part of the code before changing it, email one of the people in [AUTHORS](AUTHORS).
