import { App } from "@/App";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { server } from "./msw";

describe("Homa application shell", () => {
  it("loads in dark mode by default and displays live system health from the API", async () => {
    render(<App initialPath="/" />);

    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(
      await screen.findByRole("navigation", { name: /primary navigation/i }),
    ).toBeInTheDocument();

    expect(await screen.findByText("Operational")).toBeInTheDocument();
    expect(screen.getByText("0.1.0-test")).toBeInTheDocument();
    expect(screen.getByText("sqlite")).toBeInTheDocument();
    expect(screen.getByText("wal")).toBeInTheDocument();
    expect(screen.getByText("v1")).toBeInTheDocument();
  });

  it("toggles between dark and light themes", async () => {
    const user = userEvent.setup();
    render(<App initialPath="/" />);

    const toggle = await screen.findByRole("button", { name: /switch to light mode/i });
    await user.click(toggle);

    expect(document.documentElement.classList.contains("dark")).toBe(false);
    expect(screen.getByRole("button", { name: /switch to dark mode/i })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /switch to dark mode/i }));
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });

  it("collapses and expands the left navigation sidebar", async () => {
    const user = userEvent.setup();
    render(<App initialPath="/" />);

    const collapseButton = await screen.findByRole("button", { name: /collapse sidebar/i });
    await user.click(collapseButton);

    expect(screen.getByRole("button", { name: /expand sidebar/i })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /expand sidebar/i }));
    expect(screen.getByRole("button", { name: /collapse sidebar/i })).toBeInTheDocument();
  });

  it("renders a clean degraded state when the health endpoint fails", async () => {
    server.use(
      http.get("/api/v1/system/health", () => {
        return HttpResponse.json(
          { status: 503, title: "Service Unavailable", detail: "database offline" },
          { status: 503 },
        );
      }),
    );

    render(<App initialPath="/" />);

    expect(await screen.findByText(/system unreachable/i)).toBeInTheDocument();
    expect(screen.getByText(/database offline/i)).toBeInTheDocument();
  });
});
