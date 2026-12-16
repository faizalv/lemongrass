// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { ResterClientCall } from '../../preload/types'
import { parseCurl, shellWords } from './curlRequest.ts'
import { toCurl } from './curlExport.ts'

function call(overrides: Partial<ResterClientCall>): ResterClientCall {
  return {
    rester: 'shop',
    environment: 'staging',
    user: 'alice',
    method: 'GET',
    path: '/orders',
    body: '',
    contentType: '',
    headers: [],
    ...overrides
  }
}

const bearer = {
  headers: [
    { name: 'X-App', value: 'lemon' },
    { name: 'Authorization', value: 'Bearer tok' }
  ],
  query: []
}

test('a GET under a rester carries the rester headers and the live token', () => {
  const command = toCurl(call({}), 'https://api.example.test/orders', bearer)
  assert.equal(
    command,
    `curl \\\n  'https://api.example.test/orders' \\\n  -H 'X-App: lemon' \\\n  -H 'Authorization: Bearer tok'`
  )
  const parsed = parseCurl(command, '', true)
  assert.equal(parsed.method, 'GET')
  assert.deepEqual(parsed.headers, bearer.headers)
})

test('a query credential joins the url and HEAD uses -I', () => {
  const command = toCurl(call({ method: 'HEAD' }), 'https://api.example.test/orders?page=2', {
    headers: [],
    query: [{ name: 'access_token', value: 'a b' }]
  })
  const parsed = parseCurl(command, '', true)
  assert.equal(parsed.method, 'HEAD')
  assert.equal(parsed.url, 'https://api.example.test/orders?page=2&access_token=a+b')
})

test('a JSON body round-trips, quotes survive, and the proxy type replaces a written one', () => {
  const json = `{\n  "note": "it's here"\n}`
  const command = toCurl(
    call({ method: 'PATCH', body: json, headers: [{ name: 'Content-Type', value: 'text/plain' }] }),
    'https://api.example.test/orders/1',
    bearer
  )
  assert.ok(command.includes(`-H 'Content-Type: application/json'`))
  assert.ok(!command.includes('text/plain'))
  const parsed = parseCurl(command, '', true)
  assert.equal(parsed.method, 'PATCH')
  assert.equal(parsed.bodyKind, 'json')
  assert.equal(parsed.json, json)
})

test('a Plain JSON body keeps a written content type', () => {
  const command = toCurl(
    call({
      rester: '',
      user: '',
      method: 'POST',
      body: '{}',
      headers: [{ name: 'Content-Type', value: 'application/vnd.x+json' }]
    }),
    'https://plain.example.test/login',
    null
  )
  assert.ok(command.includes(`-H 'Content-Type: application/vnd.x+json'`))
  assert.ok(!command.includes(`'Content-Type: application/json'`))
})

test('a form body round-trips field by field', () => {
  const command = toCurl(
    call({
      method: 'POST',
      body: 'q=a+%26+b&lang=en',
      contentType: 'application/x-www-form-urlencoded'
    }),
    'https://api.example.test/search',
    bearer
  )
  assert.ok(command.includes(`--data-urlencode 'q=a & b'`))
  const parsed = parseCurl(command, '', true)
  assert.equal(parsed.bodyKind, 'form')
  assert.deepEqual(parsed.form, [
    { name: 'q', value: 'a & b' },
    { name: 'lang', value: 'en' }
  ])
})

test('a multipart body round-trips with each file type named', () => {
  const command = toCurl(
    call({
      method: 'POST',
      headers: [{ name: 'Content-Type', value: 'text/plain' }],
      multipart: [
        { name: 'sheet', kind: 'file', value: '', path: '/data/q1.xlsx', size: 1, contentType: '' },
        { name: 'note', kind: 'text', value: '@not a file', path: '', size: 0, contentType: '' },
        { name: 'raw', kind: 'file', value: '', path: '/data/a;b.bin', size: 1, contentType: 'x/y' }
      ]
    }),
    'https://api.example.test/upload',
    bearer
  )
  assert.ok(!command.includes('text/plain'))
  assert.ok(command.includes(`-F 'raw=@"/data/a;b.bin";type=x/y'`))
  const parsed = parseCurl(command, '', true)
  assert.equal(parsed.bodyKind, 'multipart')
  assert.deepEqual(
    parsed.multipart.map((part) => [
      part.name,
      part.kind,
      part.value || part.path,
      part.contentType
    ]),
    [
      ['note', 'text', '@not a file', ''],
      [
        'sheet',
        'file',
        '/data/q1.xlsx',
        'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
      ],
      ['raw', 'file', '/data/a;b.bin', 'x/y']
    ]
  )
})

test('a file body round-trips with its type from the extension', () => {
  const command = toCurl(
    call({ method: 'PUT', file: { path: "/data/it's.csv", size: 1, contentType: '' } }),
    'https://api.example.test/import',
    bearer
  )
  assert.deepEqual(shellWords(command).slice(-4), [
    '-H',
    'Content-Type: text/csv',
    '--data-binary',
    "@/data/it's.csv"
  ])
  const parsed = parseCurl(command, '', true)
  assert.equal(parsed.method, 'PUT')
  assert.equal(parsed.bodyKind, 'file')
  assert.deepEqual(parsed.file, { path: "/data/it's.csv", size: 0, contentType: 'text/csv' })
})
