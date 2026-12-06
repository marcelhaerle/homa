import { App } from "@/App";
import type {
  InventorySubnet,
  JobLogEntry,
  JobRun,
  ScanFinding,
  ScanProfile,
  ScanRun,
} from "@/lib/api/client";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";
import { server } from "./msw";

class MockEventSource {
  static instances: MockEventSource[] = [];
  readonly url: string;
  closed = false;
  onopen: ((ev: Event) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  private listeners = new Map<string, Set<(ev: MessageEvent) => void>>();

  constructor(url: string) {
    this.url = url;
    MockEventSource.instances.push(this);
  }

  addEventListener(type: string, listener: (ev: MessageEvent) => void) {
    const existing = this.listeners.get(type) ?? new Set();
    existing.add(listener);
    this.listeners.set(type, existing);
  }

  removeEventListener(type: string, listener: (ev: MessageEvent) => void) {
    this.listeners.get(type)?.delete(listener);
  }

  emit(type: string, payload: unknown) {
    const ev = new MessageEvent(type, { data: JSON.stringify(payload) });
    for (const listener of this.listeners.get(type) ?? []) {
      listener(ev);
    }
  }

  close() {
    this.closed = true;
  }
}

const originalEventSource = globalThis.EventSource;

afterEach(() => {
  MockEventSource.instances = [];
  if (originalEventSource) {
    globalThis.EventSource = originalEventSource;
  } else {
    // @ts-expect-error restore test global
    globalThis.EventSource = undefined;
  }
});

const labSubnet: InventorySubnet = {
  id: "sub-lan-1",
  name: "Core Lab VLAN",
  cidr: "10.0.10.0/24",
  ip_version: 4,
  vlan_id: 10,
  gateway: "10.0.10.1",
  count_dhcp_pool: false,
  description: "",
  notes: "",
  utilization: {
    allocated_count: 12,
    occupied_count: "12",
    total_usable: "254",
    available_count: "241",
    utilization_percent: 4.7,
    dhcp_allocated_count: 0,
  },
  tags: [],
  created_at: "2026-11-28T08:00:00Z",
  updated_at: "2026-11-28T08:00:00Z",
};

describe("Scans page — profile configuration, manual trigger, and live SSE progress", () => {
  it("allows creating, editing, and deleting a Scan Profile with subnet, explicit CIDR, ports, and cron", async () => {
    const profiles: ScanProfile[] = [];

    server.use(
      http.get("/api/v1/subnets", ({ request }) => {
        const url = new URL(request.url);
        const pageSize = Number(url.searchParams.get("page_size") ?? "25");
        if (pageSize > 100) {
          return HttpResponse.json({ detail: "page_size exceeds max 100" }, { status: 422 });
        }
        return HttpResponse.json({
          items: [labSubnet],
          total: 1,
          page: 1,
          page_size: pageSize,
          total_pages: 1,
        });
      }),
      http.get("/api/v1/discovery/profiles", () => HttpResponse.json({ profiles })),
      http.post("/api/v1/discovery/profiles", async ({ request }) => {
        const body = (await request.json()) as {
          name: string;
          description?: string;
          subnet_ids?: string[];
          cidrs?: string[];
          ports?: number[];
          icmp_ping?: boolean;
          concurrency?: number;
          timeout_ms?: number;
          cron_expr?: string;
          enabled?: boolean;
        };
        const created: ScanProfile = {
          id: "prof-1",
          name: body.name,
          description: body.description,
          provider_type: "pure_go_active",
          subnet_ids: body.subnet_ids ?? [],
          subnets: (body.subnet_ids ?? []).includes(labSubnet.id)
            ? [{ id: labSubnet.id, name: labSubnet.name, cidr: labSubnet.cidr }]
            : [],
          cidrs: body.cidrs ?? [],
          ports: body.ports ?? [80, 443],
          icmp_ping: body.icmp_ping ?? true,
          concurrency: body.concurrency ?? 64,
          timeout_ms: body.timeout_ms ?? 1500,
          cron_expr: body.cron_expr,
          enabled: body.enabled ?? true,
          schedule_id: body.cron_expr ? "sched-1" : undefined,
          next_run_at: body.cron_expr ? "2026-11-29T09:15:00Z" : undefined,
          last_run_status: "never",
          created_at: "2026-11-29T09:00:00Z",
          updated_at: "2026-11-29T09:00:00Z",
        };
        profiles.push(created);
        return HttpResponse.json(created, { status: 201 });
      }),
      http.patch("/api/v1/discovery/profiles/:id", async ({ params, request }) => {
        const idx = profiles.findIndex((p) => p.id === params.id);
        const body = (await request.json()) as Partial<ScanProfile>;
        profiles[idx] = {
          ...profiles[idx],
          ...body,
          updated_at: "2026-11-29T09:05:00Z",
        };
        return HttpResponse.json(profiles[idx]);
      }),
      http.delete("/api/v1/discovery/profiles/:id", ({ params }) => {
        const idx = profiles.findIndex((p) => p.id === params.id);
        if (idx >= 0) {
          profiles.splice(idx, 1);
        }
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const user = userEvent.setup();
    render(<App initialPath="/scans" />);

    expect(await screen.findByText(/no scan profiles configured/i)).toBeInTheDocument();

    // Open New Scan Profile drawer.
    await user.click(screen.getByRole("button", { name: /new scan profile/i }));
    const drawer = await screen.findByRole("dialog", { name: /new scan profile/i });

    // ICMP Ping Discovery switch defaults to enabled.
    const icmpSwitch = within(drawer).getByRole("switch", { name: /icmp ping discovery/i });
    expect(icmpSwitch).toBeChecked();

    await user.type(within(drawer).getByLabelText(/profile name/i), "Core Homelab Sweep");
    await user.click(
      within(drawer).getByRole("checkbox", { name: /select subnet core lab vlan/i }),
    );
    await user.type(within(drawer).getByLabelText(/explicit cidrs/i), "10.0.20.1/32");
    await user.click(within(drawer).getByRole("button", { name: /every 15m/i }));
    await user.click(within(drawer).getByRole("button", { name: /create profile/i }));

    // Verify created profile appears in table with subnet + CIDR + cron + ICMP Ping indicator.
    const profilesSection = screen.getByRole("region", { name: /scan profiles/i });
    expect(await within(profilesSection).findByText("Core Homelab Sweep")).toBeInTheDocument();
    expect(within(profilesSection).getByText("ICMP Ping")).toBeInTheDocument();
    expect(within(profilesSection).getByText("Core Lab VLAN (10.0.10.0/24)")).toBeInTheDocument();
    expect(within(profilesSection).getByText("10.0.20.1/32")).toBeInTheDocument();
    expect(within(profilesSection).getByText("*/15 * * * *")).toBeInTheDocument();

    // Edit profile name and disable ICMP Ping.
    await user.click(
      within(profilesSection).getByRole("button", { name: /edit core homelab sweep/i }),
    );
    const editDrawer = await screen.findByRole("dialog", { name: /edit scan profile/i });
    const editIcmpSwitch = within(editDrawer).getByRole("switch", { name: /icmp ping discovery/i });
    expect(editIcmpSwitch).toBeChecked();
    await user.click(editIcmpSwitch);
    expect(editIcmpSwitch).not.toBeChecked();
    const nameInput = within(editDrawer).getByLabelText(/profile name/i);
    await user.clear(nameInput);
    await user.type(nameInput, "Core Lab Nightly");
    await user.click(within(editDrawer).getByRole("button", { name: /save profile/i }));

    expect(await within(profilesSection).findByText("Core Lab Nightly")).toBeInTheDocument();
    expect(within(profilesSection).getByText("ICMP Off")).toBeInTheDocument();

    // Reopen edit drawer and verify saved icmp_ping=false is reflected.
    await user.click(
      within(profilesSection).getByRole("button", { name: /edit core lab nightly/i }),
    );
    const reopenedDrawer = await screen.findByRole("dialog", { name: /edit scan profile/i });
    expect(
      within(reopenedDrawer).getByRole("switch", { name: /icmp ping discovery/i }),
    ).not.toBeChecked();
    await user.click(within(reopenedDrawer).getByRole("button", { name: /cancel/i }));

    // Delete profile via confirmation modal.
    await user.click(
      within(profilesSection).getByRole("button", { name: /delete core lab nightly/i }),
    );
    const modal = await screen.findByRole("dialog", { name: /delete scan profile/i });
    await user.click(within(modal).getByRole("button", { name: /delete profile/i }));

    expect(await screen.findByText(/no scan profiles configured/i)).toBeInTheDocument();
  });

  it("triggers a manual scan, streams live SSE host/port progress and logs, and displays fingerprinted findings", async () => {
    // @ts-expect-error install test EventSource double
    globalThis.EventSource = MockEventSource;

    const profile: ScanProfile = {
      id: "prof-live-1",
      name: "Homelab Apps Scan",
      provider_type: "pure_go_active",
      subnet_ids: [labSubnet.id],
      subnets: [{ id: labSubnet.id, name: labSubnet.name, cidr: labSubnet.cidr }],
      cidrs: [],
      ports: [22, 3000, 8006, 8123],
      icmp_ping: true,
      concurrency: 32,
      timeout_ms: 1500,
      enabled: true,
      last_run_status: "never",
      created_at: "2026-11-29T08:00:00Z",
      updated_at: "2026-11-29T08:00:00Z",
    };

    const runningJob: JobRun = {
      id: "job-scan-1",
      job_type: "network_scan",
      status: "running",
      target_type: "scan_profile",
      target_id: profile.id,
      target_name: profile.name,
      trigger_source: "manual",
      triggered_by_name: "Lab Operator",
      progress_completed: 0,
      progress_total: 4,
      queued_at: "2026-11-29T09:00:00Z",
      started_at: "2026-11-29T09:00:01Z",
      created_at: "2026-11-29T09:00:00Z",
      updated_at: "2026-11-29T09:00:01Z",
    };

    let currentScanRun: ScanRun = {
      id: "scan-run-1",
      profile_id: profile.id,
      profile_name: profile.name,
      provider_type: "pure_go_active",
      job_run_id: runningJob.id,
      status: "running",
      trigger_source: "manual",
      triggered_by_name: "Lab Operator",
      targets: ["10.0.10.0/24"],
      ports: [22, 3000, 8006, 8123],
      hosts_total: 4,
      hosts_checked: 0,
      live_hosts: 0,
      ports_total: 16,
      ports_checked: 0,
      open_ports: 0,
      findings_count: 0,
      started_at: "2026-11-29T09:00:01Z",
      created_at: "2026-11-29T09:00:00Z",
      updated_at: "2026-11-29T09:00:01Z",
    };

    let currentFindings: ScanFinding[] = [];
    const scanRuns: ScanRun[] = [];

    server.use(
      http.get("/api/v1/discovery/profiles", () => HttpResponse.json({ profiles: [profile] })),
      http.get("/api/v1/discovery/runs", () =>
        HttpResponse.json({
          items: scanRuns,
          total: scanRuns.length,
          page: 1,
          page_size: 25,
          total_pages: scanRuns.length > 0 ? 1 : 0,
        }),
      ),
      http.post("/api/v1/discovery/profiles/:id/run", () => {
        scanRuns.splice(0, scanRuns.length, currentScanRun);
        return HttpResponse.json(
          {
            scan_run: currentScanRun,
            job_run: runningJob,
          },
          { status: 202 },
        );
      }),
      http.get("/api/v1/jobs/:id", () =>
        HttpResponse.json({
          run: runningJob,
          logs: [],
        }),
      ),
      http.get("/api/v1/discovery/runs/:id", () =>
        HttpResponse.json({
          run: currentScanRun,
          findings: currentFindings,
        }),
      ),
    );

    const user = userEvent.setup();
    render(<App initialPath="/scans" />);

    const profilesSection = await screen.findByRole("region", { name: /scan profiles/i });
    expect(await within(profilesSection).findByText("Homelab Apps Scan")).toBeInTheDocument();

    // Trigger manual scan -> opens live SSE ScanRunDrawer immediately.
    await user.click(within(profilesSection).getByRole("button", { name: /run scan/i }));
    const drawer = await screen.findByRole("dialog", { name: /scan · homelab apps scan/i });

    await waitFor(() => {
      expect(
        MockEventSource.instances.some((es) => es.url === "/api/v1/jobs/job-scan-1/events"),
      ).toBe(true);
    });
    const es = MockEventSource.instances.find(
      (inst) => inst.url === "/api/v1/jobs/job-scan-1/events",
    );
    expect(es).toBeDefined();

    // Emit live unprivileged fallback log + host/port progress over SSE.
    const fallbackLog: JobLogEntry = {
      id: 1,
      run_id: runningJob.id,
      level: "warn",
      message:
        "Active discovery mode: tcp_connect (CAP_NET_RAW unavailable; falling back to concurrent TCP connect discovery).",
      fields: {
        discovery_mode: "tcp_connect",
        discovery_mode_reason:
          "CAP_NET_RAW unavailable; falling back to concurrent TCP connect discovery",
        hosts_total: 4,
        hosts_checked: 2,
        live_hosts: 1,
        ports_total: 16,
        ports_checked: 8,
        open_ports: 2,
      },
      created_at: "2026-11-29T09:00:02Z",
    };

    act(() => {
      es?.emit("log", fallbackLog);
      es?.emit("progress", {
        ...runningJob,
        progress_completed: 2,
        progress_total: 4,
        updated_at: "2026-11-29T09:00:02Z",
      });
    });

    expect(await within(drawer).findByText("TCP Connect")).toBeInTheDocument();
    expect(within(drawer).queryByText(/tcp connect \(unprivileged\)/i)).not.toBeInTheDocument();
    expect(
      within(drawer).getByText(
        "CAP_NET_RAW unavailable; falling back to concurrent TCP connect discovery",
      ),
    ).toBeInTheDocument();
    expect(within(drawer).getByText("2 / 4")).toBeInTheDocument();

    // Now transition scan run to succeeded with persisted Proxmox + Grafana findings.
    currentFindings = [
      {
        id: "find-1",
        scan_run_id: currentScanRun.id,
        profile_id: profile.id,
        provider_type: "pure_go_active",
        ip_address: "10.0.10.5",
        mac_address: "52:54:00:aa:bb:01",
        hostnames: ["pve-01.homelab.local"],
        discovery_method: "tcp_connect",
        rtt_ms: 4,
        tls_sans: ["pve-01.homelab.local", "pve.internal"],
        primary_app: "Proxmox VE",
        open_ports: [
          {
            port: 8006,
            protocol: "tcp",
            scheme: "https",
            url: "https://10.0.10.5:8006",
            http: {
              status_code: 200,
              title: "pve-01 - Proxmox Virtual Environment",
              favicon_hash: "sha256:abcdef0123456789",
            },
            app_fingerprint: {
              app_type: "proxmox",
              app_name: "Proxmox VE",
              confidence: "high",
            },
          },
          {
            port: 3000,
            protocol: "tcp",
            scheme: "http",
            url: "http://10.0.10.5:3000",
            http: {
              status_code: 200,
              title: "Grafana",
            },
            app_fingerprint: {
              app_type: "grafana",
              app_name: "Grafana",
              confidence: "high",
            },
          },
        ],
        discovered_at: "2026-11-29T09:00:03Z",
      },
    ];
    currentScanRun = {
      ...currentScanRun,
      status: "succeeded",
      discovery_mode: "tcp_connect",
      discovery_mode_reason:
        "CAP_NET_RAW unavailable; falling back to concurrent TCP connect discovery",
      hosts_checked: 4,
      live_hosts: 1,
      ports_checked: 16,
      open_ports: 2,
      findings_count: 1,
      finished_at: "2026-11-29T09:00:04Z",
      updated_at: "2026-11-29T09:00:04Z",
    };

    act(() => {
      es?.emit("status", {
        ...runningJob,
        status: "succeeded",
        progress_completed: 4,
        progress_total: 4,
        finished_at: "2026-11-29T09:00:04Z",
        updated_at: "2026-11-29T09:00:04Z",
      });
    });

    // Verify structured findings render with IP, MAC, TLS SANs, favicon hash, and fingerprinted apps.
    expect(await within(drawer).findByText("10.0.10.5")).toBeInTheDocument();
    expect(within(drawer).getByText("52:54:00:aa:bb:01")).toBeInTheDocument();
    expect(within(drawer).getByText("Proxmox VE")).toBeInTheDocument();
    expect(within(drawer).getByText("Grafana")).toBeInTheDocument();
    expect(
      within(drawer).getByText(/SANs: pve-01\.homelab\.local, pve\.internal/),
    ).toBeInTheDocument();
    expect(within(drawer).getByText(/favicon sha256:abcdef0123456789/)).toBeInTheDocument();
    expect(es?.closed).toBe(true);
  });

  it("displays configured TCP Connect runs cleanly with their informational reason", async () => {
    const profile: ScanProfile = {
      id: "prof-tcp-1",
      name: "Firewalled DMZ",
      provider_type: "pure_go_active",
      subnet_ids: [],
      subnets: [],
      cidrs: ["10.0.99.0/28"],
      ports: [80, 443],
      icmp_ping: false,
      concurrency: 32,
      timeout_ms: 1500,
      enabled: true,
      last_run_status: "succeeded",
      created_at: "2026-12-06T09:00:00Z",
      updated_at: "2026-12-06T09:00:00Z",
    };

    const run: ScanRun = {
      id: "scan-run-tcp-1",
      profile_id: profile.id,
      profile_name: profile.name,
      provider_type: "pure_go_active",
      status: "succeeded",
      trigger_source: "manual",
      triggered_by_name: "Lab Operator",
      discovery_mode: "tcp_connect",
      discovery_mode_reason:
        "ICMP Ping disabled on scan profile; discovering hosts via TCP connect across configured ports",
      targets: ["10.0.99.0/28"],
      ports: [80, 443],
      hosts_total: 14,
      hosts_checked: 14,
      live_hosts: 2,
      ports_total: 28,
      ports_checked: 28,
      open_ports: 3,
      findings_count: 2,
      started_at: "2026-12-06T09:01:00Z",
      finished_at: "2026-12-06T09:01:05Z",
      created_at: "2026-12-06T09:01:00Z",
      updated_at: "2026-12-06T09:01:05Z",
    };

    server.use(
      http.get("/api/v1/discovery/profiles", () => HttpResponse.json({ profiles: [profile] })),
      http.get("/api/v1/discovery/runs", () =>
        HttpResponse.json({
          items: [run],
          total: 1,
          page: 1,
          page_size: 25,
          total_pages: 1,
        }),
      ),
      http.get("/api/v1/discovery/runs/:id", () =>
        HttpResponse.json({
          run,
          findings: [],
        }),
      ),
    );

    const user = userEvent.setup();
    render(<App initialPath="/scans" />);

    const runsSection = await screen.findByRole("region", { name: /scan runs/i });
    expect(await within(runsSection).findByText("TCP Connect")).toBeInTheDocument();
    expect(
      within(runsSection).queryByText(/tcp connect \(unprivileged\)/i),
    ).not.toBeInTheDocument();

    await user.click(within(runsSection).getByRole("button", { name: /inspect/i }));
    const drawer = await screen.findByRole("dialog", { name: /scan · firewalled dmz/i });
    expect(within(drawer).getByText("TCP Connect")).toBeInTheDocument();
    expect(
      within(drawer).getByText(
        "ICMP Ping disabled on scan profile; discovering hosts via TCP connect across configured ports",
      ),
    ).toBeInTheDocument();
  });

  it("supports creating a Ping Only profile via the preset button, editing ports to/from ping-only, and blocks empty ports when ICMP Ping is disabled", async () => {
    const profiles: ScanProfile[] = [];
    const createPayloads: Array<Record<string, unknown>> = [];
    const patchPayloads: Array<Record<string, unknown>> = [];

    server.use(
      http.get("/api/v1/discovery/profiles", () => HttpResponse.json({ profiles })),
      http.post("/api/v1/discovery/profiles", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        createPayloads.push(body);
        const created: ScanProfile = {
          id: `prof-${profiles.length + 1}`,
          name: String(body.name ?? ""),
          provider_type: "pure_go_active",
          subnet_ids: [],
          subnets: [],
          cidrs: (body.cidrs as string[]) ?? [],
          ports: (body.ports as number[]) ?? [],
          icmp_ping: Boolean(body.icmp_ping ?? true),
          concurrency: 64,
          timeout_ms: 1500,
          enabled: true,
          last_run_status: "never",
          created_at: "2026-12-06T10:00:00Z",
          updated_at: "2026-12-06T10:00:00Z",
        };
        profiles.push(created);
        return HttpResponse.json(created, { status: 201 });
      }),
      http.patch("/api/v1/discovery/profiles/:id", async ({ params, request }) => {
        const idx = profiles.findIndex((p) => p.id === params.id);
        const body = (await request.json()) as Record<string, unknown>;
        patchPayloads.push(body);
        profiles[idx] = {
          ...profiles[idx],
          ...(body as Partial<ScanProfile>),
          updated_at: "2026-12-06T10:05:00Z",
        };
        return HttpResponse.json(profiles[idx]);
      }),
    );

    const user = userEvent.setup();
    render(<App initialPath="/scans" />);

    expect(await screen.findByText(/no scan profiles configured/i)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /new scan profile/i }));
    const drawer = await screen.findByRole("dialog", { name: /new scan profile/i });

    await user.type(within(drawer).getByLabelText(/profile name/i), "IoT Liveness Scan");
    await user.type(within(drawer).getByLabelText(/explicit cidrs/i), "10.0.30.0/24");

    // Disable ICMP Ping first, then click Ping Only preset -> clears TCP ports AND re-enables ICMP Ping.
    const icmpSwitch = within(drawer).getByRole("switch", { name: /icmp ping discovery/i });
    await user.click(icmpSwitch);
    expect(icmpSwitch).not.toBeChecked();
    expect(
      within(drawer).getByText(/at least one tcp port is required when icmp ping is disabled/i),
    ).toBeInTheDocument();

    await user.click(within(drawer).getByRole("button", { name: /ping only/i }));
    expect(icmpSwitch).toBeChecked();
    expect(within(drawer).getByLabelText(/tcp ports/i)).toHaveValue("");
    expect(within(drawer).getByText("Ping-only")).toBeInTheDocument();

    // Now disable ICMP Ping with empty ports -> client-side validation blocks submission.
    await user.click(icmpSwitch);
    expect(icmpSwitch).not.toBeChecked();
    await user.click(within(drawer).getByRole("button", { name: /create profile/i }));

    expect(await within(drawer).findByRole("alert")).toHaveTextContent(
      /at least one tcp port is required/i,
    );
    expect(createPayloads).toHaveLength(0);

    // Re-enable ICMP Ping via Ping Only preset and submit -> sends explicit ports: [] with icmp_ping: true.
    await user.click(within(drawer).getByRole("button", { name: /ping only/i }));
    await user.click(within(drawer).getByRole("button", { name: /create profile/i }));

    const profilesSection = screen.getByRole("region", { name: /scan profiles/i });
    expect(await within(profilesSection).findByText("IoT Liveness Scan")).toBeInTheDocument();
    expect(within(profilesSection).getByText("Ping Only")).toBeInTheDocument();

    expect(createPayloads).toHaveLength(1);
    expect(createPayloads[0]).toMatchObject({
      name: "IoT Liveness Scan",
      icmp_ping: true,
      ports: [],
    });

    // Edit existing ping-only profile to restore TCP ports, then clear back to Ping Only.
    await user.click(
      within(profilesSection).getByRole("button", { name: /edit iot liveness scan/i }),
    );
    const editDrawer = await screen.findByRole("dialog", { name: /edit scan profile/i });
    expect(within(editDrawer).getByText("Ping-only")).toBeInTheDocument();
    const portsInput = within(editDrawer).getByLabelText(/tcp ports/i);
    await user.type(portsInput, "22, 443");
    expect(within(editDrawer).getByText("2 TCP ports")).toBeInTheDocument();
    await user.click(within(editDrawer).getByRole("button", { name: /save profile/i }));

    expect(await within(profilesSection).findByText("2 TCP ports")).toBeInTheDocument();
    expect(patchPayloads[0]).toMatchObject({ icmp_ping: true, ports: [22, 443] });

    await user.click(
      within(profilesSection).getByRole("button", { name: /edit iot liveness scan/i }),
    );
    const editDrawerAgain = await screen.findByRole("dialog", { name: /edit scan profile/i });
    await user.click(within(editDrawerAgain).getByRole("button", { name: /ping only/i }));
    await user.click(within(editDrawerAgain).getByRole("button", { name: /save profile/i }));

    expect(await within(profilesSection).findByText("Ping Only")).toBeInTheDocument();
    expect(patchPayloads[1]).toMatchObject({ icmp_ping: true, ports: [] });
  });
});
