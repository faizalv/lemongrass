<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import {
  AppBanner,
  AppButton,
  AppChip,
  AppConfirmButton,
  AppEmptyState,
  AppIconButton,
  AppInput,
  AppSegmented
} from '@sankasten/ui'
import {
  DAY_MS,
  claudeMcpAddCommand,
  formatBytes,
  formatWhen,
  ipcErrorMessage,
  readerStatusLabel
} from '../../mailboxFormat'
import type {
  MailboxIssuedToken,
  MailboxLinkReader,
  MailboxLocalReader,
  MailboxState,
  MailboxTransport
} from '../../../../preload/types'

const props = defineProps<{
  state: MailboxState
}>()

const emit = defineEmits<{
  refresh: []
  stateUpdate: [next: MailboxState]
}>()

const transport = ref<MailboxTransport>(props.state.linkStatus.configured ? 'link' : 'ngrok')
const label = ref('')
const expiryDays = ref(30)
const busy = ref(false)
const error = ref('')
const issued = ref<MailboxIssuedToken | null>(null)
const copied = ref('')
let copiedTimer: ReturnType<typeof setTimeout> | undefined

const transportOptions = computed(() => [
  { value: 'link' as const, label: 'Sankasten Link' },
  { value: 'ngrok' as const, label: 'ngrok Post Office' }
])

const activeNotices = computed(() =>
  props.state.localStatus.notices.filter((n) => !n.dismissed)
)

const localReaderNames = computed(
  () => new Map(props.state.localReaders.map((r) => [r.id, r.label]))
)

const issuedEndpoint = computed(() => {
  if (!issued.value) return ''
  return issued.value.transport === 'link'
    ? props.state.linkStatus.readerUrl ?? ''
    : props.state.localStatus.url ?? ''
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

onUnmounted(() => clearTimeout(copiedTimer))

async function createReader(): Promise<void> {
  const cleanLabel = label.value.trim()
  if (!cleanLabel) {
    error.value = 'Enter a name for this reader.'
    return
  }
  const days = Number(expiryDays.value)
  if (!Number.isFinite(days) || days < 1) {
    error.value = 'Expiry must be at least 1 day.'
    return
  }
  if (transport.value === 'link' && !props.state.linkStatus.configured) {
    error.value = 'Join Sankasten Link in Transports before creating a Link reader.'
    return
  }
  busy.value = true
  error.value = ''
  try {
    const expiresAt = new Date(Date.now() + days * DAY_MS).toISOString()
    if (transport.value === 'link') {
      issued.value = await window.api.mailbox.linkReaderCreate(cleanLabel, expiresAt)
    } else {
      issued.value = await window.api.mailbox.localReaderCreate(cleanLabel, expiresAt, days)
    }
    label.value = ''
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function rotateLinkReader(reader: MailboxLinkReader): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    issued.value = await window.api.mailbox.linkReaderRotate(reader.id)
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function revokeLinkReader(id: string): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    await window.api.mailbox.linkReaderRevoke(id)
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function rotateLocalReader(reader: MailboxLocalReader): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    issued.value = await window.api.mailbox.localReaderRotate(reader.id)
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function revokeLocalReader(id: string): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    const next = await window.api.mailbox.localReaderRevoke(id)
    emit('stateUpdate', next)
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function removeLocalReader(id: string): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    const next = await window.api.mailbox.localReaderRemove(id)
    emit('stateUpdate', next)
  } catch (err) {
    error.value = ipcErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function dismissNotice(grantId: string): Promise<void> {
  try {
    await window.api.mailbox.dismissLocalNotice(grantId)
    emit('refresh')
  } catch (err) {
    error.value = ipcErrorMessage(err)
  }
}
</script>

<template>
  <section class="settings-section">
    <h4 class="settings-title">Readers</h4>
    <p class="settings-text">
      Each reader is one person with one token. A reader only sees letters addressed to them. Rotate
      a token to keep the mailbox and invalidate the old token.
    </p>

    <p v-if="error" class="settings-error">{{ error }}</p>

    <AppBanner
      v-for="notice in activeNotices"
      :key="notice.grantId"
      tone="warning"
      title="Reader token used from several addresses"
    >
      {{ localReaderNames.get(notice.grantId) ?? notice.grantId }} was used from
      {{ notice.addressCount }} addresses. Rotate the token if it was shared.
      <template #actions>
        <AppButton
          size="xs"
          variant="primary"
          :busy="busy"
          @click="
            rotateLocalReader({
              id: notice.grantId,
              label: localReaderNames.get(notice.grantId) ?? 'Reader',
              expiresAt: '',
              revoked: false,
              createdAt: '',
              heldCount: 0,
              replyBytes: 0
            })
          "
        >
          Rotate
        </AppButton>
        <AppButton size="xs" variant="ghost" @click="dismissNotice(notice.grantId)">
          Dismiss
        </AppButton>
      </template>
    </AppBanner>

    <div class="reader-create-card">
      <div class="settings-field">
        <span id="reader-transport">Transport</span>
        <AppSegmented
          v-model="transport"
          :options="transportOptions"
          aria-labelledby="reader-transport"
        />
      </div>
      <div class="settings-fields">
        <label class="settings-field">
          Reader name
          <AppInput
            v-model="label"
            class="settings-input"
            type="text"
            maxlength="64"
            placeholder="Who this reader token is for"
            @keydown.enter="createReader"
          />
        </label>
        <label class="settings-field settings-field--narrow">
          Expires in days
          <AppInput v-model.number="expiryDays" class="settings-input" type="number" min="1" />
        </label>
        <AppButton variant="primary" :busy="busy" @click="createReader">Create reader</AppButton>
      </div>
    </div>

    <div v-if="issued" class="issued-card">
      <div class="issued-head">
        <span class="settings-row-title">Setup for {{ issued.label }}</span>
        <AppChip tone="info">{{ issued.transport === 'link' ? 'Link' : 'ngrok' }}</AppChip>
        <span class="issued-spacer" />
        <AppButton size="sm" variant="ghost" @click="issued = null">Done</AppButton>
      </div>
      <p class="settings-text">
        Shown once. Send it privately. After closing this box the token cannot be shown again.
      </p>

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

      <p v-if="!issuedEndpoint" class="settings-text">
        {{
          issued.transport === 'link'
            ? 'Join Link to fill in your reader URL.'
            : 'Open the ngrok tunnel to fill in your URL, or replace MAILBOX_URL by hand.'
        }}
      </p>
    </div>

    <h5 class="settings-subtitle">Sankasten Link readers</h5>
    <AppEmptyState
      v-if="!state.linkStatus.configured"
      title="Sankasten Link is not connected."
      detail="Join Link in Transports to create offline readers."
    />
    <p v-else-if="state.linkReaders.length === 0" class="settings-text">No Link readers yet.</p>
    <ul v-else class="settings-rows">
      <li v-for="r in state.linkReaders" :key="r.id" class="settings-row">
        <span class="settings-row-title">{{ r.label }}</span>
        <span
          class="settings-badge"
          :class="{ ok: readerStatusLabel(!!r.revokedAt, r.expiresAt) === 'Active' }"
        >
          {{ readerStatusLabel(!!r.revokedAt, r.expiresAt) }}
        </span>
        <span class="settings-row-meta">Expires {{ formatWhen(r.expiresAt) }}</span>
        <template v-if="!r.revokedAt">
          <AppButton size="xs" variant="ghost" :busy="busy" @click="rotateLinkReader(r)">
            Rotate
          </AppButton>
          <AppConfirmButton
            :key="r.id"
            variant="danger"
            size="xs"
            confirm-label="Click again to revoke reader"
            :disabled="busy"
            @confirm="revokeLinkReader(r.id)"
          >
            Revoke
          </AppConfirmButton>
        </template>
      </li>
    </ul>

    <h5 class="settings-subtitle">ngrok Post Office readers</h5>
    <p v-if="state.localReaders.length === 0" class="settings-text">No local readers yet.</p>
    <ul v-else class="settings-rows">
      <li v-for="r in state.localReaders" :key="r.id" class="settings-row">
        <span class="settings-row-title">{{ r.label }}</span>
        <span
          class="settings-badge"
          :class="{ ok: readerStatusLabel(r.revoked, r.expiresAt) === 'Active' }"
        >
          {{ readerStatusLabel(r.revoked, r.expiresAt) }}
        </span>
        <span class="settings-row-meta">
          Expires {{ formatWhen(r.expiresAt) }}. Held {{ r.heldCount }}. Replies
          {{ formatBytes(r.replyBytes) }}. Last used {{ formatWhen(r.lastUsed) }}.
        </span>
        <template v-if="!r.revoked">
          <AppButton size="xs" variant="ghost" :busy="busy" @click="rotateLocalReader(r)">
            Rotate
          </AppButton>
          <AppConfirmButton
            :key="r.id"
            variant="danger"
            size="xs"
            confirm-label="Click again to revoke reader"
            :disabled="busy"
            @confirm="revokeLocalReader(r.id)"
          >
            Revoke
          </AppConfirmButton>
        </template>
        <AppConfirmButton
          v-else
          :key="`rm-${r.id}`"
          variant="ghost"
          size="xs"
          confirm-label="Click again to remove reader"
          :disabled="busy"
          @confirm="removeLocalReader(r.id)"
        >
          Remove
        </AppConfirmButton>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.reader-create-card {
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
