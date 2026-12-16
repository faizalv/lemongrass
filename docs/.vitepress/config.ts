// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { defineConfig, type MarkdownRenderer } from 'vitepress'
import { guides } from './guides'

// Light and dark come from Sankasten's data-theme attribute, not from VitePress's .dark class, so the tokens switch
// with the toggle. This runs in the head before first paint and mirrors VitePress's own appearance script, which reads
// the same storage key and falls back to the configured default, so a light-mode visitor never sees a dark flash.
const themeSync = `(() => {
  const stored = localStorage.getItem('vitepress-theme-appearance') || 'dark'
  const dark = stored === 'dark' || (stored === 'auto' && matchMedia('(prefers-color-scheme: dark)').matches)
  if (!dark) document.documentElement.dataset.theme = 'light'
})()`

// A ```mermaid fence becomes a <Mermaid> component that draws in the browser. The source travels URI-encoded so
// braces and angle brackets in it are never read as Vue template syntax.
function mermaidFences(md: MarkdownRenderer) {
  const fence = md.renderer.rules.fence
  md.renderer.rules.fence = (tokens, idx, options, env, self) => {
    const token = tokens[idx]
    if (token.info.trim() === 'mermaid') {
      return `<Mermaid code="${encodeURIComponent(token.content)}" />`
    }
    return fence(tokens, idx, options, env, self)
  }
}

const development = [
  { text: 'How it fits together', link: '/development/architecture' },
  { text: 'Build', link: '/development/build' },
  { text: 'Develop', link: '/development/develop' }
]

export default defineConfig({
  title: 'Lemongrass',
  description:
    'The agent centered IDE for Claude Code, Codex and Antigravity. Agents that know your project, quality work out of the box, and full capability with a safety check on every step.',
  lang: 'en-US',
  cleanUrls: true,
  appearance: 'dark',
  markdown: { config: mermaidFences },
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/logo.svg' }],
    ['script', {}, themeSync]
  ],
  themeConfig: {
    logo: '/logo.svg',
    nav: [
      { text: 'Install', link: '/install' },
      { text: 'Guides', link: '/guides/first-five-minutes' },
      { text: 'Roadmap', link: '/roadmap' },
      { text: 'Development', link: '/development/architecture' }
    ],
    sidebar: [
      { text: 'Get started', items: [{ text: 'Install and uninstall', link: '/install' }] },
      { text: 'Guides', items: guides },
      { text: 'Roadmap', link: '/roadmap' },
      { text: 'Development', items: development }
    ],
    socialLinks: [{ icon: 'github', link: 'https://github.com/faizalv/lemongrass' }],
    search: { provider: 'local' },
    outline: [2, 3]
  }
})
