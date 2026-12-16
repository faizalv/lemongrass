---
title: Database channels
order: 4
readmeTitle: Scoped database access with zero credentials in agent context
readmeSummary: Save database credentials behind optional SSH tunnels, open table- and operation-scoped channels manually or via lgrass ask db, and rotate or remove access anytime.
---

# Database channels

Agents frequently need to check staging data or verify a migration, without ever receiving a connection string or touching sensitive tables. Lemongrass grants short-lived, table- and operation-scoped database channels either **manually from Vault** or **on demand via `lgrass ask db`**.

## 1. Add credentials and grant a channel manually

Store a database connection once in Vault, verify connectivity (including through an SSH bastion host), mint a read-only channel for specific tables, and hand only the short ID to your agent.

<DemoClip
  src="/demos/db-manual-channel.mp4"
  poster="/demos/db-manual-channel-poster.webp"
  alt="Adding a Postgres connection over an SSH tunnel in Vault, creating a read-only channel for two tables, handing ch_8k2p to Claude Code, seeing out-of-scope refusal, and rotating or removing channels"
  caption="Add a connection, create a scoped read-only channel, watch Vault block an out-of-scope table query, and rotate or remove channels."
  :steps="[
    {
      at: 0,
      title: 'Add a connection with optional SSH tunnel',
      detail: 'Open Vault > Database > Connections, fill Postgres host/database/credentials, attach SSH host staging-eu-1, and run Test connection to unlock Save.'
    },
    {
      at: 23,
      title: 'Create a table- and operation-scoped channel',
      detail: 'Switch to Channels, pick billing-staging, select only invoices and retry_jobs, grant only select, and set a 10-minute TTL.'
    },
    {
      at: 36,
      title: 'Copy the short ID and hand it to the agent',
      detail: 'Click the amber ch_8k2p pill to copy it, switch to Claude Code, and ask the agent to query staging retry_jobs.'
    },
    {
      at: 42,
      title: 'Scoped query succeeds, out-of-scope table is refused',
      detail: 'SELECT on retry_jobs returns 2 duplicate rows; SELECT on customers is blocked by Vault with an explicit scope refusal.'
    },
    {
      at: 47,
      title: 'Rotate short IDs or remove expired channels',
      detail: 'Rotate mints a fresh short ID (ch_9m4t) with a renewed TTL; two-click Remove deletes old channels cleanly.'
    }
  ]"
/>

## 2. Answer an agent's `lgrass ask db` request

You do not have to pre-create channels. When an agent knows which tables it needs, it runs `lgrass ask db` and waits until you pick a connection and approve.

<DemoClip
  src="/demos/db-ask-channel.mp4"
  poster="/demos/db-ask-channel-poster.webp"
  alt="Claude Code requesting a database channel with lgrass ask db, pulsing bell and Notification Center, validating tables against billing-staging, approving, and updating the PRD live"
  caption="An agent asks for read-only access to two tables, Vault validates both tables live against billing-staging, and the agent resumes immediately."
  :steps="[
    {
      at: 0,
      title: 'Agent requests a scoped channel and waits',
      detail: 'Claude runs lgrass ask db naming invoices, retry_jobs, SELECT, and its reason. The header sweeps amber and the bell pulses with badge 1.'
    },
    {
      at: 6,
      title: 'Open the waiting request from Notification Center',
      detail: 'Click the pulsing bell to see Waiting for you at the top and open the Database channel request modal.'
    },
    {
      at: 12,
      title: 'Pick a connection and verify table chips',
      detail: 'Table chips start red until you pick billing-staging. Vault checks both tables live, turns both chips green, and enables Approve.'
    },
    {
      at: 18,
      title: 'Agent receives ch_8k2p, queries staging, and updates the PRD',
      detail: 'lgrass ask db returns the short ID, Claude runs lgrass db ch_8k2p, and ticks off Phase 1 verification in prd.md beside the terminal.'
    }
  ]"
/>

## What `lgrass db` enforces

- **AST-checked table scope:** Every SQL statement is parsed before execution. Joins, subqueries, and CTEs touching any table outside the channel's grant are refused, as are DDL and multi-statement strings.
- **Dry-run before commit:** Write statements (`INSERT`, `UPDATE`, `DELETE`) require `--dry-run` (runs inside a rolled-back transaction and reports row count) or `--commit`. `UPDATE` and `DELETE` without a `WHERE` clause are always rejected.
- **SSH bastions without stored keys:** Selecting a host from `~/.ssh/config` dials through system `ssh -W` (`ProxyJump`, `ssh-agent`, and `known_hosts` work as normal) without opening a local listening port or storing SSH keys in Vault.
- **Performance views (optional):** Granting performance views opens curated MySQL/Postgres diagnostic views while redacting columns that contain raw SQL text.
