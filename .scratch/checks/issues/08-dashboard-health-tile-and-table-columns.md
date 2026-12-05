# 08: Dashboard Health tile and table columns

**What to build:** Operators see monitoring status at a glance: on the Home Dashboard and in the Node and Service tables.

**Blocked by:** 06: Linked Entities, Entity Health and suggestions

**Status:** ready-for-agent

- [ ] The dashboard summary API and page include a Health tile with counts of Healthy, Unhealthy and Paused Checks and a list of currently Unhealthy Checks linking to their detail pages.
- [ ] The tile updates live when Health changes, as the existing dashboard cards do.
- [ ] The Node and Service tables have a Health column showing the derived Entity Health.
- [ ] Go tests at the HTTP boundary cover the dashboard aggregation and the Entity Health in list responses; frontend tests cover the tile and the columns.
