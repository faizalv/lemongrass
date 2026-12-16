// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { _electron as electron } from 'playwright-core'
import { execFileSync } from 'node:child_process'
import { createRequire } from 'node:module'
import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const require = createRequire(import.meta.url)

const CURSOR_SCRIPT = () => {
  if (document.getElementById('lg-demo-cursor-style')) return
  const style = document.createElement('style')
  style.id = 'lg-demo-cursor-style'
  style.textContent = `
    #lg-demo-cursor {
      position: fixed;
      top: 0;
      left: 0;
      width: 24px;
      height: 24px;
      z-index: 999999;
      pointer-events: none;
      transform: translate3d(-100px, -100px, 0);
      filter: drop-shadow(0 2px 4px rgba(0, 0, 0, 0.55));
      will-change: transform;
    }
    .lg-demo-ripple {
      position: fixed;
      width: 26px;
      height: 26px;
      margin-left: -13px;
      margin-top: -13px;
      border-radius: 50%;
      border: 2px solid #f5a524;
      background: rgba(245, 165, 36, 0.22);
      z-index: 999998;
      pointer-events: none;
      animation: lg-demo-ripple-out 420ms cubic-bezier(0.22, 1, 0.36, 1) forwards;
    }
    @keyframes lg-demo-ripple-out {
      from { transform: scale(0.45); opacity: 0.95; }
      to { transform: scale(1.9); opacity: 0; }
    }
  `
  document.head.appendChild(style)

  const el = document.createElement('div')
  el.id = 'lg-demo-cursor'
  el.innerHTML = `<svg viewBox="0 0 24 24" width="24" height="24" fill="none">
    <path d="M4.5 2.5L19 12.2L12.1 13.4L8.6 19.8L4.5 2.5Z" fill="#ffffff" stroke="#111216" stroke-width="1.6" stroke-linejoin="round"/>
  </svg>`
  document.body.appendChild(el)

  window.__demoCursor = {
    x: -100,
    y: -100,
    set(x, y) {
      this.x = x
      this.y = y
      el.style.transform = `translate3d(${x - 4}px, ${y - 2}px, 0)`
    },
    ripple(x, y) {
      const ring = document.createElement('div')
      ring.className = 'lg-demo-ripple'
      ring.style.left = `${x}px`
      ring.style.top = `${y}px`
      document.body.appendChild(ring)
      setTimeout(() => ring.remove(), 460)
    }
  }
}

function clamp(val, min, max) {
  return Math.min(max, Math.max(min, val))
}

function smootherstep(u) {
  const t = clamp(u, 0, 1)
  return t * t * t * (t * (t * 6 - 15) + 10)
}

function rectFromFocus(fx, fy, scale) {
  const safeScale = Math.max(1, scale)
  const w = 1 / safeScale
  return {
    w,
    x: clamp(fx - w / 2, 0, 1 - w),
    y: clamp(fy - w / 2, 0, 1 - w)
  }
}

function buildPiecewiseExpr(transitions, key) {
  // Build nested if(lt(it, T), ...) expression over eased transitions.
  let expr = transitions[transitions.length - 1].to[key].toFixed(6)
  for (let i = transitions.length - 1; i >= 0; i--) {
    const tr = transitions[i]
    const v0 = tr.from[key]
    const v1 = tr.to[key]
    const delta = v1 - v0
    const dur = Math.max(0.001, tr.endSec - tr.startSec)
    const segExpr =
      Math.abs(delta) < 1e-6
        ? v0.toFixed(6)
        : `(st(0,(it-${tr.startSec.toFixed(4)})/${dur.toFixed(4)});${v0.toFixed(6)}+(${delta.toFixed(6)})*ld(0)*ld(0)*ld(0)*(ld(0)*(ld(0)*6-15)+10))`
    expr = `if(lt(it,${tr.endSec.toFixed(4)}),${segExpr},${expr})`
    expr = `if(lt(it,${tr.startSec.toFixed(4)}),${v0.toFixed(6)},${expr})`
  }
  return expr
}

function buildCameraTransitions(cameraMoves, frames, frameStartSecs, totalDurationSec) {
  if (cameraMoves.length === 0 || frames.length === 0) return []

  const wallToVideoSec = (wallMs) => {
    if (wallMs <= frames[0].wallMs) return 0
    for (let i = 0; i < frames.length - 1; i++) {
      const a = frames[i].wallMs
      const b = frames[i + 1].wallMs
      if (wallMs <= b) {
        const span = Math.max(1, b - a)
        const frac = clamp((wallMs - a) / span, 0, 1)
        const segDur = frameStartSecs[i + 1] - frameStartSecs[i]
        return frameStartSecs[i] + frac * segDur
      }
    }
    const lastIdx = frames.length - 1
    const extraSec = Math.max(0, (wallMs - frames[lastIdx].wallMs) / 1000)
    return Math.min(totalDurationSec, frameStartSecs[lastIdx] + extraSec)
  }

  const transitions = []
  let cur = { x: 0, y: 0, w: 1 }

  for (const move of cameraMoves) {
    const startSec = wallToVideoSec(move.wallMs)
    const durSec = Math.max(0.05, move.durationMs / 1000)

    // If a new move interrupts an active transition, start from its interpolated pose.
    if (transitions.length > 0) {
      const prev = transitions[transitions.length - 1]
      if (startSec < prev.endSec) {
        const u = clamp((startSec - prev.startSec) / Math.max(0.001, prev.endSec - prev.startSec), 0, 1)
        const e = smootherstep(u)
        cur = {
          x: prev.from.x + (prev.to.x - prev.from.x) * e,
          y: prev.from.y + (prev.to.y - prev.from.y) * e,
          w: prev.from.w + (prev.to.w - prev.from.w) * e
        }
        prev.endSec = Math.max(prev.startSec + 0.001, startSec)
        prev.to = { ...cur }
      }
    }

    const next = { ...move.rect }
    transitions.push({
      startSec,
      endSec: startSec + durSec,
      from: { ...cur },
      to: next
    })
    cur = next
  }

  return transitions
}

export async function runScenario({
  name,
  width = Number(process.env.DEMO_WIDTH || 1440),
  height = Number(process.env.DEMO_HEIGHT || 900),
  dpr = Number(process.env.DEMO_DPR || 2),
  zoom = Number(process.env.DEMO_ZOOM || 0.75),
  fixture,
  outDir,
  run
}) {
  fs.mkdirSync(outDir, { recursive: true })
  const outWidth = Math.round(width * dpr)
  const outHeight = Math.round(height * dpr)
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), `lg-demo-${name}-`))
  const fixtureFile = path.join(tmpDir, 'fixture.json')
  const framesDir = path.join(tmpDir, 'frames')
  fs.mkdirSync(framesDir, { recursive: true })
  fs.writeFileSync(fixtureFile, JSON.stringify(fixture, null, 2))

  const electronBin = require('electron')
  const env = {
    ...process.env,
    DEMO_WIDTH: String(width),
    DEMO_HEIGHT: String(height),
    DEMO_DPR: String(dpr),
    DEMO_ZOOM: String(zoom),
    DEMO_FIXTURE_FILE: fixtureFile
  }
  delete env.ELECTRON_RUN_AS_NODE

  const consoleErrors = []
  const pageErrors = []

  const app = await electron.launch({
    executablePath: electronBin,
    args: ['--no-sandbox', path.join(__dirname, 'main.cjs')],
    env
  })

  try {
    const page = await app.firstWindow()
    await page.waitForLoadState('domcontentloaded')
    page.on('console', (msg) => {
      if (msg.type() === 'error') {
        const text = msg.text()
        if (text.includes('Content Security Policy directive: "font-src')) return
        consoleErrors.push(text)
        console.error('[renderer console.error]', text)
      }
    })
    page.on('pageerror', (err) => {
      pageErrors.push(String(err))
      console.error('[renderer pageerror]', err)
    })

    await page.waitForSelector('.shell', { timeout: 15_000 })
    await page.evaluate(CURSOR_SCRIPT)

    let cursorMouseX = Math.round(width * 0.62)
    let cursorMouseY = Math.round(height * 0.56)
    let cursorCssX = Math.round((width / zoom) * 0.62)
    let cursorCssY = Math.round((height / zoom) * 0.56)
    await page.evaluate(({ x, y }) => window.__demoCursor.set(x, y), {
      x: cursorCssX,
      y: cursorCssY
    })

    const cdp = await page.context().newCDPSession(page)
    const frames = []
    const cameraMoves = []
    let recording = false
    let recordStopMs = 0

    cdp.on('Page.screencastFrame', async ({ data, metadata, sessionId }) => {
      try {
        await cdp.send('Page.screencastFrameAck', { sessionId })
      } catch {
        // Session may already be closing.
      }
      if (!recording) return
      const idx = frames.length
      const file = path.join(framesDir, `frame-${String(idx).padStart(5, '0')}.png`)
      fs.writeFileSync(file, Buffer.from(data, 'base64'))
      const tsMs = metadata && metadata.timestamp ? metadata.timestamp * 1000 : Date.now()
      frames.push({ file, tsMs, wallMs: Date.now() })
    })

    const startRecording = async () => {
      if (recording) return
      recording = true
      await cdp.send('Page.startScreencast', {
        format: 'png',
        everyNthFrame: 1,
        maxWidth: outWidth,
        maxHeight: outHeight
      })
    }

    const stopRecording = async () => {
      if (!recording) return
      recordStopMs = Date.now()
      recording = false
      try {
        await cdp.send('Page.stopScreencast')
      } catch {
        // Ignore if already stopped.
      }
    }

    const moveToTarget = async (target, durationMs = 520) => {
      const steps = Math.max(14, Math.round(durationMs / 16))
      const startMouseX = cursorMouseX
      const startMouseY = cursorMouseY
      const startCssX = cursorCssX
      const startCssY = cursorCssY
      for (let i = 1; i <= steps; i++) {
        const t = i / steps
        const ease = t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2
        const mx = startMouseX + (target.mouseX - startMouseX) * ease
        const my = startMouseY + (target.mouseY - startMouseY) * ease
        const cx = startCssX + (target.cssX - startCssX) * ease
        const cy = startCssY + (target.cssY - startCssY) * ease
        await page.mouse.move(mx, my)
        await page.evaluate(({ x, y }) => window.__demoCursor.set(x, y), { x: cx, y: cy })
        await page.waitForTimeout(Math.round(durationMs / steps))
      }
      cursorMouseX = target.mouseX
      cursorMouseY = target.mouseY
      cursorCssX = target.cssX
      cursorCssY = target.cssY
    }

    const centerOf = async (locator) => {
      await locator.waitFor({ state: 'visible', timeout: 10_000 })
      const box = await locator.boundingBox()
      if (!box) throw new Error('Target element has no bounding box')
      const rect = await locator.evaluate((el) => {
        const r = el.getBoundingClientRect()
        return { x: r.left + r.width / 2, y: r.top + r.height / 2 }
      })
      return {
        mouseX: box.x + box.width / 2,
        mouseY: box.y + box.height / 2,
        cssX: rect.x,
        cssY: rect.y
      }
    }

    const normCenterOf = async (locator) => {
      await locator.waitFor({ state: 'visible', timeout: 10_000 })
      return locator.evaluate((el) => {
        const r = el.getBoundingClientRect()
        const vw = window.innerWidth || document.documentElement.clientWidth
        const vh = window.innerHeight || document.documentElement.clientHeight
        return {
          fx: (r.left + r.width / 2) / vw,
          fy: (r.top + r.height / 2) / vh
        }
      })
    }

    const camera = {
      async focus(locator, { scale = 1.75, durationMs = 550 } = {}) {
        const { fx, fy } = await normCenterOf(locator)
        cameraMoves.push({
          wallMs: Date.now(),
          durationMs,
          rect: rectFromFocus(fx, fy, scale)
        })
      },
      focusPoint(fx, fy, { scale = 1.75, durationMs = 550 } = {}) {
        cameraMoves.push({
          wallMs: Date.now(),
          durationMs,
          rect: rectFromFocus(fx, fy, scale)
        })
      },
      reset({ durationMs = 550 } = {}) {
        cameraMoves.push({
          wallMs: Date.now(),
          durationMs,
          rect: { x: 0, y: 0, w: 1 }
        })
      }
    }

    const helper = {
      page,
      camera,
      wait: (ms) => page.waitForTimeout(ms),
      markStart: startRecording,
      async moveTo(locator, durationMs = 520) {
        const target = await centerOf(locator)
        await moveToTarget(target, durationMs)
      },
      async click(locator, durationMs = 520) {
        const target = await centerOf(locator)
        await moveToTarget(target, durationMs)
        await page.waitForTimeout(140)
        await page.evaluate(({ x, y }) => window.__demoCursor.ripple(x, y), {
          x: target.cssX,
          y: target.cssY
        })
        await page.mouse.click(target.mouseX, target.mouseY)
      },
      async rightClick(locator, durationMs = 520) {
        const target = await centerOf(locator)
        await moveToTarget(target, durationMs)
        await page.waitForTimeout(140)
        await page.evaluate(({ x, y }) => window.__demoCursor.ripple(x, y), {
          x: target.cssX,
          y: target.cssY
        })
        await locator.click({ button: 'right' })
      },
      async typePty(tabId, lines, delayMs = 70) {
        for (const chunk of lines) {
          await page.evaluate(({ id, text }) => window.__demo.pushPty(id, text), {
            id: tabId,
            text: chunk
          })
          if (delayMs > 0) await page.waitForTimeout(delayMs)
        }
      },
      async screenshot(filename) {
        const pngPath = path.join(tmpDir, `${filename}.png`)
        const webpPath = path.join(outDir, `${filename}.webp`)
        // Capture Electron's full framebuffer so zoomed pages do not get Playwright's margin artifact.
        const b64 = await app.evaluate(async ({ BrowserWindow }) => {
          const win = BrowserWindow.getAllWindows()[0]
          const img = await win.webContents.capturePage()
          return img.toPNG().toString('base64')
        })
        fs.writeFileSync(pngPath, Buffer.from(b64, 'base64'))
        execFileSync(
          'ffmpeg',
          [
            '-y',
            '-i',
            pngPath,
            '-vf',
            `scale=${outWidth}:${outHeight}:flags=lanczos`,
            '-c:v',
            'libwebp',
            '-quality',
            '90',
            webpPath
          ],
          { stdio: 'pipe' }
        )
        return webpPath
      }
    }

    await run(helper)
    await stopRecording()

    const demoState = await page.evaluate(() => window.__demo.getState())
    await app.close()

    const mp4Path = path.join(outDir, `${name}.mp4`)
    const posterPath = path.join(outDir, `${name}-poster.webp`)
    let durationSec = 0

    if (frames.length > 0) {
      const concatLines = []
      const frameStartSecs = []
      for (let i = 0; i < frames.length; i++) {
        frameStartSecs.push(durationSec)
        const nextMs = i + 1 < frames.length ? frames[i + 1].wallMs : Math.max(recordStopMs, frames[i].wallMs + 100)
        const durSec = Math.max(0.016, (nextMs - frames[i].wallMs) / 1000)
        durationSec += durSec
        concatLines.push(`file '${frames[i].file}'`)
        concatLines.push(`duration ${durSec.toFixed(4)}`)
      }
      // Repeat last frame per ffmpeg concat demuxer specification.
      concatLines.push(`file '${frames[frames.length - 1].file}'`)

      const concatFile = path.join(tmpDir, 'frames.txt')
      fs.writeFileSync(concatFile, concatLines.join('\n') + '\n')

      const transitions = buildCameraTransitions(cameraMoves, frames, frameStartSecs, durationSec)
      let vfChain = `fps=30,scale=${outWidth}:${outHeight}:flags=lanczos`
      if (transitions.length > 0) {
        const wExpr = buildPiecewiseExpr(transitions, 'w')
        const xExpr = buildPiecewiseExpr(transitions, 'x')
        const yExpr = buildPiecewiseExpr(transitions, 'y')
        vfChain += `,zoompan=z='1/(${wExpr})':x='iw*(${xExpr})':y='ih*(${yExpr})':d=1:fps=30:s=${outWidth}x${outHeight}`
      }
      const filterFile = path.join(tmpDir, 'filter.txt')
      fs.writeFileSync(filterFile, vfChain)

      execFileSync(
        'ffmpeg',
        [
          '-y',
          '-f',
          'concat',
          '-safe',
          '0',
          '-i',
          concatFile,
          '-filter_script:v',
          filterFile,
          '-c:v',
          'libx264',
          '-pix_fmt',
          'yuv420p',
          '-preset',
          'slow',
          '-crf',
          '20',
          '-movflags',
          '+faststart',
          '-an',
          mp4Path
        ],
        { stdio: 'pipe' }
      )
      execFileSync(
        'ffmpeg',
        [
          '-y',
          '-i',
          frames[0].file,
          '-vf',
          `scale=${outWidth}:${outHeight}:flags=lanczos`,
          '-c:v',
          'libwebp',
          '-quality',
          '88',
          posterPath
        ],
        { stdio: 'pipe' }
      )
    }

    return {
      frameCount: frames.length,
      cameraMoves: cameraMoves.length,
      durationSec: Number(durationSec.toFixed(2)),
      dpr,
      zoom,
      outWidth,
      outHeight,
      mp4Path: fs.existsSync(mp4Path) ? mp4Path : null,
      posterPath: fs.existsSync(posterPath) ? posterPath : null,
      mp4Bytes: fs.existsSync(mp4Path) ? fs.statSync(mp4Path).size : 0,
      posterBytes: fs.existsSync(posterPath) ? fs.statSync(posterPath).size : 0,
      consoleErrors,
      pageErrors,
      demoState
    }
  } finally {
    try {
      await app.close()
    } catch {
      // Already closed.
    }
    try {
      fs.rmSync(tmpDir, { recursive: true, force: true })
    } catch {
      // Ignore cleanup errors.
    }
  }
}
