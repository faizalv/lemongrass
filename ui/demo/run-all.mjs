// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { run as firstFiveMinutes } from './scenarios/first-five-minutes.mjs'
import { run as workingWithBiblio } from './scenarios/working-with-biblio.mjs'
import { run as vaultSetup } from './scenarios/vault-setup.mjs'
import { run as dbManualChannel } from './scenarios/db-manual-channel.mjs'
import { run as dbAskChannel } from './scenarios/db-ask-channel.mjs'
import { run as resterSetupAndChannels } from './scenarios/rester-setup-and-channels.mjs'
import { run as resterClient } from './scenarios/rester-client.mjs'
import { run as attentionSignals } from './scenarios/attention-signals.mjs'
import { run as dangerGuard } from './scenarios/danger-guard.mjs'
import { run as workgroups } from './scenarios/workgroups.mjs'
import { run as gitConflictModel } from './scenarios/git-conflict-model.mjs'
import { run as gitConflictManual } from './scenarios/git-conflict-manual.mjs'
import { run as siblingProjects } from './scenarios/sibling-projects.mjs'
import { run as dailyTools } from './scenarios/daily-tools.mjs'
import { run as overview } from './scenarios/overview.mjs'

const SCENARIOS = [
  ['first-five-minutes', firstFiveMinutes],
  ['working-with-biblio', workingWithBiblio],
  ['vault-setup', vaultSetup],
  ['db-manual-channel', dbManualChannel],
  ['db-ask-channel', dbAskChannel],
  ['rester-setup-and-channels', resterSetupAndChannels],
  ['rester-client', resterClient],
  ['attention-signals', attentionSignals],
  ['danger-guard', dangerGuard],
  ['workgroups', workgroups],
  ['git-conflict-model', gitConflictModel],
  ['git-conflict-manual', gitConflictManual],
  ['sibling-projects', siblingProjects],
  ['daily-tools', dailyTools],
  ['overview', overview]
]

const requested = new Set(process.argv.slice(2))
const selected = requested.size > 0 ? SCENARIOS.filter(([name]) => requested.has(name)) : SCENARIOS

if (selected.length === 0) {
  console.error(`Unknown scenario(s): ${[...requested].join(', ')}`)
  console.error(`Available: ${SCENARIOS.map(([name]) => name).join(', ')}`)
  process.exit(1)
}

const summary = []
let failed = false

for (const [name, fn] of selected) {
  const start = Date.now()
  process.stdout.write(`[demo] running ${name}... `)
  try {
    const res = await fn()
    const elapsedSec = ((Date.now() - start) / 1000).toFixed(1)
    const errCount = (res.consoleErrors?.length || 0) + (res.pageErrors?.length || 0)
    const sizeInfo = res.mp4Bytes ? `${Math.round(res.mp4Bytes / 1024)} KB mp4` : 'screenshot'
    console.log(`done in ${elapsedSec}s (${sizeInfo}, ${errCount} errors)`)
    summary.push({ name, elapsedSec, errCount, mp4Bytes: res.mp4Bytes || 0 })
    if (errCount > 0) failed = true
  } catch (err) {
    console.log('FAILED')
    console.error(`[demo] ${name} error:`, err)
    summary.push({ name, error: String(err) })
    failed = true
  }
}

console.log('\nSummary:')
console.log(JSON.stringify(summary, null, 2))
if (failed) process.exit(1)
