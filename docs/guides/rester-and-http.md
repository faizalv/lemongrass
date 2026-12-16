---
title: Rester and HTTP channels
order: 5
readmeTitle: Authenticated API and browser channels plus built-in Rester Client
readmeSummary: Define backend login flows and named users once in Vault, issue method- and path-scoped HTTP channels, and test endpoints directly in Rester Client.
---

# Rester and HTTP channels

A **Rester** stores one system's environments (such as `staging` and `production`), API login flow, Web browser login steps, and named users inside Vault. Once configured, both your agents (via scoped `lgrass rester` channels) and you (via the built-in **Rester Client**) can call authenticated endpoints without pasting tokens or exposing passwords.

## 1. Set up a Rester and open an HTTP channel

Create a Rester with API and Web sides, test a named user's login live, save browser login steps, and open an HTTP channel scoped by method and path exclusion.

<DemoClip
  src="/demos/rester-setup-and-channels.mp4"
  poster="/demos/rester-setup-and-channels-poster.webp"
  alt="Creating payments-api Rester in Vault, configuring API login, adding qa-admin with Test login, configuring Web browser login steps, creating a scoped HTTP channel with exclusion, rotating and removing"
  caption="Configure API and Web authentication once, verify a user login, then issue and rotate scoped HTTP channels."
  :steps="[
    {
      at: 0,
      title: 'Create a Rester with API and Web environments',
      detail: 'Open Vault > Rester > Resters, click + New rester, enter payments-api with staging API base URL and Web origin, and enable API + Web.'
    },
    {
      at: 14,
      title: 'Configure API login and token placement',
      detail: 'Edit the API card to set /v1/auth/login, token path access_token, and Bearer header placement.'
    },
    {
      at: 21,
      title: 'Add a named user and run Test login',
      detail: 'Click + User to add qa-admin with email and password fields, assign staging, and click Test login on staging to verify 200 OK before saving.'
    },
    {
      at: 35,
      title: 'Define Web browser login steps',
      detail: 'Edit the Web browser card to map Go to /login, Fill #email (bound to user field email), and Click submit so browser channels log in automatically.'
    },
    {
      at: 52,
      title: 'Create a scoped HTTP channel with path exclusions',
      detail: 'Switch to Channels, grant GET and POST with a 15-minute TTL, and add an exclusion blocking POST /v1/invoices/*/refund.'
    },
    {
      at: 64,
      title: 'Rotate the channel ID or remove old channels',
      detail: 'Rotate swaps ch_4m9x to ch_7r3q with a fresh TTL; two-click Remove cleans up expired channels.'
    }
  ]"
/>

## 2. Call endpoints directly in Rester Client

Use the built-in **Rester Client** from the bottom-left rail for quick checks. Plain requests work even while Vault is locked; authenticated Rester requests unlock Vault inline and inject Bearer tokens in memory.

<DemoClip
  src="/demos/rester-client.mp4"
  poster="/demos/rester-client-poster.webp"
  alt="Sending a plain GET request while Vault is locked, unlocking Vault inline inside the Rester picker, sending an authenticated request as qa-admin, inspecting Tree, Headers, Run history, and flushing the token"
  caption="Plain requests need no Vault unlock; unlock inline whenever you switch to a Vault-backed Rester."
  :steps="[
    {
      at: 0,
      title: 'Send a Plain request while Vault is locked',
      detail: 'Open Rester Client from the rail and send GET https://status.acme.example/health immediately with zero Vault unlock.'
    },
    {
      at: 5,
      title: 'Unlock Vault inline from the target dropdown',
      detail: 'Open the rester picker, enter your Vault passphrase in the dropdown footer, and switch to payments-api · staging.'
    },
    {
      at: 12,
      title: 'Send an authenticated request as qa-admin',
      detail: 'Pick List pending retry jobs and click Send. Vault logs in as qa-admin, injects the Bearer token in memory, and renders the interactive JSON Tree.'
    },
    {
      at: 17,
      title: 'Inspect Headers, Run history, and Flush token',
      detail: 'Switch to Headers to confirm X-Auth-Subject, open the run history popover, and click Flush token whenever a user role or permission changes.'
    }
  ]"
/>

## How agents use `lgrass rester`

- **API channels:** Agents call `lgrass rester <short-id> get /v1/retry-jobs --user qa-admin`. Vault enforces allowed HTTP methods, path exclusions, and the environment's base URL, and streams downloads straight to disk via `--out` without exposing bytes to the model.
- **Web channels:** Agents run `lgrass rester <short-id> open /dashboard --user qa-admin` to drive an app-managed browser logged in via your saved Web steps, with passwords, cookies, and tokens redacted before output reaches the agent.
- **Token refresh and flush:** Cached tokens refresh automatically on expiry, and `lgrass rester <short-id> flush` (or **Flush token** in Rester Client) drops the cached token after role changes.
