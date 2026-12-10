<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
  AppBanner,
  AppButton,
  AppChip,
  AppConfirmButton,
  AppEmptyState,
  AppInput,
  AppProgressLine,
  AppSwitcher
} from '@sankasten/ui'
import sankastenLinkMark from '../../assets/sankasten-link.svg'
import { conflictKindLabel, formatBytes, formatWhen, ipcErrorMessage } from '../../mailboxFormat'
import {
  applySyncProgress,
  clearSyncProgress,
  mailboxStatus,
  setProjectSyncAhead,
  type MailboxSection
} from '../../mailboxStatus'
import type {
  MailboxObjectView,
  MailboxState,
  MailboxSyncAutoMatch,
  MailboxSyncProgress,
  MailboxSyncResult,
  MailboxSyncStatus
} from '../../../../preload/types'

const props = defineProps<{
  state: MailboxState
  activeProjectId: string
  targetProjectId?: string | null
}>()

const emit = defineEmits<{
  refresh: []
  navigate: [section: MailboxSection]
}>()

const selectedProjectId = ref<string>(
  props.targetProjectId || props.activeProjectId || props.state.projects[0]?.projectId || ''
)

const syncStatus = ref<MailboxSyncStatus | null>(null)
const objects = ref<MailboxObjectView[]>([])
const autoMatch = ref<MailboxSyncAutoMatch | null>(null)
const pickedObjectId = ref<string | null>(null)
const createObjectName = ref('')
const lastResult = ref<MailboxSyncResult | null>(null)
const loaded = ref(false)
const busy = ref(false)
const syncingRun = ref(false)
const error = ref('')

const projectItems = computed(() =>
  props.state.projects.map((p) => ({ id: p.projectId, label: p.name }))
)

const selectedProject = computed(() =>
  props.state.projects.find((p) => p.projectId === selectedProjectId.value)
)

const availableObjects = computed(() =>
  objects.value
    .filter((o) => !o.attachedProjectId || o.attachedProjectId === selectedProjectId.value)
    .map((o) => ({
      id: o.id,
      label: o.name || o.id,
      hint: o.origin || `v${o.latest}`
    }))
)

const hasBlockingConflicts = computed(() =>
  (syncStatus.value?.conflicts ?? []).some((c) => c.kind === 'content' || c.kind === 'binary')
)

const liveProgress = computed<MailboxSyncProgress | null>(() => {
  if (!selectedProjectId.value) return null
  return (
    mailboxStatus.syncProgressByProject[selectedProjectId.value] ??
    syncStatus.value?.progress ??
    null
  )
})

const isSyncRunning = computed(() => {
  if (syncingRun.value) return true
  if (syncStatus.value?.syncing) return true
  const phase = liveProgress.value?.phase
  return phase === 'scanning' || phase === 'pulling' || phase === 'uploading' || phase === 'pushing'
})

const progressValue = computed<number | null>(() => {
  const p = liveProgress.value
  if (!p || p.total <= 0) return null
  if (p.phase !== 'uploading' && p.phase !== 'pulling') return null
  return Math.min(1, Math.max(0, p.done / p.total))
})

const progressLabel = computed((): string => {
  const p = liveProgress.value
  if (!p) return 'Starting sync...'
  switch (p.phase) {
    case 'scanning':
      return 'Scanning biblio files...'
    case 'pulling':
      return p.total > 0
        ? `Downloading blobs (${p.done} of ${p.total})...`
        : 'Pulling remote changes...'
    case 'uploading':
      return p.total > 0 ? `Uploading blobs (${p.done} of ${p.total})...` : 'Uploading blobs...'
    case 'pushing':
      return 'Pushing new version...'
    default:
      return 'Syncing...'
  }
})

const activeSyncError = computed(() => error.value || syncStatus.value?.lastError || '')

async function loadSync(): Promise<void> {
  if (
    !props.state.linkStatus.configured ||
    props.state.linkStatus.daemonDown ||
    !selectedProjectId.value
  ) {
    syncStatus.value = null
    loaded.value = false
    return
  }
  error.value = ''
  try {
    const [status, objList] = await Promise.all([
      window.api.mailbox.syncStatus(selectedProjectId.value),
      window.api.mailbox.objectsList()
    ])
    syncStatus.value = status
    objects.value = objList
    if (status.syncing && status.progress) {
      applySyncProgress(status.progress)
    } else if (!status.syncing && !syncingRun.value) {
      clearSyncProgress(selectedProjectId.value)
    }
    setProjectSyncAhead(selectedProjectId.value, {
      ahead: status.ahead,
      localBase: status.localBase,
      serverLatest: status.serverLatest ?? status.localBase
    })
    if (!status.attached) {
      createObjectName.value = selectedProject.value?.name ?? ''
      autoMatch.value = await window.api.mailbox
        .syncAutoMatch(selectedProjectId.value)
        .catch(() => null)
      pickedObjectId.value = autoMatch.value?.match?.id ?? null
    } else {
      autoMatch.value = null
    }
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    loaded.value = true
  }
}

watch([selectedProjectId, () => props.state.linkStatus.configured], () => {
  lastResult.value = null
  syncStatus.value = null
  error.value = ''
  loaded.value = false
  void loadSync()
})

watch(
  () => liveProgress.value?.phase,
  (phase) => {
    if (!selectedProjectId.value || syncingRun.value) return
    if (phase === 'done') {
      clearSyncProgress(selectedProjectId.value)
      void loadSync()
      emit('refresh')
    } else if (phase === 'error') {
      error.value = liveProgress.value?.error || 'Sync failed.'
      clearSyncProgress(selectedProjectId.value)
      void loadSync()
    }
  }
)

onMounted(() => void loadSync())

async function attachExisting(objectId: string): Promise<void> {
  if (!selectedProjectId.value || !objectId) return
  busy.value = true
  error.value = ''
  try {
    syncStatus.value = await window.api.mailbox.syncAttach(selectedProjectId.value, objectId)
    await loadSync()
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function createAndAttach(): Promise<void> {
  const name = createObjectName.value.trim()
  if (!selectedProjectId.value || !name) {
    error.value = 'Enter an object name.'
    return
  }
  busy.value = true
  error.value = ''
  try {
    syncStatus.value = await window.api.mailbox.syncAttach(selectedProjectId.value, undefined, name)
    await loadSync()
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function detach(): Promise<void> {
  if (!selectedProjectId.value) return
  busy.value = true
  error.value = ''
  try {
    await window.api.mailbox.syncDetach(selectedProjectId.value)
    lastResult.value = null
    setProjectSyncAhead(selectedProjectId.value, null)
    await loadSync()
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function runSync(): Promise<void> {
  if (!selectedProjectId.value || isSyncRunning.value) return
  const projectId = selectedProjectId.value
  syncingRun.value = true
  error.value = ''
  clearSyncProgress(projectId)
  try {
    lastResult.value = await window.api.mailbox.syncRun(projectId)
    clearSyncProgress(projectId)
    await loadSync()
    emit('refresh')
  } catch (err) {
    clearSyncProgress(projectId)
    error.value = ipcErrorMessage(err)
    await loadSync()
  } finally {
    syncingRun.value = false
  }
}

function dismissError(): void {
  error.value = ''
}
</script>

<template>
  <section
    class="settings-section"
    :class="{ 'settings-section--fixed': !state.linkStatus.configured }"
  >
    <div class="sync-header">
      <h4 class="settings-title">Sync</h4>
      <div v-if="state.linkStatus.configured" class="sync-project-picker">
        <AppSwitcher
          size="sm"
          framed
          searchable
          :items="projectItems"
          :active-id="selectedProjectId"
          placeholder="Project"
          empty-text="No projects"
          @select="(id) => (selectedProjectId = id)"
        />
      </div>
    </div>

    <div v-if="!state.linkStatus.configured" class="gate-fill">
      <img class="link-mark-lg" :src="sankastenLinkMark" alt="" width="36" height="36" />
      <p class="gate-title">Sankasten Link required</p>
      <p class="gate-detail">
        Connect Sankasten Link to keep each project's biblio folder in step across your devices.
      </p>
      <AppButton size="sm" variant="primary" @click="emit('navigate', 'connection')">
        Open Connection
      </AppButton>
    </div>

    <template v-else>
      <AppBanner v-if="activeSyncError && !isSyncRunning" tone="danger" title="Sync failed">
        {{ activeSyncError }}
        <template #actions>
          <AppButton
            v-if="syncStatus?.attached"
            size="xs"
            variant="primary"
            :busy="isSyncRunning"
            @click="runSync"
          >
            Retry
          </AppButton>
          <AppButton v-if="error" size="xs" variant="ghost" @click="dismissError">
            Dismiss
          </AppButton>
        </template>
      </AppBanner>

      <AppEmptyState v-if="!loaded && !syncStatus" size="sm" loading title="Loading sync status" />

      <template v-else-if="syncStatus && !syncStatus.attached">
        <div class="sync-card">
          <div class="sync-title-row">
            <img class="link-mark" :src="sankastenLinkMark" alt="" width="18" height="18" />
            <h5 class="sync-card-title">Attach object</h5>
          </div>
          <p v-if="syncStatus.origin" class="sync-origin">
            <code class="mono-inline">{{ syncStatus.origin }}</code>
          </p>

          <AppBanner v-if="autoMatch?.match" tone="info" title="Origin match found">
            {{ autoMatch.match.name }} (v{{ autoMatch.match.latest }})
            <template #actions>
              <AppButton
                size="xs"
                variant="primary"
                :busy="busy"
                @click="attachExisting(autoMatch.match!.id)"
              >
                Attach
              </AppButton>
            </template>
          </AppBanner>

          <div class="settings-fields">
            <div class="settings-field">
              <span>Existing</span>
              <AppSwitcher
                framed
                searchable
                :items="availableObjects"
                :active-id="pickedObjectId"
                placeholder="Choose object"
                empty-text="No unattached objects"
                @select="(id) => (pickedObjectId = id)"
              />
            </div>
            <AppButton
              variant="ghost"
              :busy="busy"
              :disabled="!pickedObjectId"
              @click="pickedObjectId && attachExisting(pickedObjectId)"
            >
              Attach
            </AppButton>
          </div>

          <div class="settings-fields">
            <label class="settings-field">
              New object
              <AppInput
                v-model="createObjectName"
                class="settings-input"
                type="text"
                maxlength="64"
                placeholder="Object name"
                @keydown.enter="createAndAttach"
              />
            </label>
            <AppButton variant="primary" :busy="busy" @click="createAndAttach">
              Create and attach
            </AppButton>
          </div>
        </div>
      </template>

      <template v-else-if="syncStatus">
        <AppBanner v-if="syncStatus.ahead && !isSyncRunning" tone="info" title="Server is ahead">
          v{{ syncStatus.localBase }} local, v{{ syncStatus.serverLatest }} remote.
          <template #actions>
            <AppButton size="xs" variant="primary" :busy="isSyncRunning" @click="runSync">
              Sync now
            </AppButton>
          </template>
        </AppBanner>

        <div class="sync-card">
          <div class="sync-actions-row">
            <div class="sync-title-row">
              <img class="link-mark" :src="sankastenLinkMark" alt="" width="18" height="18" />
              <span class="settings-row-title">
                {{ syncStatus.objectName || syncStatus.objectId }}
              </span>
              <span class="settings-badge ok">Attached</span>
            </div>
            <div class="sync-buttons">
              <AppButton variant="primary" :busy="isSyncRunning" @click="runSync">Sync</AppButton>
              <AppConfirmButton
                :key="syncStatus.projectId"
                variant="ghost"
                size="md"
                confirm-label="Click again to detach object"
                :disabled="busy || isSyncRunning"
                @confirm="detach"
              >
                Detach
              </AppConfirmButton>
            </div>
          </div>

          <div v-if="isSyncRunning" class="sync-progress">
            <AppProgressLine tone="jade" :label="progressLabel" :value="progressValue" />
            <span class="sync-progress-text">{{ progressLabel }}</span>
          </div>

          <dl class="settings-facts">
            <dt>Object ID</dt>
            <dd>
              <code class="mono-inline">{{ syncStatus.objectId }}</code>
            </dd>
            <template v-if="syncStatus.origin">
              <dt>Origin</dt>
              <dd>
                <code class="mono-inline">{{ syncStatus.origin }}</code>
              </dd>
            </template>
            <dt>Version</dt>
            <dd>
              v{{ syncStatus.localBase }}
              <template v-if="syncStatus.serverLatest !== undefined">
                (server v{{ syncStatus.serverLatest }})
              </template>
            </dd>
            <dt>Last sync</dt>
            <dd>{{ formatWhen(syncStatus.lastSyncAt) }}</dd>
          </dl>

          <p v-if="lastResult" class="sync-summary">
            v{{ lastResult.newBase }}: {{ lastResult.uploadedBlobs }} uploaded,
            {{ lastResult.downloadedBlobs }} downloaded.
          </p>
        </div>

        <template v-if="syncStatus.conflicts.length > 0">
          <AppBanner :tone="hasBlockingConflicts ? 'danger' : 'warning'" title="Merge conflicts">
            {{
              hasBlockingConflicts
                ? 'Resolve content and binary conflicts locally before pushing.'
                : 'Delete and modify conflicts kept the changed file locally.'
            }}
          </AppBanner>
          <ul class="settings-rows">
            <li v-for="c in syncStatus.conflicts" :key="c.path" class="settings-row">
              <AppChip :tone="c.kind === 'delete-modify' ? 'default' : 'danger'">
                {{ conflictKindLabel(c.kind) }}
              </AppChip>
              <span class="settings-row-meta">{{ c.path }}</span>
              <span v-if="c.theirsPath" class="settings-row-meta">{{ c.theirsPath }}</span>
            </li>
          </ul>
        </template>

        <template v-if="syncStatus.skippedFiles.length > 0">
          <AppBanner tone="warning" title="Skipped files over 50 MB" />
          <ul class="settings-rows">
            <li v-for="f in syncStatus.skippedFiles" :key="f.path" class="settings-row">
              <span class="settings-row-meta">{{ f.path }}</span>
              <span class="settings-badge">{{ formatBytes(f.size) }}</span>
            </li>
          </ul>
        </template>
      </template>
    </template>
  </section>
</template>

<style scoped>
.sync-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
  padding-right: var(--space-6);
}

.sync-project-picker {
  min-width: 190px;
}

.gate-fill {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--space-1);
  min-height: 220px;
  text-align: center;
}

.link-mark-lg {
  display: block;
  margin-bottom: var(--space-2);
  border-radius: 7px;
}

.link-mark {
  display: block;
  flex-shrink: 0;
  border-radius: 3px;
}

.gate-title {
  margin: 0;
  color: var(--color-fg-secondary);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
}

.gate-detail {
  max-width: 400px;
  margin: 0 0 var(--space-3);
  color: var(--color-fg-muted);
  font-size: var(--text-xs);
  line-height: 1.5;
}

.sync-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding: var(--space-4);
  background: var(--layer-raised);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-lg);
}

.sync-card-title {
  margin: 0;
  color: var(--color-fg-primary);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.sync-origin {
  margin: 0;
}

.sync-actions-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
  flex-wrap: wrap;
}

.sync-title-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.sync-buttons {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.mono-inline {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--color-fg-primary);
  user-select: text;
}

.sync-summary {
  margin: 0;
  color: var(--color-success);
  font-size: var(--text-xs);
}

.sync-progress {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.sync-progress-text {
  color: var(--color-fg-secondary);
  font-size: var(--text-xs);
}
</style>
