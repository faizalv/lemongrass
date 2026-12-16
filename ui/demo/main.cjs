// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

const { app, BrowserWindow, protocol } = require('electron')
const fs = require('node:fs')
const os = require('node:os')
const path = require('node:path')

protocol.registerSchemesAsPrivileged([
  { scheme: 'biblio-image', privileges: { standard: true, secure: true, supportFetchAPI: true } },
  {
    scheme: 'biblio-media',
    privileges: { standard: true, secure: true, supportFetchAPI: true, stream: true }
  },
  {
    scheme: 'project-file',
    privileges: { standard: true, secure: true, supportFetchAPI: true, stream: true }
  }
])

function buildSyntheticEvidenceSvg(fileLabel) {
  const safeLabel = String(fileLabel || 'evidence/retry-verify.png').replace(/[<>&"]/g, '')
  return `<svg xmlns="http://www.w3.org/2000/svg" width="1120" height="680" viewBox="0 0 1120 680">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%" stop-color="#14161c"/>
      <stop offset="100%" stop-color="#1b1e28"/>
    </linearGradient>
    <linearGradient id="amber" x1="0" y1="0" x2="1" y2="0">
      <stop offset="0%" stop-color="#f5a524"/>
      <stop offset="100%" stop-color="#fbbf24"/>
    </linearGradient>
  </defs>
  <rect width="1120" height="680" rx="18" fill="url(#bg)"/>
  <rect x="24" y="24" width="1072" height="632" rx="14" fill="#181b23" stroke="#2c3140" stroke-width="1.5"/>
  <rect x="24" y="24" width="1072" height="54" rx="14" fill="#202431"/>
  <rect x="24" y="64" width="1072" height="14" fill="#202431"/>
  <circle cx="54" cy="51" r="6" fill="#ef4444"/>
  <circle cx="76" cy="51" r="6" fill="#f5a524"/>
  <circle cx="98" cy="51" r="6" fill="#22c55e"/>
  <text x="128" y="56" fill="#e5e7eb" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="16" font-weight="600">acme-billing · Restart Replay Verification</text>
  <rect x="874" y="37" width="196" height="28" rx="14" fill="#143324" stroke="#22c55e" stroke-width="1"/>
  <text x="972" y="56" text-anchor="middle" fill="#4ade80" font-family="ui-sans-serif, system-ui, sans-serif" font-size="13" font-weight="700">ALL CHECKS PASSED</text>

  <text x="58" y="128" fill="#9ca3af" font-family="ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="600">VERIFICATION EVIDENCE</text>
  <text x="58" y="160" fill="#f9fafb" font-family="ui-sans-serif, system-ui, sans-serif" font-size="28" font-weight="700">Invoice retry deduplication across worker restarts</text>
  <text x="58" y="190" fill="#9ca3af" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="14">artifact: ${safeLabel} · constraint: ux_retry_jobs_invoice_attempt</text>

  <rect x="58" y="220" width="318" height="116" rx="12" fill="#1f2430" stroke="#2d3345" stroke-width="1"/>
  <text x="80" y="254" fill="#9ca3af" font-family="ui-sans-serif, system-ui, sans-serif" font-size="13" font-weight="600">REPLAYED WEBHOOKS</text>
  <text x="80" y="298" fill="#f9fafb" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="34" font-weight="700">3x -> 1 job</text>
  <text x="80" y="322" fill="#4ade80" font-family="ui-sans-serif, system-ui, sans-serif" font-size="13">Idempotent after restart replay</text>

  <rect x="400" y="220" width="318" height="116" rx="12" fill="#1f2430" stroke="#2d3345" stroke-width="1"/>
  <text x="422" y="254" fill="#9ca3af" font-family="ui-sans-serif, system-ui, sans-serif" font-size="13" font-weight="600">DUPLICATE RETRY JOBS</text>
  <text x="422" y="298" fill="#4ade80" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="34" font-weight="700">0 dupes</text>
  <text x="422" y="322" fill="#9ca3af" font-family="ui-sans-serif, system-ui, sans-serif" font-size="13">Conflict returns nil no-op</text>

  <rect x="742" y="220" width="318" height="116" rx="12" fill="#1f2430" stroke="#2d3345" stroke-width="1"/>
  <text x="764" y="254" fill="#9ca3af" font-family="ui-sans-serif, system-ui, sans-serif" font-size="13" font-weight="600">TEST &amp; BUILD SUITE</text>
  <text x="764" y="298" fill="#fbbf24" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="34" font-weight="700">12 / 12</text>
  <text x="764" y="322" fill="#9ca3af" font-family="ui-sans-serif, system-ui, sans-serif" font-size="13">go test + go build -a ./... (0.41s)</text>

  <rect x="58" y="362" width="1002" height="256" rx="12" fill="#12141a" stroke="#2a2f3d" stroke-width="1"/>
  <rect x="58" y="362" width="1002" height="36" rx="12" fill="#1c202b"/>
  <rect x="58" y="386" width="1002" height="12" fill="#1c202b"/>
  <text x="80" y="385" fill="#d1d5db" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="13" font-weight="600">Verification transcript</text>

  <text x="80" y="428" fill="#fbbf24" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="15">$ go test -v ./internal/billing/...</text>
  <text x="80" y="458" fill="#4ade80" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="14">--- PASS: TestScheduleRetryIdempotentOnRestart (0.01s)</text>
  <text x="80" y="484" fill="#4ade80" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="14">--- PASS: TestWorkerRestartReplaysSinglePendingJob (0.02s)</text>
  <text x="80" y="510" fill="#4ade80" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="14">PASS  ok  acme-billing/internal/billing  0.412s</text>
  <text x="80" y="548" fill="#fbbf24" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="15">$ go build -a ./...</text>
  <text x="80" y="578" fill="#e5e7eb" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="14">build clean · replay harness: 3 webhook deliveries -> 1 pending job (0 duplicates)</text>
  <rect x="80" y="596" width="958" height="4" rx="2" fill="url(#amber)" opacity="0.85"/>
</svg>`
}

// Keep Electron's profile completely isolated from the developer's real ~/.config/lemongrass.
const tmpProfile = fs.mkdtempSync(path.join(os.tmpdir(), 'lg-demo-profile-'))
app.setPath('userData', tmpProfile)

app.commandLine.appendSwitch('force-device-scale-factor', process.env.DEMO_DPR || '2')

const width = Number(process.env.DEMO_WIDTH || 1440)
const height = Number(process.env.DEMO_HEIGHT || 900)
const zoomFactor = Number(process.env.DEMO_ZOOM || 0.75)

function createWindow() {
  const win = new BrowserWindow({
    width,
    height,
    minWidth: width,
    minHeight: height,
    maxWidth: width,
    maxHeight: height,
    resizable: false,
    frame: false,
    show: process.env.DEMO_HIDDEN !== '1',
    backgroundColor: '#111216',
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
      zoomFactor
    }
  })

  const rendererHtml = path.resolve(__dirname, '../out/renderer/index.html')
  win.loadFile(rendererHtml)
}

app.whenReady().then(() => {
  protocol.handle('biblio-image', (request) => {
    const params = new URL(request.url).searchParams
    const rel = params.get('f') || 'staging-verify.png'
    const svg = buildSyntheticEvidenceSvg(rel)
    return new Response(svg, {
      status: 200,
      headers: { 'content-type': 'image/svg+xml; charset=utf-8' }
    })
  })
  createWindow()
})

app.on('window-all-closed', () => {
  try {
    fs.rmSync(tmpProfile, { recursive: true, force: true })
  } catch {
    // Ignore temp cleanup errors on exit.
  }
  app.quit()
})
