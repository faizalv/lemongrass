// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  encodeFiles,
  encodePowerShell,
  GNOME_FILES_FORMAT,
  MAC_WRITE_SCRIPT,
  parseGnomeFiles,
  parseMacRead,
  parseURIList,
  parseWindowsRead,
  URI_LIST_FORMAT,
  windowsWriteScript,
  writeFormatFor
} from './fileClipboardCore.ts'

const paths = ['/home/u/My Docs/a b.txt', '/home/u/données/ü#1.md', '/tmp/dir']

test('the write format follows the desktop', () => {
  assert.equal(writeFormatFor('GNOME'), GNOME_FILES_FORMAT)
  assert.equal(writeFormatFor(undefined), GNOME_FILES_FORMAT)
  assert.equal(writeFormatFor('KDE'), URI_LIST_FORMAT)
  assert.equal(writeFormatFor('ubuntu:KDE'), URI_LIST_FORMAT)
})

test('the GNOME format round-trips copy and cut with spaces and non-ASCII names', () => {
  for (const mode of ['copy', 'cut'] as const) {
    const text = encodeFiles(GNOME_FILES_FORMAT, { mode, paths })
    assert.ok(text.startsWith(`${mode}\nfile:///home/u/My%20Docs/a%20b.txt\n`))
    assert.deepEqual(parseGnomeFiles(text), { mode, paths, cutKnown: true })
  }
})

test('the URI list round-trips as a copy', () => {
  const text = encodeFiles(URI_LIST_FORMAT, { mode: 'cut', paths })
  assert.ok(text.endsWith('\r\n'))
  assert.deepEqual(parseURIList(text), { mode: 'copy', paths, cutKnown: false })
})

test('parsing drops comments, remote URIs, a trailing NUL and malformed text', () => {
  assert.deepEqual(parseURIList('# comment\r\nhttps://x.test/a\r\nfile:///tmp/a\r\n\0'), {
    mode: 'copy',
    paths: ['/tmp/a'],
    cutKnown: false
  })
  assert.deepEqual(parseGnomeFiles('cut\nsftp://host/a\nfile:///tmp/b'), {
    mode: 'cut',
    paths: ['/tmp/b'],
    cutKnown: true
  })
  assert.equal(parseGnomeFiles('move\nfile:///tmp/a'), null)
  assert.equal(parseGnomeFiles('copy\nhttps://x.test/a'), null)
  assert.equal(parseGnomeFiles(''), null)
  assert.equal(parseURIList('just some text'), null)
  assert.equal(parseURIList('file://remote-host/tmp/a'), null)
})

test('the macOS read keeps absolute paths and never knows a cut', () => {
  assert.match(MAC_WRITE_SCRIPT, /function run\(argv\)/)
  assert.deepEqual(parseMacRead(JSON.stringify(paths) + '\n'), {
    mode: 'copy',
    paths,
    cutKnown: false
  })
  assert.equal(parseMacRead('[]'), null)
  assert.equal(parseMacRead('not json'), null)
  assert.deepEqual(parseMacRead('["relative", 3, "/a"]'), {
    mode: 'copy',
    paths: ['/a'],
    cutKnown: false
  })
})

const windowsPaths = ['C:\\Users\\u\\My Docs\\a b.txt', "D:\\données\\it's ü.md"]

function windowsAnswer(value: unknown): string {
  return Buffer.from(JSON.stringify(value), 'utf8').toString('base64') + '\r\n'
}

test('the Windows write carries the request as base64 JSON, never as quoted paths', () => {
  const script = windowsWriteScript({ mode: 'cut', paths: windowsPaths })
  assert.ok(!script.includes('données') && !script.includes("it's"))
  const encoded = /FromBase64String\('([A-Za-z0-9+/=]+)'\)/.exec(script)?.[1]
  assert.ok(encoded)
  assert.deepEqual(JSON.parse(Buffer.from(encoded, 'base64').toString('utf8')), {
    mode: 'cut',
    paths: windowsPaths
  })
  assert.equal(Buffer.from(encodePowerShell(script), 'base64').toString('utf16le'), script)
})

test('the Windows read decodes paths, cut and whether the drop effect was there', () => {
  assert.deepEqual(
    parseWindowsRead(windowsAnswer({ paths: windowsPaths, mode: 'cut', cutKnown: true })),
    {
      mode: 'cut',
      paths: windowsPaths,
      cutKnown: true
    }
  )
  assert.deepEqual(
    parseWindowsRead(windowsAnswer({ paths: windowsPaths[0], mode: 'copy', cutKnown: false })),
    {
      mode: 'copy',
      paths: [windowsPaths[0]],
      cutKnown: false
    }
  )
  assert.equal(parseWindowsRead(windowsAnswer({ paths: [], mode: 'copy', cutKnown: false })), null)
  assert.equal(parseWindowsRead(windowsAnswer({ paths: ['relative\\x'] })), null)
  assert.equal(parseWindowsRead('%%%'), null)
})

test('file lists match across Unicode normal forms but not across order or length', async () => {
  const { sameFilePaths } = await import('../preload/sameFilePaths.ts')
  const composed = '/tmp/données ü.md'
  const decomposed = composed.normalize('NFD')
  assert.notEqual(composed, decomposed)
  assert.ok(sameFilePaths(['/tmp/a', composed], ['/tmp/a', decomposed]))
  assert.ok(!sameFilePaths(['/tmp/a', composed], [decomposed, '/tmp/a']))
  assert.ok(!sameFilePaths(['/tmp/a'], ['/tmp/a', composed]))
})
