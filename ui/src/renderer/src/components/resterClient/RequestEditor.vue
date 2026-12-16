<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { ref, watch } from 'vue'
import type { EditorState } from '@codemirror/state'
import {
  AppButton,
  AppEmptyState,
  AppIcon,
  AppIconButton,
  AppInput,
  AppSegmented,
  AppSwitcher
} from '@sankasten/ui'
import CodeEditor from '../CodeEditor.vue'
import PairRows from './PairRows.vue'
import MultipartRows from './MultipartRows.vue'
import FilePick from './FilePick.vue'
import { wheelSideways } from './headScroll'
import type { ResterClientBodyKind, ResterClientRequest } from '../../../../preload/types'

// Edited in place; the parent owns the request.
const request = defineModel<ResterClientRequest>({ required: true })

defineProps<{
  // Lowercase header names the chosen user gets from the vault, which are not sent from the rows.
  suppliedHeaders: string[]
}>()

const emit = defineEmits<{ collapse: [] }>()

const section = ref<'body' | 'headers'>('body')
const formatError = ref('')

const sections = [
  { value: 'body' as const, label: 'Body' },
  { value: 'headers' as const, label: 'Headers' }
]

const bodyKinds: { id: ResterClientBodyKind; label: string }[] = [
  { id: 'none', label: 'None' },
  { id: 'json', label: 'JSON' },
  { id: 'form', label: 'Form' },
  { id: 'multipart', label: 'Multipart' },
  { id: 'file', label: 'File' }
]

// The JSON editor reloads only for text it did not type itself, such as Format, a curl paste, a
// history run or another request, so typing keeps its undo history and cursor.
const jsonRevision = ref(0)
let typedJson: string | null = null

function onJsonChange(state: EditorState): void {
  typedJson = state.doc.toString()
  if (typedJson === request.value.json) return
  request.value.json = typedJson
  formatError.value = ''
}

watch(
  () => [request.value.id, request.value.json] as const,
  ([id, json], [oldId]) => {
    if (id !== oldId || json !== typedJson) jsonRevision.value++
  }
)

function formatJson(): void {
  formatError.value = ''
  if (!request.value.json.trim()) return
  try {
    request.value.json = JSON.stringify(JSON.parse(request.value.json), null, 2)
  } catch (err) {
    formatError.value = err instanceof Error ? err.message : String(err)
  }
}
</script>

<template>
  <section class="box">
    <header class="box-head">
      <div class="head-scroll" @wheel="wheelSideways">
        <span class="box-title">Request</span>
        <AppSegmented v-model="section" size="sm" :options="sections" aria-label="Request part" />
        <div v-if="section === 'body'" class="body-kind">
          <AppSwitcher
            framed
            size="sm"
            :items="bodyKinds"
            :active-id="request.bodyKind"
            placeholder="None"
            empty-text=""
            @select="request.bodyKind = $event as ResterClientBodyKind"
          />
        </div>
        <span class="head-spacer" />
        <AppButton
          v-if="section === 'body' && request.bodyKind === 'json'"
          size="sm"
          @click="formatJson"
        >
          Format
        </AppButton>
      </div>
      <AppIconButton size="sm" label="Minimize Request" @click="emit('collapse')">
        <AppIcon name="chevronRight" class="flip" />
      </AppIconButton>
    </header>

    <div class="box-body">
      <template v-if="section === 'body'">
        <AppEmptyState
          v-if="request.bodyKind === 'none'"
          layout="fill"
          title="This request sends no body."
        />
        <template v-else-if="request.bodyKind === 'json'">
          <div class="json-input">
            <CodeEditor
              :content="request.json"
              path="body.json"
              :revision="jsonRevision"
              @change="onJsonChange"
            />
          </div>
          <p v-if="formatError" class="error-text sk-selectable">{{ formatError }}</p>
        </template>
        <MultipartRows v-else-if="request.bodyKind === 'multipart'" v-model="request.multipart" />
        <template v-else-if="request.bodyKind === 'file'">
          <p class="hint">The whole body is the file's bytes, read when the request is sent.</p>
          <div class="file-body">
            <FilePick
              :path="request.file.path"
              :size="request.file.size"
              @picked="Object.assign(request.file, $event)"
            />
            <AppInput
              v-model="request.file.contentType"
              size="sm"
              type="text"
              placeholder="type from extension"
              spellcheck="false"
            />
          </div>
        </template>
        <PairRows v-else v-model="request.form" add-label="Field" name-placeholder="field" />
      </template>

      <template v-else>
        <p class="hint">
          The rester's own headers and the user's credentials are added when the request is sent.
        </p>
        <PairRows
          v-model="request.headers"
          add-label="Header"
          name-placeholder="header"
          :skipped="suppliedHeaders"
          skip-note="Not sent. The chosen user supplies this header."
        />
      </template>
    </div>
  </section>
</template>

<style scoped>
.body-kind {
  width: 120px;
}

.file-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 200px);
  gap: var(--space-2);
  align-items: center;
}

.json-input {
  flex: 1;
  min-height: 220px;
  display: flex;
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
  overflow: hidden;
}
</style>
