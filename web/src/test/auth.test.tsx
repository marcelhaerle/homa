import { App } from "@/App";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { type APIToken, defaultUser, server } from "./msw";

describe("Homa authentication and API tokens UI", () => {
  it("redirects to first-run setup when uninitialized and completes bootstrap", async () => {
    const user = userEvent.setup();
    let initialized = false;
    let authenticated = false;
    let submittedPayload: Record<string, unknown> | null = null;

    server.use(
      http.get("/api/v1/auth/status", () => {
        return HttpResponse.json({
          initialized,
          authenticated,
          ...(authenticated ? { user: defaultUser } : {}),
        });
      }),
      http.post("/api/v1/auth/bootstrap", async ({ request }) => {
        submittedPayload = (await request.json()) as Record<string, unknown>;
        initialized = true;
        authenticated = true;
        return HttpResponse.json({ user: defaultUser }, { status: 201 });
      }),
    );

    render(<App initialPath="/" />);

    expect(
      await screen.findByRole("heading", { name: /create initial administrator/i }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: /primary navigation/i }),
    ).not.toBeInTheDocument();

    // Mismatched passwords show validation error without calling bootstrap.
    await user.type(screen.getByLabelText(/display name/i), "Lab Operator");
    await user.type(screen.getByLabelText(/email address/i), "admin@homelab.local");
    await user.type(screen.getByLabelText(/^password$/i), "super-secret-pass");
    await user.type(screen.getByLabelText(/confirm password/i), "different-pass");
    await user.click(screen.getByRole("button", { name: /create administrator account/i }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/passwords do not match/i);
    expect(submittedPayload).toBeNull();

    // Fix confirmation and submit successfully.
    const confirmInput = screen.getByLabelText(/confirm password/i);
    await user.clear(confirmInput);
    await user.type(confirmInput, "super-secret-pass");
    await user.click(screen.getByRole("button", { name: /create administrator account/i }));

    await waitFor(() => {
      expect(submittedPayload).toEqual({
        display_name: "Lab Operator",
        email: "admin@homelab.local",
        password: "super-secret-pass",
      });
    });

    expect(await screen.findByText("Operational")).toBeInTheDocument();
    expect(screen.getByRole("navigation", { name: /primary navigation/i })).toBeInTheDocument();
  });

  it("redirects unauthenticated users to login, surfaces login errors, signs in, and signs out", async () => {
    const user = userEvent.setup();
    let authenticated = false;

    server.use(
      http.get("/api/v1/auth/status", () => {
        return HttpResponse.json({
          initialized: true,
          authenticated,
          ...(authenticated ? { user: defaultUser } : {}),
        });
      }),
      http.post("/api/v1/auth/login", async ({ request }) => {
        const body = (await request.json()) as { email: string; password: string };
        if (body.email === "admin@homelab.local" && body.password === "correct-password") {
          authenticated = true;
          return HttpResponse.json({ user: defaultUser });
        }
        return HttpResponse.json(
          {
            status: 401,
            title: "Unauthorized",
            detail: "invalid email or password",
            type: "about:blank",
          },
          { status: 401 },
        );
      }),
      http.post("/api/v1/auth/logout", () => {
        authenticated = false;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    // Navigating to a protected route redirects to Login.
    render(<App initialPath="/nodes" />);

    expect(await screen.findByRole("heading", { name: /sign in to homa/i })).toBeInTheDocument();
    expect(
      screen.queryByRole("navigation", { name: /primary navigation/i }),
    ).not.toBeInTheDocument();

    // Failed login displays inline error message.
    await user.type(screen.getByLabelText(/email address/i), "admin@homelab.local");
    await user.type(screen.getByLabelText(/password/i), "wrong-password");
    await user.click(screen.getByRole("button", { name: /^sign in$/i }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/invalid email or password/i);

    // Valid login enters the authenticated application shell.
    const passwordInput = screen.getByLabelText(/password/i);
    await user.clear(passwordInput);
    await user.type(passwordInput, "correct-password");
    await user.click(screen.getByRole("button", { name: /^sign in$/i }));

    expect(await screen.findByText("Operational")).toBeInTheDocument();
    expect(screen.getByText("Lab Operator")).toBeInTheDocument();

    // Signing out invalidates session and returns to login screen.
    await user.click(screen.getByRole("button", { name: /sign out/i }));
    expect(await screen.findByRole("heading", { name: /sign in to homa/i })).toBeInTheDocument();
  });

  it("creates a scoped API token, reveals secret once in modal, and revokes it in Settings", async () => {
    const user = userEvent.setup();
    let tokens: APIToken[] = [];
    let createPayload: Record<string, unknown> | null = null;
    let revokedID: string | null = null;

    server.use(
      http.get("/api/v1/auth/tokens", () => {
        return HttpResponse.json({ tokens });
      }),
      http.post("/api/v1/auth/tokens", async ({ request }) => {
        createPayload = (await request.json()) as Record<string, unknown>;
        const created: APIToken = {
          id: "tok-123",
          name: String(createPayload.name),
          token_prefix: "homa_secret_v",
          scopes: createPayload.scopes as string[],
          created_at: "2026-11-26T17:30:00Z",
        };
        tokens = [created, ...tokens];
        return HttpResponse.json(
          {
            token: created,
            secret: "homa_secret_value_once_only",
          },
          { status: 201 },
        );
      }),
      http.delete("/api/v1/auth/tokens/:id", ({ params }) => {
        revokedID = String(params.id);
        tokens = tokens.map((tok) =>
          tok.id === revokedID ? { ...tok, revoked_at: "2026-11-26T17:45:00Z" } : tok,
        );
        return new HttpResponse(null, { status: 204 });
      }),
    );

    render(<App initialPath="/settings" />);

    expect(await screen.findByRole("heading", { name: /api tokens/i })).toBeInTheDocument();
    expect(await screen.findByText(/no api tokens created yet/i)).toBeInTheDocument();

    // Open create token form and submit.
    await user.click(screen.getByRole("button", { name: /create api token/i }));
    await user.type(screen.getByLabelText(/token name/i), "Ansible Sync");
    await user.click(screen.getByLabelText(/^write$/i));
    await user.click(screen.getByRole("button", { name: /generate token/i }));

    await waitFor(() => {
      expect(createPayload).toEqual({
        name: "Ansible Sync",
        scopes: ["read", "write"],
      });
    });

    // One-time secret reveal modal displays the raw token once.
    const revealDialog = await screen.findByRole("dialog", { name: /api token created/i });
    expect(within(revealDialog).getByText("homa_secret_value_once_only")).toBeInTheDocument();
    expect(within(revealDialog).getByText(/will not be shown again/i)).toBeInTheDocument();

    await user.click(within(revealDialog).getByRole("button", { name: /done/i }));

    // Secret is gone from DOM; token metadata row is visible in the table.
    expect(screen.queryByText("homa_secret_value_once_only")).not.toBeInTheDocument();
    expect(await screen.findByText("Ansible Sync")).toBeInTheDocument();
    expect(screen.getByText("homa_secret_v")).toBeInTheDocument();
    expect(screen.getByText("Active")).toBeInTheDocument();

    // Revoke token via confirmation modal.
    await user.click(screen.getByRole("button", { name: /revoke ansible sync/i }));
    const confirmDialog = await screen.findByRole("dialog", { name: /revoke api token/i });
    await user.click(within(confirmDialog).getByRole("button", { name: /revoke token/i }));

    await waitFor(() => {
      expect(revokedID).toBe("tok-123");
    });

    expect(await screen.findByText("Revoked")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /revoke ansible sync/i })).not.toBeInTheDocument();
  });

  it("redirects to login when a protected API request returns 401 mid-session", async () => {
    server.use(
      http.get("/api/v1/auth/tokens", () => {
        return HttpResponse.json(
          {
            status: 401,
            title: "Unauthorized",
            detail: "authentication required",
            type: "about:blank",
          },
          { status: 401 },
        );
      }),
    );

    render(<App initialPath="/settings" />);

    expect(await screen.findByRole("heading", { name: /sign in to homa/i })).toBeInTheDocument();
  });

  it("renders the SSO sign-in button on login when OIDC is enabled while keeping local login available", async () => {
    server.use(
      http.get("/api/v1/auth/status", () => {
        return HttpResponse.json({
          initialized: true,
          authenticated: false,
          oidc: {
            enabled: true,
            display_name: "Pocket ID",
            login_url: "/api/v1/auth/oidc/login",
          },
        });
      }),
    );

    render(<App initialPath="/login" />);

    const ssoLink = await screen.findByRole("link", { name: /sign in with pocket id/i });
    expect(ssoLink).toBeInTheDocument();
    expect(ssoLink).toHaveAttribute("href", "/api/v1/auth/oidc/login");

    // Local email/password fallback stays available alongside SSO.
    expect(screen.getByLabelText(/email address/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/password/i)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^sign in$/i })).toBeInTheDocument();
  });

  it("omits the SSO button on login when OIDC is disabled and surfaces sso_error query parameter", async () => {
    server.use(
      http.get("/api/v1/auth/status", () => {
        return HttpResponse.json({
          initialized: true,
          authenticated: false,
          oidc: {
            enabled: false,
            display_name: "SSO",
          },
        });
      }),
    );

    render(<App initialPath="/login?sso_error=state+validation+failed" />);

    expect(await screen.findByRole("heading", { name: /sign in to homa/i })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /sign in with/i })).not.toBeInTheDocument();
    expect(await screen.findByRole("alert")).toHaveTextContent(/state validation failed/i);
  });

  it("configures OIDC SSO and Forward-Auth settings from the Settings Authentication tab", async () => {
    const user = userEvent.setup();
    let oidcPayload: Record<string, unknown> | null = null;
    let forwardAuthPayload: Record<string, unknown> | null = null;

    let currentSettings = {
      vault_configured: true,
      oidc: {
        enabled: false,
        display_name: "SSO",
        issuer_url: "",
        client_id: "",
        client_secret_configured: false,
        scopes: "openid profile email",
        auto_provision: true,
        default_role: "user",
      },
      forward_auth: {
        enabled: false,
        user_header: "Remote-User",
        email_header: "Remote-Email",
        name_header: "Remote-Name",
        trusted_proxy_cidrs: [] as string[],
        auto_provision: true,
        default_role: "user",
      },
    };

    server.use(
      http.get("/api/v1/auth/settings", () => {
        return HttpResponse.json(currentSettings);
      }),
      http.put("/api/v1/auth/settings/oidc", async ({ request }) => {
        oidcPayload = (await request.json()) as Record<string, unknown>;
        currentSettings = {
          ...currentSettings,
          oidc: {
            enabled: Boolean(oidcPayload.enabled),
            display_name: String(oidcPayload.display_name || "SSO"),
            issuer_url: String(oidcPayload.issuer_url || ""),
            client_id: String(oidcPayload.client_id || ""),
            client_secret_configured: Boolean(oidcPayload.client_secret),
            scopes: String(oidcPayload.scopes || "openid profile email"),
            auto_provision: Boolean(oidcPayload.auto_provision),
            default_role: String(oidcPayload.default_role || "user"),
          },
        };
        return HttpResponse.json(currentSettings.oidc);
      }),
      http.put("/api/v1/auth/settings/forward-auth", async ({ request }) => {
        forwardAuthPayload = (await request.json()) as Record<string, unknown>;
        currentSettings = {
          ...currentSettings,
          forward_auth: {
            enabled: Boolean(forwardAuthPayload.enabled),
            user_header: String(forwardAuthPayload.user_header || "Remote-User"),
            email_header: String(forwardAuthPayload.email_header || "Remote-Email"),
            name_header: String(forwardAuthPayload.name_header || "Remote-Name"),
            trusted_proxy_cidrs: (forwardAuthPayload.trusted_proxy_cidrs as string[]) ?? [],
            auto_provision: Boolean(forwardAuthPayload.auto_provision),
            default_role: String(forwardAuthPayload.default_role || "user"),
          },
        };
        return HttpResponse.json(currentSettings.forward_auth);
      }),
    );

    render(<App initialPath="/settings" />);

    await user.click(await screen.findByRole("tab", { name: /authentication/i }));

    expect(
      await screen.findByRole("heading", { name: /openid connect \(oidc\)/i }),
    ).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: /forward-auth headers/i })).toBeInTheDocument();

    // Configure OIDC provider
    await user.click(screen.getByRole("switch", { name: /enable oidc sso/i }));
    const displayNameInput = screen.getByLabelText(/provider display name/i);
    await user.clear(displayNameInput);
    await user.type(displayNameInput, "Authentik");
    await user.type(
      screen.getByLabelText(/issuer url/i),
      "https://auth.homelab.local/application/o/homa",
    );
    await user.type(screen.getByLabelText(/client id/i), "homa-web");
    await user.type(screen.getByLabelText(/client secret/i), "oidc-top-secret");
    await user.click(screen.getByRole("button", { name: /save oidc settings/i }));

    await waitFor(() => {
      expect(oidcPayload).toEqual({
        enabled: true,
        display_name: "Authentik",
        issuer_url: "https://auth.homelab.local/application/o/homa",
        client_id: "homa-web",
        client_secret: "oidc-top-secret",
        clear_client_secret: false,
        scopes: "openid profile email",
        auto_provision: true,
        default_role: "user",
      });
    });

    expect(await screen.findByText(/oidc settings saved/i)).toBeInTheDocument();

    // Configure Forward-Auth headers and trusted proxy CIDRs
    await user.click(screen.getByRole("switch", { name: /enable forward-auth/i }));
    const userHeaderInput = screen.getByLabelText(/user header/i);
    await user.clear(userHeaderInput);
    await user.type(userHeaderInput, "X-authentik-username");
    const emailHeaderInput = screen.getByLabelText(/email header/i);
    await user.clear(emailHeaderInput);
    await user.type(emailHeaderInput, "X-authentik-email");
    await user.type(screen.getByLabelText(/trusted proxy cidrs/i), "172.18.0.0/16\n10.0.10.3/32");
    await user.click(screen.getByRole("button", { name: /save forward-auth settings/i }));

    await waitFor(() => {
      expect(forwardAuthPayload).toEqual({
        enabled: true,
        user_header: "X-authentik-username",
        email_header: "X-authentik-email",
        name_header: "Remote-Name",
        trusted_proxy_cidrs: ["172.18.0.0/16", "10.0.10.3/32"],
        auto_provision: true,
        default_role: "user",
      });
    });

    expect(await screen.findByText(/forward-auth settings saved/i)).toBeInTheDocument();
  });
});
