import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it } from "vitest";
import type { StudentAttendanceSummaryResponse } from "@/api/client";
import { StudentAttendancePage } from "@/pages/StudentAttendancePage";
import { server } from "@/test/msw/server";

function renderPage() {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={["/attendance"]}>
        <StudentAttendancePage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("StudentAttendancePage", () => {
  it("renders attendance breakdown bar and taken-only session history links", async () => {
    const summary: StudentAttendanceSummaryResponse = {
      sessions_conducted: 4,
      status_counts: [
        {
          status_id: "s-p",
          code: "PRESENT",
          label: "Present",
          tone: "positive",
          display_order: 10,
          count: 3,
          percentage: 75,
        },
        {
          status_id: "s-a",
          code: "ABSENT",
          label: "Absent",
          tone: "negative",
          display_order: 20,
          count: 1,
          percentage: 25,
        },
      ],
      sessions: [
        {
          session_id: "sess-1",
          session_anchor_id: "TS-101",
          session_slug: "linear-algebra-1",
          group_type: "ACADEMIC",
          session_title: "Linear Algebra Lecture 1",
          started_at: "2026-12-20T09:00:00Z",
          subject_code: "MATH101",
          subject_name: "Linear Algebra",
          status: {
            id: "s-p",
            code: "PRESENT",
            label: "Present",
            tone: "positive",
          },
          note: "",
          marked_at: "2026-12-20T09:10:00Z",
        },
      ],
    };

    server.use(
      http.get("*/api/v1/students/me/attendance", () =>
        HttpResponse.json(summary),
      ),
    );

    renderPage();

    expect(
      await screen.findByText("Linear Algebra Lecture 1"),
    ).toBeInTheDocument();
    expect(screen.getByText(/75%/)).toBeInTheDocument();
    expect(screen.getByText(/25%/)).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Linear Algebra Lecture 1/i }),
    ).toHaveAttribute("href", "/sessions/linear-algebra-1");
  });

  it("renders an empty state when no attendance sessions have been taken", async () => {
    server.use(
      http.get("*/api/v1/students/me/attendance", () =>
        HttpResponse.json({
          sessions_conducted: 0,
          status_counts: [],
          sessions: [],
        }),
      ),
    );

    renderPage();

    expect(
      await screen.findByText(/No attendance recorded yet/i),
    ).toBeInTheDocument();
  });
});
