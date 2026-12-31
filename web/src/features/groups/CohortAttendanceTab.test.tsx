import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";
import type { AcademicSubBatch, CohortAttendanceResponse } from "@/api/client";
import { server } from "@/test/msw/server";
import { CohortAttendanceTab } from "./CohortAttendanceTab";

const SAMPLE_SUB_BATCHES: AcademicSubBatch[] = [
  {
    id: "sb-1",
    academic_group_id: "ag-1",
    anchor_id: "eng_aiml_s4_a_b1",
    name: "Batch A1",
    active_student_count: 10,
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
  },
];

function makeResponse(
  overrides?: Partial<CohortAttendanceResponse>,
): CohortAttendanceResponse {
  return {
    academic_group_id: "ag-1",
    academic_group_slug: "eng-aiml-s4-a",
    academic_group_label: "AIML Sem 4 A",
    unassigned_student_count: 0,
    statuses: [],
    items: [],
    total_count: 0,
    limit: 50,
    offset: 0,
    ...overrides,
  };
}

function renderTab(props?: {
  subjects?: { id: string; subject_code: string; name: string }[];
  subBatches?: AcademicSubBatch[];
}) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <CohortAttendanceTab
        slug="eng-aiml-s4-a"
        subjects={
          props?.subjects ?? [
            { id: "sub-1", subject_code: "CS401", name: "Algorithms" },
            { id: "sub-2", subject_code: "CS402", name: "Systems" },
          ]
        }
        subBatches={props?.subBatches ?? SAMPLE_SUB_BATCHES}
      />
    </QueryClientProvider>,
  );
}

describe("CohortAttendanceTab", () => {
  it("renders per-student attendance breakdown and unassigned notice", async () => {
    const payload = makeResponse({
      unassigned_student_count: 2,
      total_count: 1,
      items: [
        {
          student_id: "stu-1",
          name: "Aarav Sharma",
          email: "aarav@example.edu",
          enrollment_number: "2024AIML001",
          sub_batch_id: "sb-1",
          sub_batch_name: "Batch A1",
          sessions_conducted: 3,
          status_counts: [
            {
              status_id: "st-p",
              code: "PRESENT",
              label: "Present",
              tone: "positive",
              display_order: 1,
              count: 1,
              percentage: 34,
            },
            {
              status_id: "st-a",
              code: "ABSENT",
              label: "Absent",
              tone: "negative",
              display_order: 2,
              count: 1,
              percentage: 33,
            },
            {
              status_id: "st-m",
              code: "MEDICAL",
              label: "Medical",
              tone: "neutral",
              display_order: 3,
              count: 1,
              percentage: 33,
            },
          ],
        },
      ],
    });

    server.use(
      http.get("*/api/v1/academic-groups/eng-aiml-s4-a/attendance", () =>
        HttpResponse.json(payload),
      ),
    );

    renderTab();

    expect(await screen.findByText("Aarav Sharma")).toBeInTheDocument();
    expect(screen.getByText("2024AIML001")).toBeInTheDocument();
    expect(
      screen.getByText(
        /2 students are not assigned to a sub-batch and will only appear in whole-cohort sessions/i,
      ),
    ).toBeInTheDocument();
    expect(screen.getByText(/Conducted: 3/i)).toBeInTheDocument();
  });

  it("renders empty state when no students or sessions exist", async () => {
    server.use(
      http.get("*/api/v1/academic-groups/eng-aiml-s4-a/attendance", () =>
        HttpResponse.json(makeResponse()),
      ),
    );

    renderTab({ subBatches: [] });

    expect(
      await screen.findByText(/No students match this filter/i),
    ).toBeInTheDocument();
  });

  it("re-queries with subject_id and sub_batch_id when filters change", async () => {
    const requestedUrls: URL[] = [];
    server.use(
      http.get(
        "*/api/v1/academic-groups/eng-aiml-s4-a/attendance",
        ({ request }) => {
          requestedUrls.push(new URL(request.url));
          return HttpResponse.json(makeResponse());
        },
      ),
    );

    renderTab();

    await waitFor(() => {
      expect(requestedUrls).toHaveLength(1);
    });

    fireEvent.change(screen.getByLabelText("Subject"), {
      target: { value: "sub-1" },
    });
    await waitFor(() => {
      const last = requestedUrls[requestedUrls.length - 1];
      expect(last?.searchParams.get("subject_id")).toBe("sub-1");
    });

    fireEvent.change(screen.getByLabelText("Sub-batch"), {
      target: { value: "sb-1" },
    });
    await waitFor(() => {
      const last = requestedUrls[requestedUrls.length - 1];
      expect(last?.searchParams.get("subject_id")).toBe("sub-1");
      expect(last?.searchParams.get("sub_batch_id")).toBe("sb-1");
    });
  });
});
