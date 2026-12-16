// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Reusable ANSI TUI emulator for demo scenarios matching the real Claude Code,
// Antigravity CLI, and OpenAI Codex terminal screens inside xterm.js.

const RESET = '\x1b[0m'
const BOLD = '\x1b[1m'
const INV = '\x1b[7m'

const fg = (r, g, b) => `\x1b[38;2;${r};${g};${b}m`
const bg = (r, g, b) => `\x1b[48;2;${r};${g};${b}m`

const C = {
  white: fg(240, 242, 246),
  text: fg(222, 225, 232),
  soft: fg(174, 178, 188),
  muted: fg(134, 138, 148),
  dim: fg(96, 100, 110),
  rule: fg(62, 65, 74),
  coral: fg(217, 119, 87),
  amber: fg(245, 165, 36),
  green: fg(86, 211, 136),
  mint: fg(134, 239, 172),
  red: fg(248, 113, 113),
  cyan: fg(125, 211, 252),
  blue: fg(78, 148, 248),
  violet: fg(167, 139, 250),
  userBg: bg(35, 37, 44),
  codexBarBg: bg(34, 36, 42)
}

const ANSI_RE = /\x1b\[[0-9;?]*[a-zA-Z]/g

function stripAnsi(str) {
  return String(str).replace(ANSI_RE, '')
}

function visLen(str) {
  return [...stripAnsi(str)].length
}

function truncateVis(str, maxCols) {
  if (visLen(str) <= maxCols) return str
  // Truncate safely on plain text if no ANSI or drop trailing chars preserving reset.
  let out = ''
  let count = 0
  let i = 0
  while (i < str.length) {
    if (str[i] === '\x1b') {
      const m = str.slice(i).match(/^\x1b\[[0-9;?]*[a-zA-Z]/)
      if (m) {
        out += m[0]
        i += m[0].length
        continue
      }
    }
    const cp = str.codePointAt(i)
    const ch = String.fromCodePoint(cp)
    if (count + 1 > maxCols) break
    out += ch
    count++
    i += ch.length
  }
  return out + RESET
}

function wrapPlain(text, width) {
  const safeW = Math.max(12, width)
  const out = []
  for (const rawLine of String(text).split('\n')) {
    if (rawLine.length === 0) {
      out.push('')
      continue
    }
    const words = rawLine.split(' ')
    let cur = ''
    for (const word of words) {
      if (!cur) {
        if ([...word].length <= safeW) {
          cur = word
        } else {
          // Hard break long token (such as a file path)
          const chars = [...word]
          for (let j = 0; j < chars.length; j += safeW) {
            const slice = chars.slice(j, j + safeW).join('')
            if (j + safeW < chars.length) out.push(slice)
            else cur = slice
          }
        }
      } else if ([...cur].length + 1 + [...word].length <= safeW) {
        cur += ' ' + word
      } else {
        out.push(cur)
        if ([...word].length <= safeW) {
          cur = word
        } else {
          const chars = [...word]
          cur = ''
          for (let j = 0; j < chars.length; j += safeW) {
            const slice = chars.slice(j, j + safeW).join('')
            if (j + safeW < chars.length) out.push(slice)
            else cur = slice
          }
        }
      }
    }
    out.push(cur)
  }
  return out
}

function styleInlineMarkdown(line, baseColor = C.text) {
  // Style `code` spans in cyan and **bold** spans in bold white.
  let out = baseColor
  let i = 0
  while (i < line.length) {
    if (line[i] === '`') {
      const end = line.indexOf('`', i + 1)
      if (end !== -1) {
        out += `${C.cyan}${line.slice(i + 1, end)}${RESET}${baseColor}`
        i = end + 1
        continue
      }
    }
    if (line[i] === '*' && line[i + 1] === '*') {
      const end = line.indexOf('**', i + 2)
      if (end !== -1) {
        out += `${BOLD}${C.white}${line.slice(i + 2, end)}${RESET}${baseColor}`
        i = end + 2
        continue
      }
    }
    out += line[i]
    i++
  }
  return out + RESET
}

function padBand(styled, cols, bgSeq) {
  const clipped = truncateVis(styled, cols)
  const pad = Math.max(0, cols - visLen(clipped))
  return `${bgSeq}${clipped}${bgSeq}${' '.repeat(pad)}${RESET}`
}

function renderClaudeHeader(opts) {
  const version = opts.version || 'v2.1.347'
  const model = opts.model || 'Opus 4.6 with high effort · Claude Team'
  const cwd = opts.cwd || '/workspace/acme-billing'
  return [
    '',
    `  ${C.coral} ▐▛███▜▌ ${RESET}  ${BOLD}${C.white}Claude Code${RESET} ${C.muted}${version}${RESET}`,
    `  ${C.coral}▝▜█████▛▘${RESET}  ${C.muted}${model}${RESET}`,
    `  ${C.coral}  ▘▘ ▝▝  ${RESET}  ${C.muted}${cwd}${RESET}`,
    ''
  ]
}

function renderAntigravityHeader(opts) {
  const version = opts.version || '1.5.31'
  const email = opts.email || 'dev@acme.example'
  const model = opts.model || 'Gemini 4 Neon (High)'
  const cwd = opts.cwd || '/workspace/acme-billing'
  const y = fg(250, 204, 21)
  const o = fg(249, 115, 22)
  const r = fg(239, 68, 68)
  const p = fg(168, 85, 247)
  const b = fg(59, 130, 246)
  const c = fg(56, 189, 248)
  return [
    '',
    `     ${y}▄██▄${RESET}        ${BOLD}${C.blue}Antigravity CLI ${version}${RESET}`,
    `    ${o}██████${RESET}       ${C.muted}${email}${RESET}`,
    `   ${r}███${RESET}  ${r}███${RESET}      ${C.muted}${model}${RESET}`,
    `  ${p}██████████${RESET}     ${C.muted}${cwd}${RESET}`,
    `  ${b}███${RESET}    ${b}███${RESET}`,
    ` ${c}██▀${RESET}      ${c}▀██${RESET}`,
    ''
  ]
}

function renderCodexHeader(opts) {
  const version = opts.version || 'v0.177.4'
  const cwd = opts.cwd || '/workspace/acme-billing'
  const perms = opts.permissions || 'YOLO mode'
  return [
    '',
    ` ${BOLD}${C.blue}>_${RESET} ${BOLD}${C.white}OpenAI Codex${RESET} ${C.muted}(${version})${RESET}`,
    `    ${C.muted}${cwd}${RESET}`,
    ` ${C.muted}permissions:${RESET} ${C.violet}${perms}${RESET}`,
    ''
  ]
}

const CODEX_WATERMARK = [
  '        ⢀⣠⣴⣶⣶⣶⣤⣄⡀        ',
  '     ⢀⣴⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⣦⡀     ',
  '    ⣼⣿⣿⡿⠛⠉    ⠉⠛⢿⣿⣿⣧    ',
  '   ⣾⣿⣿⠏   ⣠⣴⣶⣤⡀   ⠹⣿⣿⣷   ',
  '   ⣿⣿⣿   ⢰⣿⡿⠛⢿⣿⡆   ⣿⣿⣿   ',
  '   ⣿⣿⣿   ⠸⣿⣷⣤⣾⣿⠇   ⣿⣿⣿   ',
  '   ⠹⣿⣿⣷⡀   ⠙⠿⠿⠋   ⢀⣾⣿⣿⠏   ',
  '    ⢻⣿⣿⣷⣄⡀    ⢀⣠⣾⣿⣿⡟    ',
  '     ⠈⠻⣿⣿⣿⣿⣿⣿⣿⣿⣿⣿⠟⠁     ',
  '        ⠈⠙⠻⠿⠿⠿⠟⠋⠁        '
]

const SPINNER_FRAMES = ['·', '✢', '✳', '✶', '✻', '✽']

function renderEntryLines(entry, cols, vendor) {
  const lines = []
  if (entry.kind === 'user') {
    const promptMark = vendor === 'codex' ? '›' : vendor === 'antigravity' ? '>' : '❯'
    const wrapped = wrapPlain(entry.text, cols - 5)
    wrapped.forEach((wline, idx) => {
      const prefix =
        idx === 0 ? ` ${C.soft}${promptMark}${RESET}${C.userBg} ` : `   `
      lines.push(padBand(`${prefix}${C.white}${wline}`, cols, C.userBg))
    })
    lines.push('')
    return lines
  }

  if (entry.kind === 'tool') {
    const bulletColor =
      entry.status === 'running'
        ? C.amber
        : entry.status === 'error'
          ? C.red
          : C.green
    const argPreview = entry.arg ? `(${entry.arg})` : ''
    const headerMax = Math.max(20, cols - 4)
    const toolLabel = `${entry.name}${argPreview}`
    const clippedArg =
      toolLabel.length > headerMax
        ? `${entry.name}(${entry.arg.slice(0, Math.max(8, headerMax - entry.name.length - 4))}…)`
        : toolLabel
    const namePart = clippedArg.slice(0, entry.name.length)
    const restPart = clippedArg.slice(entry.name.length)
    lines.push(
      ` ${bulletColor}●${RESET} ${BOLD}${C.white}${namePart}${RESET}${C.soft}${restPart}${RESET}`
    )
    const resultLines = entry.output || []
    resultLines.forEach((raw, idx) => {
      const text = typeof raw === 'string' ? raw : raw.text
      const tone = typeof raw === 'string' ? 'muted' : raw.tone || 'muted'
      const color =
        tone === 'green'
          ? C.green
          : tone === 'red'
            ? C.red
            : tone === 'amber'
              ? C.amber
              : tone === 'cyan'
                ? C.cyan
                : tone === 'text'
                  ? C.text
                  : C.muted
      const wrapped = wrapPlain(text, cols - 8)
      wrapped.forEach((wline, wi) => {
        const leader =
          idx === 0 && wi === 0 ? `   ${C.dim}⎿${RESET}  ` : '      '
        lines.push(`${leader}${color}${wline}${RESET}`)
      })
    })
    lines.push('')
    return lines
  }

  if (entry.kind === 'assistant') {
    const paragraphs = String(entry.text).split('\n')
    let firstLine = true
    for (const para of paragraphs) {
      if (para === '') {
        lines.push('')
        continue
      }
      const wrapped = wrapPlain(para, cols - 5)
      for (const wline of wrapped) {
        const prefix = firstLine ? ` ${C.white}●${RESET} ` : '   '
        firstLine = false
        lines.push(`${prefix}${styleInlineMarkdown(wline, C.text)}`)
      }
    }
    lines.push('')
    return lines
  }

  return lines
}

function buildFrame({ vendor, cols, rows, opts, entries, inputText, workingLabel, spinnerIdx }) {
  const safeCols = Math.max(44, cols)
  const safeRows = Math.max(14, rows)
  const screen = new Array(safeRows).fill('')

  const headerLines =
    vendor === 'antigravity'
      ? renderAntigravityHeader(opts)
      : vendor === 'codex'
        ? renderCodexHeader(opts)
        : renderClaudeHeader(opts)

  const convLines = []
  for (const entry of entries) {
    convLines.push(...renderEntryLines(entry, safeCols, vendor))
  }

  const workingLine = workingLabel
    ? ` ${C.coral}${SPINNER_FRAMES[spinnerIdx % SPINNER_FRAMES.length]}${RESET} ${C.coral}${workingLabel}${RESET} ${C.dim}(esc to interrupt)${RESET}`
    : null

  let cursorRow = null
  let cursorCol = null

  if (vendor === 'antigravity' && entries.length === 0 && !workingLabel) {
    // Antigravity idle screen places header + top-anchored divider input bar right beneath it.
    let r = 0
    for (const line of headerLines) {
      if (r < safeRows) screen[r++] = truncateVis(line, safeCols)
    }
    const rule = `${C.rule}${'─'.repeat(safeCols)}${RESET}`
    if (r < safeRows) screen[r++] = rule
    if (r < safeRows) {
      const prompt = inputText
        ? ` ${C.blue}>${RESET} ${C.white}${inputText}${RESET}`
        : ` ${C.blue}>${RESET} `
      screen[r] = truncateVis(prompt, safeCols)
      cursorRow = r + 1
      cursorCol = Math.min(safeCols, 4 + [...inputText].length)
      r++
    }
    if (r < safeRows) screen[r++] = rule
  } else if (vendor === 'codex') {
    const dockRows = 5
    const bodyLimit = Math.max(4, safeRows - dockRows)

    if (entries.length === 0 && !workingLabel) {
      for (let i = 0; i < headerLines.length && i < bodyLimit; i++) {
        screen[i] = truncateVis(headerLines[i], safeCols)
      }
      // Subtle centered OpenAI rosette watermark on idle screen.
      const startRow = Math.max(
        headerLines.length + 1,
        Math.floor((bodyLimit - CODEX_WATERMARK.length) / 2)
      )
      for (let i = 0; i < CODEX_WATERMARK.length; i++) {
        const rr = startRow + i
        if (rr < bodyLimit) {
          const w = visLen(CODEX_WATERMARK[i])
          const leftPad = Math.max(0, Math.floor((safeCols - w) / 2))
          screen[rr] = `${' '.repeat(leftPad)}${fg(50, 53, 60)}${CODEX_WATERMARK[i]}${RESET}`
        }
      }
    } else {
      const all = [...headerLines, ...convLines]
      if (workingLine) all.push(workingLine)
      const visible = all.length > bodyLimit ? all.slice(all.length - bodyLimit) : all
      for (let i = 0; i < visible.length; i++) {
        screen[i] = truncateVis(visible[i], safeCols)
      }
    }

    const base = safeRows - dockRows
    const cwd = opts.cwd || '/workspace/acme-billing'
    const modelShort = opts.modelShort || 'gpt-5.4 high'
    const inputContent = inputText
      ? ` ${C.soft}›${RESET}${C.codexBarBg} ${C.white}${inputText}${RESET}`
      : ` ${C.soft}›${RESET}${C.codexBarBg} ${C.muted}Ask Codex to do anything${RESET}`
    screen[base] = padBand('', safeCols, C.codexBarBg)
    screen[base + 1] = padBand(inputContent, safeCols, C.codexBarBg)
    screen[base + 2] = padBand('', safeCols, C.codexBarBg)
    screen[base + 3] = truncateVis(
      ` ${C.mint}${modelShort}${RESET} ${C.dim}·${RESET} ${C.mint}${cwd}${RESET}`,
      safeCols
    )
    screen[base + 4] = truncateVis(
      ` ${C.muted}← for agents  ·  ? for shortcuts${RESET}`,
      safeCols
    )
    if (!workingLabel) {
      cursorRow = base + 2
      cursorCol = Math.min(safeCols, 4 + [...inputText].length)
    }
  } else {
    // Claude Code (and active Antigravity conversation) with bottom-anchored prompt dock.
    const dockRows = vendor === 'claude' ? 4 : 3
    const bodyLimit = Math.max(4, safeRows - dockRows)
    const all = [...headerLines, ...convLines]
    if (workingLine) all.push(workingLine)
    const visible = all.length > bodyLimit ? all.slice(all.length - bodyLimit) : all
    for (let i = 0; i < visible.length; i++) {
      screen[i] = truncateVis(visible[i], safeCols)
    }

    const base = safeRows - dockRows
    const rule = `${C.rule}${'─'.repeat(safeCols)}${RESET}`
    if (vendor === 'claude') {
      const effortText = opts.effort || '• high · /effort'
      const padLeft = Math.max(1, safeCols - effortText.length - 2)
      screen[base] = `${' '.repeat(padLeft)}${C.muted}${effortText}${RESET}`
      screen[base + 1] = rule
      const placeholder = opts.placeholder || 'Try "fix typecheck errors"'
      if (inputText) {
        const maxIn = Math.max(12, safeCols - 6)
        const shown =
          [...inputText].length > maxIn
            ? [...inputText].slice([...inputText].length - maxIn).join('')
            : inputText
        screen[base + 2] = truncateVis(` ${C.soft}❯${RESET} ${C.white}${shown}${RESET}`, safeCols)
        if (!workingLabel) {
          cursorRow = base + 3
          cursorCol = Math.min(safeCols, 4 + [...shown].length)
        }
      } else {
        screen[base + 2] = truncateVis(
          ` ${C.soft}❯${RESET} ${C.muted}${placeholder}${RESET}`,
          safeCols
        )
        if (!workingLabel) {
          cursorRow = base + 3
          cursorCol = 4
        }
      }
      screen[base + 3] = rule
    } else {
      screen[base] = rule
      const prompt = inputText
        ? ` ${C.blue}>${RESET} ${C.white}${inputText}${RESET}`
        : ` ${C.blue}>${RESET} `
      screen[base + 1] = truncateVis(prompt, safeCols)
      screen[base + 2] = rule
      if (!workingLabel) {
        cursorRow = base + 2
        cursorCol = Math.min(safeCols, 4 + [...inputText].length)
      }
    }
  }

  // Paint all rows atomically without scrolling or clearing to blank first.
  let payload = '\x1b[?25l\x1b[?7l\x1b[6 q'
  for (let r = 0; r < safeRows; r++) {
    payload += `\x1b[${r + 1};1H${screen[r]}\x1b[K`
  }
  payload += '\x1b[?7h'
  if (cursorRow !== null && cursorCol !== null) {
    payload += `\x1b[${cursorRow};${cursorCol}H\x1b[?25h`
  }
  return payload
}

export function createTui({ page, tabId, vendor = 'claude', cwd = '/workspace/acme-billing', ...opts }) {
  const entries = []
  let inputText = ''
  let workingLabel = null
  let spinnerIdx = 0

  async function render() {
    const size = await page.evaluate((id) => window.__demo.getPtySize(id), tabId)
    const payload = buildFrame({
      vendor,
      cols: size.cols,
      rows: size.rows,
      opts: { cwd, ...opts },
      entries,
      inputText,
      workingLabel,
      spinnerIdx
    })
    await page.evaluate(({ id, data }) => window.__demo.pushPty(id, data), {
      id: tabId,
      data: payload
    })
  }

  async function setBusy(busy) {
    await page.evaluate(
      ({ projectPath, id, hookState }) => window.__demo.setTabState(projectPath, id, hookState),
      { projectPath: cwd, id: tabId, hookState: busy ? 'working' : 'idle' }
    )
  }

  return {
    async boot() {
      await setBusy(false)
      await render()
    },

    async rerender({ clear = false } = {}) {
      if (clear) {
        await page.evaluate(({ id }) => window.__demo.pushPty(id, '\x1b[2J\x1b[3J\x1b[H'), {
          id: tabId
        })
      }
      await render()
    },

    async typeAndSubmit(text, { charMs = 28, pauseBeforeEnterMs = 260 } = {}) {
      inputText = ''
      // Type smoothly in 1-2 char steps so screencast stays crisp and lively.
      const chars = [...String(text)]
      const step = chars.length > 48 ? 2 : 1
      for (let i = 0; i < chars.length; i += step) {
        inputText += chars.slice(i, i + step).join('')
        await render()
        await page.waitForTimeout(charMs)
      }
      await page.waitForTimeout(pauseBeforeEnterMs)
      entries.push({ kind: 'user', text: String(text) })
      inputText = ''
      await setBusy(true)
      await render()
    },

    async think(label = 'Working…', durationMs = 420) {
      workingLabel = label
      const ticks = Math.max(2, Math.round(durationMs / 140))
      for (let i = 0; i < ticks; i++) {
        spinnerIdx++
        await render()
        await page.waitForTimeout(Math.round(durationMs / ticks))
      }
    },

    async startTool(name, arg, { label = null, output = [] } = {}) {
      const entry = { kind: 'tool', name, arg, output, status: 'running' }
      entries.push(entry)
      workingLabel = label || `Running ${name}…`
      spinnerIdx++
      await render()
      return entry
    },

    async finishTool(entry, output = [], { status = 'done' } = {}) {
      entry.output = output
      entry.status = status
      workingLabel = null
      await render()
      return entry
    },

    async toolCall(name, arg, output = [], { runMs = 260, status = 'done' } = {}) {
      const entry = { kind: 'tool', name, arg, output: [], status: 'running' }
      entries.push(entry)
      workingLabel = `Running ${name}…`
      spinnerIdx++
      await render()
      if (runMs > 0) await page.waitForTimeout(runMs)
      entry.output = output
      entry.status = status
      workingLabel = null
      await render()
      return entry
    },

    async reply(text, { pauseAfterMs = 200 } = {}) {
      workingLabel = null
      entries.push({ kind: 'assistant', text })
      await setBusy(false)
      await render()
      if (pauseAfterMs > 0) await page.waitForTimeout(pauseAfterMs)
    }
  }
}
