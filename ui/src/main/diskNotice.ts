// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import type { NoticeEvent, NoticeInput } from '../preload/types'

export interface DiskWritesRequest {
  tab_id?: string
  project_path?: string
  disk?: {
    type?: string
    kind?: string
    group?: string
    program?: string
    command?: string
    bytes?: number
    minutes?: number
  }
}

const EVENTS: Record<string, NoticeEvent> = {
  stop: 'disk-stopped',
  over: 'disk-over',
  day: 'disk-day'
}

const KINDS = new Set(['agent', 'shell', 'outside'])

export function gigabytes(bytes: number): string {
  const gb = bytes / 1e9
  return `${gb >= 10 ? Math.floor(gb) : gb.toFixed(1)} GB`
}

export function diskNoticeInput(request: DiskWritesRequest): NoticeInput | null {
  const disk = request.disk
  const event = EVENTS[disk?.type ?? '']
  if (!disk || !event || !disk.group || !KINDS.has(disk.kind ?? '')) return null
  return {
    event,
    key: `${event}:${disk.group}`,
    projectPath: request.project_path || undefined,
    tabId: request.tab_id || undefined,
    ...(disk.kind === 'shell' ? { agent: 'shell' } : {}),
    // A Shell tab's or outside program's command is what the human ran, so its program name says enough.
    subject: (disk.kind === 'agent' && disk.command) || disk.program || undefined,
    detail: gigabytes(Number(disk.bytes) || 0),
    outcome: disk.kind,
    group: disk.group
  }
}

// Fixed text apart from the amount: a popup sits outside the app, so it never carries a command or a program name.
export function diskPopup(input: NoticeInput): { title: string; body: string } {
  const amount = input.detail ?? ''
  if (input.event === 'disk-stopped')
    return {
      title: 'Command stopped',
      body: `An agent's command was stopped after its tab wrote ${amount} to disk.`
    }
  const who =
    input.outcome === 'agent'
      ? 'An agent tab'
      : input.outcome === 'shell'
        ? 'A Shell tab'
        : 'A program outside lemongrass'
  return input.event === 'disk-day'
    ? { title: 'Heavy disk writes today', body: `${who} wrote ${amount} to disk today.` }
    : { title: 'Heavy disk writes', body: `${who} wrote ${amount} to disk in a few minutes.` }
}
