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
  AppSwitcher
} from '@sankasten/ui'
import {
  conflictKindLabel,
  formatBytes,
  formatWhen,
  ipcErrorMessage
} from '../../mailboxFormat'
import { setProjectSyncAhead } from '../../mailboxStatus'
import type {
  MailboxObjectView,
  MailboxState,
  MailboxSyncAutoMatch,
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
const loading = ref(false)
const busy = ref(false)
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

async function loadSync(): Promise<void> {
  if (!props.state.linkStatus.configured || props.state.linkStatus.daemonDown || !selectedProjectId.value) {
    syncStatus.value = null
    return
  }
  loading.value = true
  error.value = ''
  try {
    const [status, objList] = await Promise.all([
      window.api.mailbox.syncStatus(selectedProjectId.value),
      window.api.mailbox.objectsList()
    ])
    syncStatus.value = status
    objects.value = objList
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
    loading.value = false
  }
}

watch([selectedProjectId, () => props.state.linkStatus.configured], () => {
  lastResult.value = null
  void loadSync()
})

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
    error.value = 'Enter an object name to create and attach.'
    return
  }
  busy.value = true
  error.value = ''
  try {
    syncStatus.value = await window.api.mailbox.syncAttach(
      selectedProjectId.value,
      undefined,
      name
    )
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
  if (!selectedProjectId.value) return
  busy.value = true
  error.value = ''
  try {
    lastResult.value = await window.api.mailbox.syncRun(selectedProjectId.value)
    await loadSync()
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="settings-section">
    <div class="sync-header">
      <h4 class="settings-title">Project Sync</h4>
      <div class="sync-project-picker">
        <AppSwitcher
          size="sm"
          framed
          :items="projectItems"
          :active-id="selectedProjectId"
          placeholder="Pick a project"
          empty-text="No projects registered."
          @select="(id) => (selectedProjectId = id)"
        />
      </div>
    </div>

    <p class="settings-text">
      Keeps each project's biblio folder and mailbox in step across your devices through a Sankasten
      Link object. Files over 50 MB are skipped without modifying them.
    </p>

    <AppEmptyState
      v-if="!state.linkStatus.configured"
      title="Sankasten Link is not connected."
      detail="Join Link in Transports to attach and sync project biblio folders."
    />

    <template v-else>
      <p v-if="error" class="settings-error">{{ error }}</p>
      <p v-if="syncStatus?.lastError" class="settings-error">{{ syncStatus.lastError }}</p>

      <p v-if="loading && !syncStatus" class="settings-text">Loading sync status...</p>

      <template v-else-if="syncStatus && !syncStatus.attached">
        <div class="sync-card">
          <h5 class="settings-subtitle">Attach a Link object</h5>
          <p v-if="syncStatus.origin" class="settings-text">
            Git origin: <code class="mono-inline">{{ syncStatus.origin }}</code>
          </p>

          <AppBanner
            v-if="autoMatch?.match"
            tone="info"
            title="Matching object found by git origin"
          >
            {{ autoMatch.match.name }} (version {{ autoMatch.match.latest }}) matches this project.
            <template #actions>
              <AppButton
                size="xs"
                variant="primary"
                :busy="busy"
                @click="attachExisting(autoMatch.match!.id)"
              >
                Attach matched
              </AppButton>
            </template>
          </AppBanner>

          <div class="settings-fields">
            <div class="settings-field">
              <span>Attach an existing object</span>
              <AppSwitcher
                framed
                searchable
                :items="availableObjects"
                :active-id="pickedObjectId"
                placeholder="Choose an unattached object"
                empty-text="No unattached objects on this account."
                @select="(id) => (pickedObjectId = id)"
              />
            </div>
            <AppButton
              variant="ghost"
              :busy="busy"
              :disabled="!pickedObjectId"
              @click="pickedObjectId && attachExisting(pickedObjectId)"
            >
              Attach selected
            </AppButton>
          </div>

          <div class="settings-fields">
            <label class="settings-field">
              Or create a new object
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
        <AppBanner v-if="syncStatus.ahead" tone="info" title="Server is ahead">
          Remote version {{ syncStatus.serverLatest }} is newer than local base version
          {{ syncStatus.localBase }}. Sync to pull and merge changes.
          <template #actions>
            <AppButton size="xs" variant="primary" :busy="busy" @click="runSync">Sync now</AppButton>
          </template>
        </AppBanner>

        <div class="sync-card">
          <div class="sync-actions-row">
            <div class="sync-title-row">
              <span class="settings-row-title">{{ syncStatus.objectName || syncStatus.objectId }}</span>
              <span class="settings-badge ok">Attached</span>
            </div>
            <div class="sync-buttons">
              <AppButton variant="primary" :busy="busy" @click="runSync">Sync</AppButton>
              <AppConfirmButton
                :key="syncStatus.projectId"
                variant="danger"
                size="md"
                confirm-label="Click again to detach object"
                :disabled="busy"
                @confirm="detach"
              >
                Detach
              </AppConfirmButton>
            </div>
          </div>

          <dl class="settings-facts">
            <dt>Object ID</dt>
            <dd><code class="mono-inline">{{ syncStatus.objectId }}</code></dd>
            <template v-if="syncStatus.origin">
              <dt>Origin</dt>
              <dd><code class="mono-inline">{{ syncStatus.origin }}</code></dd>
            </template>
            <dt>Version</dt>
            <dd>
              Local base {{ syncStatus.localBase }}
              <template v-if="syncStatus.serverLatest !== undefined">
                , server {{ syncStatus.serverLatest }}
              </template>
            </dd>
            <dt>Last sync</dt>
            <dd>{{ formatWhen(syncStatus.lastSyncAt) }}</dd>
          </dl>

          <p v-if="lastResult" class="sync-summary">
            Sync finished at version {{ lastResult.newBase }}. Uploaded
            {{ lastResult.uploadedBlobs }} blobs, downloaded {{ lastResult.downloadedBlobs }} blobs.
          </p>
        </div>

        <template v-if="syncStatus.conflicts.length > 0">
          <AppBanner
            :tone="hasBlockingConflicts ? 'danger' : 'warning'"
            title="Merge conflicts in biblio"
          >
            {{
              hasBlockingConflicts
                ? 'Push is blocked until content and binary conflicts are resolved locally.'
                : 'Delete and modify conflicts kept the changed file locally.'
            }}
          </AppBanner>
          <ul class="settings-rows">
            <li v-for="c in syncStatus.conflicts" :key="c.path" class="settings-row">
              <AppChip :tone="c.kind === 'delete-modify' ? 'default' : 'danger'">
                {{ conflictKindLabel(c.kind) }}
              </AppChip>
              <span class="settings-row-meta">{{ c.path }}</span>
              <span v-if="c.theirsPath" class="settings-row-meta">
                Their copy: {{ c.theirsPath }}
              </span>
            </li>
          </ul>
        </template>

        <template v-if="syncStatus.skippedFiles.length > 0">
          <AppBanner tone="warning" title="Files over 50 MB were skipped">
            These files were left untouched on disk and excluded from sync.
          </AppBanner>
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

.sync-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding: var(--space-4);
  background: var(--layer-raised);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-lg);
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
</style>
