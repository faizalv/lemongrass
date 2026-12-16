---
title: Vault
order: 3
readmeTitle: Encrypted credential Vault with scoped channels
readmeSummary: Keep database passwords, API logins, and approval history encrypted in lgrassd, unlock on demand, inspect active channels, and lock back down in one click.
---

# Vault

Lemongrass Vault is the security boundary between your credentials and your coding agents. Passwords, connection strings, and API login tokens live encrypted inside `lgrassd` and never enter an agent's terminal, environment variables, or prompt context.

<DemoClip
  src="/demos/vault-setup.mp4"
  poster="/demos/vault-setup-poster.webp"
  alt="Opening the locked Vault, unlocking with a passphrase, touring Decisions, Database connections and channels, Resters and HTTP channels, and locking Vault again"
  caption="Unlock Vault once per session, inspect Decisions and Connectors, and lock it immediately when finished."
  :steps="[
    {
      at: 0,
      title: 'Open the locked Vault from the sidebar rail',
      detail: 'When Vault is locked the bottom-left lock icon has no indicator dot and opens directly onto the passphrase gate.'
    },
    {
      at: 4,
      title: 'Unlock in place with your Vault passphrase',
      detail: 'Unlocking turns the rail dot amber and opens the Decisions view showing waiting requests and answered approval history.'
    },
    {
      at: 9,
      title: 'Inspect Database connections and active channels',
      detail: 'View saved database credentials (including SSH bastion tunnels) and switch to Channels to check scopes, TTLs, and Rotate or Remove controls.'
    },
    {
      at: 13,
      title: 'Inspect Resters and HTTP channels',
      detail: 'Review configured API and Web environments, saved users, and active HTTP channels with allowed methods and path exclusions.'
    },
    {
      at: 17,
      title: 'Lock immediately (or rely on auto-lock)',
      detail: 'Click Lock at the bottom of the Vault rail to clear the passphrase from memory immediately; Vault also auto-locks after inactivity.'
    }
  ]"
/>

## What lives inside Vault

- **Decisions:** Every `lgrass ask` request from an agent (database channels, HTTP/Web channels, and guarded shell commands) is logged here so you can answer waiting asks and audit past grants.
- **Database connector:** Encrypted MySQL, MariaDB, and Postgres credentials (optionally tunneled over an `~/.ssh/config` bastion host), plus short-lived table- and operation-scoped channels. See [Database channels](/guides/database-channels).
- **Rester connector:** Encrypted API login definitions, Web/App login steps, named users, and short-lived HTTP/browser/mobile channels. See [Rester and HTTP channels](/guides/rester-and-http).
- **Guard policy lock:** Per-project Danger Guard rule changes in **Settings > Safety** also require your Vault passphrase so an agent cannot weaken its own guardrails.

## Locking and auto-lock behavior

- **Manual lock:** Click **Lock** at the bottom of the Vault navigation rail at any time to clear the in-memory session immediately.
- **Auto-lock:** Configure the inactivity timeout in **Settings > Vault**. Active channels keep working until their own TTL expires or you remove them, while creating new channels or revealing secrets requires unlocking again.
- **Zero credentials in agent context:** Even while Vault is unlocked, agents only ever hold opaque 6-character channel IDs (such as `ch_8k2p`), never raw passwords or tokens.

To see how a request crosses from the agent to your database without the credential leaving the vault, read [Where credentials live](/guides/architecture#where-credentials-live).
