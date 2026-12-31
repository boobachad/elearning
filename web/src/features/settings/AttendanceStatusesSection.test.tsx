import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";
import type { AttendanceStatus } from "@/api/client";
import { AttendanceStatusesSection } from "@/features/settings/AttendanceStatusesSection";
import { server } from "@/test/msw/server";

function renderSection() {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={qc}>
      <AttendanceStatusesSection />
    </QueryClientProvider>,
  );
}

describe("AttendanceStatusesSection", () => {
  it("locks system statuses active, creates custom statuses, and confirms deactivation via AlertDialog", async () => {
    let statuses: AttendanceStatus[] = [
      {
        id: "sys-present",
        code: "PRESENT",
        label: "Present",
        tone: "positive",
        display_order: 10,
        is_system: true,
        is_active: true,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
      {
        id: "custom-late",
        code: "LATE",
        label: "Late",
        tone: "warning",
        display_order: 30,
        is_system: false,
        is_active: true,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
    ];
    let patchCalled = false;

    server.use(
      http.get("*/api/v1/attendance/statuses", () =>
        HttpResponse.json({ items: statuses }),
      ),
      http.post("*/api/v1/attendance/statuses", async ({ request }) => {
        const body = (await request.json()) as {
          code: string;
          label: string;
          tone: AttendanceStatus["tone"];
          display_order?: number;
        };
        const created: AttendanceStatus = {
          id: "custom-excused",
          code: body.code,
          label: body.label,
          tone: body.tone,
          display_order: body.display_order ?? 40,
          is_system: false,
          is_active: true,
          created_at: "2026-01-01T00:00:00Z",
          updated_at: "2026-01-01T00:00:00Z",
        };
        statuses = [...statuses, created];
        return HttpResponse.json(created, { status: 201 });
      }),
      http.patch(
        "*/api/v1/attendance/statuses/:id",
        async ({ params, request }) => {
          patchCalled = true;
          const body = (await request.json()) as {
            label: string;
            tone: AttendanceStatus["tone"];
            display_order: number;
            is_active: boolean;
          };
          statuses = statuses.map((s) =>
            s.id === params.id ? { ...s, ...body } : s,
          );
          const updated = statuses.find((s) => s.id === params.id);
          return HttpResponse.json(updated);
        },
      ),
    );

    renderSection();

    const presentSwitch = await screen.findByRole("switch", {
      name: /Toggle Present active state/i,
    });
    expect(presentSwitch).toBeDisabled();

    // Toggling off custom status opens AlertDialog before firing PATCH
    const lateSwitch = screen.getByRole("switch", {
      name: /Toggle Late active state/i,
    });
    expect(lateSwitch).not.toBeDisabled();
    fireEvent.click(lateSwitch);

    expect(await screen.findByRole("alertdialog")).toHaveTextContent(
      /Deactivate "Late"/i,
    );
    expect(patchCalled).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: /^Deactivate$/i }));
    await waitFor(() => {
      expect(patchCalled).toBe(true);
    });

    // Create a new custom status
    fireEvent.change(screen.getByLabelText(/^Code$/i), {
      target: { value: "EXCUSED" },
    });
    fireEvent.change(screen.getByLabelText(/^Label$/i), {
      target: { value: "Excused" },
    });
    fireEvent.click(screen.getByRole("button", { name: /Add status/i }));

    expect(await screen.findByText("EXCUSED")).toBeInTheDocument();
  });
});
