import { App } from "@/App";
import { server } from "@/test/msw";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

const baseNode = {
  id: "node-1",
  name: "pve-core",
  node_type: "bare_metal",
  status: "active",
  parent_node_id: null,
  parent_node_name: "",
  notes: "Plain markdown notes only.",
  tags: [],
  ip_allocations: [],
  services: [],
  child_nodes: [],
  ancestors: [],
  dns_records: [],
  proxy_routes: [],
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
};

const sampleBacklinks = [
  {
    id: "page-arch",
    title: "Architecture Overview",
    slug: "architecture-overview",
    path: "architecture-overview",
    updated_at: "2026-12-02T10:00:00Z",
  },
  {
    id: "page-runbook",
    title: "Backup Runbook",
    slug: "backup-runbook",
    path: "ops/backup-runbook",
    updated_at: "2026-12-03T10:00:00Z",
  },
];

describe("Entity Wiki Backlinks, New Page Pre-fill & Delete Warning", () => {
  it("shows Wiki Backlinks on an Entity detail page and pre-fills Mention on New page about this", async () => {
    const user = userEvent.setup();
    server.use(
      http.get("/api/v1/nodes/node-1", () => HttpResponse.json(baseNode)),
      http.get("/api/v1/wiki/backlinks/node/node-1", () =>
        HttpResponse.json({ pages: sampleBacklinks }),
      ),
    );

    render(<App initialPath="/nodes/node-1" />);

    expect(await screen.findByRole("heading", { name: "pve-core" })).toBeInTheDocument();

    const wikiHeading = await screen.findByRole("heading", { name: "Wiki (2)" });
    const wikiSection = wikiHeading.closest("section");
    expect(wikiSection).not.toBeNull();
    const scoped = within(wikiSection as HTMLElement);

    const archLink = scoped.getByRole("link", { name: /Architecture Overview/i });
    expect(archLink).toHaveAttribute("href", "/wiki/architecture-overview");
    const runbookLink = scoped.getByRole("link", { name: /Backup Runbook/i });
    expect(runbookLink).toHaveAttribute("href", "/wiki/ops/backup-runbook");

    // Clicking "New page about this" opens the new-Page form with title and Mention pre-filled.
    await user.click(scoped.getByRole("link", { name: /New page about this/i }));

    expect(await screen.findByRole("heading", { name: "New Wiki Page" })).toBeInTheDocument();
    expect(screen.getByLabelText("Title")).toHaveValue("pve-core");

    const editor = await screen.findByLabelText("Markdown Content");
    expect(editor.textContent).toContain("[[node:node-1|pve-core]]");
  });

  it("shows empty state in Wiki section when an Entity has no Backlinks", async () => {
    server.use(
      http.get("/api/v1/nodes/node-2", () =>
        HttpResponse.json({ ...baseNode, id: "node-2", name: "pve-spare" }),
      ),
      http.get("/api/v1/wiki/backlinks/node/node-2", () => HttpResponse.json({ pages: [] })),
    );

    render(<App initialPath="/nodes/node-2" />);

    expect(await screen.findByRole("heading", { name: "pve-spare" })).toBeInTheDocument();
    expect(await screen.findByText("No wiki pages mention this node yet.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /New page about this/i })).toBeInTheDocument();
  });

  it("shows Wiki Backlinks and navigates from New page about this inside a deep-linked Entity drawer", async () => {
    const user = userEvent.setup();
    const dnsZone = {
      id: "zone-1",
      name: "lab.internal",
      default_ttl: 300,
      notes: "",
      tags: [],
      record_count: 1,
      impacted_record_count: 0,
      created_at: "2026-12-01T10:00:00Z",
      updated_at: "2026-12-01T10:00:00Z",
    };

    const dnsRecord = {
      id: "rec-1",
      zone_id: "zone-1",
      zone_name: "lab.internal",
      record_type: "A",
      name: "pve-core",
      fqdn: "pve-core.lab.internal",
      value: "10.0.10.20",
      resolved_value: "10.0.10.20",
      last_resolved_value: "10.0.10.20",
      ip_changed: false,
      effective_ttl: 300,
      managed: true,
      notes: "",
      created_at: "2026-12-01T10:00:00Z",
      updated_at: "2026-12-01T10:00:00Z",
    };

    server.use(
      http.get("/api/v1/dns/zones", () =>
        HttpResponse.json({
          items: [dnsZone],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/dns/records", () =>
        HttpResponse.json({
          items: [dnsRecord],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/dns/records/rec-1", () => HttpResponse.json(dnsRecord)),
      http.get("/api/v1/wiki/backlinks/dns_record/rec-1", () =>
        HttpResponse.json({
          pages: [
            {
              id: "page-dns",
              title: "DNS Architecture",
              slug: "dns-architecture",
              path: "network/dns-architecture",
              updated_at: "2026-12-03T10:00:00Z",
            },
          ],
        }),
      ),
    );

    render(<App initialPath="/dns?tab=records&record=rec-1" />);

    const drawer = await screen.findByRole("dialog", { name: "Edit pve-core.lab.internal" });
    expect(await within(drawer).findByRole("heading", { name: "Wiki (1)" })).toBeInTheDocument();

    const blLink = within(drawer).getByRole("link", { name: /DNS Architecture/i });
    expect(blLink).toHaveAttribute("href", "/wiki/network/dns-architecture");

    const newPageLink = within(drawer).getByRole("link", { name: /New page about this/i });
    await user.click(newPageLink);

    expect(await screen.findByRole("heading", { name: "New Wiki Page" })).toBeInTheDocument();
    expect(screen.getByLabelText("Title")).toHaveValue("pve-core.lab.internal");
    const editor = await screen.findByLabelText("Markdown Content");
    expect(editor.textContent).toContain("[[dns_record:rec-1|A pve-core.lab.internal]]");
  });

  it("shows Mentioned on N pages warning with links in delete modal and still allows delete", async () => {
    const user = userEvent.setup();
    let deleted = false;

    server.use(
      http.get("/api/v1/nodes/node-1", () => HttpResponse.json(baseNode)),
      http.get("/api/v1/wiki/backlinks/node/node-1", () =>
        HttpResponse.json({ pages: sampleBacklinks }),
      ),
      http.delete("/api/v1/nodes/node-1", () => {
        deleted = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    render(<App initialPath="/nodes/node-1" />);

    expect(await screen.findByRole("heading", { name: "pve-core" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Delete" }));

    const dialog = await screen.findByRole("dialog", { name: "Delete Node" });
    expect(await within(dialog).findByText("Mentioned on 2 pages")).toBeInTheDocument();
    expect(within(dialog).getByRole("link", { name: /Architecture Overview/i })).toHaveAttribute(
      "href",
      "/wiki/architecture-overview",
    );
    expect(within(dialog).getByRole("link", { name: /Backup Runbook/i })).toHaveAttribute(
      "href",
      "/wiki/ops/backup-runbook",
    );

    // Confirming still proceeds with the deletion.
    const confirmButton = within(dialog).getByRole("button", { name: "Delete Node" });
    expect(confirmButton).toBeEnabled();
    await user.click(confirmButton);

    await screen.findByRole("heading", { level: 2, name: "Nodes" });
    expect(deleted).toBe(true);
  });
});
