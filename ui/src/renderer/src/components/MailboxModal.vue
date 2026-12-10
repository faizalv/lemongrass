<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { AppModal, AppNavItem } from '@sankasten/ui'
import MailboxConnectionSection from './mailbox/MailboxConnectionSection.vue'
import MailboxContactsSection from './mailbox/MailboxContactsSection.vue'
import MailboxIcon from './mailbox/MailboxIcon.vue'
import MailboxLettersSection from './mailbox/MailboxLettersSection.vue'
import MailboxSyncSection from './mailbox/MailboxSyncSection.vue'
import { ipcErrorMessage } from '../mailboxFormat'
import { mailboxStatus, type MailboxSection } from '../mailboxStatus'
import type { MailboxState } from '../../../preload/types'

const props = defineProps<{
  activeProjectId: string
}>()

const emit = defineEmits<{
  close: []
}>()

const section = ref<MailboxSection>(mailboxStatus.initialSection)
const state = ref<MailboxState | null>(null)
const error = ref('')

const sections: { id: MailboxSection; label: string }[] = [
  { id: 'letters', label: 'Letters' },
  { id: 'contacts', label: 'Contacts' },
  { id: 'sync', label: 'Sync' },
  { id: 'connection', label: 'Connection' }
]

const hasAddressNotice = computed(() =>
  (state.value?.localStatus.notices ?? []).some((n) => !n.dismissed)
)

const activeProjectAhead = computed(
  () => !!mailboxStatus.aheadByProject[props.activeProjectId]?.ahead
)

const connectionNavState = computed((): string | undefined => {
  if (!state.value) return undefined
  const link = state.value.linkStatus
  const local = state.value.localStatus
  if (link.connected) return 'Online'
  if (link.connecting || local.connecting) return 'Connecting'
  if (local.running) return 'Tunnel'
  if (link.configured) return 'Offline'
  return 'Off'
})

watch(
  () => mailboxStatus.initialSection,
  (next) => {
    section.value = next
  }
)

async function refresh(): Promise<void> {
  try {
    state.value = await window.api.mailbox.state()
    error.value = ''
  } catch (err) {
    error.value = ipcErrorMessage(err)
  }
}

function onStateUpdate(next: MailboxState): void {
  state.value = next
  error.value = ''
}

function navigateTo(next: MailboxSection): void {
  section.value = next
}

let unsubChanged: (() => void) | undefined

onMounted(() => {
  void refresh()
  unsubChanged = window.api.mailbox.onChanged(() => void refresh())
})

onUnmounted(() => {
  unsubChanged?.()
})
</script>

<template>
  <AppModal scope="app" size="lg" flush label="Mailbox" @close="emit('close')">
    <div class="settings-layout">
      <aside class="settings-nav">
        <h3 class="settings-nav-title">Mailbox</h3>
        <AppNavItem
          v-for="item in sections"
          :key="item.id"
          :label="item.label"
          :state="item.id === 'connection' ? connectionNavState : undefined"
          :active="section === item.id"
          :count="
            item.id === 'letters' && state && state.unreadCount > 0 ? state.unreadCount : undefined
          "
          :dot="
            item.id === 'contacts' && hasAddressNotice
              ? 'External MCP token used from several addresses'
              : item.id === 'sync' && activeProjectAhead
                ? 'Server is ahead'
                : undefined
          "
          @click="section = item.id"
        >
          <template #icon><MailboxIcon :name="item.id" /></template>
        </AppNavItem>
      </aside>

      <section v-if="!state" class="settings-section">
        <p v-if="error" class="settings-error">{{ error }}</p>
        <p v-else class="settings-text">Loading Mailbox...</p>
      </section>

      <MailboxLettersSection
        v-else-if="section === 'letters'"
        :state="state"
        :active-project-id="activeProjectId"
        :target-project-id="mailboxStatus.targetProjectId"
        :target-mail-id="mailboxStatus.targetMailId"
        @refresh="refresh"
        @navigate="navigateTo"
      />
      <MailboxContactsSection
        v-else-if="section === 'contacts'"
        :state="state"
        @refresh="refresh"
        @state-update="onStateUpdate"
        @navigate="navigateTo"
      />
      <MailboxSyncSection
        v-else-if="section === 'sync'"
        :state="state"
        :active-project-id="activeProjectId"
        :target-project-id="mailboxStatus.targetProjectId"
        @refresh="refresh"
        @navigate="navigateTo"
      />
      <MailboxConnectionSection
        v-else
        :state="state"
        @refresh="refresh"
        @state-update="onStateUpdate"
      />
    </div>
  </AppModal>
</template>
