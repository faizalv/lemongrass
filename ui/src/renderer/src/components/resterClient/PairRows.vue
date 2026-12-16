<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { AppButton, AppIconButton, AppInput } from '@sankasten/ui'
import type { ResterClientPair } from '../../../../preload/types'

const props = defineProps<{
  addLabel: string
  namePlaceholder: string
  // Lowercase names that are kept but not sent, each row naming one showing skipNote under it.
  skipped?: string[]
  skipNote?: string
}>()

function isSkipped(name: string): boolean {
  return !!props.skipped?.includes(name.trim().toLowerCase())
}

// Edited in place; the parent owns the array.
const pairs = defineModel<ResterClientPair[]>({ required: true })
</script>

<template>
  <div class="pairs">
    <div v-for="(pair, i) in pairs" :key="i" class="pair">
      <AppInput
        v-model="pair.name"
        size="sm"
        type="text"
        :placeholder="namePlaceholder"
        spellcheck="false"
      />
      <AppInput v-model="pair.value" size="sm" type="text" placeholder="value" spellcheck="false" />
      <AppIconButton icon="close" size="sm" label="Remove" @click="pairs.splice(i, 1)" />
      <p v-if="skipNote && isSkipped(pair.name)" class="hint pair-note">{{ skipNote }}</p>
    </div>
    <AppButton class="add" size="sm" @click="pairs.push({ name: '', value: '' })"
      >+ {{ addLabel }}</AppButton
    >
  </div>
</template>

<style scoped>
.pairs {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.pair {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(0, 3fr) auto;
  gap: var(--space-2);
  align-items: center;
}

.pair-note {
  grid-column: 1 / -1;
  margin: 0;
}

.add {
  align-self: flex-start;
}
</style>
