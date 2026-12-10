// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { createHash, randomBytes, randomUUID } from 'crypto'
import { chmodSync, existsSync, mkdirSync, readFileSync, renameSync, writeFileSync } from 'fs'
import type * as net from 'net'
import { join } from 'path'
import type {
  MailboxAddressNotice,
  MailboxContact,
  MailboxContactPostcode,
  MailboxDevice,
  MailboxDraft,
  MailboxInboxLetter,
  MailboxIssuedToken,
  MailboxLinkNotice,
  MailboxLinkReader,
  MailboxLinkStatus,
  MailboxLocalPostcode,
  MailboxLocalReader,
  MailboxLocalStatus,
  MailboxObjectView,
  MailboxOpenTarget,
  MailboxPartContent,
  MailboxPartSummary,
  MailboxPendingDevice,
  MailboxPostcode,
  MailboxReaderStats,
  MailboxSentLetter,
  MailboxSkippedFile,
  MailboxSyncConflict,
  MailboxSyncPhase,
  MailboxSyncProgress,
  MailboxSyncResult,
  MailboxSyncStatus,
  NoticeInput
} from '../preload/types'

export const ZERO_TIME = '0001-01-01T00:00:00Z'
export const DEFAULT_READER_DAYS = 30
const DAY_MS = 86_400_000

// Mirrors internal/mailbox/config.go; the Go daemon only reads this file.
export interface MailboxProjectConfig {
  alias: string
  projectId: string
  postcode?: string
}

export interface LocalGrantRecord {
  id: string
  label: string
  expiresAt: string
  revoked: boolean
  createdAt: string
  tokenHash: string
}

export interface MailboxTunnelConfig {
  provider: 'ngrok' | 'local'
  authtoken?: string
  domain?: string
  localPort?: number
  until: string
}

export interface MailboxConfig {
  projects: MailboxProjectConfig[]
  grants: LocalGrantRecord[]
  tunnel: MailboxTunnelConfig
}

export interface RegistryProject {
  id: string
  name: string
  path: string
  deletedAt?: string
}

export interface MailboxDaemonRawStatus {
  running?: boolean
  connecting?: boolean
  url?: string
  until?: string
  error?: string
  lastUsed?: Record<string, string>
  postcodes?: MailboxLocalPostcode[]
  notices?: MailboxAddressNotice[]
  readerStats?: Record<string, MailboxReaderStats>
  unreadCount?: number
  unreadByProject?: Record<string, number>
}

export interface SafeAppNotice {
  title: string
  body: string
  channel: string
  payload?: MailboxOpenTarget
}

export interface MailboxHintPayload {
  kind?: string
  project_id?: string
  project_name?: string
  mail_id?: string
  grant_id?: string
}

export interface LinkHintPayload {
  kind?: string
  project_id?: string
  project_name?: string
  mail_id?: string
  phase?: string
  done?: number
  total?: number
  error?: string
}

export function emptyMailboxConfig(): MailboxConfig {
  return {
    projects: [],
    grants: [],
    tunnel: { provider: 'ngrok', until: ZERO_TIME }
  }
}

// On Windows a rename over a file another process has open, such as the mailbox daemon reading
// mailbox.json, fails with a sharing violation until that reader closes it, so the rename is
// retried for up to a second, as atomicfile does in Go.
export function renameReplacing(from: string, to: string): void {
  const deadline = Date.now() + 1000
  for (;;) {
    try {
      renameSync(from, to)
      return
    } catch (err) {
      const code = (err as NodeJS.ErrnoException).code
      const transient = code === 'EPERM' || code === 'EBUSY' || code === 'EACCES'
      if (process.platform !== 'win32' || !transient || Date.now() >= deadline) throw err
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 20)
    }
  }
}

function normalizeConfig(raw: Record<string, unknown>): MailboxConfig {
  const empty = emptyMailboxConfig()
  const rawProjects = Array.isArray(raw.projects) ? raw.projects : []
  const projects: MailboxProjectConfig[] = rawProjects
    .filter((p): p is Record<string, unknown> => !!p && typeof p === 'object')
    .map((p) => ({
      alias: String(p.alias ?? ''),
      projectId: String(p.projectId ?? ''),
      ...(typeof p.postcode === 'string' && p.postcode ? { postcode: p.postcode } : {})
    }))
    .filter((p) => p.projectId !== '')

  const rawGrants = Array.isArray(raw.grants) ? raw.grants : []
  // Shares from legacy node.json grants are intentionally dropped under mail only.
  const grants: LocalGrantRecord[] = rawGrants
    .filter((g): g is Record<string, unknown> => !!g && typeof g === 'object')
    .map((g) => ({
      id: String(g.id ?? ''),
      label: String(g.label ?? 'Unnamed'),
      expiresAt: String(g.expiresAt ?? ZERO_TIME),
      revoked: Boolean(g.revoked),
      createdAt: String(g.createdAt ?? ZERO_TIME),
      tokenHash: String(g.tokenHash ?? '')
    }))
    .filter((g) => g.id !== '' && g.tokenHash !== '')

  const rawTunnel =
    raw.tunnel && typeof raw.tunnel === 'object' ? (raw.tunnel as Record<string, unknown>) : {}
  const provider: 'ngrok' | 'local' = rawTunnel.provider === 'local' ? 'local' : 'ngrok'
  const tunnel: MailboxTunnelConfig = {
    provider,
    until:
      typeof rawTunnel.until === 'string' && rawTunnel.until ? rawTunnel.until : empty.tunnel.until,
    ...(typeof rawTunnel.authtoken === 'string' && rawTunnel.authtoken
      ? { authtoken: rawTunnel.authtoken }
      : {}),
    ...(typeof rawTunnel.domain === 'string' && rawTunnel.domain
      ? { domain: rawTunnel.domain }
      : {}),
    ...(typeof rawTunnel.localPort === 'number' && rawTunnel.localPort > 0
      ? { localPort: rawTunnel.localPort }
      : {})
  }

  return { projects, grants, tunnel }
}

// Written to a temporary file and renamed at 0600, so the daemon never reads half a file.
export function saveMailboxConfig(storeDir: string, cfg: MailboxConfig): void {
  mkdirSync(storeDir, { recursive: true, mode: 0o700 })
  const configFile = join(storeDir, 'mailbox.json')
  const tmp = `${configFile}.${process.pid}.${randomBytes(4).toString('hex')}.tmp`
  writeFileSync(tmp, JSON.stringify(cfg, null, 2), { mode: 0o600 })
  chmodSync(tmp, 0o600)
  renameReplacing(tmp, configFile)
}

// Idempotent, non-clobbering migration: only migrates node.json when mailbox.json is absent.
// Preserves tokens, tunnel settings, and project aliases while dropping legacy grant shares.
export function migrateNodeConfigIfNeeded(storeDir: string): boolean {
  const mailboxFile = join(storeDir, 'mailbox.json')
  const legacyFile = join(storeDir, 'node.json')
  if (existsSync(mailboxFile) || !existsSync(legacyFile)) return false
  try {
    const parsed = JSON.parse(readFileSync(legacyFile, 'utf-8')) as Record<string, unknown>
    const migrated = normalizeConfig(parsed)
    // Re-check right before writing so a concurrent lgrassd mailbox migration is never clobbered.
    if (existsSync(mailboxFile)) return false
    saveMailboxConfig(storeDir, migrated)
    return true
  } catch {
    return false
  }
}

export function loadMailboxConfig(storeDir: string): MailboxConfig {
  migrateNodeConfigIfNeeded(storeDir)
  const configFile = join(storeDir, 'mailbox.json')
  if (!existsSync(configFile)) return emptyMailboxConfig()
  const raw = JSON.parse(readFileSync(configFile, 'utf-8')) as Record<string, unknown>
  return normalizeConfig(raw)
}

export function aliasForProject(cfg: MailboxConfig, project: RegistryProject): string {
  const existing = cfg.projects.find((p) => p.projectId === project.id)
  if (existing) return existing.alias
  const base = project.name.replace(/[^A-Za-z0-9_.-]+/g, '-') || 'project'
  let alias = base
  for (let n = 2; cfg.projects.some((p) => p.alias === alias); n++) alias = `${base}-${n}`
  return alias
}

function hashToken(token: string): string {
  return createHash('sha256').update(token).digest('hex')
}

function mintLocalToken(): string {
  return 'lgn_' + randomBytes(32).toString('base64url')
}

function resolveExpiry(expiresAt?: string, days?: number, now = new Date()): string {
  if (expiresAt) {
    const parsed = new Date(expiresAt)
    if (Number.isNaN(parsed.getTime())) throw new Error('mailbox: the expiry is not a valid date')
    return parsed.toISOString()
  }
  const d =
    typeof days === 'number' && Number.isFinite(days) && days >= 1 ? days : DEFAULT_READER_DAYS
  return new Date(now.getTime() + d * DAY_MS).toISOString()
}

export function issueLocalReader(
  storeDir: string,
  label: string,
  expiresAt?: string,
  days?: number
): MailboxIssuedToken {
  const cfg = loadMailboxConfig(storeDir)
  const token = mintLocalToken()
  const now = new Date()
  const id = randomUUID()
  const cleanLabel = label.trim() || 'Unnamed'
  const resolvedExpiry = resolveExpiry(expiresAt, days, now)
  cfg.grants.push({
    id,
    label: cleanLabel,
    expiresAt: resolvedExpiry,
    revoked: false,
    createdAt: now.toISOString(),
    tokenHash: hashToken(token)
  })
  saveMailboxConfig(storeDir, cfg)
  return { id, label: cleanLabel, transport: 'ngrok', token, expiresAt: resolvedExpiry }
}

export function updateLocalReader(
  storeDir: string,
  id: string,
  label: string,
  expiresAt: string
): void {
  const cfg = loadMailboxConfig(storeDir)
  const grant = cfg.grants.find((g) => g.id === id)
  if (!grant) throw new Error('mailbox: no such reader')
  if (grant.revoked) throw new Error('mailbox: a revoked reader cannot change')
  grant.label = label.trim() || 'Unnamed'
  grant.expiresAt = resolveExpiry(expiresAt)
  saveMailboxConfig(storeDir, cfg)
}

// Rotating keeps the same grant.id so the daemon retains held letters, marks, and permitted
// postcodes while invalidating the previous token and clearing any many_addresses notice.
export function rotateLocalReader(
  storeDir: string,
  id: string,
  expiresAt?: string
): MailboxIssuedToken {
  const cfg = loadMailboxConfig(storeDir)
  const grant = cfg.grants.find((g) => g.id === id)
  if (!grant) throw new Error('mailbox: no such reader')
  if (grant.revoked) throw new Error('mailbox: a revoked reader cannot be rotated')
  const token = mintLocalToken()
  grant.tokenHash = hashToken(token)
  if (expiresAt) grant.expiresAt = resolveExpiry(expiresAt)
  saveMailboxConfig(storeDir, cfg)
  return { id: grant.id, label: grant.label, transport: 'ngrok', token, expiresAt: grant.expiresAt }
}

export function revokeLocalReader(storeDir: string, id: string): void {
  const cfg = loadMailboxConfig(storeDir)
  const grant = cfg.grants.find((g) => g.id === id)
  if (grant) {
    grant.revoked = true
    saveMailboxConfig(storeDir, cfg)
  }
}

export function removeLocalReader(storeDir: string, id: string): void {
  const cfg = loadMailboxConfig(storeDir)
  cfg.grants = cfg.grants.filter((g) => g.id !== id || !g.revoked)
  saveMailboxConfig(storeDir, cfg)
}

export function dropProjectFromConfig(storeDir: string, projectId: string): boolean {
  if (!existsSync(join(storeDir, 'mailbox.json'))) return false
  const cfg = loadMailboxConfig(storeDir)
  const before = cfg.projects.length
  cfg.projects = cfg.projects.filter((p) => p.projectId !== projectId)
  if (cfg.projects.length === before) return false
  saveMailboxConfig(storeDir, cfg)
  return true
}

function stringMap(value: unknown): Record<string, string> {
  if (!value || typeof value !== 'object') return {}
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
    if (typeof v === 'string') out[k] = v
  }
  return out
}

function numberMap(value: unknown): Record<string, number> {
  if (!value || typeof value !== 'object') return {}
  const out: Record<string, number> = {}
  for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
    if (typeof v === 'number' && Number.isFinite(v) && v >= 0) out[k] = v
  }
  return out
}

function stringArray(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((v): v is string => typeof v === 'string') : []
}

function str(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function optStr(value: unknown): string | undefined {
  return typeof value === 'string' && value !== '' ? value : undefined
}

function num(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}

export function sanitizeLocalStatus(raw: MailboxDaemonRawStatus | null): MailboxLocalStatus {
  if (!raw) {
    return {
      running: false,
      connecting: false,
      daemonDown: true,
      postcodes: [],
      notices: [],
      unreadCount: 0,
      unreadByProject: {}
    }
  }
  const postcodes: MailboxLocalPostcode[] = Array.isArray(raw.postcodes)
    ? raw.postcodes
        .filter((p): p is MailboxLocalPostcode => !!p && typeof p === 'object')
        .map((p) => ({
          projectId: str(p.projectId),
          alias: str(p.alias),
          postcode: str(p.postcode)
        }))
    : []
  const notices: MailboxAddressNotice[] = Array.isArray(raw.notices)
    ? raw.notices
        .filter((n): n is MailboxAddressNotice => !!n && typeof n === 'object')
        .map((n) => ({
          grantId: str(n.grantId),
          kind: 'many_addresses' as const,
          addressCount: num(n.addressCount),
          raisedAt: str(n.raisedAt),
          dismissed: Boolean(n.dismissed)
        }))
    : []
  return {
    running: Boolean(raw.running),
    connecting: Boolean(raw.connecting),
    url: optStr(raw.url),
    until: optStr(raw.until),
    error: optStr(raw.error),
    postcodes,
    notices,
    unreadCount: num(raw.unreadCount),
    unreadByProject: numberMap(raw.unreadByProject)
  }
}

export function projectLocalReaders(
  grants: LocalGrantRecord[],
  rawStatus: MailboxDaemonRawStatus | null
): MailboxLocalReader[] {
  const lastUsed = stringMap(rawStatus?.lastUsed)
  const stats = rawStatus?.readerStats ?? {}
  return grants.map((g) => ({
    id: g.id,
    label: g.label,
    expiresAt: g.expiresAt,
    revoked: g.revoked,
    createdAt: g.createdAt,
    ...(lastUsed[g.id] ? { lastUsed: lastUsed[g.id] } : {}),
    heldCount: num(stats[g.id]?.heldCount),
    replyBytes: num(stats[g.id]?.replyBytes)
  }))
}

export function sanitizePendingDevice(raw: unknown): MailboxPendingDevice | undefined {
  if (!raw || typeof raw !== 'object') return undefined
  const r = raw as Record<string, unknown>
  const code = str(r.code)
  if (!code) return undefined
  return {
    id: str(r.id),
    accountId: optStr(r.accountId),
    code,
    name: str(r.name || r.deviceName),
    createdAt: optStr(r.createdAt),
    expiresAt: str(r.expiresAt)
  }
}

export function sanitizeDevice(raw: unknown): MailboxDevice | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const id = str(r.id)
  if (!id) return null
  return {
    id,
    name: str(r.name),
    createdAt: str(r.createdAt),
    approvedBy: optStr(r.approvedBy),
    revokedAt: optStr(r.revokedAt),
    isCurrent: Boolean(r.isCurrent)
  }
}

// Explicit allowlist projection: private keys, session tokens, and any unexpected fields are never
// forwarded to the renderer.
export function sanitizeLinkStatus(raw: unknown): MailboxLinkStatus {
  if (!raw || typeof raw !== 'object') {
    return {
      configured: false,
      serverUrl: '',
      connected: false,
      connecting: false,
      daemonDown: true,
      unreadCount: 0,
      unreadByProject: {},
      servedPostcodes: [],
      notices: []
    }
  }
  const r = raw as Record<string, unknown>
  const notices: MailboxLinkNotice[] = Array.isArray(r.notices)
    ? r.notices
        .filter((n): n is Record<string, unknown> => !!n && typeof n === 'object')
        .map((n) => ({
          mailId: str(n.mailId),
          projectId: str(n.projectId),
          from: str(n.from),
          reason: str(n.reason),
          at: str(n.at)
        }))
    : []
  return {
    configured: Boolean(r.configured),
    serverUrl: str(r.serverUrl),
    accountId: optStr(r.accountId),
    accountName: optStr(r.accountName),
    deviceId: optStr(r.deviceId),
    deviceName: optStr(r.deviceName),
    readerUrl: optStr(r.readerUrl),
    connected: Boolean(r.connected),
    connecting: Boolean(r.connecting),
    lastError: optStr(r.lastError),
    pendingDevice: sanitizePendingDevice(r.pendingDevice),
    unreadCount: num(r.unreadCount),
    unreadByProject: numberMap(r.unreadByProject),
    servedPostcodes: stringArray(r.servedPostcodes),
    notices,
    syncProgress: sanitizeSyncProgressMap(r.syncProgress)
  }
}

// Strips any token or secret field from listed Link reader grants.
export function sanitizeLinkReader(raw: unknown): MailboxLinkReader | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const id = str(r.id)
  if (!id) return null
  return {
    id,
    label: str(r.label),
    createdAt: str(r.createdAt),
    expiresAt: str(r.expiresAt),
    revokedAt: optStr(r.revokedAt)
  }
}

export function sanitizeContact(raw: unknown): MailboxContact | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const peer = str(r.peer)
  if (!peer) return null
  return {
    peer,
    email: optStr(r.email),
    name: optStr(r.name),
    paired: Boolean(r.paired),
    addedAt: str(r.addedAt)
  }
}

export function sanitizeContactPostcode(raw: unknown): MailboxContactPostcode | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const id = str(r.id)
  if (!id) return null
  return { id, label: str(r.label) }
}

export function sanitizePostcode(raw: unknown): MailboxPostcode | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const id = str(r.id)
  if (!id) return null
  return {
    id,
    label: str(r.label),
    upstream: optStr(r.upstream),
    sharedWith: stringArray(r.sharedWith),
    projectId: optStr(r.projectId)
  }
}

export function sanitizePartSummary(raw: unknown): MailboxPartSummary | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const name = str(r.name)
  if (!name) return null
  return {
    name,
    kind: r.kind === 'image' ? 'image' : 'text',
    mediaType: str(r.mediaType),
    summary: str(r.summary),
    size: num(r.size),
    markedAt: optStr(r.markedAt)
  }
}

export function sanitizeDraft(raw: unknown): MailboxDraft | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const draftId = str(r.draftId)
  if (!draftId) return null
  const rawType = str(r.type)
  const type: '' | 'handover' | 'question' =
    rawType === 'handover' || rawType === 'question' ? rawType : ''
  const parts = Array.isArray(r.parts)
    ? r.parts.map(sanitizePartSummary).filter((p): p is MailboxPartSummary => p !== null)
    : []
  const entities = Array.isArray(r.entities)
    ? r.entities
        .filter((e): e is Record<string, unknown> => !!e && typeof e === 'object')
        .map((e) => ({ kind: str(e.kind), name: str(e.name) }))
    : []
  return {
    projectId: str(r.projectId),
    draftId,
    type,
    to: str(r.to),
    title: str(r.title),
    intent: str(r.intent),
    inReplyTo: optStr(r.inReplyTo),
    parts,
    entities,
    valid: Boolean(r.valid),
    validationError: optStr(r.validationError)
  }
}

export function sanitizeInboxLetter(raw: unknown): MailboxInboxLetter | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const mailId = str(r.mailId)
  if (!mailId) return null
  const parts = Array.isArray(r.parts)
    ? r.parts.map(sanitizePartSummary).filter((p): p is MailboxPartSummary => p !== null)
    : []
  return {
    projectId: str(r.projectId),
    mailId,
    transport: r.transport === 'link' ? 'link' : 'ngrok',
    kind: r.kind === 'question' ? 'question' : 'letter',
    from: str(r.from),
    fromLabel: str(r.fromLabel || r.from),
    fromPostcode: optStr(r.fromPostcode),
    fromGrant: optStr(r.fromGrant),
    inReplyTo: optStr(r.inReplyTo),
    sentAt: str(r.sentAt),
    receivedAt: str(r.receivedAt),
    title: str(r.title),
    type: str(r.type),
    intent: str(r.intent),
    parts,
    unread: Boolean(r.unread)
  }
}

export function sanitizePartContent(raw: unknown): MailboxPartContent {
  const r = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  return {
    kind: r.kind === 'image' ? 'image' : 'text',
    mediaType: str(r.mediaType),
    text: typeof r.text === 'string' ? r.text : undefined,
    dataBase64: typeof r.dataBase64 === 'string' ? r.dataBase64 : undefined
  }
}

export function sanitizeSentLetter(raw: unknown): MailboxSentLetter | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const mailId = str(r.mailId)
  if (!mailId) return null
  const parts = Array.isArray(r.parts)
    ? r.parts.map(sanitizePartSummary).filter((p): p is MailboxPartSummary => p !== null)
    : []
  const replies = Array.isArray(r.replies)
    ? r.replies.map(sanitizeInboxLetter).filter((l): l is MailboxInboxLetter => l !== null)
    : []
  return {
    projectId: str(r.projectId),
    mailId,
    transport: r.transport === 'link' ? 'link' : 'ngrok',
    fromPostcode: str(r.fromPostcode),
    toType: r.toType === 'contact' ? 'contact' : 'reader',
    toId: str(r.toId),
    toLabel: str(r.toLabel || r.toId),
    toPostcode: optStr(r.toPostcode),
    toGrant: optStr(r.toGrant),
    inReplyTo: optStr(r.inReplyTo),
    sentAt: str(r.sentAt),
    title: str(r.title),
    type: str(r.type),
    intent: str(r.intent),
    parts,
    deliveredAt: optStr(r.deliveredAt),
    readAt: optStr(r.readAt),
    released: Boolean(r.released),
    replies
  }
}

export function sanitizeObjectView(raw: unknown): MailboxObjectView | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const id = str(r.id)
  if (!id) return null
  return {
    id,
    name: str(r.name),
    origin: optStr(r.origin),
    latest: num(r.latest),
    createdAt: str(r.createdAt),
    attachedProjectId: optStr(r.attachedProjectId)
  }
}

function sanitizeConflicts(raw: unknown): MailboxSyncConflict[] {
  if (!Array.isArray(raw)) return []
  return raw
    .filter((c): c is Record<string, unknown> => !!c && typeof c === 'object')
    .map((c) => {
      const kind: MailboxSyncConflict['kind'] =
        c.kind === 'binary' || c.kind === 'delete-modify' ? c.kind : 'content'
      return {
        path: str(c.path),
        kind,
        theirsPath: optStr(c.theirsPath)
      }
    })
    .filter((c) => c.path !== '')
}

function sanitizeSkippedFiles(raw: unknown): MailboxSkippedFile[] {
  if (!Array.isArray(raw)) return []
  return raw
    .filter((f): f is Record<string, unknown> => !!f && typeof f === 'object')
    .map((f) => ({ path: str(f.path), size: num(f.size) }))
    .filter((f) => f.path !== '')
}

const SYNC_PHASES = new Set<MailboxSyncPhase>([
  'scanning',
  'pulling',
  'uploading',
  'pushing',
  'done',
  'error'
])

export function sanitizeSyncProgress(
  raw: unknown,
  fallbackProjectId = ''
): MailboxSyncProgress | undefined {
  if (!raw || typeof raw !== 'object') return undefined
  const r = raw as Record<string, unknown>
  const phase = str(r.phase) as MailboxSyncPhase
  if (!SYNC_PHASES.has(phase)) return undefined
  const projectId = str(r.projectId ?? r.project_id) || fallbackProjectId
  if (!projectId) return undefined
  return {
    projectId,
    phase,
    done: Math.max(0, Math.floor(num(r.done))),
    total: Math.max(0, Math.floor(num(r.total))),
    error: optStr(r.error),
    updatedAt: optStr(r.updatedAt ?? r.updated_at) ?? new Date().toISOString()
  }
}

function sanitizeSyncProgressMap(raw: unknown): Record<string, MailboxSyncProgress> | undefined {
  if (!raw || typeof raw !== 'object') return undefined
  const out: Record<string, MailboxSyncProgress> = {}
  let count = 0
  for (const [key, value] of Object.entries(raw as Record<string, unknown>)) {
    const progress = sanitizeSyncProgress(value, key)
    if (progress) {
      out[progress.projectId] = progress
      count++
    }
  }
  return count > 0 ? out : undefined
}

export function sanitizeSyncStatus(raw: unknown, fallbackProjectId = ''): MailboxSyncStatus {
  const r = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const projectId = str(r.projectId) || fallbackProjectId
  return {
    projectId,
    origin: optStr(r.origin),
    attached: Boolean(r.attached),
    objectId: optStr(r.objectId),
    objectName: optStr(r.objectName),
    localBase: num(r.localBase),
    serverLatest: typeof r.serverLatest === 'number' ? r.serverLatest : undefined,
    ahead: Boolean(r.ahead),
    conflicts: sanitizeConflicts(r.conflicts),
    skippedFiles: sanitizeSkippedFiles(r.skippedFiles),
    lastSyncAt: optStr(r.lastSyncAt),
    lastError: optStr(r.lastError),
    syncing: Boolean(r.syncing),
    progress: sanitizeSyncProgress(r.progress, projectId)
  }
}

export function sanitizeSyncResult(raw: unknown): MailboxSyncResult {
  const r = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  return {
    pushed: Boolean(r.pushed),
    pulled: Boolean(r.pulled),
    newBase: num(r.newBase),
    conflicts: sanitizeConflicts(r.conflicts),
    skippedFiles: sanitizeSkippedFiles(r.skippedFiles),
    uploadedBlobs: num(r.uploadedBlobs),
    downloadedBlobs: num(r.downloadedBlobs)
  }
}

export function mergeUnreadCounts(
  local: MailboxLocalStatus,
  link: MailboxLinkStatus
): { unreadCount: number; unreadByProject: Record<string, number> } {
  const byProject: Record<string, number> = {}
  for (const [id, count] of Object.entries(local.unreadByProject)) {
    byProject[id] = (byProject[id] ?? 0) + count
  }
  for (const [id, count] of Object.entries(link.unreadByProject)) {
    byProject[id] = (byProject[id] ?? 0) + count
  }
  const sum = Object.values(byProject).reduce((a, b) => a + b, 0)
  const fallback = local.unreadCount + link.unreadCount
  return {
    unreadCount: Math.max(sum, fallback),
    unreadByProject: byProject
  }
}

export function applyUnreadIds(
  letters: MailboxInboxLetter[],
  linkUnreadIds: Record<string, string[]>
): MailboxInboxLetter[] {
  const sets = new Map<string, Set<string>>()
  for (const [projectId, ids] of Object.entries(linkUnreadIds)) {
    sets.set(projectId, new Set(ids))
  }
  return letters.map((letter) => {
    if (letter.transport !== 'link') return letter
    const isUnread = sets.get(letter.projectId)?.has(letter.mailId) ?? false
    return letter.unread === isUnread ? letter : { ...letter, unread: isUnread }
  })
}

// One JSON op per connection, answered once and closed by the daemon.
// Never calls end(): on Windows pipes a half-close triggers libuv's 50 ms EOF timer.
export async function callIpcJson<T extends Record<string, unknown>>(
  connect: () => Promise<net.Socket>,
  daemonLabel: string,
  payload: Record<string, unknown>,
  timeoutMs = 40_000
): Promise<T> {
  const socket = await connect()
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = []
    socket.setTimeout(timeoutMs, () =>
      socket.destroy(new Error(`${daemonLabel}: the daemon did not answer`))
    )
    socket.write(JSON.stringify(payload) + '\n')
    socket.on('data', (chunk) => chunks.push(chunk))
    socket.on('error', reject)
    socket.on('close', () => {
      try {
        const resp = JSON.parse(Buffer.concat(chunks).toString('utf-8')) as T & {
          ok?: boolean
          error?: string
        }
        if (!resp.ok)
          reject(new Error(resp.error || `${daemonLabel}: ${String(payload.op)} failed`))
        else resolve(resp)
      } catch {
        reject(new Error(`${daemonLabel}: the daemon did not answer`))
      }
    })
  })
}

// Fixed, safe notification copy (only local project name if known, never raw sender or model text,
// and zero dashes).
export function noticeForMailboxHint(
  hint: MailboxHintPayload,
  projectName?: string
): SafeAppNotice | null {
  const safeName = optStr(projectName)
  if (hint.kind === 'reply') {
    return {
      title: 'Mailbox reply',
      body: safeName
        ? `An external MCP contact sent a reply in ${safeName}.`
        : 'An external MCP contact sent a reply to one of your letters.',
      channel: 'mailbox:open',
      payload: {
        section: 'letters',
        projectId: optStr(hint.project_id),
        mailId: optStr(hint.mail_id)
      }
    }
  }
  if (hint.kind === 'many_addresses') {
    return {
      title: 'Mailbox token notice',
      body: 'An external MCP token was used from several addresses. Rotate the token if it was shared.',
      channel: 'mailbox:open',
      payload: {
        section: 'contacts',
        grantId: optStr(hint.grant_id)
      }
    }
  }
  return null
}

export function noticeForLinkHint(
  hint: LinkHintPayload,
  projectName?: string
): SafeAppNotice | null {
  const safeName = optStr(projectName)
  if (hint.kind === 'mail') {
    return {
      title: 'New letter',
      body: safeName
        ? `A new letter arrived in ${safeName}.`
        : 'A new letter arrived in your Mailbox.',
      channel: 'mailbox:open',
      payload: {
        section: 'letters',
        projectId: optStr(hint.project_id),
        mailId: optStr(hint.mail_id)
      }
    }
  }
  if (hint.kind === 'reply') {
    return {
      title: 'Mailbox reply',
      body: safeName ? `A reply arrived in ${safeName}.` : 'A reply arrived in your Mailbox.',
      channel: 'mailbox:open',
      payload: {
        section: 'letters',
        projectId: optStr(hint.project_id),
        mailId: optStr(hint.mail_id)
      }
    }
  }
  return null
}

// Structured Notification Center items: each incoming letter or reply gets its own non-overwriting
// key (by project + mailId) and carries projectPath and projectId/mailId for click-through.
export function noticeInputForMailboxHint(
  hint: MailboxHintPayload,
  projectPath?: string
): NoticeInput | null {
  if (hint.kind === 'reply') {
    const projectId = optStr(hint.project_id)
    const mailId = optStr(hint.mail_id)
    return {
      event: 'mailbox-reply',
      key: mailId ? `mailbox-reply:${projectId ?? ''}:${mailId}` : undefined,
      projectPath: optStr(projectPath),
      subject: mailId,
      detail: projectId
    }
  }
  if (hint.kind === 'many_addresses') {
    const grantId = optStr(hint.grant_id)
    return {
      event: 'mailbox-notice',
      key: grantId ? `mailbox-notice:${grantId}` : 'mailbox-notice:many_addresses',
      subject: grantId,
      detail: 'many_addresses'
    }
  }
  return null
}

export function noticeInputForLinkHint(
  hint: LinkHintPayload,
  projectPath?: string
): NoticeInput | null {
  if (hint.kind === 'mail') {
    const projectId = optStr(hint.project_id)
    const mailId = optStr(hint.mail_id)
    return {
      event: 'mailbox-letter',
      key: mailId ? `mailbox-letter:${projectId ?? ''}:${mailId}` : undefined,
      projectPath: optStr(projectPath),
      subject: mailId,
      detail: projectId
    }
  }
  if (hint.kind === 'reply') {
    const projectId = optStr(hint.project_id)
    const mailId = optStr(hint.mail_id)
    return {
      event: 'mailbox-reply',
      key: mailId ? `mailbox-reply:${projectId ?? ''}:${mailId}` : undefined,
      projectPath: optStr(projectPath),
      subject: mailId,
      detail: projectId
    }
  }
  return null
}

// Debounces bursty OS wake and network-online events while ensuring the first trigger pokes at once.
export function createReconnectController(
  poke: () => Promise<void>,
  cooldownMs = 1500,
  now: () => number = () => Date.now()
): { trigger: () => Promise<boolean> } {
  let lastTrigger = -Infinity
  let inFlight: Promise<boolean> | null = null
  return {
    trigger(): Promise<boolean> {
      if (inFlight) return inFlight
      const current = now()
      if (current - lastTrigger < cooldownMs) return Promise.resolve(false)
      lastTrigger = current
      inFlight = poke()
        .then(
          () => true,
          () => false
        )
        .finally(() => {
          inFlight = null
        })
      return inFlight
    }
  }
}
