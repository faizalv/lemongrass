<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

export interface DemoStep {
  at: number
  title: string
  detail?: string
}

const props = defineProps<{
  src: string
  poster: string
  alt: string
  caption?: string
  steps?: DemoStep[]
}>()

const SPEEDS = [1, 1.25, 1.5, 0.75] as const

const inlineVideo = ref<HTMLVideoElement | null>(null)
const lightboxVideo = ref<HTMLVideoElement | null>(null)
const paused = ref(false)
const expanded = ref(false)
const reducedMotion = ref(false)
const currentTime = ref(0)
const duration = ref(0)
const speedIndex = ref(0)

const speed = computed(() => SPEEDS[speedIndex.value])
const hasSteps = computed(() => (props.steps?.length ?? 0) > 0)

const activeStepIndex = computed(() => {
  const list = props.steps ?? []
  if (list.length === 0) return -1
  const t = currentTime.value + 0.15
  let idx = 0
  for (let i = 0; i < list.length; i++) {
    if (t >= list[i].at) idx = i
  }
  return idx
})

const activeStep = computed(() => {
  const list = props.steps ?? []
  const idx = activeStepIndex.value
  return idx >= 0 ? list[idx] : null
})

const progressPercent = computed(() => {
  if (!duration.value || duration.value <= 0) return 0
  return Math.min(100, Math.max(0, (currentTime.value / duration.value) * 100))
})

function formatTime(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return '0:00'
  const total = Math.floor(sec)
  const mins = Math.floor(total / 60)
  const rem = total % 60
  return `${mins}:${String(rem).padStart(2, '0')}`
}

function stepMarkerLeft(at: number): string {
  if (!duration.value || duration.value <= 0) return '0%'
  return `${Math.min(100, Math.max(0, (at / duration.value) * 100))}%`
}

function activeVideo(): HTMLVideoElement | null {
  return expanded.value ? lightboxVideo.value : inlineVideo.value
}

function onTimeUpdate(event: Event) {
  const el = event.target as HTMLVideoElement
  if (el !== activeVideo()) return
  currentTime.value = el.currentTime || 0
  if (Number.isFinite(el.duration) && el.duration > 0) duration.value = el.duration
}

function onLoadedMetadata(event: Event) {
  const el = event.target as HTMLVideoElement
  if (Number.isFinite(el.duration) && el.duration > 0) duration.value = el.duration
  el.playbackRate = speed.value
}

function togglePlay() {
  const el = inlineVideo.value
  if (!el) return
  if (el.paused) {
    el.playbackRate = speed.value
    void el.play()
    paused.value = false
  } else {
    el.pause()
    paused.value = true
  }
}

function cycleSpeed() {
  speedIndex.value = (speedIndex.value + 1) % SPEEDS.length
  const next = speed.value
  if (inlineVideo.value) inlineVideo.value.playbackRate = next
  if (lightboxVideo.value) lightboxVideo.value.playbackRate = next
}

function seekTo(sec: number, playNow = true) {
  const el = activeVideo()
  if (!el) return
  const clamped = duration.value > 0 ? Math.min(Math.max(0, sec), Math.max(0, duration.value - 0.05)) : Math.max(0, sec)
  el.currentTime = clamped
  currentTime.value = clamped
  el.playbackRate = speed.value
  if (playNow && el.paused) {
    void el.play()
    if (!expanded.value) paused.value = false
  }
}

function onScrubClick(event: MouseEvent) {
  const bar = event.currentTarget as HTMLElement
  const rect = bar.getBoundingClientRect()
  if (!rect.width || !duration.value) return
  const ratio = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
  seekTo(ratio * duration.value, !paused.value)
}

function openLightbox() {
  const inline = inlineVideo.value
  const at = inline ? inline.currentTime : currentTime.value
  if (inline && !inline.paused) inline.pause()
  expanded.value = true
  requestAnimationFrame(() => {
    const lb = lightboxVideo.value
    if (!lb) return
    lb.currentTime = at
    lb.playbackRate = speed.value
    void lb.play()
  })
}

function closeLightbox() {
  const lb = lightboxVideo.value
  const at = lb ? lb.currentTime : currentTime.value
  if (lb) lb.pause()
  expanded.value = false
  const inline = inlineVideo.value
  if (inline) {
    inline.currentTime = at
    currentTime.value = at
    inline.playbackRate = speed.value
    if (!paused.value && !reducedMotion.value) {
      void inline.play()
    }
  }
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && expanded.value) {
    closeLightbox()
  }
}

onMounted(() => {
  reducedMotion.value = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  if (reducedMotion.value && inlineVideo.value) {
    inlineVideo.value.pause()
    paused.value = true
  }
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <figure class="demo-clip">
    <div class="demo-shell">
      <div class="demo-frame">
        <video
          ref="inlineVideo"
          class="demo-video"
          :src="props.src"
          :poster="props.poster"
          :aria-label="props.alt"
          :autoplay="!reducedMotion"
          muted
          loop
          playsinline
          preload="metadata"
          @click="openLightbox"
          @timeupdate="onTimeUpdate"
          @loadedmetadata="onLoadedMetadata"
        />
      </div>

      <div class="demo-bar">
        <button
          type="button"
          class="demo-btn"
          :aria-label="paused ? 'Play clip' : 'Pause clip'"
          @click="togglePlay"
        >
          {{ paused ? 'Play' : 'Pause' }}
        </button>

        <div
          class="demo-scrubber"
          role="slider"
          tabindex="0"
          aria-label="Clip progress"
          :aria-valuemin="0"
          :aria-valuemax="Math.round(duration)"
          :aria-valuenow="Math.round(currentTime)"
          @click="onScrubClick"
        >
          <div class="demo-track">
            <div class="demo-fill" :style="{ width: `${progressPercent}%` }" />
            <span
              v-for="(step, idx) in props.steps ?? []"
              :key="idx"
              class="demo-tick"
              :class="{ 'demo-tick--active': idx === activeStepIndex }"
              :style="{ left: stepMarkerLeft(step.at) }"
              :title="`${formatTime(step.at)} ${step.title}`"
            />
          </div>
        </div>

        <span class="demo-time">{{ formatTime(currentTime) }} / {{ formatTime(duration) }}</span>

        <button
          type="button"
          class="demo-btn demo-btn--mono"
          aria-label="Change playback speed"
          title="Cycle playback speed"
          @click="cycleSpeed"
        >
          {{ speed }}x
        </button>

        <button
          type="button"
          class="demo-btn demo-btn--primary"
          aria-label="Expand clip fullscreen"
          @click="openLightbox"
        >
          Expand
        </button>
      </div>

      <ol v-if="hasSteps" class="demo-steps" aria-label="Walkthrough steps">
        <li v-for="(step, idx) in props.steps" :key="idx" class="demo-step-item">
          <button
            type="button"
            class="demo-step"
            :class="{ 'demo-step--active': idx === activeStepIndex }"
            @click="seekTo(step.at)"
          >
            <span class="demo-step-num">{{ idx + 1 }}</span>
            <span class="demo-step-body">
              <span class="demo-step-title">{{ step.title }}</span>
              <span v-if="step.detail" class="demo-step-detail">{{ step.detail }}</span>
            </span>
            <span class="demo-step-time">{{ formatTime(step.at) }}</span>
          </button>
        </li>
      </ol>
    </div>

    <figcaption v-if="props.caption" class="demo-caption">{{ props.caption }}</figcaption>

    <Teleport to="body">
      <div
        v-if="expanded"
        class="demo-lightbox"
        role="dialog"
        aria-modal="true"
        :aria-label="props.alt"
        @click.self="closeLightbox"
      >
        <div class="demo-lightbox-bar">
          <div class="demo-lightbox-meta">
            <span v-if="activeStep" class="demo-lightbox-step">
              Step {{ activeStepIndex + 1 }}/{{ props.steps?.length }}: {{ activeStep.title }}
            </span>
            <span class="demo-lightbox-title">{{ props.caption || props.alt }}</span>
          </div>
          <div class="demo-lightbox-actions">
            <button
              type="button"
              class="demo-btn demo-btn--mono"
              aria-label="Change playback speed"
              @click="cycleSpeed"
            >
              {{ speed }}x
            </button>
            <button
              type="button"
              class="demo-btn demo-btn--primary"
              aria-label="Close fullscreen clip"
              @click="closeLightbox"
            >
              Close (Esc)
            </button>
          </div>
        </div>
        <video
          ref="lightboxVideo"
          class="demo-lightbox-video"
          :src="props.src"
          :poster="props.poster"
          controls
          muted
          loop
          playsinline
          @timeupdate="onTimeUpdate"
          @loadedmetadata="onLoadedMetadata"
        />
        <div v-if="hasSteps" class="demo-lightbox-pills">
          <button
            v-for="(step, idx) in props.steps"
            :key="idx"
            type="button"
            class="demo-pill"
            :class="{ 'demo-pill--active': idx === activeStepIndex }"
            @click="seekTo(step.at)"
          >
            <span class="demo-pill-time">{{ formatTime(step.at) }}</span>
            <span>{{ step.title }}</span>
          </button>
        </div>
      </div>
    </Teleport>
  </figure>
</template>

<style scoped>
.demo-clip {
  margin: var(--space-6) 0;
}

.demo-shell {
  overflow: hidden;
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-xl);
  background: var(--layer-card);
  box-shadow: var(--shadow-lg);
}

.demo-frame {
  position: relative;
  background: var(--color-surface-0);
}

.demo-video {
  display: block;
  width: 100%;
  height: auto;
  cursor: zoom-in;
}

.demo-bar {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-2) var(--space-3);
  border-top: 1px solid var(--color-border-subtle);
  background: var(--layer-raised);
}

.demo-scrubber {
  flex: 1;
  min-width: 80px;
  padding: 8px 0;
  cursor: pointer;
}

.demo-track {
  position: relative;
  height: 5px;
  border-radius: var(--radius-pill);
  background: var(--color-surface-3);
}

.demo-fill {
  height: 100%;
  border-radius: var(--radius-pill);
  background: var(--color-amber);
  transition: width 120ms linear;
}

.demo-tick {
  position: absolute;
  top: 50%;
  width: 2px;
  height: 10px;
  border-radius: 1px;
  background: var(--color-border-strong);
  transform: translate(-50%, -50%);
  pointer-events: none;
}

.demo-tick--active {
  background: var(--color-amber);
  height: 12px;
}

.demo-time {
  flex-shrink: 0;
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  font-variant-numeric: tabular-nums;
  color: var(--color-fg-muted);
}

.demo-btn {
  flex-shrink: 0;
  padding: 4px 10px;
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-md);
  background: var(--layer-card);
  color: var(--color-fg-primary);
  font-size: var(--text-xs);
  font-weight: var(--weight-medium);
  cursor: pointer;
  transition: border-color 140ms ease, background 140ms ease;
}

.demo-btn:hover {
  border-color: var(--color-amber);
}

.demo-btn--mono {
  font-family: var(--font-mono);
}

.demo-btn--primary {
  border-color: color-mix(in srgb, var(--color-amber) 55%, var(--color-border-default));
  background: var(--color-amber-muted);
  color: var(--color-amber);
}

.demo-steps {
  list-style: none;
  margin: 0;
  padding: 0;
  border-top: 1px solid var(--color-border-subtle);
}

.demo-step-item {
  margin: 0;
  padding: 0;
}

.demo-step-item + .demo-step-item {
  border-top: 1px solid var(--color-border-subtle);
}

.demo-step {
  width: 100%;
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-4);
  border: none;
  border-left: 3px solid transparent;
  background: transparent;
  color: inherit;
  font-family: var(--font-body);
  text-align: left;
  cursor: pointer;
  transition: background 140ms ease, border-color 140ms ease;
}

.demo-step:hover {
  background: var(--layer-raised);
}

.demo-step--active {
  border-left-color: var(--color-amber);
  background: color-mix(in srgb, var(--color-amber-muted) 45%, transparent);
}

.demo-step-num {
  flex-shrink: 0;
  width: 22px;
  height: 22px;
  margin-top: 1px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-pill);
  border: 1px solid var(--color-border-default);
  background: var(--layer-raised);
  color: var(--color-fg-secondary);
  font-family: var(--font-mono);
  font-size: var(--text-xs);
  font-weight: var(--weight-semibold);
}

.demo-step--active .demo-step-num {
  border-color: var(--color-amber);
  background: var(--color-amber);
  color: var(--color-on-fill);
}

.demo-step-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.demo-step-title {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  color: var(--color-fg-primary);
  line-height: 1.35;
}

.demo-step-detail {
  font-size: var(--text-xs);
  color: var(--color-fg-secondary);
  line-height: 1.45;
}

.demo-step-time {
  flex-shrink: 0;
  margin-top: 2px;
  padding: 2px 7px;
  border-radius: var(--radius-pill);
  background: var(--color-surface-3);
  color: var(--color-fg-muted);
  font-family: var(--font-mono);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}

.demo-step--active .demo-step-time {
  background: var(--color-amber-muted);
  color: var(--color-amber);
}

.demo-caption {
  margin-top: var(--space-2);
  font-size: var(--text-xs);
  color: var(--color-fg-muted);
}

.demo-lightbox {
  position: fixed;
  inset: 0;
  z-index: 200;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--space-3);
  padding: var(--space-5);
  background: rgba(8, 9, 12, 0.94);
  backdrop-filter: blur(6px);
}

.demo-lightbox-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-4);
  width: min(94vw, 1520px);
}

.demo-lightbox-meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.demo-lightbox-step {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  color: var(--color-amber);
}

.demo-lightbox-title {
  font-size: var(--text-xs);
  color: var(--color-fg-secondary);
}

.demo-lightbox-actions {
  display: flex;
  gap: var(--space-2);
  flex-shrink: 0;
}

.demo-lightbox-video {
  max-width: min(94vw, 1520px);
  max-height: 76vh;
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-xl);
  background: var(--color-surface-0);
  box-shadow: 0 24px 64px rgba(0, 0, 0, 0.6);
}

.demo-lightbox-pills {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: var(--space-2);
  width: min(94vw, 1520px);
}

.demo-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border: 1px solid var(--color-border-default);
  border-radius: var(--radius-pill);
  background: var(--layer-card);
  color: var(--color-fg-secondary);
  font-size: var(--text-xs);
  cursor: pointer;
}

.demo-pill:hover {
  border-color: var(--color-amber);
  color: var(--color-fg-primary);
}

.demo-pill--active {
  border-color: var(--color-amber);
  background: var(--color-amber-muted);
  color: var(--color-amber);
}

.demo-pill-time {
  font-family: var(--font-mono);
  font-size: 11px;
}

@media (max-width: 640px) {
  .demo-time {
    display: none;
  }
}
</style>
