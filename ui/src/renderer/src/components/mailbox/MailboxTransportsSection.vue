<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import {
  AppBanner,
  AppButton,
  AppConfirmButton,
  AppDisclosure,
  AppIconButton,
  AppInput,
  AppSegmented
} from '@sankasten/ui'
import { formatWhen, ipcErrorMessage } from '../../mailboxFormat'
import type { MailboxDevicesList, MailboxState } from '../../../../preload/types'

const props = defineProps<{
  state: MailboxState
}>()

const emit = defineEmits<{
  refresh: []
  stateUpdate: [next: MailboxState]
}>()

type SetupMode = 'join' | 'device'

const setupMode = ref<SetupMode>('join')
const setupModeOptions = [
  { value: 'join' as const, label: 'Join with invite' },
  { value: 'device' as const, label: 'Add to existing account' }
]

const providerOptions = [
  { value: 'ngrok' as const, label: 'ngrok' },
  { value: 'local' as const, label: 'This machine only' }
]

const hourOptions = [1, 4, 8, 24].map((h) => ({
  value: h,
  label: `${h} ${h === 1 ? 'hour' : 'hours'}`
}))

const linkError = ref('')
const linkBusy = ref(false)
const inviteCode = ref('')
const accountIdInput = ref('')
const deviceName = ref(props.state.hostname || '')
const serverUrl = ref('')
const advancedOpen = ref(false)

const approveCode = ref('')
const devices = ref<MailboxDevicesList>({ devices: [], pending: [] })
const loadingDevices = ref(false)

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

function copyText(key: string, text: string): void {
  void navigator.clipboard.writeText(text)
  copied.value = key
  clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => (copied.value = ''), 1500)
}

async function loadDevices(): Promise<void> {
  if (!linkStatus.value.configured || linkStatus.value.daemonDown) {
    devices.value = { devices: [], pending: [] }
    return
  }
  loadingDevices.value = true
  try {
    devices.value = await window.api.mailbox.devicesList()
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    loadingDevices.value = false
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
  if (!inviteCode.value.trim()) {
    linkError.value = 'Enter an invite code to join Sankasten Link.'
    return
  }
  if (!deviceName.value.trim()) {
    linkError.value = 'Enter a machine name for this device.'
    return
  }
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.linkJoin(
      inviteCode.value.trim(),
      deviceName.value.trim(),
      serverUrl.value.trim() || undefined
    )
    inviteCode.value = ''
    emit('refresh')
  } catch (err) {
    linkError.value = ipcErrorMessage(err)
  } finally {
    linkBusy.value = false
  }
}

async function requestDeviceAdd(): Promise<void> {
  if (!accountIdInput.value.trim()) {
    linkError.value = 'Enter your Link account ID.'
    return
  }
  if (!deviceName.value.trim()) {
    linkError.value = 'Enter a machine name for this device.'
    return
  }
  linkBusy.value = true
  linkError.value = ''
  try {
    await window.api.mailbox.deviceRequest(
      accountIdInput.value.trim(),
      deviceName.value.trim(),
      serverUrl.value.trim() || undefined
    )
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
    linkError.value = 'Enter the 8 character approval code shown on the new machine.'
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
  if (!linkStatus.value.configured) return 'Not connected'
  if (linkStatus.value.connected) return 'Connected'
  if (linkStatus.value.connecting) return 'Connecting'
  return 'Offline'
})
</script>

<template>
  <section class="settings-section">
    <h4 class="settings-title">Transports</h4>
    <p class="settings-text">
      Sankasten Link holds letters, replies, and project sync while machines are off. ngrok serves
      readers straight from this machine while its tunnel is open.
    </p>

    <div class="transports-grid">
      <div class="transport-card">
        <div class="transport-head">
          <div class="transport-title-row">
            <span
              class="transport-dot"
              :class="{ on: linkStatus.connected, busy: linkStatus.connecting }"
              aria-hidden="true"
            />
            <h5 class="transport-title">Sankasten Link</h5>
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
          The Link daemon is not running. Restart the app to start it.
        </p>
        <p v-if="linkStatus.lastError" class="settings-error">{{ linkStatus.lastError }}</p>
        <p v-if="linkError" class="settings-error">{{ linkError }}</p>

        <template v-if="!linkStatus.configured">
          <template v-if="linkStatus.pendingDevice">
            <AppBanner tone="info" title="Waiting for device approval">
              Approve this machine from an existing device using the code below.
            </AppBanner>
            <div class="approval-code-box">
              <code class="approval-code">{{ linkStatus.pendingDevice.code }}</code>
              <AppIconButton
                size="sm"
                :icon="copied === 'code' ? 'check' : 'copy'"
                :label="copied === 'code' ? 'Copied' : 'Copy approval code'"
                @click="copyText('code', linkStatus.pendingDevice.code)"
              />
            </div>
            <p class="settings-text">
              Expires {{ formatWhen(linkStatus.pendingDevice.expiresAt) }}. Checking automatically.
            </p>
            <div class="settings-add">
              <AppButton variant="ghost" :busy="linkBusy" @click="cancelDeviceRequest">
                Cancel request
              </AppButton>
            </div>
          </template>

          <template v-else>
            <AppSegmented
              v-model="setupMode"
              :options="setupModeOptions"
              aria-label="Link setup mode"
            />

            <div class="settings-fields">
              <label v-if="setupMode === 'join'" class="settings-field">
                Invite code
                <AppInput
                  v-model="inviteCode"
                  mono
                  class="settings-input"
                  type="text"
                  autocomplete="off"
                  spellcheck="false"
                  placeholder="Paste one time invite code"
                />
              </label>
              <label v-else class="settings-field">
                Account ID
                <AppInput
                  v-model="accountIdInput"
                  mono
                  class="settings-input"
                  type="text"
                  autocomplete="off"
                  spellcheck="false"
                  placeholder="Existing Link account ID"
                />
              </label>
              <label class="settings-field">
                Machine name
                <AppInput
                  v-model="deviceName"
                  class="settings-input"
                  type="text"
                  maxlength="64"
                  placeholder="Workstation"
                />
              </label>
            </div>

            <AppDisclosure v-model:open="advancedOpen" label="Server URL">
              <div class="disclosure-inner">
                <label class="settings-field">
                  Link server
                  <AppInput
                    v-model="serverUrl"
                    mono
                    size="sm"
                    class="settings-input"
                    type="text"
                    spellcheck="false"
                    :placeholder="linkStatus.serverUrl || 'https://link.sankasten.com'"
                  />
                </label>
              </div>
            </AppDisclosure>

            <div class="settings-add">
              <AppButton
                v-if="setupMode === 'join'"
                variant="primary"
                :busy="linkBusy"
                :disabled="linkStatus.daemonDown"
                @click="joinLink"
              >
                Join Link
              </AppButton>
              <AppButton
                v-else
                variant="primary"
                :busy="linkBusy"
                :disabled="linkStatus.daemonDown"
                @click="requestDeviceAdd"
              >
                Request approval code
              </AppButton>
            </div>
          </template>
        </template>

        <template v-else>
          <dl class="settings-facts">
            <dt>Account ID</dt>
            <dd class="copy-fact">
              <code class="mono-val">{{ linkStatus.accountId }}</code>
              <AppIconButton
                v-if="linkStatus.accountId"
                size="xs"
                :icon="copied === 'account' ? 'check' : 'copy'"
                :label="copied === 'account' ? 'Copied' : 'Copy account ID'"
                @click="copyText('account', linkStatus.accountId!)"
              />
            </dd>
            <dt>Reader URL</dt>
            <dd class="copy-fact">
              <code v-tip="linkStatus.readerUrl" class="mono-val">{{ linkStatus.readerUrl }}</code>
              <AppIconButton
                v-if="linkStatus.readerUrl"
                size="xs"
                :icon="copied === 'readerUrl' ? 'check' : 'copy'"
                :label="copied === 'readerUrl' ? 'Copied' : 'Copy reader URL'"
                @click="copyText('readerUrl', linkStatus.readerUrl!)"
              />
            </dd>
            <dt>This machine</dt>
            <dd>{{ linkStatus.deviceName || 'Unnamed' }}</dd>
          </dl>

          <h6 class="settings-subtitle">Approve a new device</h6>
          <div class="settings-add">
            <AppInput
              v-model="approveCode"
              mono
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
            <h6 class="settings-subtitle">Pending requests</h6>
            <ul class="settings-rows">
              <li v-for="p in devices.pending" :key="p.id" class="settings-row">
                <span class="settings-row-title">{{ p.name }}</span>
                <span class="settings-row-meta">{{ p.code }}</span>
                <AppButton size="xs" variant="primary" :busy="linkBusy" @click="approvePendingDevice(p.id)">
                  Approve
                </AppButton>
              </li>
            </ul>
          </template>

          <h6 class="settings-subtitle">Devices</h6>
          <p v-if="loadingDevices && devices.devices.length === 0" class="settings-text">
            Loading devices...
          </p>
          <ul v-else class="settings-rows">
            <li v-for="dev in devices.devices" :key="dev.id" class="settings-row">
              <span class="settings-row-title">{{ dev.name }}</span>
              <span v-if="dev.isCurrent" class="settings-badge ok">This machine</span>
              <span v-if="dev.revokedAt" class="settings-badge">Revoked</span>
              <span class="settings-row-meta">{{ dev.id }}</span>
              <AppConfirmButton
                v-if="!dev.revokedAt"
                :key="dev.id"
                variant="danger"
                size="xs"
                confirm-label="Click again to revoke device"
                :disabled="linkBusy"
                @confirm="revokeDevice(dev.id)"
              >
                Revoke
              </AppConfirmButton>
            </li>
          </ul>

          <div class="transport-footer">
            <AppConfirmButton
              variant="ghost"
              size="sm"
              confirm-label="Click again to disconnect this machine"
              :disabled="linkBusy"
              @confirm="disconnectLink"
            >
              Disconnect this machine
            </AppConfirmButton>
          </div>
        </template>
      </div>

      <div class="transport-card">
        <div class="transport-head">
          <div class="transport-title-row">
            <span
              class="transport-dot"
              :class="{ on: localStatus.running, busy: localStatus.connecting }"
              aria-hidden="true"
            />
            <h5 class="transport-title">ngrok Post Office</h5>
            <span class="settings-badge" :class="{ ok: localStatus.running }">
              {{ localStatus.running ? 'Open' : localStatus.connecting ? 'Opening' : 'Closed' }}
            </span>
          </div>
        </div>

        <p v-if="localStatus.daemonDown" class="settings-error">
          The mailbox daemon is not running. Restart the app to start it.
        </p>
        <p v-if="localStatus.error" class="settings-error">{{ localStatus.error }}</p>
        <p v-if="tunnelError" class="settings-error">{{ tunnelError }}</p>

        <ul class="settings-rows">
          <li class="settings-row">
            <span v-if="localStatus.running" v-tip="localUrl" class="settings-row-meta">
              {{ localUrl }}, until {{ formatWhen(localStatus.until) }}
            </span>
            <span v-else class="settings-row-meta">
              Nobody outside this machine can reach the local post office.
            </span>
            <template v-if="localStatus.running">
              <AppIconButton
                size="xs"
                :icon="copied === 'ngrokUrl' ? 'check' : 'copy'"
                :label="copied === 'ngrokUrl' ? 'Copied' : 'Copy URL'"
                @click="copyText('ngrokUrl', localUrl)"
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
            </template>
          </li>
        </ul>

        <div class="settings-field">
          <span id="mailbox-provider">Provider</span>
          <AppSegmented
            v-model="tunnel.provider"
            :options="providerOptions"
            aria-labelledby="mailbox-provider"
          />
        </div>

        <div v-if="tunnel.provider === 'ngrok'" class="settings-fields">
          <label class="settings-field">
            Authtoken
            <AppInput
              v-model="tunnel.authtoken"
              mono
              class="settings-input"
              type="password"
              autocomplete="off"
              :placeholder="
                state.tunnel.authtokenSet
                  ? 'Saved, type to replace'
                  : 'Paste, or set NGROK_AUTHTOKEN'
              "
            />
          </label>
          <label class="settings-field">
            Domain
            <AppInput
              v-model="tunnel.domain"
              mono
              class="settings-input"
              type="text"
              spellcheck="false"
              placeholder="Optional"
            />
          </label>
        </div>
        <div v-else class="settings-fields">
          <label class="settings-field settings-field--narrow">
            Port
            <AppInput
              v-model.number="tunnel.localPort"
              class="settings-input"
              type="number"
              placeholder="7457"
            />
          </label>
        </div>

        <template v-if="!localStatus.running">
          <div class="settings-field">
            <span id="mailbox-hours">Open for</span>
            <AppSegmented v-model="hours" :options="hourOptions" aria-labelledby="mailbox-hours" />
          </div>
          <div class="settings-add">
            <AppButton
              variant="primary"
              :busy="tunnelBusy"
              :disabled="localStatus.daemonDown"
              @click="openTunnel"
            >
              Open tunnel
            </AppButton>
          </div>
          <p class="settings-text">Opening saves these settings first.</p>
        </template>
      </div>
    </div>
  </section>
</template>

<style scoped>
.transports-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(290px, 1fr));
  gap: var(--space-4);
  align-items: start;
}

.transport-card {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding: var(--space-4);
  background: var(--layer-raised);
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-lg);
  min-width: 0;
}

.transport-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
}

.transport-title-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  min-width: 0;
}

.transport-title {
  margin: 0;
  color: var(--color-fg-primary);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.transport-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--color-fg-muted);
}

.transport-dot.on {
  background: var(--color-success);
}

.transport-dot.busy {
  background: var(--color-amber);
}

.copy-fact {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  min-width: 0;
}

.mono-val {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  color: var(--color-fg-primary);
  user-select: text;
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

.disclosure-inner {
  padding-top: var(--space-2);
}

.transport-footer {
  padding-top: var(--space-2);
  border-top: 1px solid var(--color-border-subtle);
}
</style>
