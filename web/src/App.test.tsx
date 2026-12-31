import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { MemoryRouter, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AppShell } from "./App";
import { RouteErrorBoundary } from "./components/RouteErrorBoundary";
import { useUiStore } from "./stores/useUiStore";
import { server } from "./test/msw/server";

function LocationProbe() {
  const location = useLocation();
  return <output data-testid="current-path">{location.pathname}</output>;
}

function renderAppShell(initialEntry = "/") {
  return render(
    <MemoryRouter initialEntries={[initialEntry]}>
      <LocationProbe />
      <AppShell />
    </MemoryRouter>,
  );
}

function ThrowOnRender({ shouldThrow }: { shouldThrow: boolean }) {
  if (shouldThrow) {
    throw new Error("Boom during render");
  }
  return <p>Recovered content</p>;
}

describe("AppShell routing, error boundary, and shortcuts", () => {
  beforeEach(() => {
    window.localStorage.clear();
    useUiStore.setState({
      commandPaletteOpen: false,
      sidebarCollapsed: false,
    });
  });

  it("redirects unauthenticated visitors to /login on 401", async () => {
    server.use(
      http.get("*/api/v1/persons/me", () =>
        HttpResponse.json(
          { code: "UNAUTHORIZED", message: "Not authenticated" },
          { status: 401 },
        ),
      ),
    );

    renderAppShell("/");

    await waitFor(() => {
      expect(screen.getByTestId("current-path")).toHaveTextContent("/login");
    });
    expect(
      await screen.findByRole("heading", { name: /sign in/i }),
    ).toBeInTheDocument();
  });

  it("catches render errors inside RouteErrorBoundary and recovers on retry", () => {
    const consoleErrorSpy = vi
      .spyOn(console, "error")
      .mockImplementation(() => {});
    const onReset = vi.fn();

    try {
      const { rerender } = render(
        <RouteErrorBoundary onReset={onReset}>
          <ThrowOnRender shouldThrow />
        </RouteErrorBoundary>,
      );

      const alert = screen.getByRole("alert");
      expect(alert).toBeInTheDocument();
      expect(alert).toHaveTextContent("Boom during render");

      rerender(
        <RouteErrorBoundary onReset={onReset}>
          <ThrowOnRender shouldThrow={false} />
        </RouteErrorBoundary>,
      );
      fireEvent.click(screen.getByRole("button", { name: "Try again" }));

      expect(onReset).toHaveBeenCalledTimes(1);
      expect(screen.getByText("Recovered content")).toBeInTheDocument();
    } finally {
      consoleErrorSpy.mockRestore();
    }
  });

  it("opens and closes the command palette dialog via Cmd+K", async () => {
    renderAppShell("/");

    await screen.findByRole("navigation", { name: "Workspace" });
    expect(
      screen.queryByRole("dialog", { name: /command palette/i }),
    ).not.toBeInTheDocument();

    fireEvent.keyDown(document, { key: "k", metaKey: true });
    expect(
      await screen.findByRole("dialog", { name: /command palette/i }),
    ).toBeInTheDocument();

    fireEvent.keyDown(document, { key: "k", metaKey: true });
    await waitFor(() => {
      expect(
        screen.queryByRole("dialog", { name: /command palette/i }),
      ).not.toBeInTheDocument();
    });
  });

  it("collapses and expands the navigation rail via [", async () => {
    renderAppShell("/");

    await screen.findByRole("navigation", { name: "Workspace" });
    expect(
      screen.getByRole("button", { name: "Collapse navigation" }),
    ).toBeInTheDocument();

    fireEvent.keyDown(document, { key: "[" });
    expect(
      await screen.findByRole("button", { name: "Expand navigation" }),
    ).toBeInTheDocument();

    fireEvent.keyDown(document, { key: "[" });
    expect(
      await screen.findByRole("button", { name: "Collapse navigation" }),
    ).toBeInTheDocument();
  });

  it("redirects STUDENT from /people, hides People nav, and exposes /attendance", async () => {
    server.use(
      http.get("*/api/v1/persons/me", () =>
        HttpResponse.json({
          id: "00000000-0000-0000-0000-000000000099",
          name: "Student Viewer",
          email: "student@example.edu",
          roles: ["STUDENT"],
          active_role: "STUDENT",
          is_active: true,
          google_linked: false,
          has_password: true,
        }),
      ),
    );

    renderAppShell("/people");

    const nav = await screen.findByRole("navigation", { name: "Workspace" });
    await waitFor(() => {
      expect(screen.getByTestId("current-path")).toHaveTextContent("/");
    });
    expect(nav).not.toHaveTextContent("People");
    expect(nav).toHaveTextContent("Attendance");
  });
});
