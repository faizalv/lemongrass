<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import {
  AppBanner,
  AppButton,
  AppCheckbox,
  AppChip,
  AppConfirmButton,
  AppDisclosure,
  AppEmptyState,
  AppIconButton,
  AppInput,
  AppSegmented
} from '@sankasten/ui'
import sankastenLinkMark from '../../assets/sankasten-link.svg'
import { contactsIcon } from '../../icons'
import MailboxIcon from './MailboxIcon.vue'
import {
  DAY_MS,
  claudeMcpAddCommand,
  formatBytes,
  formatWhen,
  ipcErrorMessage,
  readerStatusLabel
} from '../../mailboxFormat'
import type { MailboxSection } from '../../mailboxStatus'
import type {
  MailboxContact,
  MailboxIssuedToken,
  MailboxLinkReader,
  MailboxLocalReader,
  MailboxPostcode,
  MailboxState,
  MailboxTransport
} from '../../../../preload/types'

const props = defineProps<{
  state: MailboxState
}>()

const emit = defineEmits<{
  refresh: []
  stateUpdate: [next: MailboxState]
  navigate: [section: MailboxSection]
}>()

const identifier = ref('')
const contacts = ref<MailboxContact[]>([])
const postcodes = ref<MailboxPostcode[]>([])
const linkLoaded = ref(false)
const postcodesLoaded = ref(false)
const linkBusy = ref(false)
const linkError = ref('')
const openPeer = reactive<Record<string, boolean>>({})
const postcodeQuery = reactive<Record<string, string>>({})

const showNewMcp = ref(false)
const mcpTransport = ref<MailboxTransport>(props.state.linkStatus.configured ? 'link' : 'ngrok')
const mcpLabel = ref('')
const mcpExpiryDays = ref(30)
const mcpBusy = ref(false)
const mcpError = ref('')
const issued = ref<MailboxIssuedToken | null>(null)
const copied = ref('')
let copiedTimer: ReturnType<typeof setTimeout> | undefined

const transportOptions = [
  { value: 'link' as const, label: 'Sankasten Link' },
  { value: 'ngrok' as const, label: 'Tunnel' }
]

const hasLink = computed(() => props.state.linkStatus.configured)
const hasTunnel = computed(() => props.state.localStatus.running)
const hasConnection = computed(() => hasLink.value || hasTunnel.value)
const bothTransports = computed(() => hasLink.value && hasTunnel.value)

const projectById = computed(() => new Map(props.state.projects.map((p) => [p.projectId, p])))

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

const activeNotices = computed(() => props.state.localStatus.notices.filter((n) => !n.dismissed))

const localMcpNames = computed(() => new Map(props.state.localReaders.map((r) => [r.id, r.label])))

interface ExternalMcpRow {
  key: string
  transport: MailboxTransport
  id: string
  label: string
  status: 'Active' | 'Expired' | 'Revoked'
  revoked: boolean
  meta: string
  linkItem?: MailboxLinkReader
  localItem?: MailboxLocalReader
}

const externalMcpRows = computed<ExternalMcpRow[]>(() => {
  const rows: ExternalMcpRow[] = []
  for (const r of props.state.linkReaders) {
    const revoked = !!r.revokedAt
    rows.push({
      key: `link:${r.id}`,
      transport: 'link',
      id: r.id,
      label: r.label,
      status: readerStatusLabel(revoked, r.expiresAt),
      revoked,
      meta: `Expires ${formatWhen(r.expiresAt)}`,
      linkItem: r
    })
  }
  for (const r of props.state.localReaders) {
    rows.push({
      key: `ngrok:${r.id}`,
      transport: 'ngrok',
      id: r.id,
      label: r.label,
      status: readerStatusLabel(r.revoked, r.expiresAt),
      revoked: r.revoked,
      meta: `Expires ${formatWhen(r.expiresAt)}. Held ${r.heldCount}. Replies ${formatBytes(r.replyBytes)}.`,
      localItem: r
    })
  }
  return rows
})

const showGate = computed(() => !hasConnection.value && externalMcpRows.value.length === 0)

const issuedEndpoint = computed(() => {
  if (!issued.value) return ''
  return issued.value.transport === 'link'
    ? (props.state.linkStatus.readerUrl ?? '')
    : (props.state.localStatus.url ?? '')
})

const issuedCommand = computed(() => {
  if (!issued.value) return ''
  return claudeMcpAddCommand(
    issued.value.label,
    issued.value.transport,
    issued.value.token,
    issuedEndpoint.value
  )
})

function copyText(key: string, text: string): void {
  void navigator.clipboard.writeText(text)
  copied.value = key
  clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => (copied.value = ''), 1500)
}

async function loadLinkContacts(): Promise<void> {
  if (!props.state.linkStatus.configured || props.state.linkStatus.daemonDown) {
    contacts.value = []
    postcodes.value = []
    linkLoaded.value = false
    postcodesLoaded.value = false
    return
  }
  linkError.value = ''
  try {
    const [cList, pList] = await Promise.all([
      window.api.mailbox.contactsList(),
      window.api.mailbox.postcodesList()
    ])
    contacts.value = cList
    postcodes.value = pList
    postcodesLoaded.value = true
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkLoaded.value = true
  }
}

watch([hasLink, hasTunnel], () => {
  if (!bothTransports.value) {
    mcpTransport.value = hasLink.value ? 'link' : 'ngrok'
  }
  if (!hasConnection.value) showNewMcp.value = false
  void loadLinkContacts()
})

onMounted(() => void loadLinkContacts())
onUnmounted(() => clearTimeout(copiedTimer))

async function addContact(): Promise<void> {
  const value = identifier.value.trim()
  if (!value) {
    linkError.value = 'Enter an email or account ID.'
    return
  }
  linkBusy.value = true
  linkError.value = ''
  try {
    const isEmail = value.includes('@')
    await window.api.mailbox.contactAdd(isEmail ? value : undefined, isEmail ? undefined : value)
    identifier.value = ''
    await loadLinkContacts()
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function removeContact(peer: string): Promise<void> {
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.contactRemove(peer)
    await loadLinkContacts()
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function togglePostcodeShare(postcode: MailboxPostcode, peer: string): Promise<void> {
  const shared = postcode.sharedWith.includes(peer)
  linkBusy.value = true
  linkError.value = ''
  try {
    if (shared) {
      await window.api.mailbox.postcodeRevoke(postcode.id, peer)
    } else {
      await window.api.mailbox.postcodeShare(postcode.id, peer)
    }
    await loadLinkContacts()
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function ensurePostcode(projectId: string): Promise<void> {
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.postcodeEnsure(projectId)
    await loadLinkContacts()
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

function postcodeLabel(pc: MailboxPostcode): string {
  const proj = pc.projectId ? projectById.value.get(pc.projectId) : undefined
  return proj ? `${proj.name} (${pc.id})` : `${pc.label} (${pc.id})`
}

function sharedPostcodeCount(peer: string): number {
  return postcodes.value.filter((p) => p.sharedWith.includes(peer)).length
}

function filteredPostcodes(peer: string): MailboxPostcode[] {
  const needle = (postcodeQuery[peer] ?? '').trim().toLowerCase()
  if (!needle) return postcodes.value
  return postcodes.value.filter((pc) => {
    const projName = pc.projectId ? (projectById.value.get(pc.projectId)?.name ?? '') : ''
    return (
      projName.toLowerCase().includes(needle) ||
      pc.label.toLowerCase().includes(needle) ||
      pc.id.toLowerCase().includes(needle)
    )
  })
}

function toggleNewMcp(): void {
  showNewMcp.value = !showNewMcp.value
  mcpError.value = ''
  if (showNewMcp.value) {
    mcpTransport.value = hasLink.value ? 'link' : 'ngrok'
  }
}

async function createMcpContact(): Promise<void> {
  const cleanLabel = mcpLabel.value.trim()
  if (!cleanLabel) {
    mcpError.value = 'Enter a name.'
    return
  }
  const days = Number(mcpExpiryDays.value)
  if (!Number.isFinite(days) || days < 1) {
    mcpError.value = 'Expiry must be at least 1 day.'
    return
  }
  const targetTransport: MailboxTransport = bothTransports.value
    ? mcpTransport.value
    : hasLink.value
      ? 'link'
      : 'ngrok'
  if (targetTransport === 'link' && !hasLink.value) return
  if (targetTransport === 'ngrok' && !hasTunnel.value) return
  mcpBusy.value = true
  mcpError.value = ''
  try {
    const expiresAt = new Date(Date.now() + days * DAY_MS).toISOString()
    if (targetTransport === 'link') {
      issued.value = await window.api.mailbox.linkReaderCreate(cleanLabel, expiresAt)
    } else {
      issued.value = await window.api.mailbox.localReaderCreate(cleanLabel, expiresAt, days)
    }
    mcpLabel.value = ''
    showNewMcp.value = false
    emit('refresh')
  } catch (err) {
    mcpError.value = ipcErrorMessage(err)
  } finally {
    mcpBusy.value = false
  }
}

async function rotateMcpRow(row: ExternalMcpRow): Promise<void> {
  mcpBusy.value = true
  mcpError.value = ''
  try {
    if (row.transport === 'link') {
      issued.value = await window.api.mailbox.linkReaderRotate(row.id)
    } else {
      issued.value = await window.api.mailbox.localReaderRotate(row.id)
    }
    emit('refresh')
  } catch (err) {
    mcpError.value = ipcErrorMessage(err)
  } finally {
    mcpBusy.value = false
  }
}

async function rotateLocalById(id: string): Promise<void> {
  mcpBusy.value = true
  mcpError.value = ''
  try {
    issued.value = await window.api.mailbox.localReaderRotate(id)
    emit('refresh')
  } catch (err) {
    mcpError.value = ipcErrorMessage(err)
  } finally {
    mcpBusy.value = false
  }
}

async function revokeMcpRow(row: ExternalMcpRow): Promise<void> {
  mcpBusy.value = true
  mcpError.value = ''
  try {
    if (row.transport === 'link') {
      await window.api.mailbox.linkReaderRevoke(row.id)
      emit('refresh')
    } else {
      const next = await window.api.mailbox.localReaderRevoke(row.id)
      emit('stateUpdate', next)
    }
  } catch (err) {
    mcpError.value = ipcErrorMessage(err)
  } finally {
    mcpBusy.value = false
  }
}

async function removeLocalMcp(id: string): Promise<void> {
  mcpBusy.value = true
  mcpError.value = ''
  try {
    const next = await window.api.mailbox.localReaderRemove(id)
    emit('stateUpdate', next)
  } catch (err) {
    mcpError.value = ipcErrorMessage(err)
  } finally {
    mcpBusy.value = false
  }
}

async function dismissNotice(grantId: string): Promise<void> {
  try {
    await window.api.mailbox.dismissLocalNotice(grantId)
    emit('refresh')
  } catch (err) {
    mcpError.value = ipcErrorMessage(err)
  }
}
</script>

<template>
  <section class="settings-section" :class="{ 'settings-section--fixed': showGate }">
    <h4 class="settings-title">Contacts</h4>

    <AppEmptyState
      v-if="showGate"
      layout="fill"
      :icon="contactsIcon"
      title="No connection yet"
      detail="Connect Sankasten Link to pair with other users, or open a self-hosted tunnel to issue external MCP tokens."
    >
      <template #action>
        <AppButton size="sm" variant="primary" @click="emit('navigate', 'connection')">
          Open Connection
        </AppButton>
      </template>
    </AppEmptyState>

    <template v-else>
      <AppBanner
        v-for="notice in activeNotices"
        :key="notice.grantId"
        tone="warning"
        title="Token used from several addresses"
      >
        {{ localMcpNames.get(notice.grantId) ?? notice.grantId }} ({{ notice.addressCount }}
        addresses).
        <template #actions>
          <AppButton
            size="xs"
            variant="primary"
            :busy="mcpBusy"
            @click="rotateLocalById(notice.grantId)"
          >
            Rotate
          </AppButton>
          <AppButton size="xs" variant="ghost" @click="dismissNotice(notice.grantId)">
            Dismiss
          </AppButton>
        </template>
      </AppBanner>

      <div v-if="hasLink" class="contacts-group">
        <div class="group-header">
          <div class="group-heading">
            <img class="link-mark" :src="sankastenLinkMark" alt="" width="16" height="16" />
            <h5 class="group-title">Sankasten Link</h5>
            <span v-if="contacts.length > 0" class="settings-badge">{{ contacts.length }}</span>
          </div>
        </div>

        <p v-if="linkError" class="settings-error">{{ linkError }}</p>

        <div class="contact-add-row">
          <AppInput
            v-model="identifier"
            class="settings-input"
            type="text"
            spellcheck="false"
            placeholder="Email or account ID"
            @keydown.enter="addContact"
          />
          <AppButton variant="primary" :busy="linkBusy" @click="addContact">Add</AppButton>
        </div>

        <AppEmptyState v-if="!linkLoaded" size="sm" loading title="Loading contacts" />
        <AppEmptyState
          v-else-if="contacts.length === 0"
          size="sm"
          title="No Link contacts yet"
          detail="Add someone by email or account ID to pair and share project postcodes."
        />

        <div v-else class="contacts-list">
          <div v-for="contact in contacts" :key="contact.peer" class="contact-card">
            <div class="contact-head">
              <div class="contact-identity">
                <MailboxIcon name="contacts" :size="13" class="row-icon" />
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
                variant="ghost"
                size="xs"
                confirm-label="Click again to remove contact"
                :disabled="linkBusy"
                @confirm="removeContact(contact.peer)"
              >
                Remove
              </AppConfirmButton>
            </div>

            <template v-if="contact.paired">
              <AppDisclosure
                :open="!!openPeer[contact.peer]"
                label="Shared postcodes"
                :count="sharedPostcodeCount(contact.peer)"
                @update:open="(val) => (openPeer[contact.peer] = val)"
              />
              <div v-if="openPeer[contact.peer]" class="postcode-toggles">
                <p v-if="postcodes.length === 0" class="settings-text">No postcodes yet.</p>
                <template v-else>
                  <AppInput
                    v-model="postcodeQuery[contact.peer]"
                    size="sm"
                    icon="search"
                    class="postcode-search"
                    type="text"
                    spellcheck="false"
                    placeholder="Filter by project or postcode"
                  />
                  <p v-if="filteredPostcodes(contact.peer).length === 0" class="settings-text">
                    No matching postcodes.
                  </p>
                  <AppCheckbox
                    v-for="pc in filteredPostcodes(contact.peer)"
                    :key="pc.id"
                    size="sm"
                    :checked="pc.sharedWith.includes(contact.peer)"
                    :disabled="linkBusy"
                    @click="togglePostcodeShare(pc, contact.peer)"
                  >
                    {{ postcodeLabel(pc) }}
                  </AppCheckbox>
                </template>
              </div>
            </template>
          </div>
        </div>

        <template v-if="postcodesLoaded && projectsWithoutPostcode.length > 0">
          <h6 class="settings-subtitle">Projects without postcode</h6>
          <ul class="settings-rows">
            <li v-for="proj in projectsWithoutPostcode" :key="proj.projectId" class="settings-row">
              <span class="settings-row-title">{{ proj.name }}</span>
              <span class="settings-row-meta">Needs git origin</span>
              <AppButton
                size="xs"
                variant="ghost"
                :busy="linkBusy"
                @click="ensurePostcode(proj.projectId)"
              >
                Create
              </AppButton>
            </li>
          </ul>
        </template>
      </div>

      <div class="contacts-group" :class="{ 'contacts-group--separated': hasLink }">
        <div class="group-header">
          <div class="group-heading">
            <MailboxIcon name="mcp" :size="15" class="group-icon" />
            <h5 class="group-title">External MCP</h5>
            <span v-if="externalMcpRows.length > 0" class="settings-badge">
              {{ externalMcpRows.length }}
            </span>
          </div>
          <AppButton
            v-if="hasConnection"
            size="sm"
            :variant="hasLink ? 'ghost' : 'primary'"
            @click="toggleNewMcp"
          >
            {{ showNewMcp ? 'Cancel' : 'New token' }}
          </AppButton>
        </div>

        <p v-if="mcpError" class="settings-error">{{ mcpError }}</p>

        <div v-if="showNewMcp && hasConnection" class="mcp-create-card">
          <div v-if="bothTransports" class="settings-field">
            <span id="mcp-delivery">Via</span>
            <AppSegmented
              v-model="mcpTransport"
              size="sm"
              :options="transportOptions"
              aria-labelledby="mcp-delivery"
            />
          </div>
          <div class="settings-fields">
            <label class="settings-field">
              Name
              <AppInput
                v-model="mcpLabel"
                size="sm"
                class="settings-input"
                type="text"
                maxlength="64"
                placeholder="Contact name"
                @keydown.enter="createMcpContact"
              />
            </label>
            <label class="settings-field settings-field--narrow">
              Days
              <AppInput
                v-model.number="mcpExpiryDays"
                size="sm"
                class="settings-input"
                type="number"
                min="1"
              />
            </label>
            <AppButton size="sm" variant="primary" :busy="mcpBusy" @click="createMcpContact">
              Create
            </AppButton>
          </div>
        </div>

        <div v-if="issued" class="issued-card">
          <div class="issued-head">
            <span class="settings-row-title">{{ issued.label }}</span>
            <AppChip tone="info">{{ issued.transport === 'link' ? 'Link' : 'Tunnel' }}</AppChip>
            <span class="issued-note">Shown once</span>
            <span class="issued-spacer" />
            <AppButton size="sm" variant="ghost" @click="issued = null">Done</AppButton>
          </div>

          <span class="copy-label">Token</span>
          <div class="copy-row">
            <code class="copy-code">{{ issued.token }}</code>
            <AppIconButton
              size="sm"
              :icon="copied === 'token' ? 'check' : 'copy'"
              :label="copied === 'token' ? 'Copied' : 'Copy token'"
              @click="copyText('token', issued.token)"
            />
          </div>

          <span class="copy-label">Claude Code</span>
          <div class="copy-row">
            <code class="copy-code">{{ issuedCommand }}</code>
            <AppIconButton
              size="sm"
              :icon="copied === 'claude' ? 'check' : 'copy'"
              :label="copied === 'claude' ? 'Copied' : 'Copy command'"
              @click="copyText('claude', issuedCommand)"
            />
          </div>
        </div>

        <AppEmptyState
          v-if="externalMcpRows.length === 0 && !showNewMcp"
          size="sm"
          title="No external MCP tokens yet"
          detail="Create a token for someone using Claude Code, Codex, or another MCP client."
        />

        <ul v-else-if="externalMcpRows.length > 0" class="settings-rows">
          <li v-for="row in externalMcpRows" :key="row.key" class="settings-row">
            <MailboxIcon name="mcp" :size="13" class="row-icon" />
            <span class="settings-row-title">{{ row.label }}</span>
            <AppChip :tone="row.transport === 'link' ? 'info' : 'quiet'">
              {{ row.transport === 'link' ? 'Link' : 'Tunnel' }}
            </AppChip>
            <span class="settings-badge" :class="{ ok: row.status === 'Active' }">
              {{ row.status }}
            </span>
            <span v-tip="row.meta" class="settings-row-meta">{{ row.meta }}</span>
            <template v-if="!row.revoked">
              <AppButton size="xs" variant="ghost" :busy="mcpBusy" @click="rotateMcpRow(row)">
                Rotate
              </AppButton>
              <AppConfirmButton
                :key="row.key"
                variant="ghost"
                size="xs"
                confirm-label="Click again to revoke token"
                :disabled="mcpBusy"
                @confirm="revokeMcpRow(row)"
              >
                Revoke
              </AppConfirmButton>
            </template>
            <AppConfirmButton
              v-else-if="row.transport === 'ngrok'"
              :key="`rm-${row.key}`"
              variant="ghost"
              size="xs"
              confirm-label="Click again to remove contact"
              :disabled="mcpBusy"
              @confirm="removeLocalMcp(row.id)"
            >
              Remove
            </AppConfirmButton>
          </li>
        </ul>
      </div>
    </template>
  </section>
</template>

<style scoped>
.link-mark {
  display: block;
  flex-shrink: 0;
  border-radius: 3px;
}

.group-icon,
.row-icon {
  flex-shrink: 0;
  color: var(--color-fg-muted);
}

.contacts-group {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.contacts-group--separated {
  padding-top: var(--space-4);
  border-top: 1px solid var(--color-border-subtle);
}

.group-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3);
}

.group-heading {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.group-title {
  margin: 0;
  color: var(--color-fg-primary);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.contact-add-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.contact-add-row > .settings-input {
  flex: 1;
  min-width: 0;
}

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
  padding-top: var(--space-1);
  padding-left: var(--space-4);
}

.postcode-search {
  max-width: 280px;
  margin-bottom: var(--space-1);
}

.mcp-create-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding: var(--space-4);
  background: var(--layer-raised);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-lg);
}

.issued-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding: var(--space-4);
  background: var(--layer-raised);
  border: 1px solid var(--color-amber);
  border-radius: var(--radius-lg);
}

.issued-head {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.issued-note {
  color: var(--color-fg-muted);
  font-size: var(--text-xs);
}

.issued-spacer {
  flex: 1;
}

.copy-label {
  color: var(--color-fg-secondary);
  font-size: var(--text-xs);
  font-weight: var(--weight-medium);
}

.copy-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-2) var(--space-3);
  background: var(--layer-input);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
}

.copy-code {
  flex: 1;
  min-width: 0;
  overflow-x: auto;
  white-space: nowrap;
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--color-fg-primary);
  user-select: text;
}
</style>
