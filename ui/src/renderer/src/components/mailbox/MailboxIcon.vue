<!-- SPDX-License-Identifier: MPL-2.0 -->
<!-- Copyright (C) 2026 The Lemongrass Authors -->

<script setup lang="ts">
import { IconFrame } from '@sankasten/ui'

const SHAPES = {
  letters: [
    'M1.5 4.2a1.2 1.2 0 0 1 1.2-1.2h8.6a1.2 1.2 0 0 1 1.2 1.2v5.6a1.2 1.2 0 0 1-1.2 1.2H2.7a1.2 1.2 0 0 1-1.2-1.2z',
    'M2 4l5 3.6L12 4'
  ],
  contacts: [
    'M5.2 2.4a2 2 0 1 1 0 4a2 2 0 1 1 0-4',
    'M1.6 11.8c0-2.1 1.6-3.4 3.6-3.4s3.6 1.3 3.6 3.4',
    'M9.6 3.2a1.6 1.6 0 1 1 0 3.2',
    'M10 8.8c1.4.3 2.4 1.3 2.4 3'
  ],
  sync: [
    'M2.5 5.5a4.8 4.8 0 0 1 8.4-1.6',
    'M11 1.8v2.2H8.8',
    'M11.5 8.5a4.8 4.8 0 0 1-8.4 1.6',
    'M3 12.2V10h2.2'
  ],
  connection: [
    'M5.6 8.4l2.8-2.8',
    'M7.4 4.2l1.2-1.2a2.4 2.4 0 0 1 3.4 3.4l-1.2 1.2',
    'M6.6 9.8l-1.2 1.2a2.4 2.4 0 0 1-3.4-3.4l1.2-1.2'
  ],
  invite: ['M4.5 4.5a2.5 2.5 0 1 1 0 5a2.5 2.5 0 1 1 0-5', 'M7 7h5.5', 'M10.5 7v2', 'M12.5 7v1.5'],
  device: [
    'M2.2 3a1 1 0 0 1 1-1h7.6a1 1 0 0 1 1 1v5.8a1 1 0 0 1-1 1H3.2a1 1 0 0 1-1-1z',
    'M1.2 11.8h11.6'
  ],
  tunnel: ['M2.2 11V7a4.8 4.8 0 0 1 9.6 0v4', 'M4.6 11V7.4a2.4 2.4 0 0 1 4.8 0V11', 'M1.2 11h11.6'],
  mcp: [
    'M2 3.2a1 1 0 0 1 1-1h8a1 1 0 0 1 1 1v7.6a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1z',
    'M4.5 5.4L6.5 7l-2 1.6',
    'M7.8 8.6h2'
  ]
} as const satisfies Record<string, readonly string[]>

export type MailboxIconName = keyof typeof SHAPES

withDefaults(defineProps<{ name: MailboxIconName; size?: number }>(), { size: 13 })
</script>

<template>
  <IconFrame :size="size">
    <path v-for="d in SHAPES[name]" :key="d" :d="d" />
  </IconFrame>
</template>
