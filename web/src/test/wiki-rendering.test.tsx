import { App } from "@/App";
import { MarkdownView } from "@/components/ui/markdown";
import type { WikiPage, WikiPageTreeItem } from "@/lib/api/client";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { server } from "./msw";

const mermaidMocks = vi.hoisted(() => ({
  moduleLoaded: vi.fn(),
  initialize: vi.fn(),
  render: vi.fn(),
}));

vi.mock("mermaid", () => {
  mermaidMocks.moduleLoaded();
  return {
    default: {
      initialize: mermaidMocks.initialize,
      render: mermaidMocks.render,
    },
  };
});

const mockEditor = {
  id: "user-admin-1",
  display_name: "Homelab Admin",
  email: "admin@homa.local",
};

function mockWikiPage(page: { id: string; title: string; slug: string; body: string }) {
  const fullPage: WikiPage = {
    id: page.id,
    title: page.title,
    slug: page.slug,
    path: page.slug,
    body: page.body,
    breadcrumbs: [{ id: page.id, title: page.title, slug: page.slug, path: page.slug }],
    child_count: 0,
    tags: [],
    mentions: [],
    last_edited_by: mockEditor,
    created_at: "2026-12-01T10:00:00Z",
    updated_at: "2026-12-03T12:00:00Z",
  };
  const treeItem: WikiPageTreeItem = {
    id: page.id,
    title: page.title,
    slug: page.slug,
    path: page.slug,
    tags: [],
    child_count: 0,
    children: [],
  };

  server.use(
    http.get("/api/v1/wiki/pages/tree", () => HttpResponse.json({ roots: [treeItem] })),
    http.get("/api/v1/wiki/pages/recent", () =>
      HttpResponse.json({
        pages: [
          {
            id: page.id,
            title: page.title,
            slug: page.slug,
            path: page.slug,
            last_edited_by: mockEditor,
            updated_at: fullPage.updated_at,
          },
        ],
      }),
    ),
    http.get("/api/v1/wiki/pages/by-path", ({ request }) => {
      const url = new URL(request.url);
      if (url.searchParams.get("path") === page.slug) {
        return HttpResponse.json(fullPage);
      }
      return HttpResponse.json({ status: 404, detail: "not found" }, { status: 404 });
    }),
  );
}

describe("Wiki richer rendering (GFM, syntax highlighting, Mermaid)", () => {
  beforeEach(() => {
    mermaidMocks.initialize.mockReset();
    mermaidMocks.render.mockReset();
    window.localStorage.removeItem("homa.theme");
  });

  it("renders GFM tables, task lists, strikethrough, and autolinks in Page view and Preview, while keeping raw HTML safe", async () => {
    const user = userEvent.setup();
    const gfmBody = [
      "| Host | VLAN |",
      "| --- | --- |",
      "| pve-01 | 10 |",
      "| nas-01 | 20 |",
      "",
      "- [x] Configure trunk port",
      "- [ ] Enable jumbo frames",
      "",
      "Legacy ~~10.0.0.1~~ replaced by https://docs.homelab.local/net",
      "",
      '<script>window.__xss = true;</script><img src="x" onerror="window.__xss = true" />',
    ].join("\n");

    mockWikiPage({
      id: "page-gfm",
      title: "VLAN Checklist",
      slug: "vlan-checklist",
      body: gfmBody,
    });

    const { container, unmount } = render(<App initialPath="/wiki/vlan-checklist" />);

    expect(await screen.findByRole("heading", { name: "VLAN Checklist" })).toBeInTheDocument();

    // Table rendered with headers and cells.
    const table = screen.getByRole("table");
    expect(within(table).getByRole("columnheader", { name: "Host" })).toBeInTheDocument();
    expect(within(table).getByRole("columnheader", { name: "VLAN" })).toBeInTheDocument();
    expect(within(table).getByRole("cell", { name: "pve-01" })).toBeInTheDocument();
    expect(within(table).getByRole("cell", { name: "nas-01" })).toBeInTheDocument();

    // Task list checkboxes.
    const checkboxes = screen.getAllByRole("checkbox");
    expect(checkboxes).toHaveLength(2);
    expect(checkboxes[0]).toBeChecked();
    expect(checkboxes[0]).toBeDisabled();
    expect(checkboxes[1]).not.toBeChecked();
    expect(checkboxes[1]).toBeDisabled();

    // Strikethrough and autolink.
    const struck = screen.getByText("10.0.0.1");
    expect(struck.tagName).toBe("DEL");
    const autolink = screen.getByRole("link", { name: "https://docs.homelab.local/net" });
    expect(autolink).toHaveAttribute("href", "https://docs.homelab.local/net");

    // Raw HTML is not executed or rendered as live script/img tags.
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("img")).toBeNull();

    unmount();

    // Preview tab in editor also renders GFM.
    render(<App initialPath="/wiki/vlan-checklist/-/edit" />);
    expect(await screen.findByRole("heading", { name: "Edit Wiki Page" })).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Preview" }));
    const previewPanel = screen.getByRole("tabpanel", { name: "Preview" });
    expect(within(previewPanel).getByRole("table")).toBeInTheDocument();
    expect(within(previewPanel).getAllByRole("checkbox")).toHaveLength(2);
    expect(within(previewPanel).getByText("10.0.0.1").tagName).toBe("DEL");
    expect(
      within(previewPanel).getByRole("link", { name: "https://docs.homelab.local/net" }),
    ).toBeInTheDocument();
  });

  it("keeps Notes MarkdownView unchanged (no GFM tables or strikethrough)", () => {
    render(<MarkdownView content={"| A | B |\n| - | - |\n| 1 | 2 |\n\n~~old~~"} />);
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(screen.queryByText("old")).not.toBeInTheDocument();
  });

  it("syntax-highlights fenced code blocks for common homelab languages", async () => {
    const codeBody = [
      "```bash",
      'echo "hello homelab"',
      "```",
      "",
      "```yaml",
      "services:",
      "  caddy:",
      "    image: caddy:2",
      "```",
      "",
      "```json",
      '{"vlan": 30, "enabled": true}',
      "```",
      "",
      "```caddyfile",
      "docs.homelab.local {",
      "  reverse_proxy 10.0.10.5:8080",
      "}",
      "```",
      "",
      "```dockerfile",
      "FROM golang:1.24-alpine",
      "RUN apk add --no-cache ca-certificates",
      "```",
      "",
      "```go",
      'package main\nfunc main() { println("ok") }',
      "```",
      "",
      "```python",
      "def ping(host: str) -> bool:\n    return True",
      "```",
    ].join("\n");

    mockWikiPage({
      id: "page-code",
      title: "Homelab Snippets",
      slug: "homelab-snippets",
      body: codeBody,
    });

    const { container } = render(<App initialPath="/wiki/homelab-snippets" />);
    expect(await screen.findByRole("heading", { name: "Homelab Snippets" })).toBeInTheDocument();

    for (const lang of ["bash", "yaml", "json", "caddyfile", "dockerfile", "go", "python"]) {
      const codeEl = container.querySelector(`pre code.language-${lang}`);
      expect(codeEl, `expected code block for ${lang}`).not.toBeNull();
      expect(codeEl).toHaveClass("hljs");
      expect(
        codeEl?.querySelectorAll("span[class^='hljs-']").length,
        `expected highlight tokens for ${lang}`,
      ).toBeGreaterThan(0);
    }

    // Pages without Mermaid blocks must not load the Mermaid module.
    expect(mermaidMocks.moduleLoaded).not.toHaveBeenCalled();
  });

  it("lazy-loads Mermaid for mermaid code blocks and follows the active theme", async () => {
    mermaidMocks.render.mockResolvedValue({
      svg: '<svg data-testid="mermaid-svg"><text>WAN to LAN</text></svg>',
    });

    const diagramBody = [
      "## Network Topology",
      "",
      "```mermaid",
      "graph LR",
      "  WAN --> Firewall --> Switch",
      "```",
    ].join("\n");

    mockWikiPage({
      id: "page-topo",
      title: "Network Topology",
      slug: "network-topology",
      body: diagramBody,
    });

    const user = userEvent.setup();
    render(<App initialPath="/wiki/network-topology" />);

    expect(await screen.findByTestId("mermaid-svg")).toBeInTheDocument();
    expect(mermaidMocks.moduleLoaded).toHaveBeenCalledTimes(1);
    expect(mermaidMocks.initialize).toHaveBeenCalledWith(
      expect.objectContaining({
        startOnLoad: false,
        securityLevel: "strict",
        suppressErrorRendering: true,
        theme: "dark",
      }),
    );
    expect(mermaidMocks.render).toHaveBeenCalledWith(
      expect.stringMatching(/^mermaid-/),
      "graph LR\n  WAN --> Firewall --> Switch",
    );

    // Switching to light theme re-renders the diagram with the light theme.
    await user.click(screen.getByRole("button", { name: /Switch to light mode/i }));
    await waitFor(() => {
      expect(mermaidMocks.initialize).toHaveBeenLastCalledWith(
        expect.objectContaining({
          theme: "default",
        }),
      );
    });
  });

  it("shows an inline error with the source when a Mermaid diagram is invalid without breaking the Page", async () => {
    mermaidMocks.render.mockRejectedValue(new Error("Parse error on line 2: unexpected token"));

    const invalidBody = [
      "Intro paragraph stays visible.",
      "",
      "```mermaid",
      "graph TD",
      "  A -->> BROKEN",
      "```",
      "",
      "Outro paragraph stays visible.",
    ].join("\n");

    mockWikiPage({
      id: "page-bad-mermaid",
      title: "Broken Diagram",
      slug: "broken-diagram",
      body: invalidBody,
    });

    render(<App initialPath="/wiki/broken-diagram" />);

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText(/Failed to render Mermaid diagram/i)).toBeInTheDocument();
    expect(within(alert).getByText(/Parse error on line 2/i)).toBeInTheDocument();
    expect(within(alert).getByText(/A -->> BROKEN/)).toBeInTheDocument();

    // Surrounding Page content is unaffected.
    expect(screen.getByText("Intro paragraph stays visible.")).toBeInTheDocument();
    expect(screen.getByText("Outro paragraph stays visible.")).toBeInTheDocument();
  });
});
