<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { AppBadge, AppBanner, AppEmptyState, AppIcon, AppIconButton } from '@sankasten/ui'
import MarkdownReader from './MarkdownReader.vue'
import { showDragGhost } from '../dragGhost'
import { openFile, type ProjectRef } from '../workspace'
import { biblioImageUrl, renderReaderMarkdown } from '../readerMarkdown'
import {
  codeParts,
  parseHandover,
  parseWhiteboard,
  titleFromSlug,
  unlistedHandovers
} from '../whiteboard'
import { WHITEBOARD_PATH } from '../../../preload/biblioIndex'

const props = defineProps<{
  project: ProjectRef
  open: (path: string) => void
}>()

interface HandoverItem {
  kind: 'handover'
  path: string
  // The row's position among the file's rows, from 0. Absent for a handover without a row.
  row?: number
  // Absent for a handover the whiteboard does not rank.
  rank?: string
  title: string
  summary: string
  statusHtml: string
  tags: string[]
  blocked: boolean
  missing: boolean
}

type BoardItem = HandoverItem | { kind: 'text'; text: string }

const ranked = ref<BoardItem[]>([])
const unlisted = ref<HandoverItem[]>([])
const loading = ref(true)
const expanded = ref<Record<string, true>>({})

async function readHandover(
  projectPath: string,
  file: string,
  slug: string
): Promise<Omit<HandoverItem, 'row' | 'rank' | 'tags' | 'blocked'>> {
  const path = `handover/${file}`
  const raw = await window.api.biblio.read(projectPath, path)
  if (raw === null)
    return {
      kind: 'handover',
      path,
      title: titleFromSlug(slug),
      summary: '',
      statusHtml: '',
      missing: true
    }
  const { title, summary, status } = parseHandover(raw, slug)
  const statusHtml = status ? renderReaderMarkdown(status, path, biblioImageUrl(projectPath)) : ''
  return { kind: 'handover', path, title, summary, statusHtml, missing: false }
}

// Loads overlap when biblio/ changes in quick succession, and only the newest one may show.
let latest = 0
// The text the shown rows were read from, which a move is checked against.
let shown = ''

async function load(): Promise<void> {
  const turn = ++latest
  const projectPath = props.project.path
  const [raw, tree] = await Promise.all([
    window.api.biblio.read(projectPath, WHITEBOARD_PATH),
    window.api.biblio.tree(projectPath)
  ])
  const entries = parseWhiteboard(raw ?? '')
  let rowCount = 0
  const positions = entries.map((entry) => (entry.kind === 'row' ? rowCount++ : undefined))
  const folder = tree?.children.find((node) => node.path === 'handover')
  const files = (folder?.children ?? []).filter((n) => n.type === 'file').map((n) => n.name)
  const [rows, rest] = await Promise.all([
    Promise.all(
      entries.map(async (entry, i): Promise<BoardItem> => {
        if (entry.kind === 'text') return entry
        const { rank, tags, blocked } = entry
        const handover = await readHandover(projectPath, entry.file, entry.slug)
        return { ...handover, row: positions[i], rank, tags, blocked }
      })
    ),
    Promise.all(
      unlistedHandovers(entries, files).map(async (file) => ({
        ...(await readHandover(projectPath, file, file.replace(/\.md$/, ''))),
        tags: [],
        blocked: false
      }))
    )
  ])
  if (turn !== latest) return
  shown = raw ?? ''
  ranked.value = rows
  unlisted.value = rest
  loading.value = false
}

let unsubscribe: (() => void) | undefined

onMounted(() => {
  void load()
  unsubscribe = window.api.biblio.onChanged((projectPath) => {
    if (projectPath === props.project.path) void load()
  })
})
onBeforeUnmount(() => {
  latest++
  clearTimeout(moveErrorTimer)
  unsubscribe?.()
})
watch(
  () => props.project.path,
  () => {
    loading.value = true
    expanded.value = {}
    void load()
  }
)

function toggle(path: string): void {
  if (expanded.value[path]) delete expanded.value[path]
  else expanded.value[path] = true
}

const board = ref<HTMLElement | null>(null)
const rowItems = computed(() =>
  ranked.value.filter((item): item is HandoverItem => item.kind === 'handover')
)

const moveError = ref<string | null>(null)
let moveErrorTimer: ReturnType<typeof setTimeout> | undefined

function showMoveError(text: string): void {
  moveError.value = text
  clearTimeout(moveErrorTimer)
  moveErrorTimer = setTimeout(() => (moveError.value = null), 5000)
}

let moving = false

async function moveRow(from: number, to: number): Promise<boolean> {
  if (moving || from === to || !rowItems.value[from] || !rowItems.value[to]) return false
  moving = true
  const projectPath = props.project.path
  try {
    const result = await window.api.biblio.moveWhiteboardRow(projectPath, shown, from, to)
    if (projectPath !== props.project.path) return false
    if ('error' in result) {
      showMoveError(
        result.error === 'changed'
          ? 'The whiteboard changed on disk, so nothing was moved. Try again.'
          : 'The whiteboard could not be saved.'
      )
    } else moveError.value = null
    await load()
    return !('error' in result)
  } finally {
    moving = false
  }
}

function rowButton(row: number): HTMLElement | null {
  return board.value?.querySelector<HTMLElement>(`[data-row="${row}"] .entry-main`) ?? null
}

async function onRowKey(event: KeyboardEvent, item: HandoverItem): Promise<void> {
  if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
  if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return
  if (item.row === undefined) return
  event.preventDefault()
  event.stopPropagation()
  const to = item.row + (event.key === 'ArrowUp' ? -1 : 1)
  if (!(await moveRow(item.row, to))) return
  await nextTick()
  rowButton(to)?.focus()
}

const dragged = ref<number | null>(null)
// The gap the dragged row would land in: 0 is above the first row, the row count below the last.
const gap = ref<number | null>(null)

function onDragStart(event: DragEvent, item: HandoverItem): void {
  if (!event.dataTransfer || item.row === undefined) return
  dragged.value = item.row
  event.dataTransfer.effectAllowed = 'move'
  event.dataTransfer.setData('application/x-lemongrass-whiteboard-row', String(item.row))
  showDragGhost(event, event.currentTarget as HTMLElement, {
    background: 'var(--layer-raised)',
    onEnd: () => {
      // The ghost ends in the capture phase of a drop, before onDrop has read these.
      setTimeout(() => {
        dragged.value = null
        gap.value = null
      })
    }
  })
}

function onDragOver(event: DragEvent): void {
  if (dragged.value === null || !board.value) return
  const rows = [...board.value.querySelectorAll<HTMLElement>('[data-row]')]
  const below = rows.findIndex((row) => {
    const rect = row.getBoundingClientRect()
    return event.clientY < rect.top + rect.height / 2
  })
  const at = below === -1 ? rows.length : below
  // The gaps on either side of the dragged row leave it where it is.
  gap.value = at === dragged.value || at === dragged.value + 1 ? null : at
  if (gap.value === null) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
}

function onDragLeave(event: DragEvent): void {
  if (!board.value?.contains(event.relatedTarget as Node | null)) gap.value = null
}

function onDrop(event: DragEvent): void {
  if (dragged.value === null || gap.value === null) return
  event.preventDefault()
  const from = dragged.value
  void moveRow(from, gap.value > from ? gap.value - 1 : gap.value)
}

// The ranked list and the handovers without a rank, drawn by the same row.
function sections(): { heading?: string; items: BoardItem[] }[] {
  const out: { heading?: string; items: BoardItem[] }[] = []
  if (ranked.value.length) out.push({ items: ranked.value })
  if (unlisted.value.length) out.push({ heading: 'Not on the whiteboard', items: unlisted.value })
  return out
}
</script>

<template>
  <div
    ref="board"
    class="whiteboard"
    @dragover="onDragOver"
    @dragleave="onDragLeave"
    @drop="onDrop"
  >
    <AppEmptyState v-if="loading" layout="fill" loading title="Loading..." />
    <AppEmptyState
      v-else-if="!ranked.length && !unlisted.length"
      layout="fill"
      title="No paused tasks."
      detail="A task handed over for later shows here, most important first."
    />
    <template v-else>
      <AppBanner v-if="moveError" tone="danger" class="move-error" @click="moveError = null">{{
        moveError
      }}</AppBanner>
      <section v-for="section in sections()" :key="section.heading ?? 'ranked'">
        <h4 v-if="section.heading" class="section-heading">{{ section.heading }}</h4>
        <div class="board">
          <template v-for="(item, i) in section.items" :key="i">
            <p v-if="item.kind === 'text'" class="text-line">{{ item.text }}</p>
            <div
              v-else
              class="entry"
              :class="{
                dragging: item.row !== undefined && item.row === dragged,
                'drop-above': item.row !== undefined && item.row === gap,
                'drop-below': item.row === rowItems.length - 1 && gap === rowItems.length
              }"
              :data-row="item.row"
            >
              <div class="entry-head">
                <button
                  type="button"
                  class="entry-main"
                  :class="{ missing: item.missing }"
                  :aria-disabled="item.missing || undefined"
                  :draggable="item.row !== undefined"
                  :aria-keyshortcuts="
                    item.row !== undefined ? 'Alt+ArrowUp Alt+ArrowDown' : undefined
                  "
                  @click="item.missing || openFile(project, item.path)"
                  @keydown="onRowKey($event, item)"
                  @dragstart="onDragStart($event, item)"
                >
                  <span
                    v-if="item.row !== undefined"
                    v-tip="'Drag the row to change its priority, or press Alt+Up or Alt+Down on it'"
                    class="drag-handle"
                  >
                    <AppIcon name="dragHandle" :size="14" />
                  </span>
                  <span v-else class="drag-handle" />
                  <span class="rank">{{ item.rank }}</span>
                  <span class="entry-text">
                    <span class="title-line">
                      <span class="title">{{ item.title }}</span>
                      <AppBadge v-if="item.blocked" size="md">Blocked</AppBadge>
                      <AppBadge v-if="item.missing" tone="danger" size="md">File missing</AppBadge>
                    </span>
                    <span v-if="item.summary" class="summary">
                      <template v-for="(part, j) in codeParts(item.summary)" :key="j">
                        <code v-if="part.code">{{ part.text }}</code>
                        <template v-else>{{ part.text }}</template>
                      </template>
                    </span>
                    <span v-if="item.tags.length" class="tags">
                      <span v-for="tag in item.tags" :key="tag">{{ tag }}</span>
                    </span>
                  </span>
                </button>
                <AppIconButton
                  v-if="item.statusHtml"
                  class="expand"
                  size="sm"
                  :icon="expanded[item.path] ? 'chevronDown' : 'chevronRight'"
                  :label="expanded[item.path] ? 'Hide status' : 'Show status'"
                  :aria-expanded="!!expanded[item.path]"
                  @click="toggle(item.path)"
                />
              </div>
              <MarkdownReader
                v-if="item.statusHtml && expanded[item.path]"
                class="status"
                :html="item.statusHtml"
                :doc-path="item.path"
                :open="open"
              />
            </div>
          </template>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.whiteboard {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow-y: auto;
  will-change: scroll-position;
  padding: var(--space-6);
  display: flex;
  flex-direction: column;
  gap: var(--space-6);
}

.section-heading {
  margin-bottom: var(--space-2);
  color: var(--color-fg-secondary);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.board {
  overflow: hidden;
  background: var(--layer-card);
  border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-xl);
}

.board > * + * {
  border-top: 1px solid var(--color-border-subtle);
}

.text-line {
  padding: var(--space-3) var(--space-4);
  color: var(--color-fg-secondary);
  font-size: var(--text-sm);
}

/* The same 2px amber bar a dragged tab shows in a tab strip. It lies over the rows, whose hover
   fill would hide an inset shadow. */
.entry {
  position: relative;
}

.entry.drop-above::before,
.entry.drop-below::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  z-index: 1;
  height: 2px;
  background: var(--color-amber);
  pointer-events: none;
}

.entry.drop-above::before {
  top: 0;
}

.entry.drop-below::after {
  bottom: 0;
}

.entry.dragging {
  opacity: 0.5;
}

.move-error {
  flex-shrink: 0;
  cursor: pointer;
}

.entry-head {
  display: flex;
  align-items: flex-start;
  padding-right: var(--space-3);
  transition: background var(--duration-fast) var(--ease-out);
}

.entry-head:has(.entry-main:hover:not(.missing)) {
  background: var(--layer-raised);
}

.entry-main {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: baseline;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-2) var(--space-3) var(--space-3);
  background: none;
  border: none;
  color: inherit;
  font-family: var(--font-body);
  text-align: left;
  cursor: pointer;
}

.entry-main.missing {
  cursor: default;
}

.entry-main:focus-visible {
  outline: 2px solid var(--color-amber);
  outline-offset: -2px;
  border-radius: var(--radius-md);
}

/* Quiet at rest so the titles lead, and kept as an empty box on a row that cannot move. It takes
   the title's font so that 1lh is the title's line and the icon centers on it. */
.drag-handle {
  font-family: var(--font-display);
  font-size: var(--text-base);
  flex-shrink: 0;
  align-self: flex-start;
  display: flex;
  align-items: center;
  width: 14px;
  height: 1lh;
  margin-right: calc(-1 * var(--space-2));
  color: var(--color-fg-muted);
  cursor: grab;
}

.entry-main:hover .drag-handle,
.entry-main:focus-visible .drag-handle {
  color: var(--color-fg-primary);
}

.rank {
  flex-shrink: 0;
  width: 2ch;
  color: var(--color-fg-muted);
  font-size: var(--text-sm);
  font-variant-numeric: tabular-nums;
  text-align: right;
}

.entry-text {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.title-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--space-2);
}

.title {
  color: var(--color-fg-primary);
  font-family: var(--font-display);
  font-size: var(--text-base);
  font-weight: var(--weight-semibold);
}

.entry-main.missing .title {
  color: var(--color-fg-secondary);
}

.summary {
  max-width: 100ch;
  color: var(--color-fg-secondary);
  font-size: var(--text-sm);
  line-height: var(--leading-normal);
}

.summary code {
  font-family: var(--font-mono);
  font-size: 0.9em;
}

.tags {
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--space-3);
  color: var(--color-fg-muted);
  font-size: var(--text-xs);
}

.expand {
  margin-top: var(--space-2);
}

/* Lines up with the summary, past the row's padding, the drag handle, the two gaps and the rank.
   The ch is the rank's, so it needs the rank's font size. */
.status {
  font-size: var(--text-sm);
  padding-left: calc(var(--space-3) + 14px - var(--space-2) + 2 * var(--space-3) + 2ch);
  padding-top: 0;
}
</style>
