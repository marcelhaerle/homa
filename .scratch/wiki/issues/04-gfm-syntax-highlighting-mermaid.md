# 04: Richer Rendering: GFM, Syntax Highlighting & Mermaid

**What to build:** Wiki **Pages** render the way homelab documentation needs: GitHub-flavored Markdown (tables, task lists, strikethrough, autolinks), syntax-highlighted fenced code blocks for configs and commands, and **Mermaid** code blocks drawn as diagrams for network topologies and flows. Mermaid is lazy-loaded and bundled into the embedded SPA, so it works air-gapped with no CDN.

**Blocked by:** 01: Pages, Tree & Paths (Tracer Bullet)

**Status:** ready-for-agent

- [x] The Page view and Preview render GFM: tables, task lists, strikethrough, and autolinks.
- [x] Fenced code blocks with a language tag are syntax-highlighted using colors that fit the existing dark/light themes. Common homelab languages (bash, yaml, json, Caddyfile/nginx-style config, Dockerfile, Go, Python) are covered.
- [x] ```` ```mermaid ```` blocks render as diagrams. The Mermaid library loads only when a Page contains a Mermaid block, is served from the binary (no external requests), and follows the active theme.
- [x] An invalid Mermaid diagram shows an inline error with the source, rather than breaking the Page.
- [x] Rendering stays safe: raw HTML in Markdown is not executed, matching how Notes rendering works today.
- [x] **Notes** rendering on Entities is unchanged.
- [x] Vitest + MSW tests cover a GFM table and task list, a highlighted code block, a Mermaid block rendering through the lazy-loaded path (Mermaid mocked at its import boundary), and the invalid-diagram fallback.
