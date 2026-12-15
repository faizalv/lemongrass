// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  formatRpmVerifyError,
  isMissingRpmKeyOutput,
  RPM_GPG_KEY_URL,
  RPM_NOKEY_MESSAGE
} from './updaterRpmVerify.ts'

test('isMissingRpmKeyOutput recognizes RPM 4 and RPM 6 NOKEY outputs', () => {
  const rpm4 = [
    'lemongrass-0.5.0.x86_64.rpm:',
    '    Header V4 RSA/SHA512 Signature, key ID 9145b141: NOKEY',
    '    Header SHA256 digest: OK'
  ].join('\n')
  const rpm6 = [
    'lemongrass-0.5.0.x86_64.rpm:',
    '    Header OpenPGP V4 RSA/SHA512 signature, key fingerprint: 897ac59517c38ca7e7aecd2c9c04216a9145b141: NOKEY'
  ].join('\n')
  const rpm6Short =
    'lemongrass-0.5.0.x86_64.rpm: digests SIGNATURES NOT OK (MISSING KEYS: PGP#9145b141)'

  assert.equal(isMissingRpmKeyOutput(rpm4), true)
  assert.equal(isMissingRpmKeyOutput(rpm6), true)
  assert.equal(isMissingRpmKeyOutput(rpm6Short), true)
})

test('isMissingRpmKeyOutput ignores tampered or unsigned failures', () => {
  assert.equal(isMissingRpmKeyOutput('Header V4 RSA/SHA512 Signature, key ID 9145b141: BAD'), false)
  assert.equal(isMissingRpmKeyOutput('package lemongrass does not verify: no signature'), false)
  assert.equal(isMissingRpmKeyOutput(''), false)
})

test('formatRpmVerifyError returns import instructions when key is missing', () => {
  const err = formatRpmVerifyError(
    new Error('Header V4 RSA/SHA512 Signature, key ID 9145b141: NOKEY')
  )
  assert.equal(err.message, RPM_NOKEY_MESSAGE)
  assert.match(
    err.message,
    new RegExp(`sudo rpm --import ${RPM_GPG_KEY_URL.replace(/\./g, '\\.')}`)
  )
})

test('formatRpmVerifyError preserves non-NOKEY verification failures', () => {
  const err = formatRpmVerifyError(new Error('package lemongrass does not verify: no signature'))
  assert.equal(
    err.message,
    'updater: rpm signature verification failed: package lemongrass does not verify: no signature'
  )
})
