import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { MemoryRouter, useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { AppShell } from "@/App";
import { AuditLogsPage } from "@/features/audit/AuditLogsPage";
import {
  makeFaculty,
  makeStudent,
  SAMPLE_AUDIT_LOGS,
} from "@/test/msw/fixtures";
import { server } from "@/test/msw/server";
import { renderWithProviders } from "@/test/renderWithProviders";

function LocationProbe() {
  const location = useLocation();
  return <output data-testid="current-path">{location.pathname}</output>;
}

describe("AuditLogsPage", () => {
  it.each([
    ["STUDENT", makeStudent()],
    ["FACULTY", makeFaculty()],
  ])("blocks %s from /audit-logs and redirects to /", async (_role, user) => {
    server.use(http.get("*/api/v1/persons/me", () => HttpResponse.json(user)));

    render(
      <MemoryRouter initialEntries={["/audit-logs"]}>
        <LocationProbe />
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("current-path")).toHaveTextContent("/");
    });
    expect(
      screen.queryByRole("heading", { name: "Audit logs" }),
    ).not.toBeInTheDocument();
  });

  it("serializes the to date filter as the exclusive next-day local midnight in UTC", async () => {
    const origResolved = Intl.DateTimeFormat.prototype.resolvedOptions;
    const tzSpy = vi
      .spyOn(Intl.DateTimeFormat.prototype, "resolvedOptions")
      .mockImplementation(function (this: Intl.DateTimeFormat) {
        return { ...origResolved.call(this), timeZone: "Asia/Kolkata" };
      });

    try {
      const requestedUrls: URL[] = [];
      server.use(
        http.get("*/api/v1/audit-logs", ({ request }) => {
          requestedUrls.push(new URL(request.url));
          return HttpResponse.json(SAMPLE_AUDIT_LOGS);
        }),
      );

      renderWithProviders(<AuditLogsPage />);

      await screen.findByText("session.create");

      const toDateInput = screen.getByLabelText("To date");
      fireEvent.change(toDateInput, { target: { value: "2026-04-15" } });

      // 2026-04-16 00:00:00 Asia/Kolkata (UTC+05:30) === 2026-04-15T18:30:00.000Z
      await waitFor(() => {
        const matching = requestedUrls.find(
          (u) => u.searchParams.get("to") === "2026-04-15T18:30:00.000Z",
        );
        expect(matching).toBeDefined();
      });
    } finally {
      tzSpy.mockRestore();
    }
  });

  it("opens the inspector dialog, steps with J/K, and dismisses with Escape", async () => {
    renderWithProviders(<AuditLogsPage />);

    const inspectButton = await screen.findByRole("button", {
      name: "Inspect session.create record",
    });
    fireEvent.click(inspectButton);

    const dialog = await screen.findByRole("dialog", {
      name: /Audit record session\.create/i,
    });
    expect(dialog).toBeInTheDocument();
    expect(dialog).toHaveTextContent("Record 1 of 3");
    expect(dialog).toHaveTextContent("Linear Algebra Lecture 1");

    // Step forward with J
    fireEvent.keyDown(window, { key: "j" });
    await waitFor(() => {
      expect(screen.getByRole("dialog")).toHaveTextContent("Record 2 of 3");
    });
    expect(screen.getByRole("dialog")).toHaveTextContent("auth.login");
    expect(screen.getByRole("dialog")).toHaveTextContent("invalid_password");

    // Step forward again with uppercase J
    fireEvent.keyDown(window, { key: "J" });
    await waitFor(() => {
      expect(screen.getByRole("dialog")).toHaveTextContent("Record 3 of 3");
    });
    expect(screen.getByRole("dialog")).toHaveTextContent("group.update");

    // Step backward with K
    fireEvent.keyDown(window, { key: "k" });
    await waitFor(() => {
      expect(screen.getByRole("dialog")).toHaveTextContent("Record 2 of 3");
    });

    // Dismiss with Escape (Radix Dialog handles Escape on keydown)
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
  });
});
