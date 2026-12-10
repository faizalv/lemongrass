<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import {
  AppButton,
  AppCheckbox,
  AppConfirmButton,
  AppDisclosure,
  AppEmptyState,
  AppInput
} from '@sankasten/ui'
import { ipcErrorMessage } from '../../mailboxFormat'
import type {
  MailboxContact,
  MailboxPostcode,
  MailboxState
} from '../../../../preload/types'

const props = defineProps<{
  state: MailboxState
}>()

const emit = defineEmits<{
  refresh: []
}>()

const identifier = ref('')
const contacts = ref<MailboxContact[]>([])
const postcodes = ref<MailboxPostcode[]>([])
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const openPeer = reactive<Record<string, boolean>>({})

const projectById = computed(
  () => new Map(props.state.projects.map((p) => [p.projectId, p]))
)

const postcodeByProjectId = computed(() => {
  const map = new Map<string, MailboxPostcode>()
  for (const pc of postcodes.value) {
    if (pc.projectId) map.set(pc.projectId, pc)
  }
  return map
})

const projectsWithoutPostcode = computed(() =>
  props.state.projects.filter((p) => !postcodeByProjectId.value.has(p.projectId))
)

async function load(): Promise<void> {
  if (!props.state.linkStatus.configured || props.state.linkStatus.daemonDown) {
    contacts.value = []
    postcodes.value = []
    return
  }
  loading.value = true
  error.value = ''
  try {
    const [cList, pList] = await Promise.all([
      window.api.mailbox.contactsList(),
      window.api.mailbox.postcodesList()
    ])
    contacts.value = cList
    postcodes.value = pList
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    loading.value = false
  }
}

watch(
  () => props.state.linkStatus.configured,
  () => void load()
)

onMounted(() => void load())

async function addContact(): Promise<void> {
  const value = identifier.value.trim()
  if (!value) {
    error.value = 'Enter an email address or Link account ID.'
    return
  }
  busy.value = true
  error.value = ''
  try {
    const isEmail = value.includes('@')
    await window.api.mailbox.contactAdd(isEmail ? value : undefined, isEmail ? undefined : value)
    identifier.value = ''
    await load()
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function removeContact(peer: string): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    await window.api.mailbox.contactRemove(peer)
    await load()
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function togglePostcodeShare(postcode: MailboxPostcode, peer: string): Promise<void> {
  const shared = postcode.sharedWith.includes(peer)
  busy.value = true
  error.value = ''
  try {
    if (shared) {
      await window.api.mailbox.postcodeRevoke(postcode.id, peer)
    } else {
      await window.api.mailbox.postcodeShare(postcode.id, peer)
    }
    await load()
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function ensurePostcode(projectId: string): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    await window.api.mailbox.postcodeEnsure(projectId)
    await load()
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

function postcodeLabel(pc: MailboxPostcode): string {
  const proj = pc.projectId ? projectById.value.get(pc.projectId) : undefined
  return proj ? `${proj.name} (${pc.id})` : `${pc.label} (${pc.id})`
}
</script>

<template>
  <section class="settings-section">
    <h4 class="settings-title">Contacts</h4>
    <p class="settings-text">
      Add contacts by email or account ID. Once paired mutually, choose which project postcodes each
      contact can mail.
    </p>

    <AppEmptyState
      v-if="!state.linkStatus.configured"
      title="Sankasten Link is not connected."
      detail="Join Link in Transports to pair contacts and share project postcodes."
    />

    <template v-else>
      <p v-if="error" class="settings-error">{{ error }}</p>

      <div class="settings-add">
        <AppInput
          v-model="identifier"
          class="settings-input"
          type="text"
          spellcheck="false"
          placeholder="Email address or Link account ID"
          @keydown.enter="addContact"
        />
        <AppButton variant="primary" :busy="busy" @click="addContact">Add contact</AppButton>
      </div>

      <p v-if="loading && contacts.length === 0" class="settings-text">Loading contacts...</p>
      <p v-else-if="contacts.length === 0" class="settings-text">No contacts yet.</p>

      <div v-else class="contacts-list">
        <div v-for="contact in contacts" :key="contact.peer" class="contact-card">
          <div class="contact-head">
            <div class="contact-identity">
              <span class="settings-row-title">
                {{ contact.name || contact.email || contact.peer }}
              </span>
              <span class="settings-badge" :class="{ ok: contact.paired }">
                {{ contact.paired ? 'Paired' : 'Pending' }}
              </span>
              <span class="settings-row-meta">
                {{ contact.email ? `${contact.email} ` : '' }}{{ contact.peer }}
              </span>
            </div>
            <AppConfirmButton
              :key="contact.peer"
              variant="danger"
              size="xs"
              confirm-label="Click again to remove contact"
              :disabled="busy"
              @confirm="removeContact(contact.peer)"
            >
              Remove
            </AppConfirmButton>
          </div>

          <AppDisclosure
            v-if="contact.paired"
            :open="!!openPeer[contact.peer]"
            label="Shared postcodes"
            :count="postcodes.filter((p) => p.sharedWith.includes(contact.peer)).length"
            @update:open="(val) => (openPeer[contact.peer] = val)"
          >
            <div class="postcode-toggles">
              <p v-if="postcodes.length === 0" class="settings-text">
                No project postcodes exist yet. Projects with a git origin create one automatically.
              </p>
              <AppCheckbox
                v-for="pc in postcodes"
                :key="pc.id"
                size="sm"
                :checked="pc.sharedWith.includes(contact.peer)"
                :disabled="busy"
                @click="togglePostcodeShare(pc, contact.peer)"
              >
                {{ postcodeLabel(pc) }}
              </AppCheckbox>
            </div>
          </AppDisclosure>
        </div>
      </div>

      <template v-if="projectsWithoutPostcode.length > 0">
        <h5 class="settings-subtitle">Projects without a Link postcode</h5>
        <ul class="settings-rows">
          <li v-for="proj in projectsWithoutPostcode" :key="proj.projectId" class="settings-row">
            <span class="settings-row-title">{{ proj.name }}</span>
            <span class="settings-row-meta">Requires a git origin remote.</span>
            <AppButton
              size="xs"
              variant="ghost"
              :busy="busy"
              @click="ensurePostcode(proj.projectId)"
            >
              Create postcode
            </AppButton>
          </li>
        </ul>
      </template>
    </template>
  </section>
</template>

<style scoped>
.contacts-list {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.contact-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding: var(--space-3);
  background: var(--layer-raised);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
}

.contact-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
}

.contact-identity {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  min-width: 0;
  flex: 1;
}

.postcode-toggles {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  padding-top: var(--space-2);
}
</style>
