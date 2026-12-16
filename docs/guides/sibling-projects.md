---
title: Sibling projects
order: 10
readmeTitle: Linked sibling projects with shared workspace and preserved prompt cache
readmeSummary: Link related repositories under one anchor project so agents switch working repos with `lgrass project switch` without dropping tabs or busting prompt cache.
---

# Sibling projects

Real features often span two or more repositories (such as a backend service, a frontend app, and a shared UI package). Instead of juggling separate windows or restarting an agent when work crosses repo boundaries, link them as **sibling projects**.

<DemoClip
  src="/demos/sibling-projects.mp4"
  poster="/demos/sibling-projects-poster.webp"
  alt="Antigravity CLI beside a PRD in acme-billing, linking acme-web through the Project Switcher and Link dialog with tab heat, switching working project with lgrass project switch acme-web, and switching sidebar hue to violet without losing tabs"
  caption="Link a second repo through the Project Switcher, switch working repos inside the same agent tab without busting prompt cache, and flip sidebar context while keeping every tab live."
  :steps="[
    {
      at: 0,
      title: 'Start in anchor project with Antigravity CLI',
      detail: 'acme-billing (amber hue) is open with an Antigravity CLI tab beside the invoice-retry PRD.'
    },
    {
      at: 3,
      title: 'Link acme-web and review tab heat',
      detail: 'Open acme-web actions in the Project Switcher, two-click confirm Link to acme-billing, inspect green Active recently tab heat in the Link dialog, and click Link.'
    },
    {
      at: 11,
      title: 'Switch working project in place',
      detail: 'Inside the same Antigravity tab, lgrass project switch acme-web keeps prompt cache warm, updates the bottom strip to acme-web, and edits InvoiceBanner.vue.'
    },
    {
      at: 17,
      title: 'Switch sidebar hue and biblio without losing tabs',
      detail: 'Select sibling acme-web in the switcher (now nested under Anchor acme-billing). The header shifts from amber to violet and loads acme-web books while open tabs stay untouched.'
    }
  ]"
/>

## 1. Link a sibling repository

1. Open the **Project Switcher** in the top-left header bar.
2. Hover a second repository, open its actions menu, and two-click confirm **Link to `<anchor>`**.
3. In the **Link dialog**, check each open tab's heat (**Active recently** in green, idle time, or costly large idle context), keep the tabs you still need, and click **Link**.
4. Linked repositories stay grouped together in the switcher (anchor marked **Anchor**, siblings indented below), each keeping its own accent hue and monogram.

## 2. Switch repos without losing prompt cache

- Every agent tab in a linked group launches at the anchor with the combined **group laws** for all linked repositories already in its cached system prompt.
- When work moves into a sibling repo, the agent runs `lgrass project switch <name>` inside the same tab instead of opening a fresh session. Its prompt cache stays warm and the strip under the terminal shows the working project name (`acme-web`).
- Danger Guard automatically recognizes the linked group roots for in-project deletion exemptions while keeping boundaries intact around projects outside the group.

## 3. One shared pane layout

Switching between linked siblings in the top-left Project Switcher updates the **Biblio**, **Files**, and **Git** sidebars and header hue to match the chosen repo, while keeping all of your open terminals and document panes right where they are. You can decouple a sibling or dissolve the group at any time from the switcher's actions menu.
