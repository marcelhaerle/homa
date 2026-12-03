# 08: Backlinks on Entities & Delete Warning

**What to build:** The Wiki shows up from the inventory side. Every **Entity**'s detail view (or drawer, for types without a detail page) gets a **Wiki** section listing the Pages that mention it (its **Backlinks**) and a **"New page about this"** button that opens a new Page with a Mention of that Entity already in it. Deleting an Entity that has Backlinks shows "Mentioned on N pages" with the list in the confirmation. This is informational and never blocks the delete; the Mentions then render as deleted chips. Start by prefactoring the duplicated per-page delete confirmation modals into one shared component that can show the warning.

**Blocked by:** 07: Every Entity Type Mentionable

**Status:** ready-for-agent

- [ ] Prefactor: Entity delete confirmations use one shared confirmation component, with no behavior change. Existing delete tests stay green.
- [ ] REST API exposes Backlinks for any mentionable Entity by type and ID, driven by the mentionable registry and the Mention index rather than per-type code.
- [ ] Every Entity detail page (Node, Subnet, IP Allocation, Service, DNS Zone) and every Entity drawer for types without a detail page (DNS Record, Proxy Route, Automation Target) shows a Wiki section with its Backlinks, or an empty state.
- [ ] "New page about this" opens the new-Page screen with the body pre-filled with a Mention of the Entity, and a suggested title based on the Entity's name.
- [ ] Every Entity delete confirmation shows "Mentioned on N pages" and links to those Pages when N > 0. The delete still proceeds when confirmed.
- [ ] **Notes** stay plain Markdown: they don't support Mentions and don't contribute Backlinks.
- [ ] HTTP-boundary Go tests cover Backlinks for several Entity types and that deleting a mentioned Entity succeeds and leaves the Mention reported as deleted.
- [ ] Vitest + MSW tests cover the Wiki section on an Entity detail page and in a drawer, "New page about this" pre-filling the Mention, and the delete warning listing the Pages.
