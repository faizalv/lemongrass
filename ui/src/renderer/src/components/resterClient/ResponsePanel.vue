<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, provide, reactive, ref, watch } from 'vue'
import { AppEmptyState, AppIcon, AppIconButton, AppInput, AppSegmented } from '@sankasten/ui'
import CodeReader from '../CodeReader.vue'
import JsonNode from './JsonNode.vue'
import HistoryPopover from './HistoryPopover.vue'
import { wheelSideways } from './headScroll'
import { statusClass } from '../../resterClientCall'
import { resterErrorText } from '../../resterErrorText'
import {
  addAncestors,
  pathId,
  runSearch,
  type PathSegment,
  type SearchResult
} from '../../responseSearch'
import { responseViewOf, setResponseView } from '../../resterTreeState'
import { treeRequestKey, treeSearchKey, type TreeSearch } from './searchContext'
import type {
  ResterClientDownload,
  ResterClientResult,
  ResterClientRunSummary
} from '../../../../preload/types'

const props = defineProps<{
  result: ResterClientResult | null
  download: ResterClientDownload | null
  error: string
  sending: boolean
  // Set when the response comes from history and its body was cut when it was stored.
  bodyCut: boolean
  // When the shown response came back, null before the first send.
  at: string | null
  runs: ResterClientRunSummary[]
  runId: string | null
  // The request this response belongs to, the key of its saved tree state.
  requestId: string
}>()

const emit = defineEmits<{
  pickRun: [run: ResterClientRunSummary]
  removeRun: [runId: string]
  clearHistory: []
  collapse: []
}>()

// The view, search text and filter are kept per request, so a project switch does not reset them.
const saved = computed(() => responseViewOf(props.requestId))
const view = computed({
  get: () => saved.value.view,
  set: (value) => setResponseView(props.requestId, { view: value })
})

const parsed = computed<{ ok: boolean; value: unknown }>(() => {
  const body = props.result?.body ?? ''
  if (!body.trim()) return { ok: false, value: null }
  try {
    return { ok: true, value: JSON.parse(body) }
  } catch {
    return { ok: false, value: null }
  }
})

const views = computed(() =>
  parsed.value.ok
    ? [
        { value: 'tree' as const, label: 'Tree' },
        { value: 'raw' as const, label: 'Raw' },
        { value: 'headers' as const, label: 'Headers' }
      ]
    : [
        { value: 'raw' as const, label: 'Body' },
        { value: 'headers' as const, label: 'Headers' }
      ]
)

const activeView = computed(() => (view.value === 'tree' && !parsed.value.ok ? 'raw' : view.value))

const rawText = computed(() =>
  parsed.value.ok ? JSON.stringify(parsed.value.value, null, 2) : (props.result?.body ?? '')
)

const errorText = computed(() => (props.error ? resterErrorText(props.error) : null))

const headerRows = computed(() =>
  Object.entries(props.result?.headers ?? {}).flatMap(([name, values]) =>
    values.map((value) => ({ name, value }))
  )
)

// A large body takes a moment to walk, so the search waits for typing to pause.
const SEARCH_DELAY_MS = 150

// Past this many matched, ancestor and record nodes, only the current step's path is opened.
const OPEN_ALL_LIMIT = 300

const query = computed(() => saved.value.query)
const appliedQuery = ref(saved.value.query)
const currentIndex = ref(0)
let searchTimer: ReturnType<typeof setTimeout> | null = null

const filterOptions = [
  { value: 'all' as const, label: 'All' },
  { value: 'matches' as const, label: 'Matches' }
]

const tree = reactive<TreeSearch>({
  active: false,
  byPath: new Map(),
  ancestors: new Set(),
  records: new Set(),
  currentId: null,
  opened: new Set(),
  reveal: new Set(),
  filter: saved.value.filter,
  version: 0
})
provide(treeSearchKey, tree)
provide(treeRequestKey, () => props.requestId)

const searchOutcome = computed(() =>
  parsed.value.ok ? runSearch(parsed.value.value, appliedQuery.value) : null
)
const searchResult = computed(() =>
  searchOutcome.value && 'result' in searchOutcome.value ? searchOutcome.value.result : null
)
const searchError = computed(() =>
  searchOutcome.value && 'error' in searchOutcome.value ? searchOutcome.value.error : ''
)

const stepCount = computed(() => searchResult.value?.steps.length ?? 0)

const countText = computed(() => {
  const result = searchResult.value
  if (!result) return searchError.value
  const records = result.unit === 'record'
  if (stepCount.value === 0) return records ? 'No record' : 'No match'
  const noun = records ? (stepCount.value === 1 ? ' record' : ' records') : ''
  return `${currentIndex.value + 1} of ${stepCount.value}${noun}`
})

function onQueryInput(text: string): void {
  setResponseView(props.requestId, { query: text })
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => (appliedQuery.value = text), SEARCH_DELAY_MS)
  if (text.trim() && parsed.value.ok) view.value = 'tree'
}

// Another request brings its own search, applied at once since nobody is typing.
watch(
  () => props.requestId,
  () => {
    if (searchTimer) clearTimeout(searchTimer)
    appliedQuery.value = saved.value.query
    tree.filter = saved.value.filter
  }
)

watch(
  () => tree.filter,
  (filter) => setResponseView(props.requestId, { filter })
)

watch(searchResult, (result) => {
  currentIndex.value = 0
  tree.active = !!result
  tree.byPath = result?.byPath ?? new Map()
  tree.ancestors = result?.ancestors ?? new Set()
  tree.records = result?.records ?? new Set()
  tree.version++
  updateCurrent()
})

function updateCurrent(): void {
  const result = searchResult.value
  const step = result?.steps[currentIndex.value]
  tree.currentId = step ? pathId(step) : null
  const nodes = result
    ? openedNodes(result, step)
    : { opened: new Set<string>(), reveal: new Set<string>() }
  tree.opened = nodes.opened
  tree.reveal = nodes.reveal
}

function openAll(result: SearchResult): boolean {
  return result.ancestors.size + result.byPath.size + result.records.size <= OPEN_ALL_LIMIT
}

function openedNodes(
  result: SearchResult,
  step: PathSegment[] | undefined
): { opened: Set<string>; reveal: Set<string> } {
  if (openAll(result)) {
    return {
      opened: result.ancestors,
      reveal: new Set([...result.ancestors, ...result.byPath.keys(), ...result.records])
    }
  }
  const opened = new Set<string>()
  const reveal = new Set<string>()
  if (!step) return { opened, reveal }
  const stepId = pathId(step)
  addAncestors(opened, step)
  reveal.add(stepId)
  // A record step opens to show its own highlighted fields.
  if (result.records.has(stepId)) {
    opened.add(stepId)
    for (const match of result.matches) {
      if (match.path.length <= step.length || !step.every((seg, i) => match.path[i] === seg))
        continue
      addAncestors(opened, match.path)
      reveal.add(pathId(match.path))
    }
  }
  for (const id of opened) reveal.add(id)
  return { opened, reveal }
}

function step(delta: number): void {
  if (stepCount.value === 0) return
  currentIndex.value = (currentIndex.value + delta + stepCount.value) % stepCount.value
  updateCurrent()
}

function onSearchKeydown(event: KeyboardEvent): void {
  if (event.key === 'Enter') {
    event.preventDefault()
    step(event.shiftKey ? -1 : 1)
  } else if (event.key === 'Escape') {
    setResponseView(props.requestId, { query: '' })
    appliedQuery.value = ''
  }
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}
</script>

<template>
  <section class="box">
    <header class="box-head">
      <div class="head-scroll" @wheel="wheelSideways">
        <span class="box-title">Response</span>
        <template v-if="!sending && !error && result">
          <span class="status" :class="statusClass(result.status)">{{ result.status }}</span>
          <span class="meta">{{ result.durationMs }} ms</span>
          <span class="meta">{{ formatSize(result.size) }}</span>
          <span class="head-spacer" />
          <AppSegmented
            size="sm"
            :model-value="activeView"
            :options="views"
            aria-label="Response view"
            @update:model-value="view = $event"
          />
        </template>
        <template v-else-if="!sending && !error && download?.kind === 'saved'">
          <span class="status" :class="statusClass(download.status)">{{ download.status }}</span>
          <span class="meta">{{ download.durationMs }} ms</span>
          <span class="meta">{{ formatSize(download.bytes) }}</span>
          <span class="head-spacer" />
        </template>
        <span v-else class="head-spacer" />
        <HistoryPopover
          v-if="at && !sending"
          :at="at"
          :runs="runs"
          :run-id="runId"
          @pick="emit('pickRun', $event)"
          @remove="emit('removeRun', $event)"
          @clear="emit('clearHistory')"
        />
      </div>
      <AppIconButton size="sm" label="Minimize Response" @click="emit('collapse')">
        <AppIcon name="chevronRight" />
      </AppIconButton>
    </header>
    <div v-if="!sending && !error && result && parsed.ok" class="search-row">
      <AppInput
        :model-value="query"
        size="sm"
        mono
        class="search-input"
        type="text"
        spellcheck="false"
        placeholder="Search, key:value, a.b.*.c, price>100, AND OR NOT"
        title="Plain text matches keys and values. One or two characters match only a whole key or value, unless quoted. key:value matches under a key. A dotted path picks fields, * for any key or index. Compare with > >= < <= = !=. Quotes force plain text. Chain terms with AND, OR, NOT and parentheses to find records, objects in a list, where all of it holds."
        @update:model-value="onQueryInput"
        @keydown="onSearchKeydown"
      />
      <span v-if="countText" class="count" :class="{ invalid: searchError }">
        {{ countText }}
      </span>
      <AppIconButton
        size="sm"
        label="Previous match (Shift+Enter)"
        :disabled="stepCount === 0"
        @click="step(-1)"
      >
        ↑
      </AppIconButton>
      <AppIconButton
        size="sm"
        label="Next match (Enter)"
        :disabled="stepCount === 0"
        @click="step(1)"
      >
        ↓
      </AppIconButton>
      <AppSegmented
        size="sm"
        :model-value="tree.filter ? 'matches' : 'all'"
        :options="filterOptions"
        aria-label="Show"
        @update:model-value="tree.filter = $event === 'matches'"
      />
    </div>

    <div class="box-body">
      <AppEmptyState v-if="sending" layout="fill" loading title="Sending..." />
      <div v-else-if="error && errorText" class="failure sk-selectable">
        <p class="failure-title">{{ errorText.title }}</p>
        <p class="failure-hint">{{ errorText.hint }}</p>
        <p class="failure-raw">{{ error }}</p>
      </div>
      <p v-else-if="error" class="error-text sk-selectable">{{ error }}</p>
      <AppEmptyState
        v-else-if="download?.kind === 'saved'"
        layout="fill"
        class="sk-selectable"
        :title="`Saved to ${download.path}`"
      />
      <AppEmptyState
        v-else-if="download?.kind === 'cancelled'"
        layout="fill"
        title="Download cancelled."
      />

      <template v-else-if="result">
        <p v-if="result.truncated" class="hint">
          Only the first {{ formatSize(result.size) }} came back inline. Use Send and download for
          the whole body.
        </p>
        <p v-if="bodyCut" class="hint">This saved response was cut when it went into history.</p>
        <div v-if="activeView === 'headers'" class="sk-selectable">
          <div v-for="(row, i) in headerRows" :key="i" class="header-row">
            <span class="header-name">{{ row.name }}</span>
            <span class="header-value">{{ row.value }}</span>
          </div>
        </div>
        <AppEmptyState
          v-else-if="result.binary"
          layout="fill"
          title="The body is binary."
          detail="Use Send and download to save it."
        />
        <AppEmptyState v-else-if="!result.body" layout="fill" title="The response has no body." />
        <div v-else-if="activeView === 'tree'" class="tree sk-selectable">
          <JsonNode :value="parsed.value" :depth="0" :last="true" :path="[]" />
        </div>
        <CodeReader
          v-else
          :content="rawText"
          :path="parsed.ok ? 'response.json' : 'response.txt'"
        />
      </template>

      <AppEmptyState v-else layout="fill" title="Send the request to see its response here." />
    </div>
  </section>
</template>

<style scoped>
.meta {
  color: var(--color-fg-secondary);
  font-size: var(--text-xs);
  white-space: nowrap;
}

.tree {
  padding-left: var(--space-3);
}

.search-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-2) var(--space-3);
  border-bottom: 1px solid var(--color-border-default);
}

.search-input {
  flex: 1;
  min-width: 0;
}

.count {
  flex-shrink: 0;
  color: var(--color-fg-secondary);
  font-size: var(--text-xs);
  white-space: nowrap;
}

.count.invalid {
  color: var(--color-error);
}

.failure {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.failure-title {
  color: var(--color-error);
  font-size: var(--text-sm);
}

.failure-hint {
  color: var(--color-fg-secondary);
  font-size: var(--text-xs);
}

/* The raw error stays readable and copyable for a search or a bug report. */
.failure-raw {
  margin-top: var(--space-2);
  color: var(--color-fg-muted);
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  word-break: break-all;
}

.header-row {
  display: grid;
  grid-template-columns: minmax(120px, 1fr) minmax(0, 2fr);
  gap: var(--space-3);
  padding: 2px 0;
  font-family: var(--font-mono);
  font-size: var(--text-xs);
}

.header-name {
  color: var(--color-sapphire);
}

.header-value {
  color: var(--color-fg-primary);
  word-break: break-all;
}
</style>
