// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import type { vTip } from '@sankasten/ui'
import type { vImageBackdrop } from './vImageBackdrop'

// Types v-tip and v-image-backdrop in every template; main.ts registers them on the app.
declare module 'vue' {
  interface GlobalDirectives {
    vTip: typeof vTip
    vImageBackdrop: typeof vImageBackdrop
  }
}

export {}
