---
title: How Lemongrass works
order: 1.5
readmeTitle: How Lemongrass works under the hood
readmeSummary: Three diagrams of the machinery behind your tabs. The app, the agents, lgrassd and its vault daemon, lgrassconf, what is protected by default, and how a session's prompt, hooks and gate reach the app.
---

# How Lemongrass works

You have run your first task. This page shows what was running underneath it: which programs Lemongrass starts, what each one owns, and how a single agent session travels through them. You do not need any of this to use Lemongrass, but it explains why an agent knows your project from its first message, and why some calls are refused no matter what.

## The machinery

Lemongrass is a desktop app plus three small programs. Each agent tab is a terminal running Claude Code, Codex or Antigravity, unmodified. Everything Lemongrass adds reaches the agent through the doors its vendor documents: a system prompt file, hooks, and a command line tool on `PATH`.

<ArchMachinery />

Colours show how long each part lives: amber while the app runs, violet for each tab, indigo always on. Rose is what the gate refuses every call into.

- **The app** spawns every tab, starts the daemons on launch and stops the ones it started when its last window closes. It is also where you answer what only you can decide.
- **lgrass** is the one command the agents call, and with the hook events it is how they reach lgrassd: threads with other tabs, `lgrass db` and `lgrass rester` through a channel, `lgrass ask`, and `lgrass how` for procedures.
- **lgrassd** holds what only the app and the hooks call. It lives in `~/.lemongrass/bin`, which is off `PATH` and inside the protected zone, so an agent cannot run it by name or by path. Its daemons talk over owner-only local sockets, or named pipes on Windows, never a network port.
- **The vault daemon** is its own trust boundary. It keeps credentials sealed behind your passcode, and database and HTTP calls run inside the daemons, so an agent only ever holds a short channel id. It also holds the asks waiting for you and the guard policy for every project.
- **lgrassconf** runs from login as a user service, a systemd unit on Linux, a LaunchAgent on macOS and a logon task on Windows. It is the only writer of the agents' hook registration and orientation files, and puts them back if anything changes them.

### Protected by default

Some rules protect Lemongrass itself, so no project policy can switch them off:

- **Lemongrass's own home**, `~/.lemongrass`: the vault store, the guard policy and the `lgrassd` binary.
- **Credentials**: `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.kube`, `~/.netrc` and the OS keyring.
- **What keeps the guard in place**: every agent's settings and hook files, the `lgrass` binaries and the lgrassconf service.
- **History**: nothing inside `.git` or `biblio/scratchpad/archive` can be deleted, and neither can your home folder or the root.
- **Commands it cannot check**: a command that does not parse, a command name built at runtime, `cmd`, and PowerShell constructs the guard does not model are refused rather than guessed.

Below those locked rules each project has its own switchable rules, set to deny or ask in **Settings, Safety**. A call that reaches more than one project is judged under each project's rules, and the strictest verdict wins.

## A session's life

This is what happens from the moment you open a tab. The orientation is Lemongrass's standing instructions for every agent. Your project's laws ride with it in the system prompt, so every tab of the project reads them from the prompt cache instead of paying for them again.

```mermaid
sequenceDiagram
  actor You
  participant App as Lemongrass app
  participant Tab as Agent tab
  participant Hook as Hook engine
  participant Vault as Vault daemon

  You->>App: Open a tab
  App->>Tab: Start the agent with orientation and laws in its system prompt
  Note over App,Tab: Antigravity has no prompt file, so it gets both from the SessionStart hook
  Tab->>Hook: SessionStart
  Hook-->>Tab: Pending notifications and the project start line
  You->>Tab: Your prompt
  loop Every tool call
    Tab->>Hook: PreToolUse
    Hook->>Vault: Policy for every project the call reaches
    Hook-->>Tab: Allow, deny, or hold for you
    Tab->>Hook: PostToolUse
    Hook-->>Tab: Short notes and project tips
  end
  Hook->>Vault: A held command becomes an ask
  Vault-->>App: Ask waiting
  App->>You: Notification and decision card
  You->>App: Run it or decline
  App-->>Tab: Typed nudge with the answer or a thread message
  Tab->>Hook: Stop
```

- **Orientation and laws** are composed by lgrassconf for each vendor and passed to Claude Code as a system prompt file and to Codex as its model instructions file. A resumed session gets the laws again from SessionStart, because it replays the prompt it started with.
- **Hooks** run on every event the agent reports: session start, each prompt, before and after each tool call, and the end of a turn. The same hook engine serves all three agents. Antigravity's events are translated into the shape the others send.
- **A busy agent is never interrupted.** A nudge is typed into a tab only while its agent is idle. A working agent picks up its notifications from the next hook instead.

## Inside the gate

Every tool call passes through the danger gate before it runs. The gate reads the command the way the shell that will run it reads it, rather than matching text, so a dangerous command hidden in a wrapper or a PowerShell alias is still found.

```mermaid
flowchart TD
  call["Tool call from<br/>Claude, Codex or Antigravity"] --> norm["Translate to one shape<br/>shell, read, write, edit"]
  norm --> kind{"File tool or shell?"}
  kind -- "file tool" --> paths["Every path it touches,<br/>symlinks resolved"]
  kind -- "shell" --> which{"Which shell runs it?"}
  which -- "bash, zsh, Git Bash" --> bash["Bash parser"]
  which -- "PowerShell" --> ps["PowerShell parser<br/>a port of PowerShell's own,<br/>tested against pwsh itself"]
  which -- "cmd, WSL bash" --> deny["Deny"]
  ps --> readings["Judge every reading<br/>Windows PowerShell 5.1, pwsh 7"]
  bash --> calls["Every command with its<br/>real name, flags and paths,<br/>wrappers such as env, xargs,<br/>bash -c and eval unwrapped"]
  readings --> calls
  calls --> paths
  bash -. "does not parse" .-> deny
  ps -. "does not parse" .-> deny
  paths --> locked{"Locked rules"}
  locked -- "match" --> deny
  locked -- "clear" --> policy{"Project rules<br/>from the vault daemon"}
  policy -- "deny" --> deny
  policy -- "ask" --> ask["Held<br/>a command ask goes to you"]
  policy -- "no match" --> allow["Runs"]

  class deny tone-protected
  class ask tone-app
  class allow tone-pass
```

- **Bash** is parsed with a full shell parser, so pipelines, subshells, redirects and every wrapper are opened up and each inner command is checked on its own.
- **PowerShell** gets its own parser, a rule by rule port of PowerShell's real one, held to it by a corpus of about 4,000 inputs compared against pwsh. The gate cannot know whether Windows PowerShell 5.1 or pwsh 7 will run a call, so it judges every meaning a line could have and any deny wins. A cmdlet is mapped to what it does, so `Remove-Item -Recurse` meets the same rules as `rm -r`.
- **A held call is not lost.** Its result stays unknown to the agent until you answer, and when you run it from the decision card the output goes back to the tab.

## Where credentials live

An agent can query your database or call your API without ever holding a password, a token or a connection string. Each boundary below passes on less than it receives, and the credential never leaves the vault daemon.

```mermaid
flowchart TD
  you["You, in the Vault tab<br/>unlock with your passcode,<br/>grant a channel: tables,<br/>operations, time limit"]

  subgraph tab["Agent tab"]
    model["The agent holds only<br/>a short channel id"]
  end

  subgraph agentd["Agent daemon"]
    lookup["Looks up the short id,<br/>repeated wrong guesses lock out"]
  end

  subgraph vaultd["Vault daemon, hardened"]
    valid{"Channel still valid?"}
    scope{"Every table the SQL<br/>really touches in scope?"}
    unwrap["Unwrap this channel's own key<br/>the credential stays here"]
    run["Run it, reads in a<br/>read-only transaction"]
  end

  db[("Your database or API")]
  rows["Rows back to the agent<br/>never the credential"]
  refuse["Refused"]

  you -- "creates the channel" --> vaultd
  you -. "short id" .-> model
  model -- "short id and SQL" --> lookup
  lookup -- "real channel id and SQL" --> valid
  valid -- "yes" --> scope
  valid -- "expired or revoked" --> refuse
  scope -- "yes" --> unwrap
  scope -- "no" --> refuse
  unwrap --> run
  run --> db
  db --> rows

  class tab,model tone-agent
  class agentd,lookup,vaultd tone-app
  class refuse tone-protected
  class rows tone-pass
```

- **The short id is not the secret.** The agent daemon maps it to a long random channel id that only it holds, so guessing short ids gets nothing but "no such channel".
- **The vault decides on every call.** Expiry, revocation and scope are checked where the query reaches the database, never earlier. The vault parses the SQL itself, so a `JOIN` into a table the channel does not grant is refused even when the query names only granted tables up front.
- **Your passcode is used for a moment.** It unlocks the store when you create or reactivate a channel, then the root key is wiped from memory. Each channel has its own key, wrapping its own copy of the credential. On Linux and Windows the vault keeps those keys in locked memory and refuses other programs of yours that try to read it.
- **Closing the app ends every channel.** Channel keys are never written to disk, so after a restart every channel shows as expired until you activate it again.

HTTP channels work the same way: the vault logs in as the user you named and attaches the token itself, so the agent sees responses, never the login.

To see the gate in action, continue with [Danger Guard and command asks](/guides/danger-guard). For setting up connections and channels, read [Vault](/guides/vault).
