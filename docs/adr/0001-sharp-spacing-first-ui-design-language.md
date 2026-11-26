---
status: accepted
---

# Sharp, Spacing-First UI Design Language

Homa overrides shadcn/ui's default rounded, bordered-card styling in favor of a strictly zero-radius (`0px`), tonal-stepping, spacing-first visual language backed by self-hosted readable typography (Inter + JetBrains Mono). Homelab inventory, IPAM grids, diffs, and logs are information-dense surfaces where nested borders, box shadows, and rounded cards add visual noise without aiding scannability, while self-hosting fonts guarantees identical rendering in air-gapped homelabs with zero external CDN requests.

## Considered Options

- **Stock shadcn/ui (rounded corners + bordered cards + pill badges)**: Fast default setup, but produces visually noisy boxed layouts across dense NetBox-style tables and dashboard views.
- **Pure flat monochrome canvas with native OS fonts**: Minimal bundle weight, but weaker hierarchy between navigation/panels/overlays and inconsistent typography across Linux, macOS, and Windows browsers.

## Consequences

- Every UI primitive (including buttons, inputs, drawers, modals, tags, toggle switches, utilization bars, and `6px` square status indicators) must enforce `0px` border radius; future contributors must not introduce stock `rounded-*` shadcn defaults or boxed card wrappers around flat sections.
- Visual separation relies on 2–3 subtle neutral surface steps and generous section spacing (`24–32px`), reserving faint `1px` hairlines strictly for functional boundaries (inputs, table headers/rows, active tabs, drawers, and diff panes).
- Inter and JetBrains Mono font assets are bundled inside the embedded frontend build so the binary makes zero external font requests.
