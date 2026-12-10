<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { AppIconButton } from '@sankasten/ui'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import NotificationCenter from './NotificationCenter.vue'
import { askState } from '../asks'
import { approvals } from '../workgroups'
import {
  attentionWaiting,
  bellPulsing,
  center,
  startNotificationFeed,
  unreadCount
} from '../notifications'

const rootRef = ref<HTMLElement | null>(null)
const count = computed(() => unreadCount())
// A waiting decision holds an agent up, and an unread task reminder asks the human to act while
// a cache is warm, so either colors the badge.
const deciding = computed(
  () => askState.count.waiting > 0 || approvals.pending.length > 0 || attentionWaiting()
)
const pulsing = computed(() => bellPulsing())
const label = computed(() => {
  if (count.value === 0) return 'Notifications'
  return count.value === 1 ? 'Notifications, 1 new' : `Notifications, ${count.value} new`
})

function toggle(): void {
  center.open = !center.open
}

function onDocumentClick(event: MouseEvent): void {
  if (center.open && rootRef.value && !rootRef.value.contains(event.target as Node)) {
    center.open = false
  }
}

function onKey(event: KeyboardEvent): void {
  if (center.open && event.key === 'Escape') center.open = false
}

onMounted(() => {
  startNotificationFeed()
  document.addEventListener('click', onDocumentClick, true)
  document.addEventListener('keydown', onKey)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', onDocumentClick, true)
  document.removeEventListener('keydown', onKey)
})
</script>

<template>
  <div ref="rootRef" class="bell-zone">
    <span class="bell-anchor">
      <span v-if="pulsing" class="bell-pulse" aria-hidden="true" />
      <AppIconButton
        :label="label"
        size="sm"
        :pressed="center.open"
        :aria-expanded="center.open"
        @click="toggle"
      >
        <svg
          class="bell-glyph"
          :class="{ pulsing }"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9" />
          <path d="M10.3 21a1.94 1.94 0 0 0 3.4 0" />
        </svg>
        <template v-if="count > 0" #badge>
          <span class="count" :class="{ deciding }">
            {{ count > 99 ? '99+' : count }}
          </span>
        </template>
      </AppIconButton>
    </span>
    <NotificationCenter v-if="center.open" />
  </div>
</template>

<style scoped>
.bell-zone {
  position: relative;
  display: flex;
  align-items: center;
}

.bell-anchor {
  position: relative;
  isolation: isolate;
  display: flex;
}

/* Two amber rings ripple out behind the bell, half a cycle apart. Only transform and opacity
   animate, so the ripple stays on the compositor. */
.bell-pulse {
  position: absolute;
  inset: 0;
  z-index: -1;
  pointer-events: none;
}

.bell-pulse::before,
.bell-pulse::after {
  content: '';
  position: absolute;
  inset: 0;
  border-radius: 50%;
  background: color-mix(in oklch, var(--color-amber) 55%, transparent);
  opacity: 0;
  transform: scale(0.55);
  animation: bell-ripple 2s ease-out infinite;
  will-change: transform, opacity;
}

.bell-pulse::after {
  animation-delay: 1s;
}

@keyframes bell-ripple {
  0% {
    opacity: 0.9;
    transform: scale(0.55);
  }
  100% {
    opacity: 0;
    transform: scale(1.45);
  }
}

@media (prefers-reduced-motion: reduce) {
  .bell-pulse::before {
    animation: none;
    opacity: 0.45;
    transform: scale(1);
  }

  .bell-pulse::after {
    display: none;
  }
}

/* The gray glyph washes out against the amber rings, so it turns amber while they pulse. Set on
   the slotted glyph, since AppIconButton colors a bare glyph by its tone only on hover. */
.bell-glyph {
  transition: color var(--duration-fast) var(--ease-out);
}

.bell-glyph.pulsing {
  color: var(--color-amber);
}

.count {
  display: block;
  min-width: 15px;
  padding: 0 4px;
  border-radius: var(--radius-pill);
  background: var(--color-gray-500);
  color: var(--color-white);
  font-size: 10px;
  font-weight: var(--weight-semibold);
  line-height: 15px;
  text-align: center;
}

.count.deciding {
  background: var(--color-amber);
  color: var(--color-on-fill);
}
</style>
