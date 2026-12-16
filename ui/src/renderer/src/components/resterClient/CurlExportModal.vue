<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { AppBanner, AppButton, AppModal, AppSpinner } from '@sankasten/ui'
import CodeReader from '../CodeReader.vue'

// Shows a request written out as a curl command. The command is built by the caller, so this
// only shows it, copies it and reports a failure to build it.
const props = defineProps<{
  title: string
  command: string
  loading: boolean
  error: string
  // Says what the command carries from the vault, empty when it carries nothing.
  warning: string
}>()

const emit = defineEmits<{
  close: []
}>()

const copied = ref(false)
let copiedTimer: ReturnType<typeof setTimeout> | undefined

async function copy(): Promise<void> {
  await navigator.clipboard.writeText(props.command)
  copied.value = true
  clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => (copied.value = false), 1500)
}

onBeforeUnmount(() => clearTimeout(copiedTimer))
</script>

<template>
  <AppModal scope="app" size="lg" :title="title" @close="emit('close')">
    <div v-if="loading" class="curl-loading"><AppSpinner /></div>
    <p v-else-if="error" class="curl-error sk-selectable">{{ error }}</p>
    <template v-else>
      <AppBanner v-if="warning" tone="warning" class="curl-warning">{{ warning }}</AppBanner>
      <div class="curl-command">
        <CodeReader :content="command" path="request.sh" />
      </div>
    </template>
    <template #footer>
      <AppButton variant="primary" :disabled="loading || !!error || !command" @click="copy">
        {{ copied ? 'Copied' : 'Copy' }}
      </AppButton>
    </template>
  </AppModal>
</template>

<style scoped>
.curl-loading {
  display: flex;
  justify-content: center;
  padding: var(--space-6) 0;
}

.curl-error {
  color: var(--color-error);
  word-break: break-word;
}

.curl-warning {
  margin-bottom: var(--space-3);
}

.curl-command {
  display: flex;
  height: min(360px, 50vh);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
  overflow: hidden;
}
</style>
