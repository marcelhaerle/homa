# Mentions store the target's ID plus a label snapshot, not a name

A **Mention** in a **Page**'s Markdown is stored as `[[<type>:<id>|<label>]]`, for example `[[node:01HX…|pve01]]`. It is not stored as a bare name like `[[node:pve01]]`. Most **Entity** types have no unique name: Services repeat across Nodes (`ssh`), IP Allocations are only unique per Subnet, DNS Records share names across record types and zones, and Discovery promotion creates Nodes named after possibly duplicate hostnames. Name-based Mentions would also break, or force every Page to be rewritten, whenever an Entity is renamed.

The ID is the real reference, so the rendered chip always shows the target's current name. The label keeps the raw source readable and acts as the last-known name when the target is deleted, in which case the Mention renders as a deleted chip and is never removed. Authors never type IDs; the editor inserts Mentions through `[[`/`@` autocomplete.

## Considered Options

- **Make names unique and mention by name**: rejected for the reasons above. It would also force artificial composite names onto Services and IP Allocations.
- **ID only** (`[[node:01HX…]]`): rejected because the raw Markdown would be unreadable, and deleted targets would have no name to show.
