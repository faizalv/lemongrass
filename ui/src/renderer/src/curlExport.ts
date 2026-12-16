// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import type { ResterClientAuth, ResterClientCall } from '../../preload/types'
import { fileTypeFor } from '../../preload/resterFileTypes.ts'

// Single-quotes a word for bash. A quote inside ends the quoting, is escaped, and quoting resumes.
export function shellQuote(word: string): string {
  return `'${word.replace(/'/g, `'\\''`)}'`
}

// curl splits a -F file spec at ';' and ',' and reads double quotes, so such a path is quoted
// inside the spec.
function formPath(path: string): string {
  return /[;,"\\]/.test(path) ? `"${path.replace(/["\\]/g, '\\$&')}"` : path
}

function withQuery(url: string, query: ResterClientAuth['query']): string {
  if (query.length === 0) return url
  const parsed = new URL(url)
  for (const param of query) parsed.searchParams.set(param.name, param.value)
  return parsed.toString()
}

// Writes call as a curl command that sends what the app would: url is the full URL, and auth is
// what the vault adds for a call under a rester (its headers and the user's live credential), or
// null for a Plain request. A form, multipart or file body decides its own content type, as in
// main/resterUpload.ts, so a written Content-Type is left out for those. A JSON body goes out as
// application/json, which the vault's proxy sets over a written type and plainRequest only when
// none is written.
export function toCurl(call: ResterClientCall, url: string, auth: ResterClientAuth | null): string {
  const kind = call.multipart
    ? 'multipart'
    : call.file
      ? 'file'
      : call.body && call.contentType
        ? 'form'
        : call.body
          ? 'json'
          : 'none'
  const isContentType = (name: string): boolean => name.toLowerCase() === 'content-type'
  const ownType = kind === 'none' || (kind === 'json' && auth === null)
  const written = call.headers.filter((header) => ownType || !isContentType(header.name))

  const args: string[] = []
  if (call.method === 'HEAD') args.push('-I')
  else if (call.method !== 'GET' || kind !== 'none') args.push(`-X ${call.method}`)
  args.push(shellQuote(withQuery(url, auth?.query ?? [])))
  for (const header of [...(auth?.headers ?? []), ...written]) {
    args.push(`-H ${shellQuote(`${header.name}: ${header.value}`)}`)
  }

  if (kind === 'json') {
    if (!written.some((header) => isContentType(header.name))) {
      args.push(`-H ${shellQuote('Content-Type: application/json')}`)
    }
    args.push(`--data-raw ${shellQuote(call.body)}`)
  } else if (kind === 'form') {
    for (const [name, value] of new URLSearchParams(call.body)) {
      args.push(`--data-urlencode ${shellQuote(`${name}=${value}`)}`)
    }
  } else if (kind === 'file' && call.file) {
    const type = call.file.contentType.trim() || fileTypeFor(call.file.path)
    args.push(`-H ${shellQuote(`Content-Type: ${type}`)}`)
    args.push(`--data-binary ${shellQuote(`@${call.file.path}`)}`)
  } else if (kind === 'multipart' && call.multipart) {
    // Text fields first, then files, the order main builds the body in.
    for (const part of call.multipart.filter((p) => p.kind === 'text')) {
      args.push(`--form-string ${shellQuote(`${part.name}=${part.value}`)}`)
    }
    for (const part of call.multipart.filter((p) => p.kind === 'file')) {
      const type = part.contentType.trim() || fileTypeFor(part.path)
      args.push(`-F ${shellQuote(`${part.name}=@${formPath(part.path)};type=${type}`)}`)
    }
  }
  return ['curl', ...args].join(' \\\n  ')
}
