# Homa UI Design System

Single source of truth for Homa's frontend look-and-feel (see [ADR-0001](./adr/0001-sharp-spacing-first-ui-design-language.md)).

## Core Geometry & Separation

- **Strict `0px` radius everywhere**: Set `--radius: 0px` globally with zero exceptions—buttons, inputs, panels, drawers, modals, tags, progress/IPAM bars, toggle switches (sharp sliding rectangle inside a sharp track), checkboxes, and status indicators (`6px` sharp squares).
- **Spacing and tonal stepping over lines**: Separate sections with `24–32px` whitespace and 2–3 quiet neutral surface steps (base canvas, subtle recessed sidebar/panel, elevated drawer/popover). Omit boxed card borders and drop shadows on flat content.
- **Functional hairlines only**: Use a single faint `1px` hairline strictly for functional boundaries—form inputs, table header/row rules, active tab underlines, slide-over drawer edges, and diff panes.

## Color & Theme

- **Dark-mode-first with light-mode toggle**: Neutral cool-slate/zinc palette (deep charcoal dark canvas, crisp off-white light counterpart).
- **Single restrained primary accent**: Steel-blue reserved for primary CTAs, active navigation state, and keyboard focus rings.
- **Semantic colors strictly for state and diffs**:
  - Muted green: online, healthy, Plan additions (`+`).
  - Amber: drift detected, pending Discovery Inbox items, warnings, Plan updates (`~`).
  - Muted coral-red: offline, errors, destructive confirmations, Plan deletions (`-`).

## Typography (Self-Hosted, Air-Gapped)

- **UI sans**: Self-hosted **Inter** bundled in the frontend assets (zero external CDN calls). Enable `tabular-nums` on numerical, IP, port, utilization, and timestamp table columns.
- **Technical monospace**: Self-hosted **JetBrains Mono** for IPv4/IPv6 addresses, CIDRs, MACs, ports, DNS record values, Caddyfile snippets/diffs, and live SSE logs.

## Density & Layout Shell

- **Two-tier density**: Generous macro-spacing between page sections (`24–32px`) paired with compact-readable micro-density in data tables (`36–40px` rows, `13–14px` text).
- **Viewport budget**: Full-width fluid canvas for dashboards, tables, and IPAM grids; cap reading width only on settings forms and Markdown notes.
- **Application shell**:
  - Slim collapsible left sidebar (`~220px`) grouped into clean typographic sections (**Overview**, **Inventory**, **Discovery**, **Automation**, **System**), with a quiet numeric badge on Discovery Inbox when items are pending.
  - Minimal top utility bar holding only page title/breadcrumbs, global search trigger (`⌘K`), and live active-job indicator.
- **Responsive posture**: Optimize primarily for desktop (`1280px+`). On narrow screens, collapse the sidebar into a sharp slide-over drawer, stack multi-column forms, and let wide tables scroll horizontally—without separate mobile card views.

## Controls & Affordances

- **Primary button**: Solid sharp steel-blue fill (one clear primary CTA per view or drawer).
- **Secondary / toolbar buttons**: Quiet tonal surface fill (or ghost text inside toolbars) stepping up in contrast on hover; avoid boxed outlines.
- **Inputs & selects**: Subtle recessed tonal fill with a faint `1px` hairline that sharpens to steel-blue on focus, paired with a sharp `2px` offset keyboard focus ring.
- **Destructive actions**: Quiet neutral styling at rest; shift to muted coral-red only on hover or inside destructive confirmation dialogs.

## Tables, IPAM Grids, Diffs & Logs

- **Data tables**: Zero vertical column borders, sticky subtle-tonal header row with a `1px` bottom rule, ultra-faint horizontal row dividers, and clean tonal hover highlight (no zebra striping).
- **Status & tags**: Inline `6px` sharp colored square + plain text label for status; quiet low-contrast sharp tonal chips for Tags.
- **IPAM utilization**: Thin `4px` sharp horizontal bar paired with tabular numeric summary (`42 / 254 · 16%`).
- **Plan diffs**:
  - Structured resource diffs (e.g., Technitium DNS): borderless rows with a sharp `3px` left semantic bar (`+`/`~`/`-`) and monospace `old → new` values.
  - Text/Caddyfile diffs: recessed unified monospace diff pane with faint green/red line tints and line numbers.
- **Live SSE log console**: Recessed JetBrains Mono pane with subtle timestamps, severity tinting, smart auto-scroll (pauses when scrolled up), and one-click copy.

## Spatial Layers, Icons & Motion

- **Full pages**: Deep entities with sub-relations (Node detail, Subnet IPAM detail, Automation Target detail, Settings).
- **Sharp right-hand slide-over drawers**: Fast contextual workflows preserving table scroll/filters (Quick Create/Edit, Discovery Inbox promote/merge, Plan & Apply diff + live SSE logs).
- **Sharp minimal modals**: Strictly destructive confirmations, one-time API token reveal, and the `⌘K` global search palette.
- **Icons & empty states**: Restrained Lucide icons (`1.5px` stroke, `16px` inline, `18px` sidebar) paired with text labels on primary actions; clean text-only empty states with a single primary CTA (no decorative illustrations).
- **Motion & loading**: Fast utilitarian transitions (`100–150ms` fades/slides, no spring/bounce, honor `prefers-reduced-motion`); flat sharp shimmer skeletons for loading states.
