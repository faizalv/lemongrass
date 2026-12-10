<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import {
  AppBanner,
  AppButton,
  AppConfirmButton,
  AppDisclosure,
  AppEmptyState,
  AppIcon,
  AppIconButton,
  AppInput,
  AppSegmented
} from '@sankasten/ui'
import sankastenLinkMark from '../../assets/sankasten-link.svg'
import MailboxIcon from './MailboxIcon.vue'
import { formatWhen, ipcErrorMessage } from '../../mailboxFormat'
import type { MailboxDevicesList, MailboxState } from '../../../../preload/types'

const props = defineProps<{
  state: MailboxState
}>()

const emit = defineEmits<{
  refresh: []
  stateUpdate: [next: MailboxState]
}>()

const providerOptions = [
  { value: 'ngrok' as const, label: 'ngrok' },
  { value: 'local' as const, label: 'Local' }
]

const hourOptions = [1, 4, 8, 24].map((h) => ({
  value: h,
  label: `${h}h`
}))

const linkError = ref('')
const linkBusy = ref(false)
const inviteCode = ref('')
const accountIdInput = ref('')
const deviceName = ref(props.state.hostname || '')

const approveCode = ref('')
const devices = ref<MailboxDevicesList>({ devices: [], pending: [] })
const devicesLoaded = ref(false)

const tunnelOpen = ref(props.state.localStatus.running || props.state.localStatus.connecting)
const tunnelError = ref('')
const tunnelBusy = ref(false)
const tunnel = reactive({
  provider: props.state.tunnel.provider,
  authtoken: '',
  domain: props.state.tunnel.domain,
  localPort: props.state.tunnel.localPort
})
const hours = ref(8)

const copied = ref('')
let copiedTimer: ReturnType<typeof setTimeout> | undefined
let pollTimer: ReturnType<typeof setTimeout> | undefined

watch(
  () => props.state.tunnel,
  (t) => {
    tunnel.provider = t.provider
    tunnel.domain = t.domain
    tunnel.localPort = t.localPort
  },
  { deep: true }
)

const linkStatus = computed(() => props.state.linkStatus)
const localStatus = computed(() => props.state.localStatus)
const localUrl = computed(() => localStatus.value.url ?? '')

watch(
  () => localStatus.value.running || localStatus.value.connecting,
  (active) => {
    if (active) tunnelOpen.value = true
  }
)

function copyText(key: string, text: string): void {
  void navigator.clipboard.writeText(text)
  copied.value = key
  clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => (copied.value = ''), 1500)
}

async function loadDevices(): Promise<void> {
  if (!linkStatus.value.configured || linkStatus.value.daemonDown) {
    devices.value = { devices: [], pending: [] }
    devicesLoaded.value = false
    return
  }
  try {
    devices.value = await window.api.mailbox.devicesList()
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    devicesLoaded.value = true
  }
}

function schedulePendingPoll(): void {
  clearTimeout(pollTimer)
  if (!linkStatus.value.pendingDevice || linkStatus.value.configured) return
  pollTimer = setTimeout(async () => {
    try {
      const result = await window.api.mailbox.devicePoll()
      if (result.approved) {
        emit('refresh')
        return
      }
    } catch {
      // Keep polling until approved, expired, or cancelled.
    }
    schedulePendingPoll()
  }, 3000)
}

watch(
  () => [linkStatus.value.configured, linkStatus.value.pendingDevice?.code],
  () => {
    void loadDevices()
    schedulePendingPoll()
  }
)

onMounted(() => {
  void loadDevices()
  schedulePendingPoll()
})

onUnmounted(() => {
  clearTimeout(copiedTimer)
  clearTimeout(pollTimer)
})

async function joinLink(): Promise<void> {
  if (!deviceName.value.trim()) {
    linkError.value = 'Enter a machine name.'
    return
  }
  if (!inviteCode.value.trim()) {
    linkError.value = 'Enter an invite code.'
    return
  }
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.linkJoin(inviteCode.value.trim(), deviceName.value.trim())
    inviteCode.value = ''
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function requestDeviceAdd(): Promise<void> {
  if (!deviceName.value.trim()) {
    linkError.value = 'Enter a machine name.'
    return
  }
  if (!accountIdInput.value.trim()) {
    linkError.value = 'Enter an account ID.'
    return
  }
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.deviceRequest(accountIdInput.value.trim(), deviceName.value.trim())
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function cancelDeviceRequest(): Promise<void> {
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.deviceCancelRequest()
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function approveDeviceByCode(): Promise<void> {
  const code = approveCode.value.trim()
  if (!code) {
    linkError.value = 'Enter the 8 character code.'
    return
  }
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.deviceApprove(code)
    approveCode.value = ''
    await loadDevices()
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function approvePendingDevice(pendingId: string): Promise<void> {
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.deviceApprove(undefined, pendingId)
    await loadDevices()
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function revokeDevice(deviceId: string): Promise<void> {
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.deviceRevoke(deviceId)
    await loadDevices()
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function deleteDevice(deviceId: string): Promise<void> {
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.deviceDelete(deviceId)
    await loadDevices()
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function reconnectLink(): Promise<void> {
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.linkReconnect()
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function disconnectLink(): Promise<void> {
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.linkDisconnect()
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

// Saves typed tunnel settings first so Open never ignores what was just entered.
async function openTunnel(): Promise<void> {
  tunnelBusy.value = true
  tunnelError.value = ''
  try {
    await window.api.mailbox.saveTunnel(
      tunnel.provider,
      tunnel.authtoken ? tunnel.authtoken : null,
      tunnel.domain,
      tunnel.localPort
    )
    tunnel.authtoken = ''
    const next = await window.api.mailbox.openTunnel(hours.value)
    emit('stateUpdate', next)
  } catch (err) {
    tunnelError.value = ipcErrorMessage(err)
  } finally {
    tunnelBusy.value = false
  }
}

async function closeTunnel(): Promise<void> {
  tunnelBusy.value = true
  tunnelError.value = ''
  try {
    const next = await window.api.mailbox.closeTunnel()
    emit('stateUpdate', next)
  } catch (err) {
    tunnelError.value = ipcErrorMessage(err)
  } finally {
    tunnelBusy.value = false
  }
}

const linkPhaseLabel = computed((): string => {
  if (linkStatus.value.daemonDown) return 'Daemon offline'
  if (!linkStatus.value.configured) return 'Off'
  if (linkStatus.value.connected) return 'Connected'
  if (linkStatus.value.connecting) return 'Connecting'
  return 'Offline'
})

const tunnelPhaseLabel = computed((): string => {
  if (localStatus.value.daemonDown) return 'Daemon offline'
  if (localStatus.value.running) return 'Open'
  if (localStatus.value.connecting) return 'Opening'
  return 'Closed'
})
</script>

<template>
  <section class="settings-section">
    <h4 class="settings-title">Connection</h4>

    <div class="connection-card">
      <div class="connection-head">
        <div class="connection-title-row">
          <img class="link-mark" :src="sankastenLinkMark" alt="" width="20" height="20" />
          <h5 class="connection-title">Sankasten Link</h5>
          <span
            class="connection-dot"
            :class="{ on: linkStatus.connected, busy: linkStatus.connecting }"
            aria-hidden="true"
          />
          <span class="settings-badge" :class="{ ok: linkStatus.connected }">
            {{ linkPhaseLabel }}
          </span>
        </div>
        <AppButton
          v-if="linkStatus.configured && !linkStatus.daemonDown"
          size="sm"
          variant="ghost"
          :busy="linkBusy"
          @click="reconnectLink"
        >
          Reconnect
        </AppButton>
      </div>

      <p v-if="linkStatus.daemonDown" class="settings-error">
        Link daemon offline. Restart the app.
      </p>
      <p v-if="linkStatus.lastError" class="settings-error">{{ linkStatus.lastError }}</p>
      <p v-if="linkError" class="settings-error">{{ linkError }}</p>

      <template v-if="!linkStatus.configured">
        <template v-if="linkStatus.pendingDevice">
          <AppBanner tone="info" title="Waiting for approval">
            Enter this code on an existing device.
          </AppBanner>
          <div class="approval-code-box">
            <code class="approval-code">{{ linkStatus.pendingDevice.code }}</code>
            <AppIconButton
              size="sm"
              :icon="copied === 'code' ? 'check' : 'copy'"
              :label="copied === 'code' ? 'Copied' : 'Copy code'"
              @click="copyText('code', linkStatus.pendingDevice.code)"
            />
          </div>
          <div class="pending-footer">
            <span class="meta-line">
              Expires {{ formatWhen(linkStatus.pendingDevice.expiresAt) }}
            </span>
            <AppButton size="sm" variant="ghost" :busy="linkBusy" @click="cancelDeviceRequest">
              Cancel
            </AppButton>
          </div>
        </template>

        <template v-else>
          <label class="settings-field">
            <span class="field-label">
              <MailboxIcon name="device" :size="12" />
              Machine name
            </span>
            <AppInput
              v-model="deviceName"
              class="settings-input"
              type="text"
              maxlength="64"
              placeholder="Workstation"
            />
          </label>

          <div class="onboarding-grid">
            <div class="onboarding-card">
              <div class="path-head">
                <div class="path-label">
                  <MailboxIcon name="invite" :size="13" />
                  <span>New account</span>
                </div>
                <span
                  v-tip="
                    'Create your single Sankasten Link account on this first device using a one time invite code. Additional machines join later without an invite.'
                  "
                  class="info-tip"
                  tabindex="0"
                  role="img"
                  aria-label="New account details"
                >
                  <AppIcon name="info" :size="13" />
                </span>
              </div>
              <p class="path-desc">First device on Sankasten Link, using a one time invite.</p>
              <AppInput
                v-model="inviteCode"
                class="settings-input"
                type="text"
                autocomplete="off"
                spellcheck="false"
                placeholder="Invite code"
                @keydown.enter="joinLink"
              />
              <div class="card-action">
                <AppButton
                  variant="primary"
                  :busy="linkBusy"
                  :disabled="linkStatus.daemonDown"
                  @click="joinLink"
                >
                  Create account
                </AppButton>
              </div>
            </div>

            <div class="onboarding-card">
              <div class="path-head">
                <div class="path-label">
                  <MailboxIcon name="device" :size="13" />
                  <span>Existing account</span>
                </div>
                <span
                  v-tip="
                    'Register this machine under your existing Sankasten Link account. Copy your Account ID from Connection on an already linked device, then approve the 8 character code there. No invite needed.'
                  "
                  class="info-tip"
                  tabindex="0"
                  role="img"
                  aria-label="Existing account details"
                >
                  <AppIcon name="info" :size="13" />
                </span>
              </div>
              <p class="path-desc">
                Register this machine under your single account with an approval code.
              </p>
              <AppInput
                v-model="accountIdInput"
                class="settings-input"
                type="text"
                autocomplete="off"
                spellcheck="false"
                placeholder="Account ID"
                @keydown.enter="requestDeviceAdd"
              />
              <div class="card-action">
                <AppButton
                  variant="ghost"
                  :busy="linkBusy"
                  :disabled="linkStatus.daemonDown"
                  @click="requestDeviceAdd"
                >
                  Request code
                </AppButton>
              </div>
            </div>
          </div>
        </template>
      </template>

      <template v-else>
        <dl class="settings-facts">
          <dt>Account ID</dt>
          <dd class="copy-fact">
            <span class="fact-val">{{ linkStatus.accountId }}</span>
            <AppIconButton
              v-if="linkStatus.accountId"
              size="xs"
              :icon="copied === 'account' ? 'check' : 'copy'"
              :label="copied === 'account' ? 'Copied' : 'Copy account ID'"
              @click="copyText('account', linkStatus.accountId!)"
            />
          </dd>
          <dt>MCP endpoint</dt>
          <dd class="copy-fact">
            <span v-tip="linkStatus.readerUrl" class="fact-val">{{ linkStatus.readerUrl }}</span>
            <AppIconButton
              v-if="linkStatus.readerUrl"
              size="xs"
              :icon="copied === 'mcpUrl' ? 'check' : 'copy'"
              :label="copied === 'mcpUrl' ? 'Copied' : 'Copy MCP endpoint'"
              @click="copyText('mcpUrl', linkStatus.readerUrl!)"
            />
          </dd>
          <dt>Machine</dt>
          <dd>{{ linkStatus.deviceName || 'Unnamed' }}</dd>
        </dl>

        <div class="devices-section">
          <div class="path-label">
            <MailboxIcon name="device" :size="13" />
            <span>Approve device</span>
          </div>
          <div class="onboarding-row">
            <AppInput
              v-model="approveCode"
              size="sm"
              class="settings-input"
              type="text"
              maxlength="12"
              spellcheck="false"
              placeholder="8 character code"
              @keydown.enter="approveDeviceByCode"
            />
            <AppButton size="sm" variant="ghost" :busy="linkBusy" @click="approveDeviceByCode">
              Approve
            </AppButton>
          </div>

          <template v-if="devices.pending.length > 0">
            <h6 class="settings-subtitle">Pending</h6>
            <ul class="settings-rows">
              <li v-for="p in devices.pending" :key="p.id" class="settings-row">
                <MailboxIcon name="device" :size="13" class="row-icon" />
                <span class="settings-row-title">{{ p.name }}</span>
                <span class="settings-row-meta">{{ p.code }}</span>
                <AppButton
                  size="xs"
                  variant="primary"
                  :busy="linkBusy"
                  @click="approvePendingDevice(p.id)"
                >
                  Approve
                </AppButton>
              </li>
            </ul>
          </template>

          <h6 class="settings-subtitle">Devices</h6>
          <AppEmptyState v-if="!devicesLoaded" size="sm" loading title="Loading devices" />
          <ul v-else class="settings-rows">
            <li v-for="dev in devices.devices" :key="dev.id" class="settings-row">
              <MailboxIcon name="device" :size="13" class="row-icon" />
              <span class="settings-row-title">{{ dev.name }}</span>
              <span v-if="dev.isCurrent" class="settings-badge ok">This machine</span>
              <span v-if="dev.revokedAt" class="settings-badge">Revoked</span>
              <span class="settings-row-meta">{{ dev.id }}</span>
              <AppConfirmButton
                v-if="!dev.revokedAt"
                :key="dev.id"
                variant="ghost"
                size="xs"
                confirm-label="Click again to revoke device"
                :disabled="linkBusy"
                @confirm="revokeDevice(dev.id)"
              >
                Revoke
              </AppConfirmButton>
              <AppConfirmButton
                v-else
                :key="`rm-${dev.id}`"
                variant="ghost"
                size="xs"
                confirm-label="Click again to remove device"
                :disabled="linkBusy"
                @confirm="deleteDevice(dev.id)"
              >
                Remove
              </AppConfirmButton>
            </li>
          </ul>
        </div>

        <div class="connection-footer">
          <AppConfirmButton
            variant="ghost"
            size="sm"
            confirm-label="Click again to disconnect this machine"
            :disabled="linkBusy"
            @confirm="disconnectLink"
          >
            Disconnect
          </AppConfirmButton>
        </div>
      </template>
    </div>

    <div class="tunnel-card">
      <div class="connection-head">
        <AppDisclosure v-model:open="tunnelOpen">
          <span class="tunnel-head-label">
            <MailboxIcon name="tunnel" :size="13" />
            Self-hosted tunnel
          </span>
        </AppDisclosure>
        <div class="connection-title-row">
          <span
            class="connection-dot"
            :class="{ on: localStatus.running, busy: localStatus.connecting }"
            aria-hidden="true"
          />
          <span class="settings-badge" :class="{ ok: localStatus.running }">
            {{ tunnelPhaseLabel }}
          </span>
        </div>
      </div>

      <div v-if="tunnelOpen" class="tunnel-body">
        <p v-if="localStatus.daemonDown" class="settings-error">
          Mailbox daemon offline. Restart the app.
        </p>
        <p v-if="localStatus.error" class="settings-error">{{ localStatus.error }}</p>
        <p v-if="tunnelError" class="settings-error">{{ tunnelError }}</p>

        <div v-if="localStatus.running" class="tunnel-live-row">
          <span v-tip="localUrl" class="fact-val">{{ localUrl }}</span>
          <span class="meta-line">{{ formatWhen(localStatus.until) }}</span>
          <AppIconButton
            size="xs"
            :icon="copied === 'tunnelUrl' ? 'check' : 'copy'"
            :label="copied === 'tunnelUrl' ? 'Copied' : 'Copy URL'"
            @click="copyText('tunnelUrl', localUrl)"
          />
          <AppConfirmButton
            variant="danger"
            size="xs"
            confirm-label="Click again to close tunnel"
            :disabled="tunnelBusy"
            @confirm="closeTunnel"
          >
            Close
          </AppConfirmButton>
        </div>

        <div class="tunnel-controls">
          <AppSegmented
            v-model="tunnel.provider"
            size="sm"
            :options="providerOptions"
            aria-label="Tunnel provider"
          />
          <AppSegmented
            v-if="!localStatus.running"
            v-model="hours"
            size="sm"
            :options="hourOptions"
            aria-label="Tunnel duration"
          />
        </div>

        <div v-if="tunnel.provider === 'ngrok'" class="settings-fields">
          <label class="settings-field">
            Authtoken
            <AppInput
              v-model="tunnel.authtoken"
              size="sm"
              class="settings-input"
              type="password"
              autocomplete="off"
              :placeholder="state.tunnel.authtokenSet ? 'Saved' : 'NGROK_AUTHTOKEN'"
            />
          </label>
          <label class="settings-field">
            Domain
            <AppInput
              v-model="tunnel.domain"
              size="sm"
              class="settings-input"
              type="text"
              spellcheck="false"
              placeholder="Optional"
            />
          </label>
          <AppButton
            v-if="!localStatus.running"
            size="sm"
            variant="ghost"
            :busy="tunnelBusy"
            :disabled="localStatus.daemonDown"
            @click="openTunnel"
          >
            Open tunnel
          </AppButton>
        </div>

        <div v-else class="settings-fields">
          <label class="settings-field settings-field--narrow">
            Port
            <AppInput
              v-model.number="tunnel.localPort"
              size="sm"
              class="settings-input"
              type="number"
              placeholder="7457"
            />
          </label>
          <AppButton
            v-if="!localStatus.running"
            size="sm"
            variant="ghost"
            :busy="tunnelBusy"
            :disabled="localStatus.daemonDown"
            @click="openTunnel"
          >
            Open tunnel
          </AppButton>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.connection-card,
.tunnel-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding: var(--space-4);
  background: var(--layer-raised);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-lg);
  min-width: 0;
}

.connection-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
}

.connection-title-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  min-width: 0;
}

.link-mark {
  display: block;
  flex-shrink: 0;
  border-radius: 4px;
}

.connection-title {
  margin: 0;
  color: var(--color-fg-primary);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.connection-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--color-fg-muted);
}

.connection-dot.on {
  background: var(--color-success);
}

.connection-dot.busy {
  background: var(--color-amber);
}

.field-label,
.path-label,
.tunnel-head-label {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
}

.path-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
}

.path-label {
  color: var(--color-fg-primary);
  font-size: var(--text-xs);
  font-weight: var(--weight-semibold);
}

.info-tip {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--color-fg-muted);
  border-radius: var(--radius-sm);
  cursor: help;
  transition: color var(--duration-fast) var(--ease-out);
}

.info-tip:hover,
.info-tip:focus-visible {
  color: var(--color-fg-primary);
}

.info-tip:focus-visible {
  outline: 1px solid var(--color-amber);
  outline-offset: 2px;
}

.onboarding-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: var(--space-3);
}

.onboarding-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding: var(--space-3);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
  min-width: 0;
}

.path-desc {
  flex: 1;
  margin: 0;
  color: var(--color-fg-muted);
  font-size: var(--text-xs);
  line-height: var(--leading-relaxed);
}

.card-action {
  padding-top: var(--space-1);
}

.row-icon {
  flex-shrink: 0;
  color: var(--color-fg-muted);
}

.onboarding-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.onboarding-row > .settings-input {
  flex: 1;
  min-width: 0;
}

.pending-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
}

.meta-line {
  color: var(--color-fg-muted);
  font-size: var(--text-xs);
  white-space: nowrap;
}

.copy-fact {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  min-width: 0;
}

.fact-val {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--color-fg-primary);
  font-size: var(--text-sm);
  user-select: text;
}

.devices-section {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding-top: var(--space-3);
  border-top: 1px solid var(--color-border-subtle);
}

.approval-code-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
  padding: var(--space-3);
  background: var(--layer-input);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
}

.approval-code {
  font-family: var(--font-mono);
  font-size: var(--text-lg);
  font-weight: var(--weight-semibold);
  letter-spacing: 0.14em;
  color: var(--color-amber);
  user-select: text;
}

.connection-footer {
  padding-top: var(--space-2);
  border-top: 1px solid var(--color-border-subtle);
}

.tunnel-body {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding-top: var(--space-3);
  border-top: 1px solid var(--color-border-subtle);
}

.tunnel-live-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-2) var(--space-3);
  background: var(--layer-input);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
}

.tunnel-controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
}
</style>
