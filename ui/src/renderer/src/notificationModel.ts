// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import type { Ask, Notice, NoticeEvent, WorkgroupPending } from '../../preload/types'
import type { NamePart } from './tabNames'

export type NoticeCategory = 'waiting' | 'alert' | 'agent' | 'app'
export type FallbackNoticeIcon = 'warning' | 'info' | 'lock'

export interface StructuredCopy {
  headline: NamePart[]
  detail?: string
  detailMono?: boolean
  fallbackIcon: FallbackNoticeIcon
}

export type DiskActionView =
  | { kind: 'pending'; text: string }
  | { kind: 'done'; active: boolean; text: string }
  | { kind: 'expired'; text: string }
  | { kind: 'ready'; label: string; confirm?: string }

const ALERT_EVENTS = new Set<NoticeEvent>([
  'disk-stopped',
  'disk-over',
  'disk-day',
  'git-failed',
  'dep-problem'
])

const AGENT_EVENTS = new Set<NoticeEvent>([
  'task-close-due',
  'task-idle',
  'tab-large-idle',
  'turn-ended',
  'tab-prompting',
  'conflict-submitted'
])

export function categoryOf(event: NoticeEvent): NoticeCategory {
  if (ALERT_EVENTS.has(event)) return 'alert'
  if (AGENT_EVENTS.has(event)) return 'agent'
  return 'app'
}

const AGENT_LABELS: Record<string, string> = {
  claude: 'Claude',
  codex: 'Codex',
  agy: 'Antigravity',
  agent: 'Cursor',
  shell: 'Shell tab'
}

export function agentLabel(agent: string | undefined, closed: boolean): string {
  if (!agent) return 'lemongrass'
  const base = AGENT_LABELS[agent] ?? 'Agent'
  return closed && agent !== 'shell' ? `${base} (closed tab)` : base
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

function groupParts(name: string | undefined, adding: boolean): NamePart[] {
  return [
    { text: adding ? 'new thinkers for workgroup ' : 'workgroup ' },
    { text: name ?? '', mark: true }
  ]
}

function line(...parts: (string | NamePart[])[]): NamePart[] {
  return parts.flatMap((part) => (typeof part === 'string' ? [{ text: part }] : part))
}

export function copyOfNotice(item: Notice): StructuredCopy {
  switch (item.event) {
    case 'approval-answered': {
      const what = groupParts(item.subject, item.detail === 'add')
      if (item.outcome === 'approved') {
        return { headline: line('You approved ', what), fallbackIcon: 'info' }
      }
      if (item.outcome === 'withdrawn') {
        return { headline: line(what, ' was withdrawn'), fallbackIcon: 'info' }
      }
      return { headline: line('You declined ', what), fallbackIcon: 'info' }
    }
    case 'ask-answered': {
      const thing = ASK_THINGS[item.detail ?? ''] ?? 'a request'
      if (item.outcome === 'ran')
        return { headline: line(`You ran ${thing}`), fallbackIcon: 'info' }
      if (item.outcome === 'granted') {
        return { headline: line(`You granted ${thing}`), fallbackIcon: 'info' }
      }
      return { headline: line(`You declined ${thing}`), fallbackIcon: 'info' }
    }
    case 'turn-ended':
      return {
        headline: line(`Finished a ${item.detail}-minute turn`),
        fallbackIcon: 'info'
      }
    case 'tab-prompting':
      return {
        headline: line('Waiting for your answer'),
        fallbackIcon: 'info'
      }
    case 'task-close-due':
      return {
        headline: line('Ready to close ', [{ text: item.subject ?? 'its task', mark: true }]),
        detail:
          item.detail === 'idle'
            ? 'Every Plans item is checked. Close the task when you are ready.'
            : 'Every Plans item is checked. Closing the task now is still cheap.',
        fallbackIcon: 'info'
      }
    case 'tab-large-idle':
      return {
        headline: line('Idle over a large context'),
        detail: 'Its next prompt could be costly.',
        fallbackIcon: 'warning'
      }
    case 'task-idle':
      return item.detail === 'approval'
        ? {
            headline: line(
              'Task ',
              [{ text: item.subject ?? 'its task', mark: true }],
              ' waits for approval'
            ),
            detail: 'Finished building and waiting for your approval.',
            fallbackIcon: 'info'
          }
        : {
            headline: line('Stopped working on ', [
              { text: item.subject ?? 'its task', mark: true }
            ]),
            detail: 'The task is not finished.',
            fallbackIcon: 'info'
          }
    case 'conflict-submitted': {
      const count = Number(item.detail) || 1
      const files = count === 1 ? 'one conflicted file' : `${count} conflicted files`
      return {
        headline: line(`Submitted resolutions for ${files}`),
        detail: item.subject || undefined,
        fallbackIcon: 'info'
      }
    }
    case 'disk-stopped':
      return {
        headline: line(`Stopped command after ${item.detail ?? 'heavy'} written`),
        detail: item.subject || undefined,
        detailMono: Boolean(item.subject),
        fallbackIcon: 'warning'
      }
    case 'disk-over':
    case 'disk-day': {
      const when = item.event === 'disk-day' ? 'today' : 'in 10 minutes'
      const amount = item.detail ?? 'heavy data'
      if (item.outcome === 'agent') {
        return {
          headline: line(`Wrote ${amount} to disk ${when}`),
          detail: item.subject || undefined,
          detailMono: Boolean(item.subject),
          fallbackIcon: 'warning'
        }
      }
      if (item.outcome === 'shell') {
        return {
          headline: line(`Shell tab wrote ${amount} ${when}`),
          detail: item.subject ? `Mostly through ${item.subject}` : undefined,
          detailMono: Boolean(item.subject),
          fallbackIcon: 'warning'
        }
      }
      return {
        headline: line(
          item.subject ? [{ text: item.subject, mark: true }] : 'A program',
          ` wrote ${amount} ${when}`
        ),
        detail: 'Running outside lemongrass.',
        fallbackIcon: 'warning'
      }
    }
    case 'update-available':
      return {
        headline: line(`lemongrass ${item.subject} is ready to install`),
        detail: item.detail ? `You have ${item.detail} installed.` : undefined,
        fallbackIcon: 'info'
      }
    case 'dep-problem':
      return {
        headline: line(`${item.subject} ${DEP_PROBLEMS[item.detail ?? ''] ?? 'needs attention'}`),
        detail: 'Open Settings to inspect required dependencies.',
        fallbackIcon: 'warning'
      }
    case 'vault-locked':
      return {
        headline: line('The vault locked'),
        detail: 'Locked after 5 minutes without use.',
        fallbackIcon: 'lock'
      }
    case 'git-failed': {
      const action = item.detail === 'push' ? 'Git push' : 'Git fetch'
      return {
        headline: line(`${action} failed`),
        detail: item.subject || undefined,
        detailMono: Boolean(item.subject),
        fallbackIcon: 'warning'
      }
    }
    case 'mailbox-letter':
      return { headline: line('New letter in Mailbox'), fallbackIcon: 'info' }
    case 'mailbox-reply':
      return { headline: line('New reply in Mailbox'), fallbackIcon: 'info' }
    case 'mailbox-notice':
      return {
        headline: line('External MCP token used from several addresses'),
        detail: 'Rotate the token if it was shared.',
        fallbackIcon: 'warning'
      }
    case 'popup':
      return {
        headline: line(item.subject || 'Notification'),
        detail: item.detail || undefined,
        fallbackIcon: 'info'
      }
  }
}

export function copyOfWaitingApproval(request: WorkgroupPending): StructuredCopy {
  const count = request.members.length
  const thinkers = count === 1 ? '1 thinker proposed' : `${count} thinkers proposed`
  return {
    headline: line(
      'Workgroup ',
      [{ text: request.groupName, mark: true }],
      request.existingMembers ? ' wants more thinkers' : ' waits for approval'
    ),
    detail: thinkers,
    fallbackIcon: 'warning'
  }
}

export function copyOfWaitingAsk(ask: Ask): StructuredCopy {
  if (ask.type === 'command') {
    return {
      headline: line('Command approval needed'),
      detail: ask.command || ask.reason || undefined,
      detailMono: Boolean(ask.command),
      fallbackIcon: 'warning'
    }
  }
  if (ask.type === 'db') {
    const scope = ask.tables?.length ? ask.tables.join(', ') : undefined
    return {
      headline: line('Database channel requested'),
      detail: ask.reason || scope,
      fallbackIcon: 'warning'
    }
  }
  const methods = ask.methods?.length ? ask.methods.join(', ') : undefined
  return {
    headline: line('HTTP channel requested'),
    detail: ask.reason || methods,
    fallbackIcon: 'warning'
  }
}

export function copyOfLockedAsks(waiting: number): StructuredCopy {
  return {
    headline: line(
      waiting === 1
        ? 'An agent waits for your decision'
        : `${waiting} agent requests wait for your decision`
    ),
    detail: 'Unlock the vault to read and answer.',
    fallbackIcon: 'lock'
  }
}

export function formatClock(ms: number): string {
  const date = new Date(ms)
  const hh = String(date.getHours()).padStart(2, '0')
  const mm = String(date.getMinutes()).padStart(2, '0')
  return `${hh}:${mm}`
}

export interface DiskActionResolveInputs {
  item: Pick<Notice, 'event' | 'outcome' | 'group' | 'createdAt' | 'actionState'>
  appStartedAt: number
  now: number
  tabClosed: boolean
  pendingText?: string
}

export function resolveDiskActionView(inputs: DiskActionResolveInputs): DiskActionView | null {
  const { item, appStartedAt, now, tabClosed, pendingText } = inputs
  if (!item.group) return null
  const isAgentAllow = item.outcome === 'agent' && item.event !== 'disk-day'
  const isShellStop = item.outcome === 'shell'
  if (!isAgentAllow && !isShellStop) return null

  if (pendingText) return { kind: 'pending', text: pendingText }

  const saved = item.actionState
  if (saved) {
    if (saved.status === 'allowed') {
      if (typeof saved.until === 'number') {
        const untilClock = formatClock(saved.until)
        if (now < saved.until) {
          return { kind: 'done', active: true, text: `Allowed until ${untilClock}.` }
        }
        return { kind: 'expired', text: `Allowed until ${untilClock} (expired).` }
      }
      return {
        kind: 'done',
        active: false,
        text: `Allowed for an hour at ${formatClock(saved.at)}.`
      }
    }
    if (saved.status === 'stopped') {
      return { kind: 'done', active: true, text: `Stopped at ${formatClock(saved.at)}.` }
    }
    return { kind: 'expired', text: saved.text }
  }

  if (item.createdAt < appStartedAt) {
    return {
      kind: 'expired',
      text: isShellStop
        ? 'Session ended before restart.'
        : 'Limit cleared when lemongrass restarted.'
    }
  }

  if (isAgentAllow && tabClosed) {
    return { kind: 'expired', text: 'Tab was closed.' }
  }

  if (isAgentAllow) {
    return { kind: 'ready', label: 'Allow more for an hour' }
  }
  return {
    kind: 'ready',
    label: 'Stop the command',
    confirm: 'Click again to stop it'
  }
}
