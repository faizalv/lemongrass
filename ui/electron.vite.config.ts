// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { resolve } from 'path'
import { defineConfig } from 'electron-vite'
import vue from '@vitejs/plugin-vue'
import { bundledPackages } from './scripts/bundledPackages'

// The design system comes from the pinned @sankasten/ui package. SANKASTEN_UI_SRC, the path of a local
// checkout of github.com/sankasten/ui, swaps in that checkout's source while developing it; CI and release
// builds never set it, so they always bundle the pinned version. Its license is credited only from
// node_modules, so a build made with it set is for local use.
const sankastenSrc = process.env.SANKASTEN_UI_SRC

export default defineConfig({
  main: { plugins: [bundledPackages()] },
  preload: { plugins: [bundledPackages()] },
  renderer: {
    resolve: {
      // Deduping vue keeps a local checkout's components on the app's own Vue instance instead of
      // one resolved from the checkout's node_modules.
      alias: [
        { find: '@renderer', replacement: resolve('src/renderer/src') },
        ...(sankastenSrc
          ? [
              { find: /^@sankasten\/ui$/, replacement: resolve(sankastenSrc, 'src/index.ts') },
              { find: /^@sankasten\/ui\//, replacement: resolve(sankastenSrc, 'src') + '/' }
            ]
          : [])
      ],
      dedupe: ['vue']
    },
    plugins: [vue(), bundledPackages()]
  }
})
