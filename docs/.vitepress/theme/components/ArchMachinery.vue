<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<!-- The machinery map on the architecture guide. It is built by hand rather than drawn by mermaid because its layers must
     line up exactly, and mermaid's block layout lets whichever layer holds the widest text grow past the others. -->

<script setup lang="ts">
type Tone = 'app' | 'agent' | 'daemon' | 'protected'

interface Box {
  name: string
  detail?: string
}

interface Layer {
  title: string
  tone: Tone
  boxes: Box[]
}

const layers: Layer[] = [
  {
    title: 'What you see',
    tone: 'app',
    boxes: [{ name: 'Lemongrass app', detail: 'Tabs, git, biblio reader, Vault tab, decision cards' }]
  },
  {
    title: 'Agents, one terminal tab each',
    tone: 'agent',
    boxes: [{ name: 'Claude Code' }, { name: 'Codex' }, { name: 'Antigravity' }]
  },
  {
    title: 'lgrassd, runs while the app is open',
    tone: 'app',
    boxes: [
      { name: 'Hook engine', detail: 'Judges every call' },
      { name: 'Agent daemon', detail: 'Connectors, threads' },
      { name: 'Vault daemon', detail: 'Credentials, asks, policy' }
    ]
  },
  {
    title: 'Protected by default',
    tone: 'protected',
    boxes: [
      { name: 'Secrets', detail: '~/.lemongrass, ~/.ssh, ~/.aws, keyring' },
      { name: 'Agent hooks and settings', detail: 'and the lgrass binaries' },
      { name: '.git and closed tasks', detail: 'Never deleted' }
    ]
  }
]

const side: Layer = {
  title: 'Always on',
  tone: 'daemon',
  boxes: [{ name: 'lgrassconf', detail: 'Starts at login and keeps every agent’s hooks and orientation in place' }]
}
</script>

<template>
  <figure class="arch" aria-label="The machinery of Lemongrass, in layers">
    <div class="arch-main">
      <section v-for="layer in layers" :key="layer.title" class="arch-layer" :class="`tone-${layer.tone}`">
        <div class="arch-title">{{ layer.title }}</div>
        <div class="arch-row" :style="{ '--cols': layer.boxes.length }">
          <div v-for="box in layer.boxes" :key="box.name" class="arch-box">
            <span class="arch-name">{{ box.name }}</span>
            <span v-if="box.detail" class="arch-detail">{{ box.detail }}</span>
          </div>
        </div>
      </section>
    </div>

    <section class="arch-layer arch-side" :class="`tone-${side.tone}`">
      <div class="arch-title">{{ side.title }}</div>
      <div v-for="box in side.boxes" :key="box.name" class="arch-box arch-box--tall">
        <span class="arch-name">{{ box.name }}</span>
        <span v-if="box.detail" class="arch-detail">{{ box.detail }}</span>
      </div>
    </section>
  </figure>
</template>

<style scoped>
.arch {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(170px, 0.28fr);
  gap: 12px;
  margin: 28px 0;
  padding: 20px;
  border-radius: var(--radius-xl);
  background: var(--layer-card);
}

.arch-main {
  display: grid;
  gap: 12px;
}

.arch-layer {
  --tone: var(--color-fg-muted);
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px;
  border-radius: 16px;
  background: color-mix(in oklch, var(--tone) 8%, var(--layer-card));
}

.tone-app {
  --tone: var(--color-amber);
}

.tone-agent {
  --tone: var(--color-violet);
}

.tone-daemon {
  --tone: var(--color-indigo);
}

.tone-protected {
  --tone: var(--color-rose);
}

.arch-title {
  padding: 0 4px;
  color: var(--tone);
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.06em;
  line-height: 1.4;
  text-transform: uppercase;
}

/* Boxes in a row share its width equally whatever their text, which is what keeps the layers aligned. */
.arch-row {
  display: grid;
  grid-template-columns: repeat(var(--cols), minmax(0, 1fr));
  gap: 10px;
}

.arch-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  min-height: 64px;
  padding: 10px 14px;
  border-radius: 10px;
  background: color-mix(in oklch, var(--tone) 24%, var(--layer-card));
  text-align: center;
}

.arch-name {
  color: var(--color-fg-primary);
  font-size: 14px;
  font-weight: 600;
  line-height: 1.4;
}

.arch-detail {
  color: var(--color-fg-secondary);
  font-size: 13px;
  line-height: 1.45;
}

.arch-side .arch-box--tall {
  flex: 1;
}

@media (max-width: 640px) {
  .arch {
    grid-template-columns: 1fr;
    padding: 12px;
  }

  .arch-row {
    grid-template-columns: 1fr;
  }
}
</style>
