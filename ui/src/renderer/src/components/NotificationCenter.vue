<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onMounted, reactive, watch } from 'vue'
import { AppButton, AppConfirmButton, AppDisclosure, AppEmptyState, AppIcon } from '@sankasten/ui'
import AgentIcon from './AgentIcon.vue'
import MarkedText from './MarkedText.vue'
import { ageNow } from '../ageClock'
import { askState } from '../asks'
import { formatAge } from '../relativeAge'
import { vaultSession } from '../vaultSession'
import {
  center,
  loadProjects,
  loadWaitingAsks,
  storedRows,
  waitingRows,
  type CenterRow,
  type NoticeCategory
} from '../notifications'

const waiting = computed(() => waitingRows())
const stored = computed(() => storedRows())
const hasUnread = computed(() => center.items.some((item) => !item.read))

const sections: {
  id: NoticeCategory
  label: string
  tone: 'accent' | 'danger' | 'success' | 'neutral'
}[] = [
  { id: 'waiting', label: 'Waiting for you', tone: 'accent' },
  { id: 'alert', label: 'Alerts and stops', tone: 'danger' },
  { id: 'agent', label: 'Agent activity', tone: 'success' },
  { id: 'app', label: 'App and history', tone: 'neutral' }
]

const grouped = computed<Record<NoticeCategory, CenterRow[]>>(() => {
  const buckets: Record<NoticeCategory, CenterRow[]> = {
    waiting: waiting.value,
    alert: [],
    agent: [],
    app: []
  }
  for (const row of stored.value) buckets[row.category].push(row)
  return buckets
})

const open = reactive<Record<NoticeCategory, boolean>>({
  waiting: true,
  alert: true,
  agent: true,
  app: false
})

function markAllRead(): void {
  void window.api.notifications.markRead()
}

function clearAll(): void {
  void window.api.notifications.clear()
}

function age(row: CenterRow): string {
  return formatAge(new Date(row.at).toISOString(), ageNow.value)
}

onMounted(() => {
  loadProjects()
  void loadWaitingAsks()
  if (grouped.value.app.some((row) => row.unread)) open.app = true
})

watch(
  () => [askState.version, askState.count.waiting, vaultSession.unlocked],
  () => void loadWaitingAsks()
)
</script>

<template>
  <div class="center" role="dialog" aria-label="Notifications">
    <div class="center-head">
      <span class="center-title">Notifications</span>
      <AppButton v-if="hasUnread" size="xs" variant="text" @click="markAllRead">
        Mark all read
      </AppButton>
      <AppConfirmButton
        v-if="center.items.length > 0"
        variant="ghost"
        size="xs"
        confirm-label="Click again to clear all"
        @confirm="clearAll"
      >
        Clear
      </AppConfirmButton>
    </div>

    <div class="center-body">
      <template v-for="sec in sections" :key="sec.id">
        <div v-if="grouped[sec.id].length > 0" class="group">
          <AppDisclosure
            v-model:open="open[sec.id]"
            :label="sec.label"
            :count="grouped[sec.id].length"
            count-look="pill"
            :count-tone="sec.tone"
            block
          />

          <div v-if="open[sec.id]" class="group-list">
            <div
              v-for="row in grouped[sec.id]"
              :key="row.key"
              class="row"
              :class="[`cat-${sec.id}`, { unread: row.unread }]"
              role="button"
              tabindex="0"
              @click="row.open()"
              @keydown.enter.prevent="row.open()"
              @keydown.space.prevent="row.open()"
            >
              <span
                v-tip="row.agentTip"
                class="who-slot"
                :class="{
                  closed: row.closed,
                  app: !row.agent
                }"
              >
                <AgentIcon v-if="row.agent" :agent-id="row.agent" :size="14" />
                <AppIcon v-else :name="row.fallbackIcon" :size="13" />
              </span>

              <div class="row-body">
                <div class="row-top">
                  <MarkedText class="row-headline" :parts="row.headline" capitalize />
                  <span class="row-age">{{ age(row) }}</span>
                </div>

                <div v-if="row.tabLabel || row.project" class="row-meta">
                  <span class="meta-text">
                    <MarkedText v-if="row.tabLabel" :parts="row.tabLabel" />
                    <template v-if="row.tabLabel && row.project"> · </template>
                    <template v-if="row.project">{{ row.project }}</template>
                  </span>
                </div>

                <div
                  v-if="row.detail"
                  v-tip="row.detail"
                  class="row-detail"
                  :class="{ mono: row.detailMono }"
                >
                  {{ row.detail }}
                </div>

                <div v-if="row.action" class="row-footer" @click.stop @keydown.stop>
                  <span
                    v-if="row.action.view.kind === 'done'"
                    class="action-status"
                    :class="{ muted: !row.action.view.active }"
                    role="status"
                  >
                    <AppIcon name="check" :size="12" />
                    {{ row.action.view.text }}
                  </span>
                  <span
                    v-else-if="row.action.view.kind === 'pending'"
                    class="action-expired"
                    role="status"
                  >
                    {{ row.action.view.text }}
                  </span>
                  <span v-else-if="row.action.view.kind === 'expired'" class="action-expired">
                    {{ row.action.view.text }}
                  </span>
                  <AppConfirmButton
                    v-else-if="row.action.view.confirm"
                    variant="danger"
                    tone="error"
                    size="xs"
                    :confirm-label="row.action.view.confirm"
                    @confirm="row.action.run()"
                  >
                    {{ row.action.view.label }}
                  </AppConfirmButton>
                  <AppButton v-else size="xs" variant="ghost" @click="row.action.run()">
                    {{ row.action.view.label }}
                  </AppButton>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>

      <AppEmptyState
        v-if="waiting.length === 0 && stored.length === 0"
        size="sm"
        title="Nothing new."
        detail="Decisions, agent events and app events show up in this list."
      />
    </div>
  </div>
</template>

<style scoped>
.center {
  position: absolute;
  top: calc(100% + var(--space-1));
  right: 0;
  z-index: 90;
  width: 400px;
  max-height: 70vh;
  display: flex;
  flex-direction: column;
  background: var(--layer-float);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-xl);
  overflow: hidden;
  -webkit-app-region: no-drag;
  cursor: default;
}

.center-head {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-3) var(--space-3) var(--space-2) var(--space-4);
  border-bottom: 1px solid var(--color-border-subtle);
}

.center-title {
  flex: 1;
  color: var(--color-fg-primary);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.center-body {
  overflow-y: auto;
  will-change: scroll-position;
  padding: var(--space-2);
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.group {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.group-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-left: var(--space-1);
}

.row {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: var(--space-2);
  padding: var(--space-2) var(--space-3) var(--space-2) calc(var(--space-3) + 4px);
  border-radius: var(--radius-md);
  color: var(--color-fg-secondary);
  font-family: var(--font-body);
  font-size: var(--text-xs);
  line-height: 1.4;
  text-align: left;
  cursor: pointer;
  transition: background var(--duration-fast) var(--ease-out);
}

.row::before {
  content: '';
  position: absolute;
  left: 4px;
  top: 8px;
  bottom: 8px;
  width: 3px;
  border-radius: var(--radius-pill);
  background: transparent;
}

.row:hover {
  background: var(--layer-float-hover);
}

.row:focus-visible {
  outline: 2px solid var(--color-fg-accent);
  outline-offset: -2px;
}

.row.unread {
  color: var(--color-fg-primary);
}

.row.cat-waiting {
  /* Muted text reads as secondary on this tint, keeping it above its contrast floor. */
  --color-fg-muted: var(--color-fg-secondary);
  color: var(--color-fg-primary);
  background: var(--color-amber-muted);
}

.row.cat-waiting::before {
  background: var(--color-amber);
}

.row.cat-waiting:hover {
  background: var(--color-surface-3);
}

.row.cat-alert.unread::before {
  background: var(--color-error);
}

.row.cat-agent.unread::before {
  background: var(--color-jade);
}

.row.cat-app.unread::before {
  background: var(--color-info);
}

.who-slot {
  flex-shrink: 0;
  width: 24px;
  height: 24px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-md);
  background: var(--color-surface-1);
  border: 1px solid var(--color-border-subtle);
  color: var(--color-fg-secondary);
}

.row.unread .who-slot {
  color: var(--color-fg-primary);
}

.row.cat-waiting .who-slot {
  background: color-mix(in oklch, var(--color-amber) 18%, var(--color-surface-1));
  border-color: color-mix(in oklch, var(--color-amber) 35%, transparent);
  color: var(--color-amber);
}

.row.cat-alert.unread .who-slot {
  border-color: color-mix(in oklch, var(--color-error) 35%, transparent);
}

.who-slot.app {
  color: var(--color-fg-muted);
}

.row.cat-alert .who-slot.app {
  color: var(--color-error);
}

.who-slot.closed {
  opacity: 0.55;
}

.row-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.row-top {
  display: flex;
  align-items: baseline;
  gap: var(--space-2);
}

.row-headline {
  flex: 1;
  min-width: 0;
  font-weight: var(--weight-medium);
  overflow-wrap: anywhere;
}

.row.unread .row-headline,
.row.cat-waiting .row-headline {
  font-weight: var(--weight-semibold);
}

.row-age {
  flex-shrink: 0;
  color: var(--color-fg-muted);
  font-size: 11px;
  white-space: nowrap;
}

.row-meta {
  display: flex;
  align-items: center;
  min-width: 0;
  color: var(--color-fg-muted);
  font-size: 11px;
}

.meta-text {
  min-width: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.row-detail {
  color: var(--color-fg-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.row-detail.mono {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--color-fg-muted);
}

.row-footer {
  margin-top: 6px;
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.action-status {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--color-jade);
  font-size: 11px;
}

.action-status.muted {
  color: var(--color-fg-muted);
}

.action-expired {
  color: var(--color-fg-muted);
  font-size: 11px;
}
</style>
