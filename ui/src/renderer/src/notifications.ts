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
import * as tree from './layoutTree'
import { askState, openAsk } from './asks'
import { lastSegment, pathWithin } from './pathForm'
import { isWindows } from './platform'
import {
  askParts,
  askWhere,
  askWorkingPath,
  loadAskProjects,
  loadAskWorking
} from './components/decisions/askOrigin'
import { shellTitles } from './shellRegistry'
import { cleanTitle, tabParts, type NamePart } from './tabNames'
import { closeReminderFor, idleTaskReminderFor, largeIdleReminderFor } from './closeReminder'
import { mailboxStatus, noteMailboxNoticeArrived, openMailboxModal } from './mailboxStatus'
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

// The notification center: stored items from main, plus waiting decisions read live, each said as
// one sentence naming the tab as the ask dialog does (tabNames.ts) and the project by its name.

export type SettingsSection = 'updates' | 'dependencies'

export interface CenterHost {
  activeProjectId: () => string | null
  selectProject: (id: string) => Promise<void>
  openSettings: (section: SettingsSection) => void
}

export interface CenterRow {
  key: string
  // Waiting rows are live decisions; the rest are stored items.
  waiting: boolean
  title?: string
  sentence: NamePart[]
  at: number
  unread: boolean
  open: () => void
  action?: RowAction
}

// A button under a stored row. Once pressed, result replaces it.
export interface RowAction {
  label: string
  // Set when the button must be pressed twice, with what it then reads.
  confirm?: string
  result?: string
  run: () => void
}

export const center = reactive({
  items: [] as Notice[],
  open: false,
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

function projectOf(path: string | undefined): Project | undefined {
  if (!path) return undefined
  return center.projects
    .filter((p) => pathWithin(p.path, path, isWindows))
    .sort((a, b) => b.path.length - a.path.length)[0]
}

function projectName(path: string | undefined): string {
  if (!path) return 'a project'
  return projectOf(path)?.name ?? lastSegment(path, isWindows)
}

function who(tabId: string | undefined, closedTitle?: string): NamePart[] {
  return tabId ? tabParts(tabId, closedTitle) : [{ text: 'an agent' }]
}

// A group name is model-written like a tab title, so it is marked the same way.
function groupParts(name: string | undefined, adding: boolean): NamePart[] {
  return [
    { text: adding ? 'new thinkers for workgroup ' : 'workgroup ' },
    { text: name ?? '', mark: true }
  ]
}

function line(...parts: (string | NamePart[])[]): NamePart[] {
  return parts.flatMap((part) => (typeof part === 'string' ? [{ text: part }] : part))
}

const ASK_THINGS: Record<string, string> = {
  command: 'a command',
  db: 'a database channel',
  rester: 'a rester channel'
}

const DEP_PROBLEMS: Record<string, string> = {
  missing: 'is missing',
  belowFloor: 'is older than lemongrass needs',
  unknownVersion: 'has a version lemongrass cannot read'
}

// Parts start lower case where a tab name leads; the center renders them capitalized.
export function sentenceOf(item: Notice): NamePart[] {
  const tab = who(item.tabId, item.tabTitle)
  const where = ` in ${projectName(item.projectPath)}`
  switch (item.event) {
    case 'approval-answered': {
      const what = groupParts(item.subject, item.detail === 'add')
      if (item.outcome === 'approved')
        return line('You approved ', what, ' from ', tab, `${where}.`)
      if (item.outcome === 'withdrawn')
        return line(tab, ' withdrew ', what, `${where} before you answered.`)
      return line('You declined ', what, ' from ', tab, `${where}.`)
    }
    case 'ask-answered': {
      const thing = ASK_THINGS[item.detail ?? ''] ?? 'a request'
      if (item.outcome === 'ran') return line(`You ran ${thing} for `, tab, `${where}.`)
      if (item.outcome === 'granted') return line(`You granted ${thing} to `, tab, `${where}.`)
      return line(`You declined ${thing} from `, tab, `${where}.`)
    }
    case 'turn-ended':
      return line(tab, ` finished a ${item.detail}-minute turn${where}.`)
    case 'tab-prompting':
      return line(tab, ` waits for your answer${where}.`)
    case 'task-close-due':
      return line(
        tab,
        ' finished every Plans item of ',
        [{ text: item.subject ?? 'its task', mark: true }],
        item.detail === 'idle'
          ? `${where}. Close the task when you are ready.`
          : `${where}. Closing the task now is still cheap.`
      )
    case 'tab-large-idle':
      return line(tab, ` sat idle over a large context${where}. Its next prompt could be costly.`)
    case 'task-idle':
      return item.detail === 'approval'
        ? line(
            tab,
            ' finished ',
            [{ text: item.subject ?? 'its task', mark: true }],
            `${where}. The task is waiting for your approval.`
          )
        : line(
            tab,
            ' stopped working on ',
            [{ text: item.subject ?? 'its task', mark: true }],
            `${where}, but the task is not finished.`
          )
    case 'conflict-submitted': {
      const count = Number(item.detail) || 1
      const files = count === 1 ? 'one conflicted file' : `${count} conflicted files`
      return line(tab, ` submitted resolutions for ${files}${where}.`)
    }
    case 'disk-stopped':
      return line(
        'Lemongrass stopped ',
        item.subject ? [{ text: item.subject, mark: true }] : 'a command',
        ' from ',
        tab,
        `${where}. The tab wrote ${item.detail} to disk within 10 minutes.`
      )
    case 'disk-over':
    case 'disk-day': {
      const when = item.event === 'disk-day' ? 'today' : 'within 10 minutes'
      const wrote = ` wrote ${item.detail} to disk ${when}`
      const program = item.subject
        ? line(', mostly through ', [{ text: item.subject, mark: true }], '.')
        : line('.')
      if (item.outcome === 'agent') return line(tab, `${where}${wrote}`, program)
      if (item.outcome === 'shell') return line(`A Shell tab${wrote}`, program)
      return line(
        item.subject ? [{ text: item.subject, mark: true }] : 'A program',
        `, running outside lemongrass,${wrote}.`
      )
    }
    case 'update-available':
      return line(
        `lemongrass ${item.subject} is ready to install. You have ${item.detail} installed.`
      )
    case 'dep-problem':
      return line(
        `${item.subject} ${DEP_PROBLEMS[item.detail ?? ''] ?? 'needs attention'}, and lemongrass needs it.`
      )
    case 'vault-locked':
      return line('The vault locked after 5 minutes without use.')
    case 'git-failed': {
      const action = item.detail === 'push' ? 'Push' : 'Fetch'
      return line(
        item.subject
          ? `${action} failed${where}. Git said: ${item.subject}`
          : `${action} failed${where}.`
      )
    }
    case 'mailbox-letter':
      return line(
        item.projectPath ? `A new letter arrived${where}.` : 'A new letter arrived in your Mailbox.'
      )
    case 'mailbox-reply':
      return line(
        item.projectPath ? `A reply arrived${where}.` : 'A reply arrived in your Mailbox.'
      )
    case 'mailbox-notice':
      return line(
        'An external MCP token was used from several addresses. Rotate the token if it was shared.'
      )
    case 'popup':
      return line(item.detail ?? '')
  }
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

// What came of a disk button, by notice and the time it was raised, since a repeat of the notice offers it again.
const diskResults = reactive(new Map<string, string>())

function diskAction(item: Notice): RowAction | undefined {
  const group = item.group
  if (!group) return undefined
  const key = `${item.id}:${item.createdAt}`
  const act = (send: Promise<boolean>, done: string, nothing: string): void => {
    diskResults.set(key, 'Working on it.')
    send
      .then((ok) => diskResults.set(key, ok ? done : nothing))
      .catch(() => diskResults.set(key, 'That did not work. Is lemongrass still starting?'))
    if (!item.read) void window.api.notifications.markRead([item.id])
  }
  if (item.outcome === 'agent' && item.event !== 'disk-day')
    return {
      label: 'Allow more for an hour',
      result: diskResults.get(key),
      run: () =>
        act(window.api.disk.allow(group), 'Allowed for an hour.', 'This tab is no longer limited.')
    }
  if (item.outcome === 'shell')
    return {
      label: 'Stop the command',
      confirm: 'Click again to stop it',
      result: diskResults.get(key),
      run: () => act(window.api.disk.stop(group), 'Stopped.', 'The command had already ended.')
    }
  return undefined
}

function storedRow(item: Notice): CenterRow {
  return {
    key: item.id,
    waiting: false,
    title: item.event === 'popup' ? item.subject : undefined,
    sentence: sentenceOf(item),
    at: item.createdAt,
    unread: !item.read,
    open: () => {
      if (!item.read) void window.api.notifications.markRead([item.id])
      void goTo(item)
    },
    action: diskAction(item)
  }
}

function approvalRow(request: WorkgroupPending): CenterRow {
  return {
    key: `approval:${request.requestId}`,
    waiting: true,
    sentence: line(
      who(request.leaderTabId),
      ' proposes ',
      groupParts(request.groupName, !!request.existingMembers),
      ` in ${projectName(request.projectPath)} and waits for your approval.`
    ),
    at: request.createdAt,
    unread: true,
    open: () => {
      center.open = false
      openApprovals(request.requestId)
    }
  }
}

// The dialog's headline leaves the project out; the center spans projects, so it goes before the full stop.
function withProject(parts: NamePart[], where: string): NamePart[] {
  const last = parts[parts.length - 1]
  if (!last || last.mark) return [...parts, { text: ` in ${where}.` }]
  return [...parts.slice(0, -1), { text: `${last.text.replace(/\.$/, '')} in ${where}.` }]
}

function askRow(ask: Ask): CenterRow {
  return {
    key: `ask:${ask.id}`,
    waiting: true,
    sentence: withProject(askParts(ask), askWhere(ask)),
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
  return {
    key: 'asks:locked',
    waiting: true,
    sentence: line(
      waiting === 1
        ? 'An agent waits for your decision. Unlock the vault to read and answer it.'
        : `${waiting} agent requests wait for your decision. Unlock the vault to read and answer them.`
    ),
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
