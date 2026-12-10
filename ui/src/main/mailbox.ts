// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { BrowserWindow, ipcMain, powerMonitor } from 'electron'
import { readFileSync } from 'fs'
import { homedir, hostname } from 'os'
import { join } from 'path'
import { notify } from './appNotify'
import { ipcConnect } from './ipcAddress'
import { recordNotification } from './notifications'
import {
  ZERO_TIME,
  aliasForProject,
  applyUnreadIds,
  callIpcJson,
  createReconnectController,
  dropProjectFromConfig,
  issueLocalReader,
  loadMailboxConfig,
  mergeUnreadCounts,
  noticeForLinkHint,
  noticeForMailboxHint,
  noticeInputForLinkHint,
  noticeInputForMailboxHint,
  projectLocalReaders,
  removeLocalReader,
  revokeLocalReader,
  rotateLocalReader,
  sanitizeContact,
  sanitizeContactPostcode,
  sanitizeDevice,
  sanitizeDraft,
  sanitizeInboxLetter,
  sanitizeLinkReader,
  sanitizeLinkStatus,
  sanitizeLocalStatus,
  sanitizeObjectView,
  sanitizePartContent,
  sanitizePendingDevice,
  sanitizePostcode,
  sanitizeSentLetter,
  sanitizeSyncProgress,
  sanitizeSyncResult,
  sanitizeSyncStatus,
  saveMailboxConfig,
  updateLocalReader,
  type LinkHintPayload,
  type MailboxDaemonRawStatus,
  type MailboxHintPayload,
  type RegistryProject
} from './mailboxCore'
import type {
  MailboxContact,
  MailboxContactPostcode,
  MailboxDevice,
  MailboxDevicesList,
  MailboxDraft,
  MailboxInboxLetter,
  MailboxIssuedToken,
  MailboxLinkReader,
  MailboxLinkStatus,
  MailboxObjectView,
  MailboxPartContent,
  MailboxPendingDevice,
  MailboxPostcode,
  MailboxProjectInfo,
  MailboxSendDraftRequest,
  MailboxSendResult,
  MailboxSentLetter,
  MailboxState,
  MailboxSyncAutoMatch,
  MailboxSyncCheck,
  MailboxSyncResult,
  MailboxSyncStatus
} from '../preload/types'

const STORE_DIR = join(homedir(), '.lemongrass')

let currentWindow: () => BrowserWindow | undefined = () => undefined

function loadRegistry(): RegistryProject[] {
  try {
    const projects = JSON.parse(
      readFileSync(join(STORE_DIR, 'projects.json'), 'utf-8')
    ) as RegistryProject[]
    return projects.filter((p) => !p.deletedAt)
  } catch {
    return []
  }
}

function callMailboxDaemon<T extends Record<string, unknown>>(
  payload: Record<string, unknown>,
  timeoutMs = 40_000
): Promise<T> {
  return callIpcJson<T>(() => ipcConnect('mailbox'), 'mailbox', payload, timeoutMs)
}

function callLinkDaemon<T extends Record<string, unknown>>(
  payload: Record<string, unknown>,
  timeoutMs = 40_000
): Promise<T> {
  return callIpcJson<T>(() => ipcConnect('link'), 'link', payload, timeoutMs)
}

async function mailboxDaemonStatus(
  op: 'reload' | 'status'
): Promise<MailboxDaemonRawStatus | null> {
  try {
    const resp = await callMailboxDaemon<{ status?: MailboxDaemonRawStatus }>({ op })
    return resp.status ?? null
  } catch {
    return null
  }
}

async function linkDaemonStatus(): Promise<MailboxLinkStatus> {
  try {
    const resp = await callLinkDaemon<{ status?: unknown }>({ op: 'status' }, 10_000)
    return sanitizeLinkStatus(resp.status)
  } catch {
    return sanitizeLinkStatus(null)
  }
}

async function listLinkReadersSafe(configured: boolean): Promise<MailboxLinkReader[]> {
  if (!configured) return []
  try {
    const resp = await callLinkDaemon<{ grants?: unknown[] }>({ op: 'grants_list' }, 15_000)
    return Array.isArray(resp.grants)
      ? resp.grants.map(sanitizeLinkReader).filter((g): g is MailboxLinkReader => g !== null)
      : []
  } catch {
    return []
  }
}

function notifyRendererChanged(): void {
  const win = currentWindow()
  if (win && !win.isDestroyed()) win.webContents.send('mailbox:changed')
}

async function buildState(localOp: 'reload' | 'status' = 'status'): Promise<MailboxState> {
  const cfg = loadMailboxConfig(STORE_DIR)
  const [rawLocal, linkStatus] = await Promise.all([
    mailboxDaemonStatus(localOp),
    linkDaemonStatus()
  ])
  const localStatus = sanitizeLocalStatus(rawLocal)
  const linkReaders = await listLinkReadersSafe(linkStatus.configured)
  const projects: MailboxProjectInfo[] = loadRegistry().map((p) => ({
    projectId: p.id,
    name: p.name,
    alias: aliasForProject(cfg, p),
    path: p.path
  }))
  const unread = mergeUnreadCounts(localStatus, linkStatus)
  return {
    tunnel: {
      provider: cfg.tunnel.provider,
      authtokenSet: !!cfg.tunnel.authtoken,
      domain: cfg.tunnel.domain ?? '',
      localPort: cfg.tunnel.localPort ?? 0
    },
    localStatus,
    linkStatus,
    localReaders: projectLocalReaders(cfg.grants, rawLocal),
    linkReaders,
    projects,
    unreadCount: unread.unreadCount,
    unreadByProject: unread.unreadByProject,
    hostname: hostname()
  }
}

const reconnectController = createReconnectController(async () => {
  await callLinkDaemon({ op: 'reconnect' }, 10_000)
  notifyRendererChanged()
})

function resolveProjectContext(
  projectId?: string,
  fallbackName?: string
): { path?: string; name?: string } {
  const match = projectId ? loadRegistry().find((p) => p.id === projectId) : undefined
  return {
    path: match?.path,
    name: match?.name || fallbackName
  }
}

export function handleMailboxHint(
  hint: MailboxHintPayload,
  getWindow: () => BrowserWindow | undefined
): { ok: boolean } {
  const win = getWindow()
  const project = resolveProjectContext(hint.project_id, hint.project_name)
  const record = noticeInputForMailboxHint(hint, project.path)
  if (record) recordNotification(record)
  const notice = noticeForMailboxHint(hint, project.name)
  if (notice && win && !win.isDestroyed()) notify(win, notice)
  notifyRendererChanged()
  return { ok: true }
}

export function handleLinkHint(
  hint: LinkHintPayload,
  getWindow: () => BrowserWindow | undefined
): { ok: boolean } {
  const win = getWindow()
  if (hint.kind === 'sync_progress') {
    const progress = sanitizeSyncProgress(hint, hint.project_id)
    if (progress && win && !win.isDestroyed()) {
      win.webContents.send('mailbox:sync-progress', progress)
    }
    if (progress?.phase === 'done' || progress?.phase === 'error') notifyRendererChanged()
    return { ok: true }
  }
  const project = resolveProjectContext(hint.project_id, hint.project_name)
  const record = noticeInputForLinkHint(hint, project.path)
  if (record) recordNotification(record)
  const notice = noticeForLinkHint(hint, project.name)
  if (notice && win && !win.isDestroyed()) notify(win, notice)
  notifyRendererChanged()
  return { ok: true }
}

export async function refreshLinkProjects(): Promise<void> {
  try {
    await callLinkDaemon({ op: 'refresh_projects' }, 10_000)
  } catch {
    // Best effort: the daemon may not be running or configured yet.
  }
}

// Called by the purge of a deleted project: drops its alias from mailbox.json, reloads the local
// post office, and asks the Link daemon to detach and refresh its served postcodes.
export async function dropMailboxProject(projectId: string): Promise<void> {
  if (dropProjectFromConfig(STORE_DIR, projectId)) {
    await mailboxDaemonStatus('reload')
  }
  try {
    await callLinkDaemon({ op: 'sync_detach', project_id: projectId }, 10_000)
  } catch {
    // Ignore when not attached or not configured.
  }
  await refreshLinkProjects()
}

export function registerMailboxHandlers(getWindow: () => BrowserWindow | undefined): void {
  currentWindow = getWindow

  // Poke lgrassd link to reconnect immediately when the machine wakes or unlocks.
  powerMonitor.on('resume', () => void reconnectController.trigger())
  powerMonitor.on('unlock-screen', () => void reconnectController.trigger())

  ipcMain.handle('mailbox:state', () => buildState('status'))

  // Local post office & ngrok tunnel controls
  ipcMain.handle(
    'mailbox:saveTunnel',
    (
      _e,
      provider: 'ngrok' | 'local',
      authtoken: string | null,
      domain: string,
      localPort: number
    ) => {
      const cfg = loadMailboxConfig(STORE_DIR)
      cfg.tunnel.provider = provider === 'local' ? 'local' : 'ngrok'
      if (authtoken !== null) cfg.tunnel.authtoken = authtoken.trim() || undefined
      cfg.tunnel.domain = domain.trim() || undefined
      cfg.tunnel.localPort = localPort > 0 ? localPort : undefined
      saveMailboxConfig(STORE_DIR, cfg)
      return buildState('reload')
    }
  )

  ipcMain.handle('mailbox:openTunnel', (_e, hours: number) => {
    const cfg = loadMailboxConfig(STORE_DIR)
    cfg.tunnel.until = new Date(Date.now() + Math.max(0.25, hours) * 3_600_000).toISOString()
    saveMailboxConfig(STORE_DIR, cfg)
    return buildState('reload')
  })

  ipcMain.handle('mailbox:closeTunnel', () => {
    const cfg = loadMailboxConfig(STORE_DIR)
    cfg.tunnel.until = ZERO_TIME
    saveMailboxConfig(STORE_DIR, cfg)
    return buildState('reload')
  })

  // Local ngrok reader grants
  ipcMain.handle(
    'mailbox:localReaderCreate',
    async (_e, label: string, expiresAt?: string, days?: number): Promise<MailboxIssuedToken> => {
      const issued = issueLocalReader(STORE_DIR, label, expiresAt, days)
      await mailboxDaemonStatus('reload')
      notifyRendererChanged()
      return issued
    }
  )

  ipcMain.handle(
    'mailbox:localReaderUpdate',
    async (_e, id: string, label: string, expiresAt: string): Promise<MailboxState> => {
      updateLocalReader(STORE_DIR, id, label, expiresAt)
      const next = await buildState('reload')
      notifyRendererChanged()
      return next
    }
  )

  ipcMain.handle(
    'mailbox:localReaderRotate',
    async (_e, id: string, expiresAt?: string): Promise<MailboxIssuedToken> => {
      const issued = rotateLocalReader(STORE_DIR, id, expiresAt)
      await mailboxDaemonStatus('reload')
      notifyRendererChanged()
      return issued
    }
  )

  ipcMain.handle('mailbox:localReaderRevoke', async (_e, id: string): Promise<MailboxState> => {
    revokeLocalReader(STORE_DIR, id)
    const next = await buildState('reload')
    notifyRendererChanged()
    return next
  })

  ipcMain.handle('mailbox:localReaderRemove', async (_e, id: string): Promise<MailboxState> => {
    removeLocalReader(STORE_DIR, id)
    const next = await buildState('reload')
    notifyRendererChanged()
    return next
  })

  ipcMain.handle('mailbox:dismissLocalNotice', async (_e, grantId: string): Promise<void> => {
    await callMailboxDaemon({ op: 'dismiss_notice', grant_id: grantId })
    notifyRendererChanged()
  })

  ipcMain.handle('mailbox:dismissLinkNotice', async (_e, mailId: string): Promise<void> => {
    await callLinkDaemon({ op: 'dismiss_notice', mail_id: mailId })
    notifyRendererChanged()
  })

  // Link account & device lifecycle
  ipcMain.handle(
    'mailbox:linkJoin',
    async (
      _e,
      inviteCode: string,
      deviceName: string,
      serverUrl?: string
    ): Promise<MailboxLinkStatus> => {
      const resp = await callLinkDaemon<{ status?: unknown }>({
        op: 'join',
        invite_code: inviteCode,
        device_name: deviceName,
        ...(serverUrl ? { server_url: serverUrl } : {})
      })
      notifyRendererChanged()
      return sanitizeLinkStatus(resp.status)
    }
  )

  ipcMain.handle('mailbox:linkDisconnect', async (): Promise<void> => {
    await callLinkDaemon({ op: 'disconnect' })
    notifyRendererChanged()
  })

  ipcMain.handle('mailbox:linkReconnect', async (): Promise<void> => {
    await callLinkDaemon({ op: 'reconnect' }, 10_000)
    notifyRendererChanged()
  })

  ipcMain.handle('mailbox:networkOnline', async (): Promise<void> => {
    await reconnectController.trigger()
  })

  ipcMain.handle(
    'mailbox:deviceRequest',
    async (
      _e,
      accountId: string,
      deviceName: string,
      serverUrl?: string
    ): Promise<MailboxPendingDevice> => {
      const resp = await callLinkDaemon<{ pending?: unknown }>({
        op: 'device_request',
        account_id: accountId,
        device_name: deviceName,
        ...(serverUrl ? { server_url: serverUrl } : {})
      })
      const pending = sanitizePendingDevice(resp.pending)
      if (!pending) throw new Error('mailbox: invalid pending device response')
      notifyRendererChanged()
      return pending
    }
  )

  ipcMain.handle(
    'mailbox:devicePoll',
    async (): Promise<{ approved: boolean; status: MailboxLinkStatus }> => {
      const resp = await callLinkDaemon<{ approved?: boolean; status?: unknown }>({
        op: 'device_poll'
      })
      if (resp.approved) notifyRendererChanged()
      return {
        approved: Boolean(resp.approved),
        status: sanitizeLinkStatus(resp.status)
      }
    }
  )

  ipcMain.handle('mailbox:deviceCancelRequest', async (): Promise<void> => {
    await callLinkDaemon({ op: 'device_cancel_request' })
    notifyRendererChanged()
  })

  ipcMain.handle('mailbox:devicesList', async (): Promise<MailboxDevicesList> => {
    const resp = await callLinkDaemon<{ devices?: unknown[]; pending?: unknown[] }>({
      op: 'devices_list'
    })
    return {
      devices: Array.isArray(resp.devices)
        ? resp.devices.map(sanitizeDevice).filter((d): d is MailboxDevice => d !== null)
        : [],
      pending: Array.isArray(resp.pending)
        ? resp.pending
            .map(sanitizePendingDevice)
            .filter((p): p is MailboxPendingDevice => p !== undefined)
        : []
    }
  })

  ipcMain.handle(
    'mailbox:deviceApprove',
    async (_e, code?: string, pendingId?: string): Promise<MailboxDevice | null> => {
      const resp = await callLinkDaemon<{ device?: unknown }>({
        op: 'device_approve',
        ...(code ? { code } : {}),
        ...(pendingId ? { pending_id: pendingId } : {})
      })
      notifyRendererChanged()
      return sanitizeDevice(resp.device)
    }
  )

  ipcMain.handle('mailbox:deviceRevoke', async (_e, deviceId: string): Promise<void> => {
    await callLinkDaemon({ op: 'device_revoke', device_id: deviceId })
    notifyRendererChanged()
  })

  ipcMain.handle('mailbox:deviceDelete', async (_e, deviceId: string): Promise<void> => {
    await callLinkDaemon({ op: 'device_delete', device_id: deviceId })
    notifyRendererChanged()
  })

  // Link reader grants
  ipcMain.handle('mailbox:linkReadersList', async (): Promise<MailboxLinkReader[]> => {
    const resp = await callLinkDaemon<{ grants?: unknown[] }>({ op: 'grants_list' })
    return Array.isArray(resp.grants)
      ? resp.grants.map(sanitizeLinkReader).filter((g): g is MailboxLinkReader => g !== null)
      : []
  })

  ipcMain.handle(
    'mailbox:linkReaderCreate',
    async (_e, label: string, expiresAt: string): Promise<MailboxIssuedToken> => {
      const resp = await callLinkDaemon<{ grant?: unknown; token?: unknown }>({
        op: 'grant_create',
        label,
        expires_at: expiresAt
      })
      const grant = sanitizeLinkReader(resp.grant)
      const token = typeof resp.token === 'string' ? resp.token : ''
      if (!grant || !token) throw new Error('mailbox: invalid reader grant response')
      notifyRendererChanged()
      return {
        id: grant.id,
        label: grant.label,
        transport: 'link',
        token,
        expiresAt: grant.expiresAt
      }
    }
  )

  ipcMain.handle(
    'mailbox:linkReaderRotate',
    async (_e, grantId: string, expiresAt?: string): Promise<MailboxIssuedToken> => {
      const resp = await callLinkDaemon<{ grant?: unknown; token?: unknown }>({
        op: 'grant_rotate',
        grant_id: grantId,
        ...(expiresAt ? { expires_at: expiresAt } : {})
      })
      const grant = sanitizeLinkReader(resp.grant)
      const token = typeof resp.token === 'string' ? resp.token : ''
      if (!grant || !token) throw new Error('mailbox: invalid reader rotate response')
      notifyRendererChanged()
      return {
        id: grant.id,
        label: grant.label,
        transport: 'link',
        token,
        expiresAt: grant.expiresAt
      }
    }
  )

  ipcMain.handle('mailbox:linkReaderRevoke', async (_e, grantId: string): Promise<void> => {
    await callLinkDaemon({ op: 'grant_revoke', grant_id: grantId })
    notifyRendererChanged()
  })

  // Contacts & postcodes
  ipcMain.handle('mailbox:contactsList', async (): Promise<MailboxContact[]> => {
    const resp = await callLinkDaemon<{ contacts?: unknown[] }>({ op: 'contacts_list' })
    return Array.isArray(resp.contacts)
      ? resp.contacts.map(sanitizeContact).filter((c): c is MailboxContact => c !== null)
      : []
  })

  ipcMain.handle(
    'mailbox:contactAdd',
    async (_e, email?: string, peer?: string): Promise<MailboxContact | null> => {
      const resp = await callLinkDaemon<{ contact?: unknown }>({
        op: 'contact_add',
        ...(email ? { email } : {}),
        ...(peer ? { peer } : {})
      })
      notifyRendererChanged()
      return sanitizeContact(resp.contact)
    }
  )

  ipcMain.handle('mailbox:contactRemove', async (_e, peer: string): Promise<void> => {
    await callLinkDaemon({ op: 'contact_remove', peer })
    notifyRendererChanged()
  })

  ipcMain.handle(
    'mailbox:contactPostcodes',
    async (_e, peer: string): Promise<{ owner: string; postcodes: MailboxContactPostcode[] }> => {
      const resp = await callLinkDaemon<{ owner?: unknown; postcodes?: unknown[] }>({
        op: 'contact_postcodes',
        peer
      })
      return {
        owner: typeof resp.owner === 'string' ? resp.owner : peer,
        postcodes: Array.isArray(resp.postcodes)
          ? resp.postcodes
              .map(sanitizeContactPostcode)
              .filter((p): p is MailboxContactPostcode => p !== null)
          : []
      }
    }
  )

  ipcMain.handle('mailbox:postcodesList', async (): Promise<MailboxPostcode[]> => {
    const resp = await callLinkDaemon<{ postcodes?: unknown[] }>({ op: 'postcodes_list' })
    return Array.isArray(resp.postcodes)
      ? resp.postcodes.map(sanitizePostcode).filter((p): p is MailboxPostcode => p !== null)
      : []
  })

  ipcMain.handle(
    'mailbox:postcodeEnsure',
    async (_e, projectId: string): Promise<MailboxPostcode | null> => {
      const resp = await callLinkDaemon<{ postcode?: unknown }>({
        op: 'postcode_ensure',
        project_id: projectId
      })
      return sanitizePostcode(resp.postcode)
    }
  )

  ipcMain.handle(
    'mailbox:postcodeShare',
    async (_e, postcodeId: string, peer: string): Promise<void> => {
      await callLinkDaemon({ op: 'postcode_share', postcode_id: postcodeId, peer })
    }
  )

  ipcMain.handle(
    'mailbox:postcodeRevoke',
    async (_e, postcodeId: string, peer: string): Promise<void> => {
      await callLinkDaemon({ op: 'postcode_revoke', postcode_id: postcodeId, peer })
    }
  )

  // Letters: Drafts, Inbox, Sent, Send, Read marks
  ipcMain.handle('mailbox:listDrafts', async (_e, projectId?: string): Promise<MailboxDraft[]> => {
    const resp = await callMailboxDaemon<{ drafts?: unknown[] }>({
      op: 'list_drafts',
      ...(projectId ? { project_id: projectId } : {})
    })
    return Array.isArray(resp.drafts)
      ? resp.drafts.map(sanitizeDraft).filter((d): d is MailboxDraft => d !== null)
      : []
  })

  ipcMain.handle(
    'mailbox:listInbox',
    async (_e, projectId?: string): Promise<MailboxInboxLetter[]> => {
      const [inboxResp, unreadResp] = await Promise.all([
        callMailboxDaemon<{ letters?: unknown[] }>({
          op: 'list_inbox',
          ...(projectId ? { project_id: projectId } : {})
        }),
        callLinkDaemon<{ unreadIds?: Record<string, string[]> }>(
          { op: 'mail_unread' },
          5_000
        ).catch(() => ({ unreadIds: {} }))
      ])
      const letters = Array.isArray(inboxResp.letters)
        ? inboxResp.letters
            .map(sanitizeInboxLetter)
            .filter((l): l is MailboxInboxLetter => l !== null)
        : []
      return applyUnreadIds(letters, unreadResp.unreadIds ?? {})
    }
  )

  ipcMain.handle(
    'mailbox:readInboxPart',
    async (_e, projectId: string, mailId: string, part: string): Promise<MailboxPartContent> => {
      const resp = await callMailboxDaemon({
        op: 'read_inbox_part',
        project_id: projectId,
        mail_id: mailId,
        part
      })
      return sanitizePartContent(resp)
    }
  )

  ipcMain.handle(
    'mailbox:markInboxRead',
    async (_e, projectId: string, mailId: string, transport: 'link' | 'ngrok'): Promise<void> => {
      if (transport === 'link') {
        await callLinkDaemon({ op: 'mail_mark_read', project_id: projectId, mail_id: mailId })
      } else {
        await callMailboxDaemon({ op: 'mark_inbox_read', project_id: projectId, mail_id: mailId })
      }
      notifyRendererChanged()
    }
  )

  ipcMain.handle(
    'mailbox:listSent',
    async (_e, projectId?: string): Promise<MailboxSentLetter[]> => {
      const resp = await callMailboxDaemon<{ letters?: unknown[] }>({
        op: 'list_sent',
        ...(projectId ? { project_id: projectId } : {})
      })
      return Array.isArray(resp.letters)
        ? resp.letters.map(sanitizeSentLetter).filter((l): l is MailboxSentLetter => l !== null)
        : []
    }
  )

  ipcMain.handle(
    'mailbox:sendDraft',
    async (_e, req: MailboxSendDraftRequest): Promise<MailboxSendResult> => {
      if (req.transport === 'ngrok') {
        if (!req.grantId) throw new Error('mailbox: pick a reader before sending')
        const resp = await callMailboxDaemon<{ mail?: { mailId?: string; sentAt?: string } }>({
          op: 'send_local',
          project_id: req.projectId,
          draft_id: req.draftId,
          grant_id: req.grantId
        })
        notifyRendererChanged()
        return {
          mailId: String(resp.mail?.mailId ?? ''),
          sentAt: String(resp.mail?.sentAt ?? new Date().toISOString())
        }
      }
      const resp = await callLinkDaemon<{ mailId?: string; sentAt?: string }>({
        op: 'mail_send',
        project_id: req.projectId,
        draft_id: req.draftId,
        to_type: req.toType,
        ...(req.toAccount ? { to_account: req.toAccount } : {}),
        ...(req.toPostcode ? { to_postcode: req.toPostcode } : {}),
        ...(req.grantId ? { to_grant: req.grantId } : {}),
        ...(req.toLabel ? { to_label: req.toLabel } : {})
      })
      notifyRendererChanged()
      return {
        mailId: String(resp.mailId ?? ''),
        sentAt: String(resp.sentAt ?? new Date().toISOString())
      }
    }
  )

  // Project biblio/ object sync
  ipcMain.handle('mailbox:objectsList', async (): Promise<MailboxObjectView[]> => {
    const resp = await callLinkDaemon<{ objects?: unknown[] }>({ op: 'objects_list' })
    return Array.isArray(resp.objects)
      ? resp.objects.map(sanitizeObjectView).filter((o): o is MailboxObjectView => o !== null)
      : []
  })

  ipcMain.handle(
    'mailbox:syncStatus',
    async (_e, projectId: string): Promise<MailboxSyncStatus> => {
      const resp = await callLinkDaemon<{ sync?: unknown }>({
        op: 'sync_status',
        project_id: projectId
      })
      return sanitizeSyncStatus(resp.sync, projectId)
    }
  )

  ipcMain.handle('mailbox:syncCheck', async (_e, projectId: string): Promise<MailboxSyncCheck> => {
    const resp = await callLinkDaemon<{
      ahead?: boolean
      localBase?: number
      serverLatest?: number
    }>({ op: 'sync_check', project_id: projectId }, 10_000)
    return {
      ahead: Boolean(resp.ahead),
      localBase: typeof resp.localBase === 'number' ? resp.localBase : 0,
      serverLatest: typeof resp.serverLatest === 'number' ? resp.serverLatest : 0
    }
  })

  ipcMain.handle(
    'mailbox:syncAttach',
    async (
      _e,
      projectId: string,
      objectId?: string,
      createName?: string
    ): Promise<MailboxSyncStatus> => {
      const resp = await callLinkDaemon<{ sync?: unknown }>({
        op: 'sync_attach',
        project_id: projectId,
        ...(objectId ? { object_id: objectId } : {}),
        ...(createName ? { create_name: createName } : {})
      })
      notifyRendererChanged()
      return sanitizeSyncStatus(resp.sync, projectId)
    }
  )

  ipcMain.handle('mailbox:syncDetach', async (_e, projectId: string): Promise<void> => {
    await callLinkDaemon({ op: 'sync_detach', project_id: projectId })
    notifyRendererChanged()
  })

  ipcMain.handle('mailbox:syncRun', async (_e, projectId: string): Promise<MailboxSyncResult> => {
    const resp = await callLinkDaemon<{ result?: unknown }>(
      { op: 'sync_run', project_id: projectId },
      10 * 60_000
    )
    notifyRendererChanged()
    return sanitizeSyncResult(resp.result)
  })

  ipcMain.handle(
    'mailbox:syncAutoMatch',
    async (_e, projectId: string): Promise<MailboxSyncAutoMatch> => {
      const resp = await callLinkDaemon<{ origin?: unknown; match?: unknown }>({
        op: 'sync_auto_match',
        project_id: projectId
      })
      return {
        origin: typeof resp.origin === 'string' ? resp.origin : '',
        match: sanitizeObjectView(resp.match) ?? undefined
      }
    }
  )
}
