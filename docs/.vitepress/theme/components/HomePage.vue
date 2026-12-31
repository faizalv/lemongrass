<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import HomeHero from './HomeHero.vue'
import InstallCards from './InstallCards.vue'
import FeatureTiles, { type Tile } from './FeatureTiles.vue'
import screenshot from '../../../images/overview.webp'

// Rows of the six column grid add up to six, so wide screens never leave a gap.
const features: Tile[] = [
  {
    title: 'Real terminals, your own accounts.',
    body: 'Claude Code, Codex and Antigravity run in terminal panes, signed in with the subscription you already have. Lemongrass tracks which account each tab uses.',
    link: '/guides/first-five-minutes',
    cols: 2
  },
  {
    title: 'One set of instructions.',
    body: 'Claude, Codex and Antigravity get the same rules and the same step by step procedures. The shared system prompt is built to stay cached across many agents.',
    cols: 4,
    glow: 'amber'
  },
  {
    title: 'Project memory in plain files.',
    body: '<code>biblio</code> keeps decisions, rules and paused work beside your code, so a fresh session can pick up a task cold.',
    link: '/guides/working-with-biblio',
    cols: 4,
    glow: 'violet'
  },
  {
    title: 'Scoped channels.',
    body: 'Agents query databases, call APIs and drive web apps through channels. You pick the tables, methods and users, and every channel expires.',
    link: '/guides/database-channels',
    cols: 2
  },
  {
    title: 'A guard instead of prompts.',
    body: 'Permission prompts are off. A deterministic guard checks each command, with a real parser for PowerShell, and checks SQL against what you allowed.',
    link: '/guides/danger-guard',
    cols: 3,
    glow: 'rose'
  },
  {
    title: 'Workgroups.',
    body: 'Agents from all three vendors work as one team. You approve the team, they post plans and message each other, and nobody changes anything before the leader’s go.',
    link: '/guides/workgroups',
    cols: 3
  },
  {
    title: 'Asks.',
    body: 'When an agent needs access or a held command run, you get a card to approve or decline.',
    link: '/guides/attention-signals',
    cols: 2
  },
  {
    title: 'A vault.',
    body: 'Database passwords and API logins stay encrypted. The agent gets a 6 character channel code and never sees a credential.',
    link: '/guides/vault',
    cols: 4,
    glow: 'indigo'
  },
  {
    title: 'The rest of the IDE.',
    items: [
      'A Git client with a conflict resolver.',
      'SSH with a file explorer, editor and key manager.',
      'Rester, an HTTP client.'
    ],
    link: '/guides/daily-tools',
    cols: 6
  }
]
</script>

<template>
  <div class="home">
    <HomeHero />

    <img
      class="shot"
      :src="screenshot"
      alt="The Lemongrass app with an SSH terminal and its file browser, biblio editors, the Git panel, an agent tab and the Rester client"
    />

    <section class="notice">
      <h2>This is a passion project.</h2>
      <p>
        I build Lemongrass for my own work. It’s free, it comes with no support promise, and I don’t take feature
        requests. If you need it to be something else, fork it.
      </p>
    </section>

    <InstallCards />

    <hr class="divider" />

    <section class="section">
      <FeatureTiles :tiles="features" />
    </section>

    <footer class="license">Lemongrass is licensed under the Mozilla Public License 2.0.</footer>
  </div>
</template>

<style scoped>
.home {
  max-width: 1152px;
  margin: 0 auto;
  padding: 0 var(--space-6) var(--space-12);
}

.shot {
  display: block;
  max-width: 100%;
  margin: 0 auto;
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-xl);
  box-shadow: var(--shadow-lg);
}

.divider {
  margin: var(--space-8) 0 var(--space-16);
  border: 0;
  border-top: 1px solid var(--color-border-subtle);
}

.section {
  padding-bottom: var(--space-16);
}

.notice {
  max-width: 40rem;
  margin: 0 auto;
  padding: var(--space-16) 0 var(--space-8);
  text-align: center;
}

.notice h2 {
  margin: 0 0 var(--space-3);
  font-size: var(--text-2xl);
  line-height: var(--leading-snug);
  font-weight: var(--weight-bold);
  color: var(--color-fg-primary);
}

.notice p {
  margin: 0;
  font-size: var(--text-lg);
  line-height: var(--leading-relaxed);
  color: var(--color-fg-secondary);
}

.license {
  padding-top: var(--space-8);
  border-top: 1px solid var(--color-border-subtle);
  font-size: var(--text-sm);
  text-align: center;
  color: var(--color-fg-muted);
}
</style>
