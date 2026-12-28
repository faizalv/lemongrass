// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { reactive, watch } from 'vue'
import type {
  Ask,
  DepsState,
  Notice,
  NoticeInput,
  Project,
  UpdateState,
  WorkgroupPending
} from '../../preload/types'
import { ageNow } from './ageClock'
import * as tree from './layoutTree'
import { askState, openAsk } from './asks'
import { lastSegment, pathWithin } from './pathForm'
import { isWindows } from './platform'
import {
  askWhere,
  askWorkingPath,
  loadAskProjects,
  loadAskWorking
} from './components/decisions/askOrigin'
import { shellTitles } from './shellRegistry'
import { cleanTitle, tabDisplay, type NamePart } from './tabNames'
import { closeReminderFor, idleTaskReminderFor, largeIdleReminderFor } from './closeReminder'
import { mailboxStatus, noteMailboxNoticeArrived, openMailboxModal } from './mailboxStatus'
import {
  agentLabel,
  categoryOf,
  copyOfLockedAsks,
  copyOfNotice,
  copyOfWaitingApproval,
  copyOfWaitingAsk,
  resolveDiskActionView,
  type DiskActionView,
  type FallbackNoticeIcon,
  type NoticeCategory
} from './notificationModel'
import {
  BELL_REARM_MS,
  BRIEF_PULSE_MS,
  mailboxTargetForNotice,
  noticePulseTier,
  resolveBellPulse,
  resolveHeaderPulse,
  type HeaderPulseTier
} from './notificationTiers'
import { vaultSession } from './vaultSession'
import { approvals, openApprovals } from './workgroups'
import {
  focusTab,
  openConflict,
  openVault,
  layoutIdOf,
  shellTabById,
  tabProjectId,
  workspaceOf,
  type ProjectRef
} from './workspace'

// The notification center: stored items from main plus live waiting decisions, grouped by category
// with structured headlines, agent icon tiles, metadata, and persisted in-card action state.

export type SettingsSection = 'updates' | 'dependencies'
export type { DiskActionView, FallbackNoticeIcon, NoticeCategory }

export interface CenterHost {
  activeProjectId: () => string | null
  selectProject: (id: string) => Promise<void>
  openSettings: (section: SettingsSection) => void
}

export interface CenterRow {
  key: string
  category: NoticeCategory
  headline: NamePart[]
  detail?: string
  detailMono?: boolean
  agent?: string
  agentTip: string
  fallbackIcon: FallbackNoticeIcon
  tabLabel?: NamePart[]
  closed: boolean
  project?: string
  at: number
  unread: boolean
  open: () => void
  action?: RowAction
}

export interface RowAction {
  view: DiskActionView
  run: () => void
}

export const center = reactive({
  items: [] as Notice[],
  open: false,
  // Main process start timestamp, used to expire unpressed disk buttons from prior runs.
  appStartedAt: Date.now(),
  // Waiting asks read through the vault while its session is unlocked.
  asks: [] as Ask[],
  projects: [] as Project[]
})

export const headerPulse = reactive({
  briefActive: false,
  briefSeq: 0
})

let briefTimer: ReturnType<typeof setTimeout> | undefined
let feedInitialized = false
const seenNoticeTimes = new Map<string, number>()

function triggerBriefPulse(): void {
  clearTimeout(briefTimer)
  headerPulse.briefSeq++
  headerPulse.briefActive = true
  briefTimer = setTimeout(() => {
    headerPulse.briefActive = false
  }, BRIEF_PULSE_MS)
}

export function currentHeaderPulseTier(): HeaderPulseTier {
  return resolveHeaderPulse({
    waitingAsks: askState.count.waiting,
    pendingApprovals: approvals.pending.length,
    mailboxUnreadCount: mailboxStatus.unreadCount,
    mailboxNoticePending: mailboxStatus.noticePending,
    mailboxOpen: mailboxStatus.modalOpen,
    mailboxPulseAcked: mailboxStatus.pulseAcked,
    briefActive: headerPulse.briefActive
  })
}

let host: CenterHost | null = null
let started = false

export function registerCenterHost(next: CenterHost): void {
  host = next
}

function liveTitle(tabId: string): string {
  const found = shellTabById(tabId)
  return found ? cleanTitle(shellTitles[tabId] ?? '') || found.tab.label : ''
}

function liveAgent(tabId: string): string | undefined {
  return shellTabById(tabId)?.tab.command
}

function projectOf(path: string | undefined): Project | undefined {
  if (!path) return undefined
  return center.projects
    .filter((p) => pathWithin(p.path, path, isWindows))
    .sort((a, b) => b.path.length - a.path.length)[0]
}

function projectName(path: string | undefined): string | undefined {
  if (!path) return undefined
  return projectOf(path)?.name ?? lastSegment(path, isWindows)
}

async function showProject(path: string | undefined): Promise<ProjectRef | null> {
  const project = projectOf(path)
  if (!project || !host) return null
  if (host.activeProjectId() !== project.id) await host.selectProject(project.id)
  return { id: project.id, path: project.path }
}

async function goToTab(item: Notice): Promise<void> {
  const found = item.tabId ? shellTabById(item.tabId) : null
  const project = await showProject(found?.project.path ?? item.projectPath)
  if (project && item.tabId && found) focusTab(project, item.tabId)
}

async function goTo(item: Notice): Promise<void> {
  center.open = false
  switch (item.event) {
    case 'update-available':
      host?.openSettings('updates')
      return
    case 'dep-problem':
      host?.openSettings('dependencies')
      return
    case 'vault-locked': {
      const id = host?.activeProjectId()
      const project = center.projects.find((p) => p.id === id)
      if (project) openVault({ id: project.id, path: project.path })
      return
    }
    case 'git-failed':
      await showProject(item.projectPath)
      return
    case 'conflict-submitted': {
      const project = await showProject(item.projectPath)
      if (project && item.subject) openConflict(project, item.subject)
      return
    }
    case 'mailbox-letter':
    case 'mailbox-reply':
    case 'mailbox-notice': {
      const target = mailboxTargetForNotice(item)
      if (!target) return
      // MailboxModal mounts inside SidebarRail, which needs an active project.
      if (!host?.activeProjectId()) {
        const project =
          center.projects.find((p) => p.id === target.projectId) ??
          projectOf(item.projectPath) ??
          center.projects[0]
        if (project && host) await host.selectProject(project.id)
      }
      openMailboxModal(target)
      return
    }
    case 'popup':
      return
    default:
      await goToTab(item)
  }
}

// Transient in-flight or IPC error state while a disk button call is running; the settled result
// is persisted by main onto item.actionState and pushed back via notifications:changed.
const diskPending = reactive(new Map<string, string>())

function diskAction(item: Notice, tabClosed: boolean): RowAction | undefined {
  const group = item.group
  if (!group) return undefined
  const key = `${item.id}:${item.createdAt}`
  const view = resolveDiskActionView({
    item,
    appStartedAt: center.appStartedAt,
    now: ageNow.value,
    tabClosed,
    pendingText: diskPending.get(key)
  })
  if (!view) return undefined

  const target = { noticeId: item.id, createdAt: item.createdAt }
  const run = (): void => {
    if (view.kind !== 'ready') return
    diskPending.set(key, 'Working on it.')
    const call =
      item.outcome === 'shell'
        ? window.api.disk.stop(group, target)
        : window.api.disk.allow(group, target)
    call
      .then(() => {
        diskPending.delete(key)
      })
      .catch(() => {
        diskPending.set(key, 'That did not work. Is lemongrass still starting?')
      })
  }
  return { view, run }
}

function storedRow(item: Notice): CenterRow {
  const copy = copyOfNotice(item)
  const display =
    item.outcome === 'shell' && (item.event === 'disk-over' || item.event === 'disk-day')
      ? {
          agent: 'shell',
          label: [{ text: 'Shell tab' }],
          closed: item.createdAt < center.appStartedAt
        }
      : tabDisplay(item.tabId, item.tabTitle, item.agent)
  const agent = display?.agent ?? item.agent
  const closed = display?.closed ?? false
  return {
    key: item.id,
    category: categoryOf(item.event),
    headline: copy.headline,
    detail: copy.detail,
    detailMono: copy.detailMono,
    agent,
    agentTip: agentLabel(agent, closed),
    fallbackIcon: copy.fallbackIcon,
    tabLabel: display?.label,
    closed,
    project: projectName(item.projectPath),
    at: item.createdAt,
    unread: !item.read,
    open: () => {
      if (!item.read) void window.api.notifications.markRead([item.id])
      void goTo(item)
    },
    action: diskAction(item, closed)
  }
}

function approvalRow(request: WorkgroupPending): CenterRow {
  const copy = copyOfWaitingApproval(request)
  const display = tabDisplay(request.leaderTabId)
  return {
    key: `approval:${request.requestId}`,
    category: 'waiting',
    headline: copy.headline,
    detail: copy.detail,
    detailMono: copy.detailMono,
    agent: display?.agent,
    agentTip: agentLabel(display?.agent, display?.closed ?? false),
    fallbackIcon: copy.fallbackIcon,
    tabLabel: display?.label,
    closed: display?.closed ?? false,
    project: projectName(request.projectPath),
    at: request.createdAt,
    unread: true,
    open: () => {
      center.open = false
      openApprovals(request.requestId)
    }
  }
}

function askRow(ask: Ask): CenterRow {
  const copy = copyOfWaitingAsk(ask)
  const display = tabDisplay(ask.tab_id)
  return {
    key: `ask:${ask.id}`,
    category: 'waiting',
    headline: copy.headline,
    detail: copy.detail,
    detailMono: copy.detailMono,
    agent: display?.agent,
    agentTip: agentLabel(display?.agent, display?.closed ?? false),
    fallbackIcon: copy.fallbackIcon,
    tabLabel: display?.label,
    closed: display?.closed ?? false,
    project: askWhere(ask),
    at: new Date(ask.created_at).getTime(),
    unread: true,
    open: () => {
      center.open = false
      openAsk(ask.id)
    }
  }
}

// While the vault is locked only the count is readable, so the asks show as one row.
function lockedAsksRow(waiting: number): CenterRow {
  const copy = copyOfLockedAsks(waiting)
  return {
    key: 'asks:locked',
    category: 'waiting',
    headline: copy.headline,
    detail: copy.detail,
    agentTip: 'Vault locked',
    fallbackIcon: copy.fallbackIcon,
    closed: false,
    at: Date.now(),
    unread: true,
    open: () => {
      center.open = false
      openAsk('')
    }
  }
}

export function waitingRows(): CenterRow[] {
  const rows = approvals.pending.map(approvalRow)
  const asks = center.asks.filter((ask) => ask.state === 'waiting')
  if (vaultSession.unlocked && asks.length > 0) rows.push(...asks.map(askRow))
  else if (askState.count.waiting > 0) rows.push(lockedAsksRow(askState.count.waiting))
  return rows.sort((a, b) => b.at - a.at)
}

export function storedRows(): CenterRow[] {
  return center.items.map(storedRow)
}

export function unreadCount(): number {
  return (
    center.items.filter((item) => !item.read).length +
    askState.count.waiting +
    approvals.pending.length
  )
}

export function loadProjects(): void {
  loadAskProjects()
  window.api.projects
    .list()
    .then((list) => (center.projects = list))
    .catch(() => undefined)
}

export async function loadWaitingAsks(): Promise<void> {
  if (!vaultSession.unlocked) {
    center.asks = []
    return
  }
  try {
    center.asks = await window.api.ask.list(vaultSession.passphrase)
    loadAskWorking(center.asks.map((ask) => ask.tab_id))
  } catch {
    center.asks = []
  }
}

function add(input: NoticeInput): void {
  void window.api.notifications.add(input).catch(() => undefined)
}

// Main pushes state on every change and again at each start, so these are recorded once per key.
function addOnce(input: NoticeInput): void {
  add({ ...input, once: true })
}

export function noteAskAnswered(ask: Ask, outcome: 'ran' | 'declined' | 'granted'): void {
  add({
    event: 'ask-answered',
    projectPath: askWorkingPath(ask) ?? projectOf(ask.cwd)?.path ?? ask.cwd,
    tabId: ask.tab_id,
    tabTitle: liveTitle(ask.tab_id) || undefined,
    agent: liveAgent(ask.tab_id),
    detail: ask.type,
    outcome
  })
}

function onUpdate(state: UpdateState): void {
  if (!state.available || !state.latest) return
  addOnce({
    event: 'update-available',
    key: `update:${state.latest}`,
    subject: state.latest,
    detail: state.current
  })
}

function onDeps(state: DepsState): void {
  for (const dep of state.report?.deps ?? []) {
    if (!dep.required || dep.status === 'ok') continue
    addOnce({
      event: 'dep-problem',
      key: `dep:${dep.name}:${dep.status}`,
      subject: dep.name,
      detail: dep.status
    })
  }
}

const POLL_MS = 10_000
const LONG_TURN_MS = 3 * 60 * 1000

interface TabWatch {
  state: 'working' | 'prompting' | 'idle'
  since: number
}

const watched = new Map<string, TabWatch>()

// tabSessions:states reports these reasons for a busy tab; anything else is idle.
function stateOf(reason: string | null | undefined): TabWatch['state'] {
  if (reason === 'Mid-turn') return 'working'
  if (reason === 'Permission prompt open') return 'prompting'
  return 'idle'
}

// shown: the tab is its pane's active tab in the active project. focused: it is also the active
// tab of the pane the human works in, the only place a reminder banner is surely in view.
// Every member of a sibling group shares the anchor's layout, so only the project's own shells are
// returned: each tab is judged once, under the project its pane banner uses.
function shellTabsOf(project: Project): { tabId: string; shown: boolean; focused: boolean }[] {
  const layout = workspaceOf(project.id)?.layout
  const root = layout?.root ?? null
  const layoutId = layoutIdOf(project.id)
  // Any member being active shows the shared layout.
  const activeId = host?.activeProjectId()
  const active = !!activeId && layoutIdOf(activeId) === layoutId
  return tree.allLeaves(root).flatMap((leaf) =>
    leaf.tabs
      .filter((tab) => tab.kind === 'shell' && tabProjectId(layoutId, tab) === project.id)
      .map((tab) => {
        const shown = active && leaf.activeTabId === tab.id
        return { tabId: tab.id, shown, focused: shown && leaf.id === layout?.focusedPaneId }
      })
  )
}

function noteTab(
  event: 'turn-ended' | 'tab-prompting',
  project: Project,
  tabId: string,
  shown: boolean,
  detail?: string
): void {
  add({
    event,
    key: `${event}:${tabId}`,
    projectPath: project.path,
    tabId,
    tabTitle: liveTitle(tabId) || undefined,
    agent: liveAgent(tabId),
    detail,
    read: shown && document.hasFocus()
  })
}

// Reminders already announced, by kind, tab, task and idle stretch.
const remindersNoted = new Set<string>()
const startedAt = Date.now()

type ReminderPopup = 'close' | 'idle' | 'approval' | 'finished' | 'large'

function noteReminder(
  project: Project,
  tabId: string,
  focused: boolean,
  event: 'task-close-due' | 'task-idle' | 'tab-large-idle',
  reminder: { task: string; seenAt: number; dueAt: number } | null,
  detail: string | undefined,
  popup: ReminderPopup
): void {
  if (!reminder) return
  const key = `${event}:${tabId}:${reminder.task}:${reminder.seenAt}`
  if (remindersNoted.has(key)) return
  remindersNoted.add(key)
  // A reminder already due when this app run started goes to the center but raises no popup, so a
  // restart under many tabs idle for days lists them without a burst of popups.
  const old = reminder.dueAt < startedAt
  const seen = focused && document.hasFocus()
  add({
    event,
    key: `${event}:${tabId}:${reminder.task}`,
    projectPath: project.path,
    tabId,
    tabTitle: liveTitle(tabId) || undefined,
    agent: liveAgent(tabId),
    subject: reminder.task || undefined,
    detail,
    read: seen
  })
  // A banner shows over the tab the human works in, so only other tabs pop up.
  if (!seen && !old)
    void window.api.tabSessions.taskPopup(project.path, tabId, popup).catch(() => undefined)
}

function noteReminders(project: Project, tabId: string, focused: boolean, now: number): void {
  const close = closeReminderFor(project.path, tabId, now)
  noteReminder(
    project,
    tabId,
    focused,
    'task-close-due',
    close,
    close?.idleOnly ? 'idle' : undefined,
    close?.idleOnly ? 'finished' : 'close'
  )
  const idle = idleTaskReminderFor(project.path, tabId, now)
  const approval = idle?.awaitingApproval === true
  noteReminder(
    project,
    tabId,
    focused,
    'task-idle',
    idle,
    approval ? 'approval' : 'open',
    approval ? 'approval' : 'idle'
  )
  const large = largeIdleReminderFor(project.path, tabId, now)
  noteReminder(
    project,
    tabId,
    focused,
    'tab-large-idle',
    large && { ...large, task: '' },
    undefined,
    'large'
  )
}

// Unread reminder and Mailbox mail items color the bell like a waiting decision.
const ATTENTION_EVENTS = new Set([
  'task-close-due',
  'task-idle',
  'tab-large-idle',
  'disk-stopped',
  'disk-over',
  'mailbox-letter',
  'mailbox-reply'
])

export function attentionWaiting(): boolean {
  return center.items.some((item) => !item.read && ATTENTION_EVENTS.has(item.event))
}

// What the human saw when the center last closed, and a clock that ticks once BELL_REARM_MS later
// so a still unanswered important request pulses the bell again.
export const bellPulse = reactive({
  seenKeys: new Set<string>(),
  closedAt: null as number | null,
  clock: Date.now()
})

let bellRearmTimer: ReturnType<typeof setTimeout> | undefined

// One key per waiting item that colors the badge amber. A repeated notice gets a new createdAt,
// so it counts as new. Asks are keyed by id while the vault is unlocked, by the newest id otherwise.
function attentionKeys(): string[] {
  const keys: string[] = []
  const asks = center.asks.filter((ask) => ask.state === 'waiting')
  if (vaultSession.unlocked && asks.length > 0) for (const ask of asks) keys.push(`ask:${ask.id}`)
  else if (askState.count.waiting > 0) keys.push(`ask:${askState.count.newestId}`)
  for (const pending of approvals.pending) keys.push(`approval:${pending.requestId}`)
  for (const item of center.items) {
    if (!item.read && ATTENTION_EVENTS.has(item.event)) {
      keys.push(`notice:${item.id}:${item.createdAt}`)
    }
  }
  return keys
}

export function bellPulsing(): boolean {
  return resolveBellPulse({
    attentionKeys: attentionKeys(),
    seenKeys: bellPulse.seenKeys,
    closedAt: bellPulse.closedAt,
    centerOpen: center.open,
    now: bellPulse.clock
  })
}

function onCenterClosed(): void {
  const now = Date.now()
  bellPulse.seenKeys = new Set(attentionKeys())
  bellPulse.closedAt = now
  bellPulse.clock = now
  clearTimeout(bellRearmTimer)
  bellRearmTimer = setTimeout(() => {
    bellPulse.clock = Date.now()
  }, BELL_REARM_MS)
}

async function pollTabs(): Promise<void> {
  const now = Date.now()
  const seen = new Set<string>()
  for (const project of center.projects) {
    const tabs = shellTabsOf(project)
    if (tabs.length === 0) continue
    let states: Record<string, { reason: string | null }>
    try {
      states = await window.api.tabSessions.states(project.path)
    } catch {
      continue
    }
    for (const { tabId, shown, focused } of tabs) {
      seen.add(tabId)
      noteReminders(project, tabId, focused, now)
      const next = stateOf(states[tabId]?.reason)
      const before = watched.get(tabId)
      if (!before) {
        watched.set(tabId, { state: next, since: now })
        continue
      }
      if (before.state === next) continue
      if (before.state !== 'idle' && next === 'idle' && now - before.since >= LONG_TURN_MS) {
        const minutes = Math.round((now - before.since) / 60_000)
        noteTab('turn-ended', project, tabId, shown, String(minutes))
      }
      if (next === 'prompting') noteTab('tab-prompting', project, tabId, shown)
      // A turn paused on a prompt is still the same turn, so its start time carries over.
      const keepsTurn = before.state !== 'idle' && next !== 'idle'
      watched.set(tabId, { state: next, since: keepsTurn ? before.since : now })
    }
  }
  for (const tabId of watched.keys()) if (!seen.has(tabId)) watched.delete(tabId)
  for (const key of remindersNoted) if (!seen.has(key.split(':')[1])) remindersNoted.delete(key)
}

function syncNoticeItems(items: Notice[], initial: boolean): void {
  center.items = items
  if (initial || !feedInitialized) {
    seenNoticeTimes.clear()
    for (const item of items) seenNoticeTimes.set(item.id, item.createdAt)
    feedInitialized = true
    return
  }
  let hasNewBrief = false
  let hasNewMailbox = false
  const currentIds = new Set<string>()
  for (const item of items) {
    currentIds.add(item.id)
    const prev = seenNoticeTimes.get(item.id) ?? 0
    if (!item.read && item.createdAt > prev) {
      const tier = noticePulseTier(item.event)
      if (tier === 'continuous') hasNewMailbox = true
      else if (tier === 'brief') hasNewBrief = true
    }
    seenNoticeTimes.set(item.id, item.createdAt)
  }
  for (const id of seenNoticeTimes.keys()) {
    if (!currentIds.has(id)) seenNoticeTimes.delete(id)
  }
  if (hasNewMailbox) noteMailboxNoticeArrived()
  if (hasNewBrief) triggerBriefPulse()
}

export function startNotificationFeed(): void {
  if (started) return
  started = true
  watch(
    () => center.open,
    (open, wasOpen) => {
      if (wasOpen && !open) onCenterClosed()
    }
  )
  loadProjects()
  window.api.notifications
    .startedAt()
    .then((ts) => {
      if (typeof ts === 'number' && Number.isFinite(ts)) center.appStartedAt = ts
    })
    .catch(() => undefined)
  window.api.notifications
    .list()
    .then((items) => syncNoticeItems(items, true))
    .catch(() => undefined)
  window.api.notifications.onChanged((items) => syncNoticeItems(items, false))
  window.api.update
    .state()
    .then(onUpdate)
    .catch(() => undefined)
  window.api.update.onState(onUpdate)
  window.api.deps
    .state()
    .then(onDeps)
    .catch(() => undefined)
  window.api.deps.onState(onDeps)
  window.api.conflictAgent.onSubmitted((submitted) =>
    add({
      event: 'conflict-submitted',
      projectPath: submitted.projectPath,
      tabId: submitted.tabId,
      tabTitle: liveTitle(submitted.tabId) || undefined,
      agent: liveAgent(submitted.tabId),
      subject: submitted.files[0],
      detail: String(submitted.files.length)
    })
  )
  window.api.tabSessions.onOpenTab(({ tabId }) => void openTabFromPopup(tabId))
  setInterval(() => void pollTabs(), POLL_MS)
}

async function openTabFromPopup(tabId: string): Promise<void> {
  const found = shellTabById(tabId)
  if (!found) return
  const project = await showProject(found.project.path)
  if (project) focusTab(project, tabId)
}
