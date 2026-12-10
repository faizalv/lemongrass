<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import {
  AppBadge,
  AppBanner,
  AppButton,
  AppChip,
  AppEmptyState,
  AppSegmented,
  AppSwitcher
} from '@sankasten/ui'
import { mailboxIcon } from '../../icons'
import {
  formatBytes,
  formatWhen,
  ipcErrorMessage,
  letterTypeLabel,
  readerStatusLabel
} from '../../mailboxFormat'
import { mailboxStatus, type MailboxSection } from '../../mailboxStatus'
import type {
  MailboxContact,
  MailboxContactPostcode,
  MailboxDraft,
  MailboxInboxLetter,
  MailboxPartContent,
  MailboxSentLetter,
  MailboxState
} from '../../../../preload/types'

const props = defineProps<{
  state: MailboxState
  activeProjectId: string
  targetProjectId?: string | null
  targetMailId?: string | null
}>()

const emit = defineEmits<{
  refresh: []
  navigate: [section: MailboxSection]
}>()

type Tab = 'inbox' | 'drafts' | 'sent'

const tab = ref<Tab>('inbox')
const projectFilter = ref<string>(props.targetProjectId || props.activeProjectId || 'all')

const inbox = ref<MailboxInboxLetter[]>([])
const drafts = ref<MailboxDraft[]>([])
const sent = ref<MailboxSentLetter[]>([])
const contacts = ref<MailboxContact[]>([])
const loaded = ref(false)
const busy = ref(false)
const error = ref('')
const statusNote = ref('')

// Selected inbox letter and opened part
const selectedMailKey = ref<string | null>(null)
const selectedPartName = ref<string | null>(null)
const partContent = ref<MailboxPartContent | null>(null)
const loadingPart = ref(false)

// Selected reply part inside Sent view
const openReplyKey = ref<string | null>(null)
const openReplyPartName = ref<string | null>(null)
const replyPartContent = ref<MailboxPartContent | null>(null)
const loadingReplyPart = ref(false)

// Per-draft picked destination id (encoded as "link-reader:<id>", "ngrok-reader:<id>", "contact:<peer>")
const draftDest = reactive<Record<string, string>>({})
const draftContactPostcode = reactive<Record<string, string>>({})
const contactPostcodesByPeer = reactive<Record<string, MailboxContactPostcode[]>>({})
const loadingContactPostcodes = reactive<Record<string, boolean>>({})

const projectById = computed(() => new Map(props.state.projects.map((p) => [p.projectId, p])))

const projectItems = computed(() => [
  { id: 'all', label: 'All projects', pinned: true },
  ...props.state.projects.map((p) => ({ id: p.projectId, label: p.name }))
])

const tabOptions = computed(() => [
  { value: 'inbox' as const, label: `Inbox (${inbox.value.length})` },
  { value: 'drafts' as const, label: `Drafts (${drafts.value.length})` },
  { value: 'sent' as const, label: `Sent (${sent.value.length})` }
])

const destinationItems = computed(() => {
  const items: { id: string; label: string; group: string; hint?: string }[] = []
  for (const c of contacts.value) {
    if (!c.paired) continue
    items.push({
      id: `contact:${c.peer}`,
      label: c.name || c.email || c.peer,
      group: 'Sankasten Link',
      hint: c.email || c.peer
    })
  }
  for (const r of props.state.linkReaders) {
    if (readerStatusLabel(!!r.revokedAt, r.expiresAt) !== 'Active') continue
    items.push({
      id: `link-reader:${r.id}`,
      label: r.label,
      group: 'External MCP (Link)',
      hint: 'Link'
    })
  }
  for (const r of props.state.localReaders) {
    if (readerStatusLabel(r.revoked, r.expiresAt) !== 'Active') continue
    items.push({
      id: `ngrok-reader:${r.id}`,
      label: r.label,
      group: 'External MCP (tunnel)',
      hint: 'Tunnel'
    })
  }
  return items
})

function mailKey(projectId: string, mailId: string): string {
  return `${projectId}:${mailId}`
}

function draftKey(d: MailboxDraft): string {
  return `${d.projectId}:${d.draftId}`
}

function projectName(projectId: string): string {
  return projectById.value.get(projectId)?.name ?? projectId
}

const selectedInboxLetter = computed(
  () => inbox.value.find((l) => mailKey(l.projectId, l.mailId) === selectedMailKey.value) ?? null
)

async function loadLetters(): Promise<void> {
  error.value = ''
  const pid = projectFilter.value === 'all' ? undefined : projectFilter.value
  try {
    const [inList, draftList, sentList, contactList] = await Promise.all([
      window.api.mailbox.listInbox(pid).catch(() => [] as MailboxInboxLetter[]),
      window.api.mailbox.listDrafts(pid).catch(() => [] as MailboxDraft[]),
      window.api.mailbox.listSent(pid).catch(() => [] as MailboxSentLetter[]),
      props.state.linkStatus.configured
        ? window.api.mailbox.contactsList().catch(() => [] as MailboxContact[])
        : Promise.resolve([] as MailboxContact[])
    ])
    inbox.value = inList
    drafts.value = draftList
    sent.value = sentList
    contacts.value = contactList

    for (const d of draftList) {
      const key = draftKey(d)
      if (draftDest[key] || !d.to) continue
      const needle = d.to.trim().toLowerCase()
      const matches = destinationItems.value.filter(
        (item) =>
          item.label.toLowerCase() === needle || (item.hint && item.hint.toLowerCase() === needle)
      )
      if (matches.length === 1) {
        void selectDestination(d, matches[0].id)
      }
    }

    if (props.targetMailId) {
      const target = inList.find((l) => l.mailId === props.targetMailId)
      if (target) void openInboxLetter(target)
    }
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    loaded.value = true
  }
}

watch([projectFilter, () => props.state.unreadCount], () => void loadLetters())
watch(
  () => [props.targetProjectId, props.targetMailId, mailboxStatus.openSeq],
  async ([nextProjectId, nextMailId]) => {
    if (!nextProjectId && !nextMailId) return
    tab.value = 'inbox'
    if (
      typeof nextProjectId === 'string' &&
      nextProjectId &&
      projectFilter.value !== nextProjectId
    ) {
      projectFilter.value = nextProjectId
      return
    }
    if (typeof nextMailId === 'string' && nextMailId) {
      const existing = inbox.value.find((l) => l.mailId === nextMailId)
      if (existing) {
        await openInboxLetter(existing)
      } else {
        await loadLetters()
      }
    }
  }
)
onMounted(() => void loadLetters())

async function openInboxLetter(letter: MailboxInboxLetter): Promise<void> {
  selectedMailKey.value = mailKey(letter.projectId, letter.mailId)
  selectedPartName.value = null
  partContent.value = null
  if (letter.unread) {
    try {
      await window.api.mailbox.markInboxRead(letter.projectId, letter.mailId, letter.transport)
      letter.unread = false
      emit('refresh')
    } catch (err) {
      error.value = ipcErrorMessage(err)
    }
  }
  if (letter.parts.length > 0) {
    await openInboxPart(letter, letter.parts[0].name)
  }
}

async function openInboxPart(letter: MailboxInboxLetter, partName: string): Promise<void> {
  selectedPartName.value = partName
  loadingPart.value = true
  error.value = ''
  try {
    partContent.value = await window.api.mailbox.readInboxPart(
      letter.projectId,
      letter.mailId,
      partName
    )
  } catch (err) {
    error.value = ipcErrorMessage(err)
    partContent.value = null
  } finally {
    loadingPart.value = false
  }
}

async function openReplyPart(reply: MailboxInboxLetter, partName: string): Promise<void> {
  const key = mailKey(reply.projectId, reply.mailId)
  if (openReplyKey.value === key && openReplyPartName.value === partName) {
    openReplyKey.value = null
    openReplyPartName.value = null
    replyPartContent.value = null
    return
  }
  openReplyKey.value = key
  openReplyPartName.value = partName
  loadingReplyPart.value = true
  error.value = ''
  try {
    replyPartContent.value = await window.api.mailbox.readInboxPart(
      reply.projectId,
      reply.mailId,
      partName
    )
    if (reply.unread) {
      await window.api.mailbox.markInboxRead(reply.projectId, reply.mailId, reply.transport)
      reply.unread = false
      emit('refresh')
    }
  } catch (err) {
    error.value = ipcErrorMessage(err)
    replyPartContent.value = null
  } finally {
    loadingReplyPart.value = false
  }
}

async function selectDestination(draft: MailboxDraft, destId: string): Promise<void> {
  const key = draftKey(draft)
  draftDest[key] = destId
  if (!destId.startsWith('contact:')) return
  const peer = destId.slice('contact:'.length)
  if (contactPostcodesByPeer[peer]) {
    draftContactPostcode[key] = contactPostcodesByPeer[peer][0]?.id ?? ''
    return
  }
  loadingContactPostcodes[peer] = true
  try {
    const res = await window.api.mailbox.contactPostcodes(peer)
    contactPostcodesByPeer[peer] = res.postcodes
    draftContactPostcode[key] = res.postcodes[0]?.id ?? ''
  } catch (err) {
    error.value = ipcErrorMessage(err)
    contactPostcodesByPeer[peer] = []
  } finally {
    loadingContactPostcodes[peer] = false
  }
}

function contactPostcodeItems(peer: string): { id: string; label: string }[] {
  return (contactPostcodesByPeer[peer] ?? []).map((p) => ({
    id: p.id,
    label: `${p.label} (${p.id})`
  }))
}

async function sendDraft(draft: MailboxDraft): Promise<void> {
  const key = draftKey(draft)
  const dest = draftDest[key]
  if (!dest) {
    error.value = 'Pick a contact before sending.'
    return
  }
  busy.value = true
  error.value = ''
  statusNote.value = ''
  try {
    if (dest.startsWith('ngrok-reader:')) {
      const grantId = dest.slice('ngrok-reader:'.length)
      await window.api.mailbox.sendDraft({
        projectId: draft.projectId,
        draftId: draft.draftId,
        transport: 'ngrok',
        toType: 'reader',
        grantId
      })
    } else if (dest.startsWith('link-reader:')) {
      const grantId = dest.slice('link-reader:'.length)
      const reader = props.state.linkReaders.find((r) => r.id === grantId)
      await window.api.mailbox.sendDraft({
        projectId: draft.projectId,
        draftId: draft.draftId,
        transport: 'link',
        toType: 'reader',
        grantId,
        toLabel: reader?.label
      })
    } else if (dest.startsWith('contact:')) {
      const peer = dest.slice('contact:'.length)
      const postcode = draftContactPostcode[key]
      if (!postcode) {
        error.value = 'This contact has no shared postcode available to receive mail.'
        busy.value = false
        return
      }
      const contact = contacts.value.find((c) => c.peer === peer)
      await window.api.mailbox.sendDraft({
        projectId: draft.projectId,
        draftId: draft.draftId,
        transport: 'link',
        toType: 'contact',
        toAccount: peer,
        toPostcode: postcode,
        toLabel: contact?.name || contact?.email || peer
      })
    }
    statusNote.value = `Sent ${draft.title || draft.draftId}.`
    await loadLetters()
    emit('refresh')
    tab.value = 'sent'
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function dismissLinkNotice(mailId: string): Promise<void> {
  try {
    await window.api.mailbox.dismissLinkNotice(mailId)
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  }
}

function markedPartCount(letter: MailboxSentLetter): number {
  return letter.parts.filter((p) => !!p.markedAt).length
}

function imageDataUrl(content: MailboxPartContent): string {
  const mime = content.mediaType || 'image/png'
  return `data:${mime};base64,${content.dataBase64 ?? ''}`
}
</script>

<template>
  <section class="settings-section settings-section--fixed">
    <div class="letters-header">
      <div class="letters-title-group">
        <h4 class="settings-title">Letters</h4>
        <AppSegmented v-model="tab" size="sm" :options="tabOptions" aria-label="Mailbox folders" />
      </div>
      <div class="letters-filter">
        <AppSwitcher
          size="sm"
          framed
          searchable
          :items="projectItems"
          :active-id="projectFilter"
          placeholder="All projects"
          empty-text="No projects registered."
          @select="(id) => (projectFilter = id)"
        />
      </div>
    </div>

    <p v-if="error" class="settings-error">{{ error }}</p>
    <p v-if="statusNote" class="letters-ok">{{ statusNote }}</p>

    <AppBanner
      v-for="notice in state.linkStatus.notices"
      :key="notice.mailId"
      tone="warning"
      title="Incoming letter rejected"
    >
      From {{ notice.from }}: {{ notice.reason }}.
      <template #actions>
        <AppButton size="xs" variant="ghost" @click="dismissLinkNotice(notice.mailId)">
          Dismiss
        </AppButton>
      </template>
    </AppBanner>

    <div
      class="letters-body"
      :class="tab === 'inbox' && inbox.length > 0 ? 'letters-body--split' : 'settings-scroll'"
    >
      <template v-if="tab === 'inbox'">
        <AppEmptyState v-if="!loaded" layout="fill" loading title="Loading inbox" />
        <AppEmptyState
          v-else-if="
            inbox.length === 0 && !state.linkStatus.configured && !state.localStatus.running
          "
          layout="fill"
          :icon="mailboxIcon"
          title="No connection yet"
          detail="Connect Sankasten Link or open a self-hosted tunnel to receive letters and replies."
        >
          <template #action>
            <AppButton size="sm" variant="primary" @click="emit('navigate', 'connection')">
              Open Connection
            </AppButton>
          </template>
        </AppEmptyState>
        <AppEmptyState
          v-else-if="inbox.length === 0"
          layout="fill"
          :icon="mailboxIcon"
          title="Inbox is empty"
          detail="Incoming letters and replies arrive here."
        />
        <div v-else class="inbox-split">
          <ul class="letter-list">
            <li
              v-for="letter in inbox"
              :key="mailKey(letter.projectId, letter.mailId)"
              class="letter-item"
              :class="{
                active: selectedMailKey === mailKey(letter.projectId, letter.mailId),
                unread: letter.unread
              }"
              @click="openInboxLetter(letter)"
            >
              <div class="letter-item-top">
                <span class="letter-item-title">{{ letter.title || letter.mailId }}</span>
                <AppBadge v-if="letter.unread" size="sm" tone="accent">New</AppBadge>
              </div>
              <div class="letter-item-meta">
                <span>{{ letter.fromLabel }}</span>
                <span>{{ projectName(letter.projectId) }}</span>
                <span>{{ letter.transport === 'link' ? 'Link' : 'Tunnel' }}</span>
              </div>
              <p v-if="letter.intent" class="letter-item-intent">{{ letter.intent }}</p>
            </li>
          </ul>

          <div class="letter-reader">
            <AppEmptyState
              v-if="!selectedInboxLetter"
              title="Select a letter to read."
              detail="Parts open on demand."
            />
            <template v-else>
              <div class="reader-head">
                <div class="reader-head-row">
                  <h5 class="reader-title">
                    {{ selectedInboxLetter.title || selectedInboxLetter.mailId }}
                  </h5>
                  <AppChip tone="info">
                    {{ selectedInboxLetter.transport === 'link' ? 'Link' : 'Tunnel' }}
                  </AppChip>
                  <AppChip>{{ letterTypeLabel(selectedInboxLetter.type) }}</AppChip>
                </div>
                <p v-if="selectedInboxLetter.intent" class="settings-text">
                  {{ selectedInboxLetter.intent }}
                </p>
                <div class="reader-meta">
                  <span>From {{ selectedInboxLetter.fromLabel }}</span>
                  <span>Project {{ projectName(selectedInboxLetter.projectId) }}</span>
                  <span>Received {{ formatWhen(selectedInboxLetter.receivedAt) }}</span>
                </div>
              </div>

              <div class="parts-bar">
                <AppButton
                  v-for="part in selectedInboxLetter.parts"
                  :key="part.name"
                  size="sm"
                  :pressed="selectedPartName === part.name"
                  @click="openInboxPart(selectedInboxLetter, part.name)"
                >
                  {{ part.name }} ({{ formatBytes(part.size) }})
                </AppButton>
              </div>

              <div class="part-viewer sk-selectable">
                <p v-if="loadingPart" class="settings-text">Loading part...</p>
                <img
                  v-else-if="partContent?.kind === 'image' && partContent.dataBase64"
                  v-image-backdrop
                  class="part-image"
                  :src="imageDataUrl(partContent)"
                  :alt="selectedPartName || 'Letter attachment'"
                />
                <pre v-else-if="partContent?.text !== undefined" class="part-text">{{
                  partContent.text
                }}</pre>
                <p v-else class="settings-text">Choose a part above to read it.</p>
              </div>
            </template>
          </div>
        </div>
      </template>

      <template v-else-if="tab === 'drafts'">
        <AppEmptyState v-if="!loaded" layout="fill" loading title="Loading drafts" />
        <AppEmptyState
          v-else-if="drafts.length === 0"
          layout="fill"
          :icon="mailboxIcon"
          title="No drafts"
          detail="Drafts written to biblio/mailbox/out appear here ready to send."
        />
        <div v-else class="cards-stack">
          <div v-for="draft in drafts" :key="draftKey(draft)" class="letter-card">
            <div class="card-head">
              <span class="settings-row-title">{{ draft.title || draft.draftId }}</span>
              <AppChip>{{ letterTypeLabel(draft.type) }}</AppChip>
              <AppChip tone="quiet">{{ projectName(draft.projectId) }}</AppChip>
              <span v-if="draft.to" class="settings-row-meta">Suggested: {{ draft.to }}</span>
            </div>

            <p v-if="draft.intent" class="settings-text">{{ draft.intent }}</p>

            <AppBanner v-if="!draft.valid" tone="danger" title="Draft cannot be sent yet">
              {{ draft.validationError || 'Validation failed for this draft.' }}
            </AppBanner>

            <div v-if="draft.parts.length > 0" class="parts-list">
              <span v-for="p in draft.parts" :key="p.name" class="part-pill">
                {{ p.name }} ({{ formatBytes(p.size) }})
              </span>
            </div>

            <div v-if="draft.entities.length > 0" class="parts-list">
              <AppChip v-for="ent in draft.entities" :key="`${ent.kind}:${ent.name}`" tone="quiet">
                {{ ent.kind }}: {{ ent.name }}
              </AppChip>
            </div>

            <div class="draft-send-bar">
              <div class="draft-dest-picker">
                <AppSwitcher
                  framed
                  searchable
                  size="sm"
                  :items="destinationItems"
                  :active-id="draftDest[draftKey(draft)] ?? null"
                  placeholder="Pick a contact"
                  empty-text="No contacts yet. Add one in Contacts."
                  @select="(id) => selectDestination(draft, id)"
                />
              </div>

              <div
                v-if="draftDest[draftKey(draft)]?.startsWith('contact:')"
                class="draft-postcode-picker"
              >
                <AppSwitcher
                  framed
                  size="sm"
                  :items="contactPostcodeItems(draftDest[draftKey(draft)].slice('contact:'.length))"
                  :active-id="draftContactPostcode[draftKey(draft)] || null"
                  :placeholder="
                    loadingContactPostcodes[draftDest[draftKey(draft)].slice('contact:'.length)]
                      ? 'Loading postcodes...'
                      : 'Pick contact postcode'
                  "
                  empty-text="No shared postcode from this contact."
                  @select="(id) => (draftContactPostcode[draftKey(draft)] = id)"
                />
              </div>

              <AppButton
                variant="primary"
                size="sm"
                :busy="busy"
                :disabled="!draft.valid || !draftDest[draftKey(draft)]"
                @click="sendDraft(draft)"
              >
                Send
              </AppButton>
            </div>
          </div>
        </div>
      </template>

      <template v-else>
        <AppEmptyState v-if="!loaded" layout="fill" loading title="Loading sent letters" />
        <AppEmptyState
          v-else-if="sent.length === 0"
          layout="fill"
          :icon="mailboxIcon"
          title="No sent letters"
          detail="Sent letters, read marks, and replies appear here."
        />
        <div v-else class="cards-stack">
          <div
            v-for="letter in sent"
            :key="mailKey(letter.projectId, letter.mailId)"
            class="letter-card"
          >
            <div class="card-head">
              <span class="settings-row-title">{{ letter.title || letter.mailId }}</span>
              <AppChip tone="info">{{ letter.transport === 'link' ? 'Link' : 'Tunnel' }}</AppChip>
              <AppChip>{{ letterTypeLabel(letter.type) }}</AppChip>
              <span class="settings-row-meta">
                To {{ letter.toLabel }} in {{ projectName(letter.projectId) }}
              </span>
            </div>

            <p v-if="letter.intent" class="settings-text">{{ letter.intent }}</p>

            <div class="receipts-row">
              <span class="settings-badge">Sent {{ formatWhen(letter.sentAt) }}</span>
              <span v-if="letter.deliveredAt" class="settings-badge ok">
                Delivered {{ formatWhen(letter.deliveredAt) }}
              </span>
              <span
                v-if="markedPartCount(letter) > 0"
                class="settings-badge"
                :class="{ ok: markedPartCount(letter) === letter.parts.length }"
              >
                Marked {{ markedPartCount(letter) }} of {{ letter.parts.length }}
              </span>
              <span v-if="letter.readAt" class="settings-badge ok">
                Read {{ formatWhen(letter.readAt) }}
              </span>
              <span v-if="letter.released" class="settings-badge">Released</span>
            </div>

            <ul v-if="letter.parts.length > 0" class="sent-parts">
              <li v-for="part in letter.parts" :key="part.name" class="sent-part-row">
                <span class="sent-part-name">{{ part.name }}</span>
                <span class="settings-row-meta">{{ formatBytes(part.size) }}</span>
                <span class="settings-badge" :class="{ ok: !!part.markedAt }">
                  {{ part.markedAt ? `Marked ${formatWhen(part.markedAt)}` : 'Not marked' }}
                </span>
              </li>
            </ul>

            <div v-if="letter.replies.length > 0" class="replies-block">
              <span class="settings-subtitle">Replies ({{ letter.replies.length }})</span>
              <div
                v-for="reply in letter.replies"
                :key="mailKey(reply.projectId, reply.mailId)"
                class="reply-card"
              >
                <div class="card-head">
                  <span class="settings-row-title">{{ reply.title || 'Reply' }}</span>
                  <AppBadge v-if="reply.unread" size="sm" tone="accent">New</AppBadge>
                  <span class="settings-row-meta">
                    From {{ reply.fromLabel }} at {{ formatWhen(reply.receivedAt) }}
                  </span>
                </div>
                <p v-if="reply.intent" class="settings-text">{{ reply.intent }}</p>
                <div class="parts-bar">
                  <AppButton
                    v-for="rp in reply.parts"
                    :key="rp.name"
                    size="xs"
                    :pressed="
                      openReplyKey === mailKey(reply.projectId, reply.mailId) &&
                      openReplyPartName === rp.name
                    "
                    @click="openReplyPart(reply, rp.name)"
                  >
                    {{ rp.name }}
                  </AppButton>
                </div>
                <div
                  v-if="openReplyKey === mailKey(reply.projectId, reply.mailId)"
                  class="part-viewer part-viewer--inline sk-selectable"
                >
                  <p v-if="loadingReplyPart" class="settings-text">Loading reply...</p>
                  <img
                    v-else-if="replyPartContent?.kind === 'image' && replyPartContent.dataBase64"
                    v-image-backdrop
                    class="part-image"
                    :src="imageDataUrl(replyPartContent)"
                    :alt="openReplyPartName || 'Reply image'"
                  />
                  <pre v-else-if="replyPartContent?.text !== undefined" class="part-text">{{
                    replyPartContent.text
                  }}</pre>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>
  </section>
</template>

<style scoped>
.letters-header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
  padding-right: var(--space-6);
}

.letters-title-group {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  flex-wrap: wrap;
}

.letters-filter {
  min-width: 170px;
}

.letters-ok {
  margin: 0;
  color: var(--color-success);
  font-size: var(--text-xs);
}

.letters-body--split {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding-top: var(--space-3);
  border-top: 1px solid var(--color-border-default);
  overflow: hidden;
}

.inbox-split {
  display: grid;
  grid-template-columns: minmax(210px, 260px) 1fr;
  gap: var(--space-3);
  min-height: 0;
  flex: 1;
}

.letter-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  overflow-y: auto;
  will-change: scroll-position;
}

.letter-item {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: var(--space-2) var(--space-3);
  border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-md);
  background: var(--layer-raised);
  cursor: pointer;
}

.letter-item:hover {
  background: var(--layer-raised-hover);
}

.letter-item.active {
  border-color: var(--color-amber);
}

.letter-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
}

.letter-item-title {
  color: var(--color-fg-primary);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.letter-item.unread .letter-item-title {
  font-weight: var(--weight-semibold);
}

.letter-item-meta {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2);
  color: var(--color-fg-muted);
  font-size: var(--text-xs);
}

.letter-item-intent {
  margin: 0;
  color: var(--color-fg-secondary);
  font-size: var(--text-xs);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.letter-reader {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding: var(--space-3);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
  background: var(--layer-raised);
  min-width: 0;
  min-height: 0;
}

.reader-head {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.reader-head-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--space-2);
}

.reader-title {
  margin: 0;
  color: var(--color-fg-primary);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.reader-meta {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
  color: var(--color-fg-muted);
  font-size: var(--text-xs);
}

.parts-bar {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1);
}

.part-viewer {
  flex: 1;
  min-height: 160px;
  overflow: auto;
  padding: var(--space-3);
  background: var(--layer-input);
  border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-md);
}

.part-viewer--inline {
  min-height: 80px;
  max-height: 240px;
}

.part-text {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--color-fg-primary);
  line-height: var(--leading-relaxed);
}

.part-image {
  max-width: 100%;
  height: auto;
  border-radius: var(--radius-sm);
}

.cards-stack {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.letter-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding: var(--space-3);
  background: var(--layer-raised);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
}

.card-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--space-2);
}

.parts-list {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1);
}

.part-pill {
  padding: 2px var(--space-2);
  border-radius: var(--radius-sm);
  background: var(--color-surface-3);
  color: var(--color-fg-secondary);
  font-family: var(--font-mono);
  font-size: var(--text-xs);
}

.draft-send-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2);
  padding-top: var(--space-1);
}

.draft-dest-picker {
  flex: 1 1 220px;
  min-width: 0;
}

.draft-postcode-picker {
  flex: 1 1 180px;
  min-width: 0;
}

.receipts-row {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1);
}

.sent-parts {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.sent-part-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: 4px var(--space-2);
  border-radius: var(--radius-sm);
  background: var(--color-surface-1);
}

.sent-part-name {
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--color-fg-primary);
}

.replies-block {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding-top: var(--space-2);
  border-top: 1px solid var(--color-border-subtle);
}

.reply-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding: var(--space-2) var(--space-3);
  background: var(--color-surface-1);
  border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-md);
}
</style>
