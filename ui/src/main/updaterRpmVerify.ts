// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

export const RPM_GPG_KEY_URL = 'https://pkg.lemongrass.sankasten.com/rpm/RPM-GPG-KEY-lemongrass'

export const RPM_NOKEY_MESSAGE = `updater: the Lemongrass signing key is not imported yet. Run once in a terminal: sudo rpm --import ${RPM_GPG_KEY_URL}`

// RPM 4 and RPM 6 report NOKEY or MISSING KEYS when a signed package's key is not in the system
// rpmdb, whereas a tampered or unsigned package reports BAD or no signature.
export function isMissingRpmKeyOutput(output: string): boolean {
  return /\bNOKEY\b|\bMISSING KEYS\b/.test(output)
}

export function formatRpmVerifyError(err: unknown): Error {
  const output = err instanceof Error ? err.message : String(err)
  if (isMissingRpmKeyOutput(output)) {
    return new Error(RPM_NOKEY_MESSAGE)
  }
  const detail = output.trim()
  return new Error(
    detail.startsWith('updater:')
      ? detail
      : `updater: rpm signature verification failed: ${detail || 'unknown error'}`
  )
}
