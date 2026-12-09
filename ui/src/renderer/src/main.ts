// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Bundled, not fetched at runtime: xterm measures its cell once when a terminal opens, so a web
// font arriving later would leave terminals sized for the fallback face.
import '@fontsource-variable/comfortaa/wght.css'
import '@fontsource-variable/dm-sans/opsz.css'
import '@fontsource-variable/dm-sans/opsz-italic.css'
import '@fontsource-variable/jetbrains-mono/wght.css'
import '@fontsource-variable/jetbrains-mono/wght-italic.css'
import '@sankasten/ui/styles/index.css'
import './style.css'
import './settings.css'

import { createApp } from 'vue'
import { vTip } from '@sankasten/ui'
import App from './App.vue'
import { applyInitialTheme, loadAppearance } from './appearance'
import { installSelectAll } from './selectAll'
import { startTabStates } from './tabStates'
import { startTabTools } from './tabTools'
import { vImageBackdrop } from './vImageBackdrop'

applyInitialTheme()
installSelectAll()
startTabStates()
startTabTools()
void loadAppearance()
// v-tip and v-image-backdrop are global, since tooltips and images appear across every screen.
createApp(App).directive('tip', vTip).directive('image-backdrop', vImageBackdrop).mount('#app')
