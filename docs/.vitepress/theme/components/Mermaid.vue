<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useData } from 'vitepress'

const props = defineProps<{ code: string }>()

const { isDark } = useData()
const root = ref<HTMLElement | null>(null)
const probe = ref<HTMLElement | null>(null)
const svg = ref('')
const failed = ref('')
const natural = ref({ width: 0, height: 0 })

const expanded = ref(false)
const scale = ref(1)
const title = ref('')
const stage = ref<HTMLElement | null>(null)
const MIN_SCALE = 0.25
const MAX_SCALE = 4
const zoomStyle = computed(() => ({
  width: `${Math.round(natural.value.width * scale.value)}px`,
  height: `${Math.round(natural.value.height * scale.value)}px`
}))

let seq = 0
const uid = `lg-mermaid-${Math.random().toString(36).slice(2, 10)}`

// Mermaid derives shades from its theme colours with a parser that knows no oklch, and Sankasten's tokens are oklch.
// Painting each token onto a canvas turns it into plain rgb; a translucent token is painted over the page colour so
// the result is the opaque colour a reader actually sees.
function resolveTokens(el: HTMLElement) {
  const style = getComputedStyle(el)
  const ctx = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!
  ctx.canvas.width = ctx.canvas.height = 1
  const page = style.getPropertyValue('--layer-page').trim()
  const read = (name: string) => {
    ctx.clearRect(0, 0, 1, 1)
    ctx.fillStyle = page
    ctx.fillRect(0, 0, 1, 1)
    ctx.fillStyle = style.getPropertyValue(name).trim()
    ctx.fillRect(0, 0, 1, 1)
    const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data
    return `#${[r, g, b].map((v) => v.toString(16).padStart(2, '0')).join('')}`
  }
  return {
    page: read('--layer-page'),
    card: read('--layer-card'),
    raised: read('--layer-raised'),
    fg: read('--color-fg-primary'),
    fg2: read('--color-fg-secondary'),
    border: read('--color-border-strong'),
    accent: read('--color-amber'),
    accentMuted: read('--color-amber-muted'),
    font: style.getPropertyValue('--font-body').trim()
  }
}

async function render() {
  if (!probe.value) return
  const id = `${uid}-${seq++}`
  const t = resolveTokens(probe.value)
  const { default: mermaid } = await import('mermaid')
  // Text is measured while laying out, so a fallback font would leave labels clipped once the real one loads.
  await document.fonts.ready
  mermaid.initialize({
    startOnLoad: false,
    securityLevel: 'strict',
    theme: 'base',
    // Mermaid 12 defaults to drop shadows and orthogonal routing; the site wants flat boxes on soft curves.
    look: 'classic',
    layout: 'dagre',
    htmlLabels: true,
    // Labels break only where a diagram writes <br/>, so the box mermaid measures is the box the browser draws.
    markdownAutoWrap: false,
    fontFamily: t.font,
    themeVariables: {
      darkMode: isDark.value,
      nodeShadow: false,
      fontFamily: t.font,
      fontSize: '14px',
      background: t.card,
      primaryColor: t.raised,
      primaryTextColor: t.fg,
      primaryBorderColor: t.raised,
      secondaryColor: t.raised,
      tertiaryColor: t.card,
      lineColor: t.fg2,
      textColor: t.fg,
      mainBkg: t.raised,
      nodeBorder: t.raised,
      clusterBkg: t.raised,
      clusterBorder: t.raised,
      titleColor: t.fg,
      edgeLabelBackground: t.card,
      actorBkg: t.raised,
      actorBorder: t.raised,
      actorTextColor: t.fg,
      actorLineColor: t.border,
      signalColor: t.fg2,
      signalTextColor: t.fg,
      labelBoxBkgColor: t.raised,
      labelBoxBorderColor: t.raised,
      labelTextColor: t.fg,
      loopTextColor: t.fg2,
      noteBkgColor: t.accentMuted,
      noteBorderColor: t.accentMuted,
      noteTextColor: t.fg,
      activationBkgColor: t.raised,
      activationBorderColor: t.border,
      sequenceNumberColor: t.card
    },
    flowchart: { curve: 'basis', padding: 18, nodeSpacing: 56, rankSpacing: 72, diagramPadding: 12, wrappingWidth: 480 },
    sequence: {
      mirrorActors: false,
      showSequenceNumbers: false,
      actorMargin: 72,
      boxMargin: 12,
      noteMargin: 14,
      messageMargin: 44,
      width: 160,
      height: 52
    }
  })
  try {
    const out = await mermaid.render(id, decodeURIComponent(props.code))
    svg.value = out.svg
    failed.value = ''
    // The viewBox is the diagram's natural size, which the zoom view scales from.
    const box = out.svg.match(/viewBox="[-\d.]+ [-\d.]+ ([\d.]+) ([\d.]+)"/)
    natural.value = box ? { width: Number(box[1]), height: Number(box[2]) } : { width: 0, height: 0 }
  } catch (err) {
    failed.value = String(err)
  }
}

// Fits the diagram inside the stage, the scale "Fit" returns to.
function fitScale() {
  const el = stage.value
  const { width, height } = natural.value
  if (!el || !width || !height) return 1
  const pad = 48
  return Math.min((el.clientWidth - pad) / width, (el.clientHeight - pad) / height)
}

function clamp(value: number) {
  return Math.min(MAX_SCALE, Math.max(MIN_SCALE, value))
}

// The nearest heading above the diagram names it in the zoom view's bar.
function headingAbove() {
  let el = root.value?.previousElementSibling
  while (el && !/^H[1-4]$/.test(el.tagName)) el = el.previousElementSibling
  // VitePress puts a header anchor holding a zero width space inside each heading.
  return el?.textContent?.replace(/\u200b/g, '').trim() || 'Diagram'
}

async function openZoom() {
  if (!svg.value || !natural.value.width) return
  title.value = headingAbove()
  expanded.value = true
  document.documentElement.style.overflow = 'hidden'
  await nextTick()
  // Natural size when it is larger than the window, so the text reads at its real size and the view scrolls;
  // a small diagram is enlarged to fill the window, up to 1.6 times.
  scale.value = clamp(Math.max(1, Math.min(fitScale(), 1.6)))
}

function closeZoom() {
  expanded.value = false
  document.documentElement.style.overflow = ''
}

function zoomBy(factor: number) {
  scale.value = clamp(scale.value * factor)
}

function fit() {
  scale.value = clamp(fitScale())
}

function onWheel(event: WheelEvent) {
  if (!event.ctrlKey && !event.metaKey) return
  event.preventDefault()
  zoomBy(event.deltaY < 0 ? 1.1 : 1 / 1.1)
}

function onKeydown(event: KeyboardEvent) {
  if (!expanded.value) return
  if (event.key === 'Escape') closeZoom()
  else if (event.key === '+' || event.key === '=') zoomBy(1.25)
  else if (event.key === '-') zoomBy(1 / 1.25)
  else if (event.key === '0') fit()
}

onMounted(() => {
  render()
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  if (expanded.value) closeZoom()
})
// The probe carries the theme the toggle is moving to, so its tokens are right even before the Layout's watcher
// has flipped data-theme on the document.
watch(isDark, () => requestAnimationFrame(render))
</script>

<template>
  <figure ref="root" class="lg-mermaid">
    <span ref="probe" class="lg-mermaid-probe" :data-theme="isDark ? 'dark' : 'light'" aria-hidden="true" />
    <div
      v-if="svg"
      class="lg-mermaid-svg"
      role="button"
      tabindex="0"
      aria-label="Enlarge diagram"
      @click="openZoom"
      @keydown.enter.prevent="openZoom"
      @keydown.space.prevent="openZoom"
      v-html="svg"
    />
    <pre v-else-if="failed" class="lg-mermaid-error">{{ failed }}</pre>
    <div v-else class="lg-mermaid-loading">Drawing diagram</div>
    <span v-if="svg" class="lg-mermaid-hint" aria-hidden="true">Click to enlarge</span>

    <Teleport to="body">
      <div v-if="expanded" class="lg-zoom" role="dialog" aria-modal="true" :aria-label="title" @click.self="closeZoom">
        <div class="lg-zoom-bar">
          <span class="lg-zoom-title">{{ title }}</span>
          <div class="lg-zoom-actions">
            <button type="button" class="lg-zoom-btn" aria-label="Zoom out" @click="zoomBy(1 / 1.25)">−</button>
            <span class="lg-zoom-level">{{ Math.round(scale * 100) }}%</span>
            <button type="button" class="lg-zoom-btn" aria-label="Zoom in" @click="zoomBy(1.25)">+</button>
            <button type="button" class="lg-zoom-btn" @click="fit">Fit</button>
            <button type="button" class="lg-zoom-btn lg-zoom-btn--primary" @click="closeZoom">Close (Esc)</button>
          </div>
        </div>
        <div ref="stage" class="lg-zoom-stage" @click.self="closeZoom" @wheel="onWheel">
          <div class="lg-zoom-canvas" :style="zoomStyle" v-html="svg" />
        </div>
      </div>
    </Teleport>
  </figure>
</template>

<style scoped>
.lg-mermaid {
  position: relative;
  margin: 28px 0;
  padding: 44px 20px 28px;
  border-radius: var(--radius-xl);
  background: var(--layer-card);
  overflow-x: auto;
}

.lg-mermaid-hint {
  position: absolute;
  top: 10px;
  right: 12px;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  background: var(--layer-raised);
  color: var(--color-fg-muted);
  font-size: 12px;
  pointer-events: none;
  transition: color 140ms ease;
}

.lg-mermaid:hover .lg-mermaid-hint {
  color: var(--color-fg-primary);
}

.lg-mermaid-probe {
  display: none;
}

.lg-mermaid-svg {
  display: flex;
  justify-content: center;
  border-radius: var(--radius-md);
  cursor: zoom-in;
}

.lg-mermaid-svg:focus-visible {
  outline: 2px solid var(--color-amber);
  outline-offset: 6px;
}

.lg-mermaid-svg :deep(svg) {
  max-width: 100%;
  height: auto;
}

.lg-mermaid-loading {
  min-height: 120px;
  display: grid;
  place-items: center;
  color: var(--color-fg-muted);
  font-size: 14px;
}

.lg-zoom {
  position: fixed;
  inset: 0;
  z-index: 200;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 20px;
  background: rgba(8, 9, 12, 0.94);
  backdrop-filter: blur(6px);
}

.lg-zoom-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.lg-zoom-title {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--color-fg-secondary);
  font-size: 14px;
  font-weight: 600;
}

.lg-zoom-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.lg-zoom-level {
  min-width: 48px;
  text-align: center;
  color: var(--color-fg-secondary);
  font-family: var(--font-mono);
  font-size: 12px;
}

.lg-zoom-btn {
  min-width: 32px;
  padding: 4px 10px;
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
  background: var(--layer-card);
  color: var(--color-fg-primary);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 140ms ease;
}

.lg-zoom-btn:hover {
  border-color: var(--color-amber);
}

.lg-zoom-btn--primary {
  border-color: color-mix(in srgb, var(--color-amber) 55%, var(--color-border-default));
  background: var(--color-amber-muted);
  color: var(--color-amber);
}

/* The stage keeps the card colour the diagram was drawn on, so edge labels and boxes look as they do in the page. */
.lg-zoom-stage {
  flex: 1;
  min-height: 0;
  display: flex;
  overflow: auto;
  border-radius: var(--radius-xl);
  background: var(--layer-card);
}

.lg-zoom-canvas {
  flex-shrink: 0;
  margin: auto;
  padding: 24px;
  box-sizing: content-box;
}

.lg-zoom-canvas :deep(svg) {
  display: block;
  width: 100% !important;
  height: 100% !important;
  max-width: none !important;
}

.lg-mermaid-error {
  margin: 0;
  color: var(--color-error);
  white-space: pre-wrap;
  font-size: 13px;
}
</style>

<!-- Not scoped: mermaid measures labels in a copy of the svg it appends to the body, outside this component, so the
     text metrics must apply there too or the boxes are sized for one font setting and drawn with another. Everything
     else paints with the live tokens, so it follows the theme toggle, and !important wins over the id-scoped rules
     mermaid writes into each svg. -->
<style>
svg[id^='lg-mermaid'] {
  --lg-m-tone: var(--color-fg-muted);
  --lg-m-node: var(--layer-raised);
  --lg-m-group: color-mix(in oklch, var(--layer-raised) 55%, var(--layer-card));
}

svg[id^='lg-mermaid'] :is(.nodeLabel, .edgeLabel, .cluster-label, .label) {
  font-family: var(--font-body);
  font-size: 14px;
  letter-spacing: normal;
  line-height: 1.45;
}

/* A label a pixel wider than measured spills into the box's padding instead of being cut off. */
svg[id^='lg-mermaid'] foreignObject {
  overflow: visible;
}

svg[id^='lg-mermaid'] p {
  margin: 0;
  line-height: 1.45;
}

svg[id^='lg-mermaid'] * {
  filter: none !important;
}

svg[id^='lg-mermaid'] .node :is(rect, path, polygon, circle, ellipse) {
  fill: var(--lg-m-node) !important;
  stroke: none !important;
}

svg[id^='lg-mermaid'] .node rect {
  rx: 10px;
  ry: 10px;
}

svg[id^='lg-mermaid'] .node .nodeLabel {
  color: var(--color-fg-primary) !important;
}

svg[id^='lg-mermaid'] .cluster > rect {
  fill: var(--lg-m-group) !important;
  stroke: none !important;
  rx: 16px;
  ry: 16px;
}

svg[id^='lg-mermaid'] .cluster :is(.cluster-label, .nodeLabel, span, p) {
  color: var(--lg-m-tone) !important;
  font-weight: 600;
  font-size: 12px;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}

svg[id^='lg-mermaid'] :is(.flowchart-link, .edgePath .path) {
  stroke: var(--color-fg-muted) !important;
  stroke-width: 1.25px !important;
}

svg[id^='lg-mermaid'] marker :is(path, circle) {
  fill: var(--color-fg-muted) !important;
  stroke: var(--color-fg-muted) !important;
}

svg[id^='lg-mermaid'] :is(.edgeLabel, .edgeLabel p, .edgeLabel span, .labelBkg) {
  background: var(--layer-card) !important;
  background-color: var(--layer-card) !important;
  color: var(--color-fg-secondary) !important;
  font-size: 12px;
}

svg[id^='lg-mermaid'] .edgeLabel rect {
  fill: var(--layer-card) !important;
  opacity: 1 !important;
}

/* Tone classes a diagram puts on a node or subgraph with `class <id> tone-<name>`: a group gets a faint wash of its
   colour and a coloured title, a node a flat fill strong enough to read as that colour. */
svg[id^='lg-mermaid'] .tone-app {
  --lg-m-tone: var(--color-amber);
}

svg[id^='lg-mermaid'] .tone-agent {
  --lg-m-tone: var(--color-violet);
}

svg[id^='lg-mermaid'] .tone-daemon {
  --lg-m-tone: var(--color-indigo);
}

svg[id^='lg-mermaid'] .tone-protected {
  --lg-m-tone: var(--color-rose);
}

svg[id^='lg-mermaid'] .tone-pass {
  --lg-m-tone: var(--color-jade);
}

svg[id^='lg-mermaid'] .cluster[class*='tone-'] > rect {
  fill: color-mix(in oklch, var(--lg-m-tone) 8%, var(--layer-card)) !important;
}

svg[id^='lg-mermaid'] .node[class*='tone-'] :is(rect, path, polygon, circle, ellipse) {
  fill: color-mix(in oklch, var(--lg-m-tone) 24%, var(--layer-card)) !important;
}

/* Sequence diagrams: flat actor boxes and notes, thin lifelines, quiet loop frames. */
svg[id^='lg-mermaid'] rect.actor {
  fill: var(--layer-raised) !important;
  stroke: none !important;
  rx: 10px;
  ry: 10px;
}

svg[id^='lg-mermaid'] .actor-line {
  stroke: var(--color-border-default) !important;
  stroke-width: 1px !important;
}

svg[id^='lg-mermaid'] :is(.messageLine0, .messageLine1) {
  stroke: var(--color-fg-muted) !important;
  stroke-width: 1.25px !important;
}

svg[id^='lg-mermaid'] .messageText {
  fill: var(--color-fg-primary) !important;
  font-size: 13px !important;
}

svg[id^='lg-mermaid'] rect.note {
  fill: color-mix(in oklch, var(--color-amber) 14%, var(--layer-card)) !important;
  stroke: none !important;
  rx: 8px;
  ry: 8px;
}

svg[id^='lg-mermaid'] :is(.loopLine) {
  stroke: var(--color-border-strong) !important;
  stroke-width: 1px !important;
  stroke-dasharray: 3 4 !important;
}

svg[id^='lg-mermaid'] .labelBox {
  fill: var(--layer-raised) !important;
  stroke: none !important;
}

svg[id^='lg-mermaid'] :is(.labelText, .loopText, .loopText > tspan) {
  fill: var(--color-fg-secondary) !important;
}

svg[id^='lg-mermaid'] :is(#arrowhead path, [id$='-arrowhead'] path, #crosshead path, [id$='-crosshead'] path) {
  fill: var(--color-fg-muted) !important;
  stroke: var(--color-fg-muted) !important;
}
</style>
