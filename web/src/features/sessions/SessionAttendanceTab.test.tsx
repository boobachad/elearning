import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { Toaster } from "sonner";
import { describe, expect, it, vi } from "vitest";
import type { SessionAttendanceResponse } from "@/api/client";
import { SessionAttendanceTab } from "@/features/sessions/SessionAttendanceTab";
import { server } from "@/test/msw/server";

const PRESENT_ID = "11111111-1111-1111-1111-111111111111";
const ABSENT_ID = "22222222-2222-2222-2222-222222222222";
const LATE_ID = "33333333-3333-3333-3333-333333333333";

function makeAttendanceResponse(
  overrides: Partial<SessionAttendanceResponse> = {},
): SessionAttendanceResponse {
  return {
    session_id: "sess-1",
    lifecycle_state: "LIVE",
    state: "NOT_TAKEN",
    taken_at: null,
    last_updated_at: null,
    statuses: [
      {
        id: PRESENT_ID,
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
        id: ABSENT_ID,
        code: "ABSENT",
        label: "Absent",
        tone: "negative",
        display_order: 20,
        is_system: true,
        is_active: true,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
      {
        id: LATE_ID,
        code: "LATE",
        label: "Late",
        tone: "warning",
        display_order: 30,
        is_system: false,
        is_active: true,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      },
    ],
    students: [
      {
        student_id: "stu-1",
        name: "Aarav Sharma",
        email: "aarav@example.edu",
        enrollment_number: "EN-001",
        academic_group_id: "grp-a",
        academic_group_label: "CS 2026 · A",
        sub_batch_id: null,
        sub_batch_name: null,
        special_group_id: null,
        special_group_name: null,
        status_id: null,
        note: "",
        marked_at: null,
      },
      {
        student_id: "stu-2",
        name: "Diya Patel",
        email: "diya@example.edu",
        enrollment_number: "EN-002",
        academic_group_id: "grp-a",
        academic_group_label: "CS 2026 · A",
        sub_batch_id: null,
        sub_batch_name: null,
        special_group_id: null,
        special_group_name: null,
        status_id: null,
        note: "",
        marked_at: null,
      },
    ],
    ...overrides,
  };
}

function renderWithQuery(ui: React.ReactNode) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={qc}>
      {ui}
      <Toaster />
    </QueryClientProvider>,
  );
}

describe("SessionAttendanceTab", () => {
  it("optimistically marks a student, adapts bulk-mark CTA, and rolls back on 409 SESSION_LOCKED", async () => {
    let state = makeAttendanceResponse();
    let putCount = 0;

    server.use(
      http.get("*/api/v1/sessions/sess-1/attendance", () =>
        HttpResponse.json(state),
      ),
      http.put("*/api/v1/sessions/sess-1/attendance", async ({ request }) => {
        putCount += 1;
        const body = (await request.json()) as {
          marks: Array<{ student_id: string; status_id: string }>;
        };
        if (putCount === 2) {
          return HttpResponse.json(
            { code: "SESSION_LOCKED", message: "Attendance is locked." },
            { status: 409 },
          );
        }
        state = {
          ...state,
          state: "TAKEN",
          students: state.students.map((s) => {
            const m = body.marks.find(
              (item) => item.student_id === s.student_id,
            );
            return m ? { ...s, status_id: m.status_id } : s;
          }),
        };
        return HttpResponse.json(state);
      }),
    );

    renderWithQuery(
      <SessionAttendanceTab
        sessionId="sess-1"
        lifecycleState="LIVE"
        viewerRole="FACULTY"
        canEditWindow
      />,
    );

    await screen.findByText("Aarav Sharma");
    expect(
      screen.getByRole("button", { name: /Mark all Present/i }),
    ).toBeInTheDocument();

    // Tap Present for Aarav scoped via accessible radiogroup
    const [aaravGroup] = screen.getAllByRole("radiogroup", {
      name: /Attendance status for Aarav Sharma/i,
    });
    if (!aaravGroup) {
      throw new Error("Expected Aarav radiogroup");
    }
    const aaravPresent = within(aaravGroup).getByRole("radio", {
      name: /^Present$/i,
    });
    fireEvent.click(aaravPresent);

    // Bulk button adapts to remaining unmarked count (1)
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /Mark remaining Present \(1\)/i }),
      ).toBeInTheDocument();
    });

    // Second tap triggers 409 and rolls back Diya's optimistic state
    const [diyaGroup] = screen.getAllByRole("radiogroup", {
      name: /Attendance status for Diya Patel/i,
    });
    if (!diyaGroup) {
      throw new Error("Expected Diya radiogroup");
    }
    const diyaAbsent = within(diyaGroup).getByRole("radio", {
      name: /^Absent$/i,
    });
    fireEvent.click(diyaAbsent);

    await waitFor(() => {
      expect(diyaAbsent).not.toBeChecked();
    });
  });

  it("opens Admin/Management post-lock override dialog requiring a 10+ char reason", async () => {
    let submittedReason: string | undefined;
    const lockedResponse = makeAttendanceResponse({
      lifecycle_state: "LOCKED",
      state: "TAKEN",
    });

    server.use(
      http.get("*/api/v1/sessions/sess-1/attendance", () =>
        HttpResponse.json(lockedResponse),
      ),
      http.put("*/api/v1/sessions/sess-1/attendance", async ({ request }) => {
        const body = (await request.json()) as { override_reason?: string };
        submittedReason = body.override_reason;
        return HttpResponse.json(lockedResponse);
      }),
    );

    renderWithQuery(
      <SessionAttendanceTab
        sessionId="sess-1"
        lifecycleState="LOCKED"
        viewerRole="ADMIN"
        canEditWindow={false}
      />,
    );

    await screen.findByText("Aarav Sharma");
    // Clicking a radio on a LOCKED session as ADMIN opens the override dialog directly
    const firstPresent = screen.getAllByRole("radio", { name: "Present" })[0];
    if (!firstPresent) {
      throw new Error("Expected Present radio");
    }
    fireEvent.click(firstPresent);

    const textarea = await screen.findByLabelText(/Override reason/i);
    const saveBtn = screen.getByRole("button", { name: /Save override/i });
    expect(saveBtn).toBeDisabled();

    fireEvent.change(textarea, { target: { value: "short" } });
    expect(saveBtn).toBeDisabled();

    fireEvent.change(textarea, {
      target: { value: "Corrected after medical certificate verification" },
    });
    expect(saveBtn).not.toBeDisabled();
    fireEvent.click(saveBtn);

    await waitFor(() => {
      expect(submittedReason).toBe(
        "Corrected after medical certificate verification",
      );
    });
  });

  it("bulk-marks remaining Present and sends remove_student_ids when Undo toast action is clicked", async () => {
    const payloads: Array<{
      marks?: Array<{ student_id: string; status_id: string }>;
      remove_student_ids?: string[];
    }> = [];
    let state = makeAttendanceResponse();

    server.use(
      http.get("*/api/v1/sessions/sess-1/attendance", () =>
        HttpResponse.json(state),
      ),
      http.put("*/api/v1/sessions/sess-1/attendance", async ({ request }) => {
        const body = (await request.json()) as {
          marks?: Array<{ student_id: string; status_id: string }>;
          remove_student_ids?: string[];
        };
        payloads.push(body);
        if (body.remove_student_ids && body.remove_student_ids.length > 0) {
          const removeSet = new Set(body.remove_student_ids);
          const nextStudents = state.students.map((s) =>
            removeSet.has(s.student_id) ? { ...s, status_id: null } : s,
          );
          state = {
            ...state,
            state: nextStudents.some((s) => s.status_id !== null)
              ? "TAKEN"
              : "NOT_TAKEN",
            students: nextStudents,
          };
        } else if (body.marks) {
          state = {
            ...state,
            state: "TAKEN",
            students: state.students.map((s) => {
              const m = body.marks?.find(
                (item) => item.student_id === s.student_id,
              );
              return m ? { ...s, status_id: m.status_id } : s;
            }),
          };
        }
        return HttpResponse.json(state);
      }),
    );

    renderWithQuery(
      <SessionAttendanceTab
        sessionId="sess-1"
        lifecycleState="LIVE"
        viewerRole="FACULTY"
        canEditWindow
      />,
    );

    const bulkBtn = await screen.findByRole("button", {
      name: /Mark all Present/i,
    });
    fireEvent.click(bulkBtn);

    const undoBtn = await screen.findByRole("button", { name: /^Undo$/i });
    fireEvent.click(undoBtn);

    await waitFor(() => {
      expect(payloads).toHaveLength(2);
      expect(payloads[1]?.remove_student_ids).toEqual(["stu-1", "stu-2"]);
      expect(screen.getByText("Not taken")).toBeInTheDocument();
    });
  });

  it("preserves existing custom status when clicking Mark remaining Present (N)", async () => {
    const payloads: Array<{
      marks?: Array<{ student_id: string; status_id: string }>;
    }> = [];
    const base = makeAttendanceResponse({
      state: "TAKEN",
      statuses: [
        ...makeAttendanceResponse().statuses,
        {
          id: "status-late",
          code: "LATE",
          label: "Late",
          tone: "warning",
          display_order: 3,
          is_system: false,
          is_active: true,
          created_at: "2026-06-01T00:00:00Z",
          updated_at: "2026-06-01T00:00:00Z",
        },
      ],
      students: [
        {
          student_id: "stu-1",
          name: "Aarav Shah",
          email: "aarav@demo.edu",
          enrollment_number: "CS001",
          academic_group_id: "ag-1",
          academic_group_label: "ENG / CSE / S4 / A",
          sub_batch_id: null,
          sub_batch_name: null,
          status_id: "status-late",
          note: "",
          marked_at: "2026-06-01T10:00:00Z",
        },
        {
          student_id: "stu-2",
          name: "Diya Desai",
          email: "diya@demo.edu",
          enrollment_number: "CS002",
          academic_group_id: "ag-1",
          academic_group_label: "ENG / CSE / S4 / A",
          sub_batch_id: null,
          sub_batch_name: null,
          status_id: null,
          note: "",
          marked_at: null,
        },
      ],
    });

    server.use(
      http.get("*/api/v1/sessions/sess-1/attendance", () =>
        HttpResponse.json(base),
      ),
      http.put("*/api/v1/sessions/sess-1/attendance", async ({ request }) => {
        const body = (await request.json()) as {
          marks?: Array<{ student_id: string; status_id: string }>;
        };
        payloads.push(body);
        return HttpResponse.json({
          ...base,
          students: base.students.map((s) =>
            s.student_id === "stu-2"
              ? { ...s, status_id: "11111111-1111-1111-1111-111111111111" }
              : s,
          ),
        });
      }),
    );

    renderWithQuery(
      <SessionAttendanceTab
        sessionId="sess-1"
        lifecycleState="LIVE"
        viewerRole="FACULTY"
        canEditWindow
      />,
    );

    const remainingBtn = await screen.findByRole("button", {
      name: /Mark remaining Present \(1\)/i,
    });
    fireEvent.click(remainingBtn);

    await waitFor(() => {
      expect(payloads).toHaveLength(1);
      expect(payloads[0]?.marks).toEqual([
        {
          student_id: "stu-2",
          status_id: "11111111-1111-1111-1111-111111111111",
          note: "",
        },
      ]);
    });
  });

  it("handles rapid concurrent taps without clobbering optimistic state", async () => {
    let getCount = 0;
    let putCount = 0;
    const base = makeAttendanceResponse();
    const serverState = new Map<string, string>(
      base.students.map((s) => [s.student_id, PRESENT_ID]),
    );
    const deferredResolvers: Array<() => void> = [];

    const buildServerPayload = () => ({
      ...base,
      state: "TAKEN" as const,
      students: base.students.map((s) => ({
        ...s,
        status_id: serverState.get(s.student_id) ?? PRESENT_ID,
      })),
    });

    server.use(
      http.get("*/api/v1/sessions/sess-1/attendance", () => {
        getCount += 1;
        return HttpResponse.json(buildServerPayload());
      }),
      http.put("*/api/v1/sessions/sess-1/attendance", async ({ request }) => {
        putCount += 1;
        const body = (await request.json()) as {
          marks?: Array<{ student_id: string; status_id: string }>;
        };
        await new Promise<void>((resolve) => {
          deferredResolvers.push(resolve);
        });
        for (const mark of body.marks ?? []) {
          serverState.set(mark.student_id, mark.status_id);
        }
        return HttpResponse.json(buildServerPayload());
      }),
    );

    renderWithQuery(
      <SessionAttendanceTab
        sessionId="sess-1"
        lifecycleState="LIVE"
        viewerRole="FACULTY"
        canEditWindow
      />,
    );

    const [aaravGroup] = await screen.findAllByRole("radiogroup", {
      name: /Attendance status for Aarav Sharma/i,
    });
    const [diyaGroup] = await screen.findAllByRole("radiogroup", {
      name: /Attendance status for Diya Patel/i,
    });
    expect(aaravGroup).toBeDefined();
    expect(diyaGroup).toBeDefined();
    const aaravAbsent = aaravGroup
      ? within(aaravGroup).getByRole("radio", { name: /^Absent$/i })
      : null;
    const diyaAbsent = diyaGroup
      ? within(diyaGroup).getByRole("radio", { name: /^Absent$/i })
      : null;
    expect(aaravAbsent).not.toBeNull();
    expect(diyaAbsent).not.toBeNull();
    expect(getCount).toBe(1);

    // Fire both rapid taps before either PUT resolves
    if (aaravAbsent) fireEvent.click(aaravAbsent);
    if (diyaAbsent) fireEvent.click(diyaAbsent);

    await waitFor(() => {
      expect(putCount).toBe(2);
      expect(deferredResolvers).toHaveLength(2);
    });
    expect(aaravAbsent).toBeChecked();
    expect(diyaAbsent).toBeChecked();

    // Resolve PUT #2 first while PUT #1 is still in-flight:
    // isMutating({ mutationKey }) is 2, so onSettled MUST NOT trigger a premature GET refetch.
    deferredResolvers[1]?.();
    await new Promise((resolve) => setTimeout(resolve, 25));
    expect(getCount).toBe(1);
    expect(aaravAbsent).toBeChecked();
    expect(diyaAbsent).toBeChecked();

    // Resolve PUT #1 (last in-flight mutation): onSettled now refetches cleanly and preserves both marks.
    deferredResolvers[0]?.();
    await waitFor(() => {
      expect(getCount).toBe(2);
      expect(aaravAbsent).toBeChecked();
      expect(diyaAbsent).toBeChecked();
    });
  });

  it("smooth-centers the focused row on J/K only when outside the comfort band and ignores mouse hover", async () => {
    const scrollSpy = vi
      .spyOn(Element.prototype, "scrollIntoView")
      .mockImplementation(() => {});
    const origInnerHeight = window.innerHeight;
    Object.defineProperty(window, "innerHeight", {
      configurable: true,
      value: 900,
    });

    try {
      server.use(
        http.get("*/api/v1/sessions/sess-1/attendance", () =>
          HttpResponse.json(makeAttendanceResponse()),
        ),
      );

      renderWithQuery(
        <SessionAttendanceTab
          sessionId="sess-1"
          lifecycleState="LIVE"
          viewerRole="FACULTY"
          canEditWindow
        />,
      );

      const aaravRow = (await screen.findByText("Aarav Sharma")).closest("li");
      const diyaRow = screen.getByText("Diya Patel").closest("li");
      expect(aaravRow).not.toBeNull();
      expect(diyaRow).not.toBeNull();

      // Mouse hover updates focus without scrolling the viewport
      if (diyaRow) fireEvent.mouseEnter(diyaRow);
      expect(scrollSpy).not.toHaveBeenCalled();

      // Row comfortably inside viewport (140px .. 702px) does not trigger scroll
      if (aaravRow) {
        vi.spyOn(aaravRow, "getBoundingClientRect").mockReturnValue({
          top: 300,
          bottom: 364,
          left: 0,
          right: 800,
          width: 800,
          height: 64,
          x: 0,
          y: 300,
          toJSON: () => ({}),
        });
      }
      fireEvent.keyDown(window, { key: "k" });
      expect(scrollSpy).not.toHaveBeenCalled();

      // Row near bottom edge triggers smooth centering
      if (diyaRow) {
        vi.spyOn(diyaRow, "getBoundingClientRect").mockReturnValue({
          top: 760,
          bottom: 824,
          left: 0,
          right: 800,
          width: 800,
          height: 64,
          x: 0,
          y: 760,
          toJSON: () => ({}),
        });
      }
      fireEvent.keyDown(window, { key: "j" });
      expect(scrollSpy).toHaveBeenCalledTimes(1);
      expect(scrollSpy.mock.instances[0]).toBe(diyaRow);
      expect(scrollSpy).toHaveBeenLastCalledWith({
        block: "center",
        behavior: "smooth",
      });

      // Key-repeat uses instant scroll so holding J/K never lags
      fireEvent.keyDown(window, { key: "j", repeat: true });
      expect(scrollSpy).toHaveBeenCalledTimes(2);
      expect(scrollSpy).toHaveBeenLastCalledWith({
        block: "center",
        behavior: "auto",
      });
    } finally {
      Object.defineProperty(window, "innerHeight", {
        configurable: true,
        value: origInnerHeight,
      });
      scrollSpy.mockRestore();
    }
  });
});
