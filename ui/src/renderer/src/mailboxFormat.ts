// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import type { MailboxTransport } from '../../preload/types'

export const DAY_MS = 86_400_000

export function ipcErrorMessage(err: unknown): string {
  return err instanceof Error
    ? err.message.replace(/^Error invoking remote method '[^']+': (Error: )?/, '')
    : String(err)
}

export function formatWhen(iso?: string): string {
  if (!iso) return 'Not yet'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime()) || date.getUTCFullYear() <= 1970) return 'Not yet'
  return date.toLocaleString()
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B'
  if (bytes < 1024) return `${Math.round(bytes)} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

export function daysUntil(expiresAt: string, now = Date.now()): number {
  const ts = new Date(expiresAt).getTime()
  if (Number.isNaN(ts)) return 30
  return Math.max(1, Math.ceil((ts - now) / DAY_MS))
}

export function mcpServerName(label: string): string {
  const slug = label
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '')
  return `lgrass-${slug || 'mailbox'}`
}

// Builds a ready-to-paste Claude Code command for Link or self-hosted tunnel MCP tokens.
export function claudeMcpAddCommand(
  label: string,
  transport: MailboxTransport,
  token: string,
  endpointUrl: string
): string {
  const name = mcpServerName(label)
  const cleanUrl = endpointUrl.trim().replace(/\/+$/, '')
  const url =
    transport === 'link'
      ? cleanUrl || 'LINK_MCP_URL'
      : cleanUrl
        ? cleanUrl.endsWith('/mcp')
          ? cleanUrl
          : `${cleanUrl}/mcp`
        : 'MAILBOX_URL/mcp'
  return `claude mcp add --transport http ${name} ${url} --header "Authorization: Bearer ${token}"`
}

export function readerStatusLabel(
  revoked: boolean,
  expiresAt: string,
  now = Date.now()
): 'Active' | 'Expired' | 'Revoked' {
  if (revoked) return 'Revoked'
  const ts = new Date(expiresAt).getTime()
  if (!Number.isNaN(ts) && ts <= now) return 'Expired'
  return 'Active'
}

export function letterTypeLabel(type: string): string {
  if (type === 'handover') return 'Handover'
  if (type === 'question') return 'Question'
  return 'Letter'
}

export function conflictKindLabel(kind: 'content' | 'binary' | 'delete-modify'): string {
  if (kind === 'binary') return 'Binary'
  if (kind === 'delete-modify') return 'Delete and modify'
  return 'Content'
}
