// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

const { contextBridge, webFrame } = require('electron')
const fs = require('node:fs')

const fixturePath = process.env.DEMO_FIXTURE_FILE
const fixture = fixturePath ? JSON.parse(fs.readFileSync(fixturePath, 'utf8')) : {}
const encoder = new TextEncoder()

function makeEmitter() {
  const listeners = new Set()
  return {
    on(cb) {
      listeners.add(cb)
      return () => listeners.delete(cb)
    },
    emit(payload) {
      for (const cb of [...listeners]) {
        try {
          cb(payload)
        } catch (err) {
          console.error('[demo-preload] listener error:', err)
        }
      }
    }
  }
}

const state = {
  uiState: {
    theme: 'dark',
    terminalTheme: 'dark',
    terminalFontSize: 13,
    sidebarView: 'biblio',
    sidebarPane: 'files',
    sidebarPanel: 'none',
    sidebarFoldHeight: 540,
    windowControls: 'right',
    startup: 'lastProject',
    vaultAutoLockMinutes: 30,
    zoomFactor: Number(process.env.DEMO_ZOOM || 0.75),
    ...(fixture.uiState || {})
  },
  projects: structuredClone(fixture.projects || []),
  addProjectQueue: structuredClone(fixture.addProjectQueue || []),
  workingProjects: structuredClone(fixture.workingProjects || {}),
  layouts: structuredClone(fixture.layouts || {}),
  biblioTrees: structuredClone(fixture.biblioTrees || {}),
  biblioFiles: structuredClone(fixture.biblioFiles || {}),
  projectEntries: structuredClone(fixture.projectEntries || {}),
  projectFiles: structuredClone(fixture.projectFiles || {}),
  gitStatus: structuredClone(fixture.gitStatus || {}),
  gitDiffs: structuredClone(fixture.gitDiffs || {}),
  gitBranches: structuredClone(fixture.gitBranches || {}),
  gitConflicts: structuredClone(fixture.gitConflicts || {}),
  conflictStatus: structuredClone(fixture.conflictStatus || {}),
  connections: structuredClone(fixture.connections || {}),
  connectionStrings: structuredClone(fixture.connectionStrings || {}),
  connectionSSHHosts: structuredClone(fixture.connectionSSHHosts || {}),
  resters: structuredClone(fixture.resters || []),
  resterSummaries: structuredClone(fixture.resterSummaries || []),
  resterRecords: structuredClone(fixture.resterRecords || {}),
  httpChannels: structuredClone(fixture.httpChannels || []),
  resterRequests: structuredClone(fixture.resterRequests || []),
  resterResponses: structuredClone(fixture.resterResponses || {}),
  resterRuns: structuredClone(fixture.resterRuns || {}),
  biblioMedia: structuredClone(fixture.biblioMedia || {}),
  sshHosts: structuredClone(fixture.sshHosts || []),
  sshKeys: structuredClone(fixture.sshKeys || []),
  sshHome: structuredClone(fixture.sshHome || {}),
  sshFiles: structuredClone(fixture.sshFiles || {}),
  sshFileContents: structuredClone(fixture.sshFileContents || {}),
  mailbox: structuredClone(fixture.mailbox || null),
  accounts: structuredClone(fixture.accounts || []),
  workgroupPending: structuredClone(fixture.workgroupPending || []),
  workgroups: structuredClone(fixture.workgroups || {}),
  workgroupThreads: structuredClone(fixture.workgroupThreads || {}),
  commandOutputs: structuredClone(fixture.commandOutputs || {}),
  policyCatalog: structuredClone(fixture.policyCatalog || []),
  policies: structuredClone(
    fixture.policies || {
      global: { rules: {}, binaries: [], paths: [], exclude_binaries: [], exclude_paths: [] },
      projects: {}
    }
  ),
  asks: new Map((fixture.asks || []).map((a) => [a.id, structuredClone(a)])),
  notices: structuredClone(fixture.notices || []),
  tabStates: structuredClone(fixture.tabStates || {}),
  tabOwners: structuredClone(fixture.tabOwners || {}),
  tabTitles: structuredClone(fixture.tabTitles || {}),
  usageContexts: structuredClone(fixture.usageContexts || null),
  ptysByTabId: new Map(),
  ptySizes: new Map(),
  channels: structuredClone(fixture.channels || []),
  unhandled: [],
  nextPty: 1,
  nextNotice: 1,
  nextAttach: 1,
  nextGroup: 1,
  dbShortIdIdx: 0,
  httpShortIdIdx: 0
}

const DB_SHORT_IDS = ['ch_8k2p', 'ch_9m4t', 'ch_3v7q', 'ch_5d2n']
const HTTP_SHORT_IDS = ['ch_4m9x', 'ch_7r3q', 'ch_2w8k', 'ch_6p1v']
const IMAGE_EXT_RE = /\.(png|jpe?g|gif|webp|svg)$/i

function slugifyTitle(title) {
  const s = String(title || '')
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
  return s || 'note'
}

function syncResterSummary(name, rester) {
  const summary = {
    Name: name,
    Environments: (rester.Environments || []).map((e) => ({
      Name: e.Name,
      BaseURL: e.BaseURL || '',
      Origin: e.Origin || ''
    }))
  }
  const idx = state.resterSummaries.findIndex((r) => (r.Name || r.name) === name)
  if (idx !== -1) state.resterSummaries[idx] = summary
  else state.resterSummaries.push(summary)
  if (!state.resters.includes(name)) state.resters.push(name)
}

const ev = {
  ptyData: makeEmitter(),
  ptyExit: makeEmitter(),
  askCount: makeEmitter(),
  askChanged: makeEmitter(),
  askOpen: makeEmitter(),
  askTermData: makeEmitter(),
  askTermEnd: makeEmitter(),
  noticesChanged: makeEmitter(),
  biblioChanged: makeEmitter(),
  projectFilesChanged: makeEmitter(),
  tabStateChanged: makeEmitter(),
  tabOpen: makeEmitter(),
  nudgeHeld: makeEmitter(),
  workgroupPending: makeEmitter(),
  workgroupSpawn: makeEmitter(),
  workgroupThinker: makeEmitter(),
  workgroupOpenApprovals: makeEmitter(),
  updateState: makeEmitter(),
  depsState: makeEmitter(),
  usageContexts: makeEmitter(),
  mailboxChanged: makeEmitter(),
  mailboxOpen: makeEmitter(),
  mailboxSync: makeEmitter(),
  conflictSubmitted: makeEmitter(),
  webWatch: makeEmitter(),
  webState: makeEmitter(),
  devicePacket: makeEmitter(),
  deviceEnd: makeEmitter(),
  deviceTabActivity: makeEmitter(),
  sshRunData: makeEmitter(),
  sshRunExit: makeEmitter(),
  fullScreen: makeEmitter(),
  maximized: makeEmitter(),
  closing: makeEmitter()
}

function computeAskCount() {
  let waiting = 0
  let blocking = 0
  let newestId = ''
  let newestMs = -1
  for (const ask of state.asks.values()) {
    if (ask.state !== 'waiting') continue
    waiting++
    if (ask.blocking) blocking++
    const ms = new Date(ask.created_at).getTime()
    if (ms >= newestMs) {
      newestMs = ms
      newestId = ask.id
    }
  }
  return { waiting, blocking, newestId }
}

function notifyAsksChanged() {
  ev.askCount.emit(computeAskCount())
  ev.askChanged.emit()
}

function kindForEvent(eventName) {
  if (eventName === 'ask-answered' || eventName === 'approval-answered') return 'history'
  if (
    eventName === 'update-available' ||
    eventName === 'dep-problem' ||
    eventName === 'vault-locked' ||
    eventName === 'git-failed'
  ) {
    return 'app'
  }
  return 'agent'
}

const activeCommandStreams = new Map()

const rawApi = {
  ask: {
    count: async () => computeAskCount(),
    list: async () => [...state.asks.values()],
    get: async (_pass, id) => {
      const found = state.asks.get(id)
      if (!found) throw new Error(`ask: ${id} not found`)
      return structuredClone(found)
    },
    execute: async (_pass, id) => {
      const ask = state.asks.get(id)
      if (!ask) throw new Error(`ask: ${id} not found`)
      const chunks = state.commandOutputs[id]
      const startedAt = new Date().toISOString()
      if (chunks && chunks.length > 0) {
        ask.state = 'running'
        ask.result = {
          exit_code: 0,
          output_tail: '',
          timed_out: false,
          stopped: false,
          started_at: startedAt
        }
        notifyAsksChanged()
        const stream = { attachId: null, replay: '' }
        activeCommandStreams.set(id, stream)
        let idx = 0
        const pushNext = () => {
          if (idx < chunks.length) {
            const text = chunks[idx++]
            stream.replay += text
            if (stream.attachId !== null) {
              ev.askTermData.emit({ attachId: stream.attachId, data: encoder.encode(text) })
            }
            setTimeout(pushNext, 340)
          } else {
            ask.state = 'answered'
            ask.result = {
              exit_code: 0,
              output_tail: stream.replay.replace(/\x1b\[[0-9;]*m/g, '').trim(),
              timed_out: false,
              stopped: false,
              started_at: startedAt,
              ended_at: new Date().toISOString()
            }
            if (stream.attachId !== null) {
              ev.askTermEnd.emit({ attachId: stream.attachId, reason: 'ended' })
            }
            activeCommandStreams.delete(id)
            notifyAsksChanged()
          }
        }
        setTimeout(pushNext, 420)
        return structuredClone(ask)
      }
      ask.state = 'answered'
      ask.result = {
        exit_code: 0,
        output_tail: 'ok',
        timed_out: false,
        stopped: false,
        started_at: startedAt,
        ended_at: new Date().toISOString()
      }
      notifyAsksChanged()
      return structuredClone(ask)
    },
    stop: async () => undefined,
    decline: async (_pass, id, note) => {
      const ask = state.asks.get(id)
      if (ask) {
        ask.state = 'declined'
        ask.note = note
        notifyAsksChanged()
      }
    },
    termAttach: async (_pass, id) => {
      const attachId = state.nextAttach++
      const stream = activeCommandStreams.get(id)
      let replay = new Uint8Array()
      if (stream) {
        stream.attachId = attachId
        replay = encoder.encode(stream.replay)
      }
      return { attachId, replay }
    },
    termInput: () => undefined,
    termResize: () => undefined,
    termDetach: () => undefined,
    onTermData: ev.askTermData.on,
    onTermEnd: ev.askTermEnd.on,
    onCount: ev.askCount.on,
    onChanged: ev.askChanged.on,
    onOpen: ev.askOpen.on
  },
  workgroup: {
    onSpawn: ev.workgroupSpawn.on,
    reportSpawn: () => undefined,
    onThinkerStarted: ev.workgroupThinker.on,
    pending: async () => structuredClone(state.workgroupPending),
    decide: async (requestId, approved, _reason, accounts) => {
      const idx = state.workgroupPending.findIndex((p) => p.requestId === requestId)
      if (idx === -1) return false
      const [req] = state.workgroupPending.splice(idx, 1)
      ev.workgroupPending.emit(structuredClone(state.workgroupPending))
      if (approved) {
        const groupId = state.nextGroup++
        const threadId = `wg-thread-${groupId}`
        const spawnMembers = req.members.map((m, i) => ({
          tabId: `a1b20${groupId}0${i + 1}-0000-4000-8000-00000000000${i + 1}`,
          label: m.label,
          vendor: m.vendor,
          model: m.model,
          prompt: m.prompt,
          account: accounts && accounts[i] ? accounts[i] : ''
        }))
        const groupInfo = {
          id: groupId,
          name: req.groupName,
          threadId,
          leaderTabId: req.leaderTabId,
          members: [
            { tabId: req.leaderTabId, role: 'leader', label: req.leaderLabel, vendor: 'claude' },
            ...spawnMembers.map((m) => ({
              tabId: m.tabId,
              role: 'thinker',
              label: m.label,
              vendor: m.vendor
            }))
          ]
        }
        state.workgroups[req.projectPath] = state.workgroups[req.projectPath] || []
        state.workgroups[req.projectPath].push(groupInfo)
        if (!state.workgroupThreads[threadId]) {
          state.workgroupThreads[threadId] = {
            id: threadId,
            title: req.groupName,
            groupId,
            kind: 'workgroup',
            scope: '',
            assignee: '',
            closed: false,
            messages: [
              {
                id: 1,
                tabId: req.leaderTabId,
                label: req.leaderLabel,
                body: `Workgroup ${req.groupName} opened. Each thinker: inspect your assigned area and post your plan here before editing.`,
                createdAt: new Date().toISOString(),
                author: 'tab',
                kind: 'message',
                anchor: null,
                files: [],
                replyTo: null,
                data: null
              }
            ],
            more: false
          }
        }
        ev.workgroupSpawn.emit({
          requestId,
          projectPath: req.projectPath,
          leaderTabId: req.leaderTabId,
          accountsChosen: Boolean(accounts && accounts.length > 0),
          members: spawnMembers
        })
      }
      return true
    },
    onPendingChange: ev.workgroupPending.on,
    onOpenApprovals: ev.workgroupOpenApprovals.on,
    list: async (projectPath) => structuredClone(state.workgroups[projectPath] || []),
    thread: async (_projectPath, threadId) => {
      const thread = state.workgroupThreads[threadId]
      if (!thread) return { ok: false, error: 'thread not found' }
      return { ok: true, thread: structuredClone(thread) }
    },
    disband: async (projectPath, groupId) => {
      if (state.workgroups[projectPath]) {
        state.workgroups[projectPath] = state.workgroups[projectPath].filter((g) => g.id !== groupId)
      }
      return { ok: true }
    },
    join: async () => ({ ok: true })
  },
  accounts: {
    list: async () => structuredClone(state.accounts),
    add: async () => ({ ok: false, error: 'demo mode' }),
    remove: async () => ({ ok: false, error: 'demo mode' })
  },
  behavior: {
    state: async () => ({ enabled: false }),
    setEnabled: async () => ({ enabled: false }),
    clear: async () => ({ enabled: false }),
    summary: async () => null
  },
  usage: {
    get: async () => null,
    statusLine: async () => null,
    setStatusLine: async () => null,
    contexts: async () => structuredClone(state.usageContexts),
    onContexts: ev.usageContexts.on
  },
  notifications: {
    list: async () => structuredClone(state.notices),
    add: async (input) => {
      const id = input.key || `notice-${state.nextNotice++}`
      const existingIdx = input.key ? state.notices.findIndex((n) => n.key === input.key) : -1
      if (existingIdx !== -1 && input.once) return
      const item = {
        ...input,
        id,
        kind: kindForEvent(input.event),
        createdAt: Date.now(),
        read: Boolean(input.read)
      }
      if (existingIdx !== -1) state.notices.splice(existingIdx, 1)
      state.notices.unshift(item)
      ev.noticesChanged.emit(structuredClone(state.notices))
    },
    markRead: async (ids) => {
      for (const n of state.notices) {
        if (!ids || ids.includes(n.id)) n.read = true
      }
      ev.noticesChanged.emit(structuredClone(state.notices))
    },
    clear: async (ids) => {
      state.notices = ids ? state.notices.filter((n) => !ids.includes(n.id)) : []
      ev.noticesChanged.emit(structuredClone(state.notices))
    },
    onChanged: ev.noticesChanged.on
  },
  update: {
    state: async () => ({
      phase: 'idle',
      current: '0.7.9',
      latest: '0.7.9',
      available: false,
      checkedAt: Date.now(),
      downloaded: false,
      progress: null,
      message: null
    }),
    check: async () => ({
      phase: 'idle',
      current: '0.7.9',
      latest: '0.7.9',
      available: false,
      checkedAt: Date.now(),
      downloaded: false,
      progress: null,
      message: null
    }),
    install: async () => undefined,
    restart: async () => undefined,
    onState: ev.updateState.on
  },
  deps: {
    state: async () => ({
      phase: 'ready',
      report: {
        os: { family: 'linux', id: 'fedora', version: '42' },
        deps: [
          { name: 'claude', label: 'Claude Code', required: false, agent: true, features: [], floor: '', path: '/usr/local/bin/claude', version: '2.1.0', origin: { kind: 'manual' }, status: 'ok', offer: null, message: '' },
          { name: 'codex', label: 'Codex', required: false, agent: true, features: [], floor: '', path: '/usr/local/bin/codex', version: '0.28.0', origin: { kind: 'manual' }, status: 'ok', offer: null, message: '' },
          { name: 'agy', label: 'Antigravity', required: false, agent: true, features: [], floor: '', path: '/usr/local/bin/agy', version: '1.5.31', origin: { kind: 'manual' }, status: 'ok', offer: null, message: '' }
        ]
      },
      message: null,
      installing: null,
      outcomes: {},
      unsupported: null,
      setupDue: false,
      offPath: {}
    }),
    check: async () => rawApi.deps.state(),
    install: async () => undefined,
    setupDone: async () => undefined,
    onState: ev.depsState.on
  },
  credits: {
    list: async () => ({ entries: [], missing: false }),
    openChromiumLicenses: async () => ''
  },
  links: {
    openExternal: async () => undefined
  },
  pty: {
    spawn: async (opts) => {
      const id = `pty-${state.nextPty++}`
      const key =
        (opts && opts.tabId) ||
        (opts && opts.command === 'ssh' && Array.isArray(opts.args) && opts.args.length > 0
          ? `ssh:${opts.args[opts.args.length - 1]}`
          : id)
      state.ptysByTabId.set(key, id)
      state.ptySizes.set(id, {
        cols: Math.max(40, Number((opts && opts.cols) || 120)),
        rows: Math.max(12, Number((opts && opts.rows) || 36))
      })
      const savedTitle = opts && opts.tabId ? state.tabTitles[opts.tabId] : null
      if (savedTitle) {
        setTimeout(() => {
          ev.ptyData.emit({ id, data: `\x1b]0;${savedTitle}\x07` })
        }, 30)
      }
      return { id }
    },
    write: () => undefined,
    resize: (id, cols, rows) => {
      if (id && Number.isFinite(cols) && Number.isFinite(rows)) {
        state.ptySizes.set(id, {
          cols: Math.max(40, Math.floor(cols)),
          rows: Math.max(12, Math.floor(rows))
        })
      }
    },
    kill: () => undefined,
    gracefulClose: () => undefined,
    onData: ev.ptyData.on,
    onExit: ev.ptyExit.on
  },
  projects: {
    list: async () => structuredClone(state.projects),
    add: async () => {
      const next = state.addProjectQueue.shift()
      if (!next) return null
      state.projects.push(next)
      return structuredClone(next)
    },
    setHues: async (hues) => {
      for (const p of state.projects) {
        if (hues[p.id]) p.hue = hues[p.id]
      }
      return structuredClone(state.projects)
    },
    setTrust: async (id, trusted) => {
      const p = state.projects.find((item) => item.id === id)
      if (!p) return null
      p.trusted = trusted
      return structuredClone(p)
    },
    home: async () => '/workspace',
    liveShells: async () => ({}),
    delete: async () => ({ ok: true }),
    link: async (anchorId, siblingId) => {
      const sibling = state.projects.find((p) => p.id === siblingId)
      if (!sibling) return { ok: false, error: 'project not found' }
      sibling.anchor = anchorId
      return { ok: true, projects: structuredClone(state.projects), resetTabs: [] }
    },
    unlink: async (siblingId) => {
      const sibling = state.projects.find((p) => p.id === siblingId)
      if (!sibling) return { ok: false, error: 'project not found' }
      delete sibling.anchor
      return { ok: true, projects: structuredClone(state.projects), resetTabs: [] }
    },
    dissolve: async (anchorId) => {
      for (const p of state.projects) {
        if (p.anchor === anchorId) delete p.anchor
      }
      return { ok: true, projects: structuredClone(state.projects), resetTabs: [] }
    },
    focus: async () => undefined,
    working: async (tabIds) => {
      const out = {}
      for (const id of tabIds || []) {
        if (state.workingProjects[id]) out[id] = state.workingProjects[id]
      }
      return out
    },
    owners: async (projectId) => structuredClone(state.tabOwners[projectId] || {})
  },
  tabSessions: {
    list: async () => ({}),
    clear: async () => undefined,
    title: async (_projectPath, tabId, title) => {
      state.tabTitles[tabId] = title
    },
    forget: async () => undefined,
    states: async (projectPath) => structuredClone(state.tabStates[projectPath] || {}),
    owners: async (projectPath) => structuredClone(state.tabOwners[projectPath] || {}),
    closeTask: async () => '',
    wrapUp: async () => '',
    wrapUpActive: async () => false,
    onNudgeHeld: ev.nudgeHeld.on,
    taskPopup: async () => undefined,
    onOpenTab: ev.tabOpen.on,
    onStateChanged: ev.tabStateChanged.on
  },
  workspaceLayouts: {
    load: async (projectId) => structuredClone(state.layouts[projectId] || null),
    save: (projectId, layout) => {
      state.layouts[projectId] = structuredClone(layout)
    }
  },
  uiState: {
    initialTheme: (fixture.uiState && fixture.uiState.theme) || 'dark',
    load: async () => structuredClone(state.uiState),
    save: (patch) => {
      Object.assign(state.uiState, patch)
    },
    zoomPresets: async () => [0.75, 1, 1.25, 1.5]
  },
  biblio: {
    init: async (projectPath) => {
      if (!state.biblioTrees[projectPath]) {
        state.biblioTrees[projectPath] = {
          toc: { name: 'toc.md', path: 'books/toc.md', type: 'file' },
          children: [
            { name: 'books', path: 'books', type: 'dir', children: [] },
            { name: 'toolbox', path: 'toolbox', type: 'dir', children: [] },
            {
              name: 'handover',
              path: 'handover',
              type: 'dir',
              children: [{ name: 'whiteboard.md', path: 'handover/whiteboard.md', type: 'file' }]
            },
            {
              name: 'laws',
              path: 'laws',
              type: 'dir',
              children: [{ name: 'summary.md', path: 'laws/summary.md', type: 'file' }]
            },
            { name: 'scratchpad', path: 'scratchpad', type: 'dir', children: [] }
          ]
        }
      }
      state.biblioFiles[projectPath] = {
        'books/toc.md': '',
        'handover/whiteboard.md': '',
        'laws/summary.md': '',
        ...(state.biblioFiles[projectPath] || {})
      }
      ev.biblioChanged.emit(projectPath)
      return true
    },
    tree: async (projectPath) => structuredClone(state.biblioTrees[projectPath] || null),
    read: async (projectPath, rel) => {
      const files = state.biblioFiles[projectPath] || {}
      return rel in files ? files[rel] : null
    },
    readFile: async (projectPath, rel) => {
      const media = state.biblioMedia[projectPath] || {}
      if (IMAGE_EXT_RE.test(rel) && (rel in media || rel in (state.biblioFiles[projectPath] || {}))) {
        return { kind: 'image', modifiedMs: Date.now() }
      }
      const files = state.biblioFiles[projectPath] || {}
      return rel in files ? { kind: 'text', text: files[rel] } : null
    },
    listMedia: async (projectPath, relDir) => {
      const prefix = relDir ? `${relDir.replace(/\/+$/, '')}/` : ''
      const all = {
        ...(state.biblioFiles[projectPath] || {}),
        ...(state.biblioMedia[projectPath] || {})
      }
      const items = []
      for (const rel of Object.keys(all)) {
        if (!IMAGE_EXT_RE.test(rel)) continue
        if (prefix && !rel.startsWith(prefix)) continue
        const rest = prefix ? rel.slice(prefix.length) : rel
        if (rest.includes('/')) continue
        items.push({ name: rest, path: rel, kind: 'image', modifiedMs: Date.now() })
      }
      return items
    },
    write: async (projectPath, rel, content) => {
      state.biblioFiles[projectPath] = state.biblioFiles[projectPath] || {}
      state.biblioFiles[projectPath][rel] = content
      return true
    },
    createScratchpad: async (projectPath, title, content) => {
      const slug = slugifyTitle(title)
      const noteRel = `scratchpad/${slug}/notes.md`
      const actRel = `scratchpad/${slug}/activities.md`
      state.biblioFiles[projectPath] = state.biblioFiles[projectPath] || {}
      state.biblioFiles[projectPath][noteRel] = content || `# ${title}\n`
      state.biblioFiles[projectPath][actRel] = `# activities\n\n- 2026-12-15: Created scratchpad \`${slug}\`.\n`
      const tree = state.biblioTrees[projectPath]
      if (tree && Array.isArray(tree.children)) {
        let sp = tree.children.find((c) => c.type === 'dir' && c.name === 'scratchpad')
        if (!sp) {
          sp = { name: 'scratchpad', path: 'scratchpad', type: 'dir', children: [] }
          tree.children.unshift(sp)
        }
        sp.children = sp.children || []
        sp.children.unshift({
          name: slug,
          path: `scratchpad/${slug}`,
          type: 'dir',
          children: [
            { name: 'notes.md', path: noteRel, type: 'file' },
            { name: 'activities.md', path: actRel, type: 'file' }
          ]
        })
      }
      ev.biblioChanged.emit(projectPath)
      return noteRel
    },
    createScratchpadFile: async (projectPath, folderPath, title, content) => {
      const slug = slugifyTitle(title)
      const rel = `${folderPath}/${slug}.md`
      state.biblioFiles[projectPath] = state.biblioFiles[projectPath] || {}
      state.biblioFiles[projectPath][rel] = content || ''
      ev.biblioChanged.emit(projectPath)
      return rel
    },
    saveScratchpadImage: async () => ({ error: 'failed' }),
    readImageFile: async () => ({ error: 'failed' }),
    archiveScratchpad: async () => true,
    move: async () => ({ ok: false, error: 'failed', done: [] }),
    copy: async () => ({ ok: false, error: 'failed', done: [] }),
    trash: async () => ({ ok: false, error: 'failed', done: [] }),
    onChanged: ev.biblioChanged.on
  },
  projectFiles: {
    list: async (projectPath, dir) => {
      const byDir = state.projectEntries[projectPath] || {}
      return { entries: structuredClone(byDir[dir || ''] || []) }
    },
    unwatch: () => undefined,
    search: async (projectPath, query) => {
      const needle = (query || '').trim().toLowerCase()
      const paths = []
      const projFiles = state.projectFiles[projectPath] || {}
      for (const rel of Object.keys(projFiles)) {
        if (!needle || rel.toLowerCase().includes(needle)) {
          paths.push({ path: rel, type: 'file' })
        }
      }
      const bFiles = state.biblioFiles[projectPath] || {}
      for (const rel of Object.keys(bFiles)) {
        const full = `biblio/${rel}`
        if (!needle || full.toLowerCase().includes(needle)) {
          paths.push({ path: full, type: 'file', ignored: true })
        }
      }
      return { paths, truncated: false }
    },
    grep: async (projectPath, query) => {
      const needle = (query || '').trim().toLowerCase()
      if (needle.length < 2) return { hits: [], truncated: false }
      const hits = []
      const scan = (files, prefix) => {
        for (const [rel, content] of Object.entries(files)) {
          const lines = String(content).split('\n')
          lines.forEach((line, idx) => {
            const pos = line.toLowerCase().indexOf(needle)
            if (pos !== -1) {
              const trimmed = line.trim()
              const tPos = trimmed.toLowerCase().indexOf(needle)
              hits.push({
                path: prefix ? `${prefix}${rel}` : rel,
                line: idx + 1,
                text: trimmed,
                ranges: tPos >= 0 ? [[tPos, tPos + needle.length]] : []
              })
            }
          })
        }
      }
      scan(state.projectFiles[projectPath] || {}, '')
      scan(state.biblioFiles[projectPath] || {}, 'biblio/')
      return { hits: hits.slice(0, 40), truncated: false }
    },
    gitPrefix: async () => '',
    existing: async (projectPath, paths) => {
      const pFiles = state.projectFiles[projectPath] || {}
      const bFiles = state.biblioFiles[projectPath] || {}
      return (paths || []).filter((p) => {
        if (p.startsWith('biblio/')) return p.slice(7) in bFiles
        return p in pFiles
      })
    },
    readFile: async (projectPath, rel) => {
      const files = state.projectFiles[projectPath] || {}
      return rel in files ? { kind: 'text', text: files[rel] } : null
    },
    listMedia: async () => [],
    onChanged: ev.projectFilesChanged.on
  },
  git: {
    status: async (projectPath) =>
      structuredClone(
        state.gitStatus[projectPath] || {
          isRepo: true,
          branch: 'main',
          detached: false,
          upstream: 'origin/main',
          ahead: 0,
          behind: 0,
          hasCommits: true,
          pushTarget: 'origin/main',
          operation: null,
          operationRefs: null,
          files: []
        }
      ),
    diff: async (projectPath, filePath) => {
      const diffs = state.gitDiffs[projectPath] || {}
      return structuredClone(diffs[filePath] || { status: 'empty' })
    },
    commit: async (projectPath, _message, paths) => {
      const st = state.gitStatus[projectPath]
      if (st) {
        if (paths && paths.length > 0) {
          const set = new Set(paths)
          st.files = st.files.filter((f) => !set.has(f.path))
        } else {
          st.files = []
        }
        st.ahead = (st.ahead || 0) + 1
      }
      return { ok: true }
    },
    push: async () => ({ ok: true }),
    lastMessage: async () => '',
    branches: async (projectPath) =>
      structuredClone(
        state.gitBranches[projectPath] || {
          current: 'main',
          local: [{ name: 'main', upstream: 'origin/main', ahead: 0, behind: 0 }],
          remote: ['origin/main']
        }
      ),
    stashList: async () => [],
    finish: async (projectPath, action) => {
      const st = state.gitStatus[projectPath]
      if (st && action === 'continue') {
        st.operation = null
        st.operationRefs = null
        st.files = st.files.filter((f) => f.kind !== 'conflicted')
      }
      return { ok: true }
    },
    conflict: async (projectPath, filePath) => {
      const byPath = state.gitConflicts[projectPath] || {}
      return structuredClone(byPath[filePath] || { status: 'notConflicted' })
    },
    conflictApply: async (projectPath, filePath) => {
      const st = state.gitStatus[projectPath]
      if (st) {
        st.files = st.files.map((f) =>
          f.path === filePath ? { ...f, kind: 'modified', group: 'changed', staged: true, conflictBlocks: 0 } : f
        )
      }
      return { ok: true }
    },
    conflictSave: async (projectPath, filePath, content) => {
      const byPath = state.gitConflicts[projectPath]
      if (byPath && byPath[filePath]) {
        byPath[filePath].working = content
      }
      return { ok: true }
    },
    conflictStage: async (projectPath, filePath) => rawApi.git.conflictApply(projectPath, filePath),
    conflictPick: async (projectPath, filePath) => rawApi.git.conflictApply(projectPath, filePath),
    log: async () => ({ commits: [], hasMore: false }),
    logToken: async () => 'demo'
  },
  review: {
    submit: async () => ({ ok: true })
  },
  conflictAgent: {
    status: async (projectPath) => structuredClone(state.conflictStatus[projectPath] || null),
    start: async (projectPath, tabId, settled, asked, messages) => {
      const existing = state.conflictStatus[projectPath]
      const threadId = (existing && existing.threadId) || 'conflict-thread-1'
      state.conflictStatus[projectPath] = { threadId, scope: 'merge', assignee: tabId }
      if (!state.workgroupThreads[threadId]) {
        state.workgroupThreads[threadId] = {
          id: threadId,
          title: 'Merge conflict',
          groupId: 0,
          kind: 'conflict',
          scope: 'merge',
          assignee: tabId,
          closed: false,
          messages: [],
          more: false
        }
      }
      const th = state.workgroupThreads[threadId]
      th.assignee = tabId
      for (const batch of settled || []) {
        th.messages.push({
          id: th.messages.length + 1,
          tabId: '',
          label: 'You',
          body: '',
          createdAt: new Date().toISOString(),
          author: 'human',
          kind: 'verdicts',
          anchor: null,
          files: [],
          replyTo: null,
          data: structuredClone(batch)
        })
      }
      if (asked) {
        th.messages.push({
          id: th.messages.length + 1,
          tabId: '',
          label: 'You',
          body: '',
          createdAt: new Date().toISOString(),
          author: 'human',
          kind: 'verdicts',
          anchor: null,
          files: [],
          replyTo: null,
          data: structuredClone(asked)
        })
      }
      for (const m of messages || []) {
        th.messages.push({
          id: th.messages.length + 1,
          tabId: '',
          label: 'You',
          body: m.body,
          createdAt: new Date().toISOString(),
          author: 'human',
          kind: 'message',
          anchor: m.anchor || null,
          files: [],
          replyTo: m.replyTo || null,
          data: null
        })
      }
      return { ok: true, threadId }
    },
    post: async (projectPath, messages) => {
      const st = state.conflictStatus[projectPath]
      if (st && state.workgroupThreads[st.threadId]) {
        const th = state.workgroupThreads[st.threadId]
        for (const m of messages || []) {
          th.messages.push({
            id: th.messages.length + 1,
            tabId: '',
            label: 'You',
            body: m.body,
            createdAt: new Date().toISOString(),
            author: 'human',
            kind: 'message',
            anchor: m.anchor || null,
            files: [],
            replyTo: m.replyTo || null,
            data: null
          })
        }
      }
      return { ok: true }
    },
    verdicts: async (projectPath, batch) => {
      const st = state.conflictStatus[projectPath]
      if (st && state.workgroupThreads[st.threadId]) {
        const th = state.workgroupThreads[st.threadId]
        th.messages.push({
          id: th.messages.length + 1,
          tabId: '',
          label: 'You',
          body: '',
          createdAt: new Date().toISOString(),
          author: 'human',
          kind: 'verdicts',
          anchor: null,
          files: [],
          replyTo: null,
          data: structuredClone(batch)
        })
      }
      return { ok: true }
    },
    close: async (projectPath) => {
      state.conflictStatus[projectPath] = null
      return { ok: true }
    },
    onSubmitted: ev.conflictSubmitted.on
  },
  device: {
    list: async () => ({ ok: true, devices: [] }),
    activeTabs: async () => [],
    onPacket: ev.devicePacket.on,
    onEnd: ev.deviceEnd.on,
    onTabActivity: ev.deviceTabActivity.on
  },
  resterClient: {
    load: async () => structuredClone(state.resterRequests),
    save: async (reqs) => {
      state.resterRequests = structuredClone(reqs)
    },
    history: async (requestId) => {
      const runs = state.resterRuns[requestId] || []
      return runs.map((r) => ({
        ...r,
        result: r.result
          ? {
              status: r.result.status,
              headers: r.result.headers,
              binary: r.result.binary,
              size: r.result.size,
              truncated: r.result.truncated,
              durationMs: r.result.durationMs,
              url: r.result.url
            }
          : null,
        bytes: r.result ? r.result.size : 0
      }))
    },
    run: async (requestId, runId) => {
      const runs = state.resterRuns[requestId] || []
      return structuredClone(runs.find((r) => r.id === runId) || null)
    },
    recordRun: async (requestId, run) => {
      state.resterRuns[requestId] = state.resterRuns[requestId] || []
      state.resterRuns[requestId].unshift(structuredClone(run))
      return rawApi.resterClient.history(requestId)
    },
    deleteRun: async () => [],
    clearHistory: async () => undefined,
    flush: async () => 1,
    request: async (_pass, call) => {
      const key = `${call.method} ${call.path}`
      const res =
        state.resterResponses[key] ||
        state.resterResponses[call.path] ||
        state.resterResponses.default
      if (res) return structuredClone(res)
      const isPlain = !call.rester
      const url = isPlain ? call.path : `https://staging.api.acme.example${call.path}`
      const body = JSON.stringify({ ok: true, url, user: call.user || null }, null, 2)
      return {
        status: 200,
        headers: { 'Content-Type': ['application/json; charset=utf-8'] },
        body,
        binary: false,
        size: body.length,
        truncated: false,
        durationMs: 42,
        url
      }
    },
    download: async () => ({ kind: 'cancelled' }),
    pickFile: async () => null
  },
  ssh: {
    listKeys: async () => ({ keys: structuredClone(state.sshKeys), agent: true }),
    listHosts: async () => ({
      hosts: structuredClone(state.sshHosts),
      include: 'included',
      configFile: '/home/dev/.ssh/config',
      managedFile: '/home/dev/.ssh/lemongrass_hosts'
    }),
    terminalArgs: async (alias) => ['ssh', alias],
    onRunData: ev.sshRunData.on,
    onRunExit: ev.sshRunExit.on,
    session: {
      request: async (_tabId, alias, req) => {
        if (req.op === 'home') {
          return { ok: true, result: { path: state.sshHome[alias] || '/srv/acme-billing' } }
        }
        if (req.op === 'list') {
          const byPath = state.sshFiles[alias] || {}
          return { ok: true, result: { path: req.path, entries: structuredClone(byPath[req.path] || []) } }
        }
        if (req.op === 'read') {
          const byPath = state.sshFileContents[alias] || {}
          const content = byPath[req.path] ?? ''
          return { ok: true, result: { content, mtime: Date.now(), size: content.length } }
        }
        return { ok: true, result: {} }
      },
      onEvent: () => () => undefined,
      stop: () => undefined,
      setSudo: async () => undefined,
      pathForFile: () => ''
    }
  },
  mailbox: {
    state: async () =>
      structuredClone(
        (state.mailbox && state.mailbox.state) || {
          tunnel: { provider: 'local', authtokenSet: false, domain: '', localPort: 0 },
          localStatus: {
            running: false,
            connecting: false,
            postcodes: [],
            notices: [],
            unreadCount: 0,
            unreadByProject: {}
          },
          linkStatus: {
            configured: false,
            serverUrl: '',
            connected: false,
            connecting: false,
            unreadCount: 0,
            unreadByProject: {},
            servedPostcodes: [],
            notices: []
          },
          localReaders: [],
          linkReaders: [],
          projects: [],
          unreadCount: 0,
          unreadByProject: {},
          hostname: 'dev-workstation'
        }
      ),
    listDrafts: async () => structuredClone((state.mailbox && state.mailbox.drafts) || []),
    listInbox: async () => structuredClone((state.mailbox && state.mailbox.inbox) || []),
    listSent: async () => structuredClone((state.mailbox && state.mailbox.sent) || []),
    contactsList: async () => structuredClone((state.mailbox && state.mailbox.contacts) || []),
    contactPostcodes: async (peer) => ({
      owner: peer,
      postcodes: structuredClone((state.mailbox && state.mailbox.contactPostcodes && state.mailbox.contactPostcodes[peer]) || [])
    }),
    postcodesList: async () => structuredClone((state.mailbox && state.mailbox.postcodes) || []),
    readInboxPart: async (_pid, _mid, part) => ({
      kind: 'text',
      mediaType: 'text/markdown',
      text: (state.mailbox && state.mailbox.parts && state.mailbox.parts[part]) || ''
    }),
    markInboxRead: async (_pid, mailId) => {
      if (state.mailbox && Array.isArray(state.mailbox.inbox)) {
        const letter = state.mailbox.inbox.find((l) => l.mailId === mailId)
        if (letter && letter.unread) {
          letter.unread = false
          if (state.mailbox.state) {
            state.mailbox.state.unreadCount = Math.max(0, (state.mailbox.state.unreadCount || 1) - 1)
            if (state.mailbox.state.linkStatus) {
              state.mailbox.state.linkStatus.unreadCount = state.mailbox.state.unreadCount
            }
          }
          ev.mailboxChanged.emit()
        }
      }
    },
    sendDraft: async (req) => {
      const sentAt = new Date().toISOString()
      const mailId = `mail-${Date.now()}`
      if (state.mailbox && Array.isArray(state.mailbox.drafts)) {
        const idx = state.mailbox.drafts.findIndex((d) => d.draftId === req.draftId)
        if (idx !== -1) {
          const [draft] = state.mailbox.drafts.splice(idx, 1)
          state.mailbox.sent = state.mailbox.sent || []
          state.mailbox.sent.unshift({
            projectId: draft.projectId,
            mailId,
            transport: req.transport || 'link',
            fromPostcode: 'acme-billing',
            toType: req.toType || 'contact',
            toId: req.toAccount || req.grantId || 'peer',
            toLabel: req.toLabel || draft.to || 'teammate',
            toPostcode: req.toPostcode || 'acme-billing',
            sentAt,
            title: draft.title,
            type: draft.type || 'handover',
            intent: draft.intent,
            parts: draft.parts,
            deliveredAt: sentAt,
            replies: []
          })
        }
      }
      ev.mailboxChanged.emit()
      return { mailId, sentAt }
    },
    objectsList: async () => [],
    syncStatus: async (projectId) => ({
      projectId,
      attached: false,
      localBase: 0,
      ahead: false,
      conflicts: [],
      skippedFiles: []
    }),
    syncCheck: async () => ({ ahead: false, localBase: 0, serverLatest: 0 }),
    onChanged: ev.mailboxChanged.on,
    onOpen: ev.mailboxOpen.on,
    onSyncProgress: ev.mailboxSync.on
  },
  web: {
    openTabs: async () => [],
    onWatch: ev.webWatch.on,
    onState: ev.webState.on
  },
  vault: {
    list: async () => structuredClone(state.channels),
    create: async (_pass, name, dbName, scope, ttlSeconds, askId) => {
      const shortId = DB_SHORT_IDS[state.dbShortIdIdx++ % DB_SHORT_IDS.length]
      const channel = {
        ID: `chan-${Date.now()}-${state.channels.length + 1}`,
        Name: name,
        DBName: dbName,
        Scope: scope,
        ExpiresAt: new Date(Date.now() + ttlSeconds * 1000).toISOString(),
        Active: true
      }
      state.channels.unshift(channel)
      if (askId && state.asks.has(askId)) {
        const ask = state.asks.get(askId)
        ask.state = 'answered'
        ask.short_id = shortId
        ask.granted = { tables: scope.Tables, operations: scope.Operations }
        notifyAsksChanged()
      }
      return { channel: structuredClone(channel), shortId }
    },
    activate: async (_pass, id, ttlSeconds) => {
      const ch = state.channels.find((c) => c.ID === id)
      const shortId = DB_SHORT_IDS[state.dbShortIdIdx++ % DB_SHORT_IDS.length]
      if (ch) {
        ch.Active = true
        ch.ExpiresAt = new Date(Date.now() + ttlSeconds * 1000).toISOString()
      }
      return { channel: structuredClone(ch), shortId }
    },
    revoke: async (id) => {
      state.channels = state.channels.filter((c) => c.ID !== id)
    },
    listConnections: async () => Object.keys(state.connections),
    putCredential: async (_pass, name, connectionString) => {
      if (!state.connections[name]) {
        state.connections[name] = ['invoices', 'retry_jobs', 'customers', 'payments']
      }
      state.connectionStrings[name] = connectionString
      const m = String(connectionString || '').match(/[?&](?:lgrass_ssh|ssh_host)=([^&]+)/)
      if (m) state.connectionSSHHosts[name] = decodeURIComponent(m[1])
      else delete state.connectionSSHHosts[name]
    },
    getConnection: async (_pass, name) =>
      state.connectionStrings[name] || 'postgres://readonly:demo@10.42.8.20:5432/billing',
    updateConnection: async (_pass, name, connectionString) => {
      state.connectionStrings[name] = connectionString
      const m = String(connectionString || '').match(/[?&](?:lgrass_ssh|ssh_host)=([^&]+)/)
      if (m) state.connectionSSHHosts[name] = decodeURIComponent(m[1])
      else delete state.connectionSSHHosts[name]
    },
    deleteConnection: async (name) => {
      delete state.connections[name]
      delete state.connectionStrings[name]
      delete state.connectionSSHHosts[name]
    },
    testConnection: async () => null,
    testSavedConnection: async () => null,
    connectionSSHHosts: async () => structuredClone(state.connectionSSHHosts),
    listSSHHosts: async () => state.sshHosts.map((h) => h.alias),
    resolveSSHHost: async (alias) => {
      const found = state.sshHosts.find((h) => h.alias === alias)
      return {
        hostname: (found && found.hostname) || '10.42.8.5',
        user: (found && found.user) || 'deploy',
        port: (found && found.port) || '22',
        proxyJump: ''
      }
    },
    listTables: async (_pass, name) => structuredClone(state.connections[name] || []),
    hasPassphrase: async () => true,
    verifyPassphrase: async () => undefined,
    setPassphrase: async () => undefined,
    resetVault: async () => undefined,
    migratePolicy: async () => undefined,
    listResters: async () => structuredClone(state.resters),
    listResterSummaries: async () => structuredClone(state.resterSummaries),
    putRester: async (_pass, name, rester) => {
      state.resterRecords[name] = structuredClone(rester)
      syncResterSummary(name, rester)
    },
    updateRester: async (_pass, name, rester) => {
      state.resterRecords[name] = structuredClone(rester)
      syncResterSummary(name, rester)
    },
    deleteRester: async (name) => {
      delete state.resterRecords[name]
      state.resters = state.resters.filter((r) => r !== name)
      state.resterSummaries = state.resterSummaries.filter((r) => (r.Name || r.name) !== name)
    },
    testResterLogin: async () => ({
      error: '',
      status: 200,
      body: JSON.stringify({ access_token: 'eyJhbGciOiJIUzI1NiJ9.demo.sig', expires_in: 3600 }, null, 2)
    }),
    getRester: async (_pass, name) => {
      if (state.resterRecords[name]) return structuredClone(state.resterRecords[name])
      const summary = state.resterSummaries.find((r) => (r.Name || r.name) === name)
      const envs = (
        summary?.Environments || [
          { Name: 'staging', BaseURL: 'https://staging.api.acme.example', Origin: '' }
        ]
      ).map((e) => ({
        Name: e.Name,
        BaseURL: e.BaseURL,
        Origin: e.Origin || '',
        Headers: null
      }))
      const envNames = envs.map((e) => e.Name)
      return {
        API: {
          LoginEndpoint: '/v1/auth/login',
          TokenPath: 'access_token',
          TTLOrigin: '',
          FixedTTLSeconds: 3600,
          TokenPlacement: { Location: 'header', Name: 'Authorization', Prefix: 'Bearer ' },
          Headers: null
        },
        Web: null,
        App: null,
        Environments: envs,
        Users: [
          {
            Name: 'qa-admin',
            Fields: { email: 'qa-admin@acme.example', password: '••••••••' },
            FieldTypes: { email: 'string', password: 'string' },
            Token: '',
            Tags: ['admin'],
            Environments: envNames,
            Overrides: null
          },
          {
            Name: 'support-ro',
            Fields: { email: 'support-ro@acme.example', password: '••••••••' },
            FieldTypes: { email: 'string', password: 'string' },
            Token: '',
            Tags: ['read-only'],
            Environments: envNames,
            Overrides: null
          }
        ]
      }
    },
    listHTTPChannels: async () => structuredClone(state.httpChannels),
    createHTTPChannel: async (_pass, name, rester, environment, type, scope, webScope, ttlSeconds, askId) => {
      const shortId = HTTP_SHORT_IDS[state.httpShortIdIdx++ % HTTP_SHORT_IDS.length]
      const channel = {
        ID: `hchan-${Date.now()}-${state.httpChannels.length + 1}`,
        Name: name,
        Rester: rester,
        Environment: environment,
        Type: type || 'api',
        Scope: structuredClone(scope || { Methods: [], Exclusions: [] }),
        WebScope: webScope ? structuredClone(webScope) : null,
        ExpiresAt: new Date(Date.now() + ttlSeconds * 1000).toISOString(),
        Active: true
      }
      state.httpChannels.unshift(channel)
      if (askId && state.asks.has(askId)) {
        const ask = state.asks.get(askId)
        ask.state = 'answered'
        ask.short_id = shortId
        notifyAsksChanged()
      }
      return { channel: structuredClone(channel), shortId }
    },
    activateHTTPChannel: async (_pass, id, ttlSeconds) => {
      const ch = state.httpChannels.find((c) => c.ID === id)
      const shortId = HTTP_SHORT_IDS[state.httpShortIdIdx++ % HTTP_SHORT_IDS.length]
      if (ch) {
        ch.Active = true
        ch.ExpiresAt = new Date(Date.now() + ttlSeconds * 1000).toISOString()
      }
      return { channel: structuredClone(ch), shortId }
    },
    revokeHTTPChannel: async (id) => {
      state.httpChannels = state.httpChannels.filter((c) => c.ID !== id)
    },
    policyCatalog: async () => structuredClone(state.policyCatalog),
    listPolicies: async () => structuredClone(state.policies),
    putPolicy: async (_pass, projectId, policy) => {
      if (projectId) state.policies.projects[projectId] = structuredClone(policy)
      else state.policies.global = structuredClone(policy)
    }
  },
  windowControls: {
    minimize: () => undefined,
    toggleMaximize: () => undefined,
    close: () => window.close(),
    isMaximized: async () => false,
    isFullScreen: async () => false,
    setHeaderHeight: () => undefined,
    onFullScreenChange: ev.fullScreen.on,
    onMaximizedChange: ev.maximized.on,
    onClosing: ev.closing.on
  }
}

// contextBridge copies own enumerable properties, so expose plain objects directly.
contextBridge.exposeInMainWorld('electron', {
  process: {
    platform: process.env.DEMO_PLATFORM || 'linux'
  },
  webFrame: {
    setZoomFactor: (factor) => webFrame.setZoomFactor(factor)
  }
})

contextBridge.exposeInMainWorld('api', rawApi)

contextBridge.exposeInMainWorld('__demo', {
  pushPty(tabId, data) {
    const ptyId = state.ptysByTabId.get(tabId)
    if (!ptyId) return false
    ev.ptyData.emit({ id: ptyId, data })
    return true
  },
  hasPty(tabId) {
    return state.ptysByTabId.has(tabId)
  },
  listPtys() {
    return [...state.ptysByTabId.keys()]
  },
  getPtySize(tabId) {
    const ptyId = state.ptysByTabId.get(tabId)
    if (!ptyId) return { cols: 120, rows: 36 }
    return structuredClone(state.ptySizes.get(ptyId) || { cols: 120, rows: 36 })
  },
  setTabState(projectPath, tabId, hookState) {
    state.tabStates[projectPath] = state.tabStates[projectPath] || {}
    state.tabStates[projectPath][tabId] = {
      busy: hookState === 'working',
      reason: hookState === 'working' ? 'running' : null,
      state: hookState || 'idle'
    }
    ev.tabStateChanged.emit({
      tabId,
      state: hookState || 'idle'
    })
  },
  pushAsk(ask) {
    state.asks.set(ask.id, structuredClone(ask))
    notifyAsksChanged()
  },
  clearAsks() {
    state.asks.clear()
    notifyAsksChanged()
  },
  openAsk(id) {
    ev.askOpen.emit(id)
  },
  pushNotice(input) {
    return rawApi.notifications.add(input)
  },
  pushWorkgroupPending(pending) {
    state.workgroupPending.push(structuredClone(pending))
    ev.workgroupPending.emit(structuredClone(state.workgroupPending))
  },
  openWorkgroupApprovals() {
    ev.workgroupOpenApprovals.emit()
  },
  pushWorkgroupMessage(threadId, msg) {
    const th = state.workgroupThreads[threadId]
    if (!th) return false
    th.messages.push({
      id: th.messages.length + 1,
      tabId: msg.tabId || '',
      label: msg.label || 'Agent',
      body: msg.body || '',
      createdAt: new Date().toISOString(),
      author: msg.author || 'tab',
      kind: msg.kind || 'message',
      anchor: msg.anchor || null,
      files: msg.files || [],
      replyTo: msg.replyTo || null,
      data: msg.data || null
    })
    return true
  },
  updateBiblioFile(projectPath, rel, content) {
    state.biblioFiles[projectPath] = state.biblioFiles[projectPath] || {}
    state.biblioFiles[projectPath][rel] = content
    ev.biblioChanged.emit(projectPath)
  },
  setBiblioTree(projectPath, tree, extraFiles, extraMedia) {
    state.biblioTrees[projectPath] = structuredClone(tree)
    if (extraFiles) {
      state.biblioFiles[projectPath] = {
        ...(state.biblioFiles[projectPath] || {}),
        ...structuredClone(extraFiles)
      }
    }
    if (extraMedia) {
      state.biblioMedia[projectPath] = {
        ...(state.biblioMedia[projectPath] || {}),
        ...structuredClone(extraMedia)
      }
    }
    ev.biblioChanged.emit(projectPath)
  },
  updateGitConflict(projectPath, filePath, patch) {
    state.gitConflicts[projectPath] = state.gitConflicts[projectPath] || {}
    if (state.gitConflicts[projectPath][filePath]) {
      Object.assign(state.gitConflicts[projectPath][filePath], structuredClone(patch))
    }
  },
  disbandWorkgroup(projectPath, groupId) {
    if (state.workgroups[projectPath]) {
      state.workgroups[projectPath] = state.workgroups[projectPath].filter((g) => g.id !== groupId)
    }
  },
  setTabTitle(tabId, title) {
    state.tabTitles[tabId] = title
    const ptyId = state.ptysByTabId.get(tabId)
    if (ptyId) ev.ptyData.emit({ id: ptyId, data: `\x1b]0;${title}\x07` })
  },
  setWorkingProject(tabId, projectId) {
    if (projectId) state.workingProjects[tabId] = projectId
    else delete state.workingProjects[tabId]
  },
  setGitStatus(projectPath, nextStatus) {
    state.gitStatus[projectPath] = structuredClone(nextStatus)
  },
  emitConflictSubmitted(projectPath, tabId, files) {
    ev.conflictSubmitted.emit({ projectPath, tabId, files })
  },
  getState() {
    return {
      asks: [...state.asks.values()],
      channels: structuredClone(state.channels),
      notices: structuredClone(state.notices),
      projects: structuredClone(state.projects),
      workgroups: structuredClone(state.workgroups),
      unhandled: [...state.unhandled]
    }
  }
})
