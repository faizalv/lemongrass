<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  AppBanner,
  AppButton,
  AppCheckbox,
  AppContextMenu,
  AppEmptyState,
  AppIconButton,
  AppInput,
  AppModal,
  AppNavItem,
  AppSwitcher,
  type MenuItem
} from '@sankasten/ui'
import BiblioTreeItem from './BiblioTreeItem.vue'
import MarkdownEditor from './MarkdownEditor.vue'
import TreeSearchBar from './treeSearch/TreeSearchBar.vue'
import {
  activePath,
  closeUnder,
  flushDocsUnder,
  openFile,
  projectRelativePath,
  retargetDocTabs,
  type ProjectRef
} from '../workspace'
import { biblioExpandedOf } from '../explorerStore'
import { biblioClipboard, clearBiblioClipboard, opErrorText } from '../explorerOps'
import {
  finishCut,
  putTreeFiles,
  refreshSystemFiles,
  systemClipboardSupported,
  systemFiles
} from '../systemFileClipboard'
import { droppedPaths, isOSFileDrag } from '../osFileDrop'
import { isBiblioWriteTarget } from '../../../preload/biblioWriteTarget'
import { FILE_OP_ICONS } from '../fileOpIcons'
import { useBiblioSearch } from '../useBiblioSearch'
import { mailboxStatus, openMailboxModal } from '../mailboxStatus'
import { isBiblioIndex } from '../../../preload/biblioIndex'
import type { BiblioScope } from '../biblioSearch'
import type { BiblioNode, BiblioOpsResult, BiblioTree } from '../../../preload/types'

const props = defineProps<{
  tree: BiblioTree | null
  project: ProjectRef
}>()

const emit = defineEmits<{
  refresh: []
}>()

const selectedPath = computed((): string | null => activePath(props.project.id))

function selectFile(path: string): void {
  openFile(props.project, path)
}

function toggleDir(path: string): void {
  const expanded = biblioExpandedOf(props.project.id)
  if (expanded[path]) delete expanded[path]
  else expanded[path] = true
}

function expandDir(path: string): void {
  biblioExpandedOf(props.project.id)[path] = true
}

const panel = ref<HTMLElement | null>(null)

// A null tree means the project has no biblio/ folder; the main process notices it appear and sends
// biblio:changed, and the refresh here only makes the pane follow at once.
const settingUp = ref(false)
async function setUpBiblio(): Promise<void> {
  settingUp.value = true
  try {
    await window.api.biblio.init(props.project.path)
    emit('refresh')
  } finally {
    settingUp.value = false
  }
}

const search = useBiblioSearch({
  panel,
  nodes: () => props.tree?.children ?? [],
  expanded: () => biblioExpandedOf(props.project.id),
  openFile: selectFile,
  toggleOwn: toggleDir
})

const scopeItems: { id: BiblioScope; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'books', label: 'Books' },
  { id: 'scratchpad', label: 'Scratchpad' },
  { id: 'handover', label: 'Handover' },
  { id: 'laws', label: 'Laws' }
]

function pickScope(id: string): void {
  search.scope.value = id as BiblioScope
}

// The tree refetches when biblio/ changes on disk, and an open search follows it.
watch(
  () => props.tree,
  () => search.refresh()
)

async function archiveScratchpad(taskPath: string): Promise<void> {
  const ok = await window.api.biblio.archiveScratchpad(props.project.path, taskPath)
  if (!ok) return
  closeUnder(props.project, taskPath)
  emit('refresh')
}

// The category folders and the index files stay in place: their menu offers only Copy path and
// Paste. Main refuses them too.
const CATEGORY_PATHS = new Set(['books', 'handover', 'laws', 'scratchpad', 'scratchpad/archive'])

const opError = ref<string | null>(null)
let opErrorTimer: ReturnType<typeof setTimeout> | undefined

function showOpResult(result: BiblioOpsResult): string[] {
  if (!('error' in result)) return result.paths
  opError.value = opErrorText(result.error)
  clearTimeout(opErrorTimer)
  opErrorTimer = setTimeout(() => (opError.value = null), 5000)
  return result.done
}

onBeforeUnmount(() => clearTimeout(opErrorTimer))

const cutPaths = computed((): string[] =>
  biblioClipboard.mode === 'cut' && biblioClipboard.projectPath === props.project.path
    ? biblioClipboard.paths
    : []
)

const hasClipboardFiles = computed(() =>
  systemClipboardSupported
    ? systemFiles.paths.length > 0
    : biblioClipboard.projectPath === props.project.path && biblioClipboard.paths.length > 0
)

function parentOf(path: string): string {
  return path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : ''
}

function folderOf(node: BiblioNode): string {
  return node.type === 'dir' ? node.path : parentOf(node.path)
}

async function cutOrCopy(mode: 'cut' | 'copy', path: string): Promise<void> {
  const error = await putTreeFiles(props.project.path, 'biblio', mode, [path])
  if (error) showOpResult({ error, done: [] })
}

async function paste(destDir: string): Promise<void> {
  if (!isBiblioWriteTarget(destDir)) return
  if (systemClipboardSupported) return pasteSystem(destDir)
  if (!hasClipboardFiles.value) return
  const paths = [...biblioClipboard.paths]
  if (biblioClipboard.mode === 'copy') {
    showOpResult(await window.api.biblio.copy(props.project.path, paths, destDir))
    expandDir(destDir)
    return
  }
  await Promise.all(paths.map((path) => flushDocsUnder(props.project, path)))
  const result = await window.api.biblio.move(props.project.path, paths, destDir)
  const done = showOpResult(result)
  // The move reports the new paths in the order it was given the old ones.
  done.forEach((to, index) => retargetDocTabs(props.project, paths[index], to))
  if (!('error' in result)) clearBiblioClipboard()
  expandDir(destDir)
}

// Files from the system clipboard, put there by either tree, another project or another app. A
// cut moves them, as the file manager that cut them expects.
async function pasteSystem(destDir: string): Promise<void> {
  const files = await refreshSystemFiles(props.project.path)
  if (!files.paths.length) return
  const move = files.mode === 'cut'
  const fromBiblio = files.projectPaths.map((from) =>
    from?.startsWith('biblio/') ? from.slice('biblio/'.length) : null
  )
  if (move) {
    for (const from of fromBiblio) if (from) await flushDocsUnder(props.project, from)
  }
  const result = await window.api.biblio.import(
    props.project.path,
    files.paths,
    destDir,
    move ? 'move' : 'copy'
  )
  const done = showOpResult(result)
  if (move) {
    // The import reports the new paths in the order it was given the old ones.
    done.forEach((to, index) => {
      const from = fromBiblio[index]
      if (from) retargetDocTabs(props.project, from, to)
    })
    if (!('error' in result)) await finishCut(files)
  }
  expandDir(destDir)
}

// Files dragged in from the desktop land only where a paste may: a scratchpad task or a toolbox
// item. Elsewhere the drag is refused with the no-drop cursor.
const dropPath = ref<string | null>(null)
let hoverTimer: ReturnType<typeof setTimeout> | undefined
let hoverDir: string | null = null
const EXPAND_ON_HOVER_MS = 700

function dropTargetOf(event: DragEvent): { dir: string; closedDir: string | null } | null {
  const row = (event.target as HTMLElement | null)?.closest<HTMLElement>('[data-biblio-path]')
  const path = row?.dataset.biblioPath
  if (!row || path === undefined) return null
  const isDir = row.dataset.biblioType === 'dir'
  const dir = isDir ? path : parentOf(path)
  if (!isBiblioWriteTarget(dir)) return null
  const closedDir = isDir && !biblioExpandedOf(props.project.id)[path] ? path : null
  return { dir, closedDir }
}

function hoverOpen(dir: string | null): void {
  if (dir === hoverDir) return
  clearTimeout(hoverTimer)
  hoverDir = dir
  if (dir) hoverTimer = setTimeout(() => expandDir(dir), EXPAND_ON_HOVER_MS)
}

function endTreeDrag(): void {
  dropPath.value = null
  hoverOpen(null)
}

function onTreeDragOver(event: DragEvent): void {
  if (!isOSFileDrag(event) || !event.dataTransfer) return
  event.preventDefault()
  const target = dropTargetOf(event)
  event.dataTransfer.dropEffect = target ? 'copy' : 'none'
  dropPath.value = target?.dir ?? null
  hoverOpen(target?.closedDir ?? null)
}

function onTreeDragLeave(event: DragEvent): void {
  if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null)) {
    endTreeDrag()
  }
}

async function onTreeDrop(event: DragEvent): Promise<void> {
  if (!isOSFileDrag(event)) return
  event.preventDefault()
  const target = dropTargetOf(event)
  endTreeDrag()
  const paths = target ? droppedPaths(event) : []
  if (!target || !paths.length) return
  showOpResult(await window.api.biblio.import(props.project.path, paths, target.dir, 'copy'))
  expandDir(target.dir)
}

onBeforeUnmount(() => clearTimeout(hoverTimer))

async function trash(path: string): Promise<void> {
  await flushDocsUnder(props.project, path)
  showOpResult(await window.api.biblio.trash(props.project.path, [path]))
}

async function copyText(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    return
  }
}

const menu = ref<{ x: number; y: number; node: BiblioNode } | null>(null)

function openMenu(event: MouseEvent, node: BiblioNode): void {
  void refreshSystemFiles()
  menu.value = { x: event.clientX, y: event.clientY, node }
}

const menuItems = computed((): MenuItem[] => {
  const node = menu.value?.node
  if (!node) return []
  const fixed = CATEGORY_PATHS.has(node.path) || isBiblioIndex(node.path)
  const items: MenuItem[] = [{ key: 'copyPath', label: 'Copy path', icon: FILE_OP_ICONS.path }]
  if (!fixed) {
    items.push(
      { key: 'cut', label: 'Cut', icon: FILE_OP_ICONS.cut },
      { key: 'copy', label: 'Copy', icon: FILE_OP_ICONS.copy }
    )
  }
  items.push({
    key: 'paste',
    label: 'Paste',
    icon: FILE_OP_ICONS.paste,
    disabled: !hasClipboardFiles.value || !isBiblioWriteTarget(folderOf(node))
  })
  if (!fixed)
    items.push({ key: 'trash', label: 'Delete', icon: FILE_OP_ICONS.trash, confirm: true })
  return items
})

function onMenuSelect(key: string): void {
  const node = menu.value?.node
  menu.value = null
  if (!node) return
  if (key === 'copyPath') void copyText(projectRelativePath(node.path))
  else if (key === 'cut' || key === 'copy') void cutOrCopy(key, node.path)
  else if (key === 'paste') void paste(folderOf(node))
  else if (key === 'trash') void trash(node.path)
  panel.value?.focus()
}

const showCreateForm = ref(false)
const newTitle = ref('')
const newContent = ref('')
const creating = ref(false)
// Media dropped into the create form before its note exists, keyed by the URL the markdown holds:
// an image as a File, a video as its source path, copied from disk once the note is created.
const pendingImages = new Map<string, File | string>()

function clearPendingImages(): void {
  for (const url of pendingImages.keys()) {
    if (url.startsWith('blob:')) URL.revokeObjectURL(url.split('#')[0])
  }
  pendingImages.clear()
}

async function storePendingImages(notePath: string, content: string): Promise<void> {
  let resolved = content
  for (const [url, source] of pendingImages) {
    if (!resolved.includes(url)) continue
    const result =
      typeof source === 'string'
        ? await window.api.biblio.importScratchpadVideo(props.project.path, notePath, source)
        : await window.api.biblio.saveScratchpadImage(
            props.project.path,
            notePath,
            new Uint8Array(await source.arrayBuffer()),
            source.type
          )
    if ('path' in result) resolved = resolved.replaceAll(url, result.path)
  }
  if (resolved !== content) await window.api.biblio.write(props.project.path, notePath, resolved)
}

// Non-null when the create form targets an existing folder instead of a new task directory.
const createTargetFolder = ref<string | null>(null)

function openCreateForm(): void {
  clearPendingImages()
  newTitle.value = ''
  newContent.value = ''
  createTargetFolder.value = null
  showCreateForm.value = true
}

function openCreateFileForm(folderPath: string): void {
  clearPendingImages()
  newTitle.value = ''
  newContent.value = ''
  createTargetFolder.value = folderPath
  showCreateForm.value = true
}

function cancelCreate(): void {
  clearPendingImages()
  showCreateForm.value = false
}

async function submitCreate(): Promise<void> {
  if (!newTitle.value.trim() || creating.value) return
  creating.value = true
  const path = createTargetFolder.value
    ? await window.api.biblio.createScratchpadFile(
        props.project.path,
        createTargetFolder.value,
        newTitle.value,
        newContent.value
      )
    : await window.api.biblio.createScratchpad(props.project.path, newTitle.value, newContent.value)
  if (path) await storePendingImages(path, newContent.value)
  creating.value = false
  if (!path) return
  clearPendingImages()
  showCreateForm.value = false
  emit('refresh')
  selectFile(path)
}
</script>

<template>
  <div ref="panel" class="biblio-view" tabindex="0" @keydown="search.onPanelKeydown">
    <div class="biblio-head">
      <span class="head-label">biblio</span>
      <AppIconButton
        size="sm"
        tone="accent"
        icon="search"
        label="Search"
        title="Search (or start typing)"
        :pressed="search.open.value"
        @click="search.show()"
      />
    </div>
    <div class="tree-scroll">
      <AppNavItem
        v-if="tree?.toc"
        class="toc-item"
        size="sm"
        label="Table of Content"
        :active="tree.toc.path === selectedPath"
        @click="selectFile(tree.toc.path)"
      >
        <template #icon>
          <svg
            viewBox="0 0 14 14"
            fill="none"
            stroke="currentColor"
            stroke-width="1.2"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <line x1="2" y1="3" x2="12" y2="3" />
            <line x1="2" y1="7" x2="12" y2="7" />
            <line x1="2" y1="11" x2="8" y2="11" />
          </svg>
        </template>
      </AppNavItem>

      <TreeSearchBar
        v-if="search.open.value"
        :search="search"
        :status="search.status.value"
        placeholder="Search biblio"
      >
        <div class="search-options">
          <AppSwitcher
            size="sm"
            :items="scopeItems"
            :active-id="search.scope.value"
            placeholder="Scope"
            empty-text="No scopes."
            @select="pickScope"
          />
          <AppCheckbox
            size="sm"
            :checked="search.includeArchive.value"
            @click="search.includeArchive.value = !search.includeArchive.value"
          >
            Include archive
          </AppCheckbox>
        </div>
      </TreeSearchBar>

      <AppBanner
        v-if="mailboxStatus.aheadByProject[project.id]?.ahead"
        tone="info"
        class="sync-ahead-hint"
      >
        Server is ahead.
        <template #actions>
          <AppButton
            size="xs"
            variant="ghost"
            @click="openMailboxModal({ section: 'sync', projectId: project.id })"
          >
            Sync
          </AppButton>
        </template>
      </AppBanner>

      <AppBanner v-if="opError" tone="danger" class="op-error" @click="opError = null">{{
        opError
      }}</AppBanner>

      <div
        class="tree-groups"
        @dragover="onTreeDragOver"
        @dragleave="onTreeDragLeave"
        @drop="onTreeDrop"
      >
        <template v-if="tree?.children?.length">
          <BiblioTreeItem
            v-for="child in search.result.value?.tree ?? tree.children"
            :key="child.path"
            :node="child"
            :selected-path="selectedPath"
            :depth="0"
            :expanded-paths="search.expandedPaths.value"
            :matches="search.result.value?.matches"
            :cursor-path="search.cursorPath.value"
            :no-match="search.result.value?.noMatch"
            :cut-paths="cutPaths"
            :drop-path="dropPath"
            @select="selectFile"
            @toggle="search.toggle"
            @expand="expandDir"
            @add-scratchpad="openCreateForm"
            @add-scratchpad-file="openCreateFileForm"
            @archive-scratchpad="archiveScratchpad"
            @menu="openMenu"
          />
        </template>
        <AppEmptyState
          v-else-if="tree === null"
          class="tree-empty"
          size="sm"
          title="No biblio/ in this project yet."
          detail="It keeps plans, laws, handovers and books beside the code."
        >
          <template #action>
            <AppButton variant="primary" size="sm" :busy="settingUp" @click="setUpBiblio">
              Set up biblio
            </AppButton>
          </template>
        </AppEmptyState>
        <AppEmptyState v-else class="tree-empty" size="sm" title="Nothing in biblio/ yet." />
      </div>
    </div>

    <Teleport to="body">
      <AppContextMenu
        v-if="menu"
        :x="menu.x"
        :y="menu.y"
        :items="menuItems"
        @select="onMenuSelect"
        @close="menu = null"
      />
    </Teleport>

    <AppModal
      v-if="showCreateForm"
      scope="app"
      size="md"
      :title="createTargetFolder ? 'New file' : 'New scratchpad'"
      @close="cancelCreate"
    >
      <AppInput
        v-model="newTitle"
        type="text"
        placeholder="Title"
        autofocus
        @keydown.enter="submitCreate"
      />
      <MarkdownEditor
        v-model="newContent"
        @image-pending="(url, source) => pendingImages.set(url, source)"
      />
      <template #footer>
        <AppButton @click="cancelCreate">Cancel</AppButton>
        <AppButton variant="primary" :disabled="!newTitle.trim() || creating" @click="submitCreate">
          {{ creating ? 'Creating...' : 'Create' }}
        </AppButton>
      </template>
    </AppModal>
  </div>
</template>

<style scoped>
.biblio-view {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  outline: none;
}

.biblio-head {
  display: flex;
  align-items: center;
  gap: 2px;
  padding: var(--space-2) var(--space-3) var(--space-1) var(--space-3);
}

.head-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--color-fg-secondary);
  font-size: var(--text-xs);
  font-weight: var(--weight-semibold);
}

.tree-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  will-change: scroll-position;
  padding: var(--space-3) var(--space-2) var(--space-4);
}

.toc-item {
  margin-bottom: var(--space-3);
}

.search-options {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
  padding: 0 var(--space-1);
}

.op-error {
  margin: 0 0 var(--space-2);
  cursor: pointer;
}

.tree-groups {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.tree-empty {
  margin: var(--space-2);
}
</style>
