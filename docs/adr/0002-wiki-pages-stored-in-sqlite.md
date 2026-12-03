# Wiki Pages are stored in SQLite, not as Markdown files on disk

Wiki **Pages** live in the embedded SQLite database next to the inventory, not as `.md` files in a data directory. That keeps Homa a single binary with a single volume, so one backup covers everything. It also means full-text search can run on the same engine (FTS5), and **Mentions** of inventory entities can be stored as real, checkable references instead of fragile text that drifts when files change outside the app.

## Considered Options

- **Markdown files on disk** (e.g. `/data/wiki/*.md`): you could edit them in your own editor and keep them in git. We rejected it because files can drift from entity IDs, there would be a second thing to back up and keep consistent, and search would need its own index. A Markdown export can be added later if people need portability.
