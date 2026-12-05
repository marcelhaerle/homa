# Check Results sit behind a portable repository with configurable retention

**Check Results** are Homa's first high-volume write path (100 **Checks** at a 30s interval is about 288k rows a day). They are stored in the embedded SQLite database today, but behind a small repository interface that uses plain, portable SQL (no SQLite-only features), because a move to PostgreSQL is expected. Raw results are rolled up into hourly aggregates and pruned. Both windows are operator settings, with defaults of 48 hours raw and 90 days of rollups. A Check's current **Health** and its state transitions are kept permanently and are not pruned.

## Considered Options

- **Raw results only, one retention window**: simplest, but about 8.6M rows per 30 days that are almost never read individually. We rejected it for storage and query cost.
- **Separate time-series store** (e.g. Prometheus, VictoriaMetrics): better at this load, but it breaks the single-binary, single-volume model (see ADR 0002). We rejected it for now.
- **SQLite-specific optimisations**: faster today, but they would make the PostgreSQL migration harder, so we avoid them.
