// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import type {
  ResterClientCall,
  ResterClientFileBody,
  ResterClientPart,
  ResterClientRequest,
  VaultRester,
  VaultResterUser
} from '../../preload/types'
import { CREDENTIAL_HEADERS } from './curlRequest.ts'

// A user is a token user when it carries a token anywhere, mirroring vault.ResterUser.IsBYOT.
function isTokenUser(user: VaultResterUser): boolean {
  return !!user.Token || Object.values(user.Overrides ?? {}).some((override) => !!override.Token)
}

// The users the vault lets call environment's api side, the api half of vault.Rester.CanUse.
export function apiUsers(rester: VaultRester, environment: string): VaultResterUser[] {
  const env = rester.Environments.find((e) => e.Name === environment)
  if (!rester.API || !env?.BaseURL) return []
  return rester.Users.filter((user) => {
    if (!(user.Environments ?? []).includes(environment)) return false
    if (user.BasicAuth) return hasUsername(user, environment)
    return isTokenUser(user) || rester.API!.LoginEndpoint !== ''
  })
}

// A basic auth user needs a username field in the environment, its own or an override's.
function hasUsername(user: VaultResterUser, environment: string): boolean {
  const fields = { ...(user.Fields ?? {}), ...(user.Overrides?.[environment]?.Fields ?? {}) }
  return 'username' in fields
}

// How a user signs in, as the client names it.
export function userKind(user: VaultResterUser): 'Basic' | 'Token' | 'Login' {
  if (user.BasicAuth) return 'Basic'
  return isTokenUser(user) ? 'Token' : 'Login'
}

// The headers the vault sets on a call as userName and refuses from the call itself: the
// credential headers, plus the rester's token header for a user that is not basic auth. Lowercase,
// and empty with no user.
export function userSuppliedHeaders(rester: VaultRester | undefined, userName: string): string[] {
  if (!rester || !userName) return []
  const user = rester.Users.find((u) => u.Name === userName)
  const placement = rester.API?.TokenPlacement
  const names = [...CREDENTIAL_HEADERS]
  if (!user?.BasicAuth && placement?.Kind === 'header' && placement.Name) {
    names.push(placement.Name.toLowerCase())
  }
  return names
}

// Requests saved before multipart and file bodies existed load without those fields.
export function withBodyDefaults(request: ResterClientRequest): ResterClientRequest {
  request.multipart ??= []
  request.file ??= { path: '', size: 0, contentType: '' }
  return request
}

// Turns a saved request into what the vault sends. An empty user under a rester is No user, sent
// with no token so the request's own auth headers go out. A JSON body leaves the content type empty, so the
// proxy sets application/json; a form body is urlencoded. A multipart or file body travels as its
// parts or path, because only main can read the files.
// supplied lists the headers the chosen user gets from the vault (userSuppliedHeaders); rows naming
// them are kept in the request but left out of the call, which the vault would otherwise refuse.
export function buildCall(request: ResterClientRequest, supplied: string[] = []): ResterClientCall {
  let body = ''
  let contentType = ''
  let multipart: ResterClientPart[] | undefined
  let file: ResterClientFileBody | undefined
  if (request.bodyKind === 'multipart') {
    const parts = (request.multipart ?? [])
      .filter((part) => part.name.trim() !== '')
      .map((part) => ({ ...part, name: part.name.trim() }))
    if (parts.length > 0) multipart = parts
  } else if (request.bodyKind === 'file' && request.file) {
    file = { ...request.file }
  } else if (request.bodyKind === 'json') {
    body = request.json.trim()
  } else if (request.bodyKind === 'form') {
    const params = new URLSearchParams()
    for (const field of request.form) {
      if (field.name.trim() !== '') params.append(field.name.trim(), field.value)
    }
    body = params.toString()
    contentType = 'application/x-www-form-urlencoded'
  }
  return {
    rester: request.rester,
    environment: request.environment,
    user: request.user,
    method: request.method,
    path: request.url.trim(),
    body,
    contentType: body ? contentType : '',
    ...(multipart ? { multipart } : {}),
    ...(file ? { file } : {}),
    ...(request.rester && !request.user ? { noUser: true } : {}),
    headers: request.headers
      .filter((header) => header.name.trim() !== '')
      .filter((header) => !supplied.includes(header.name.trim().toLowerCase()))
      .map((header) => ({ name: header.name.trim(), value: header.value }))
  }
}

// The status capsule's color class in resterClient.css.
export function statusClass(status: number): string {
  if (status >= 200 && status < 300) return 'ok'
  if (status >= 300 && status < 400) return 'redirect'
  if (status >= 400 && status < 500) return 'client'
  return 'server'
}
