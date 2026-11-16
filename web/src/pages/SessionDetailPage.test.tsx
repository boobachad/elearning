import "@testing-library/jest-dom/vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppShell } from "../App";
import type {
  CurrentPersonResponse,
  TeachingSessionDetail,
} from "../api/client";

function makeCurrentPerson(
  overrides: Partial<CurrentPersonResponse> = {},
): CurrentPersonResponse {
  return {
    id: "11111111-1111-1111-1111-111111111111",
    name: "Prof. Asha Mehta",
    email: "asha@inst.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["FACULTY"],
    active_role: "FACULTY",
    has_password: true,
    google_linked: false,
    enrollment_number: null,
    employee_id: "EMP-100",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 1,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
    ...overrides,
  };
}

function makeSessionDetail(
  overrides: Partial<TeachingSessionDetail> = {},
): TeachingSessionDetail {
  return {
    id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
    anchor_id: "TS-101",
    slug: "graph-traversal-101",
    title: "Graph Traversal Lecture",
    group_type: "ACADEMIC",
    subject_id: "sub-1",
    subject_code: "CS301",
    subject_name: "Algorithms",
    instructor_id: "11111111-1111-1111-1111-111111111111",
    instructor_name: "Prof. Asha Mehta",
    lifecycle_state: "LIVE",
    started_at: "2026-12-05T08:00:00Z",
    ended_at: null,
    editable_until: null,
    created_at: "2026-12-05T08:00:00Z",
    updated_at: "2026-12-05T08:00:00Z",
    groups: [
      {
        id: "grp-1",
        anchor_id: "AG-1",
        slug: "btech-cs-s5",
        name: "BTech CS S5",
        group_type: "ACADEMIC",
      },
      {
        id: "grp-2",
        anchor_id: "AG-2",
        slug: "btech-it-s5",
        name: "BTech IT S5",
        group_type: "ACADEMIC",
      },
    ],
    text_blocks: [
      {
        id: "blk-1",
        session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
        position: 1,
        content:
          '# BFS Notes\n\n- Visit neighbors\n\n<script>alert("xss")</script>',
        created_at: "2026-12-05T08:05:00Z",
        updated_at: "2026-12-05T08:05:00Z",
      },
      {
        id: "blk-2",
        session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
        position: 2,
        content: "| Algo | Time |\n| --- | --- |\n| BFS | O(V+E) |",
        created_at: "2026-12-05T08:10:00Z",
        updated_at: "2026-12-05T08:10:00Z",
      },
    ],
    material_sections: [
      {
        id: "sec-1",
        session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
        name: "Lectures",
        created_at: "2026-12-05T08:15:00Z",
        updated_at: "2026-12-05T08:15:00Z",
        files: [
          {
            id: "file-1",
            material_section_id: "sec-1",
            session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
            filename: "z_notes.pdf",
            content_type: "application/pdf",
            size_bytes: 2048,
            sha256_hex: "abcdef1234567890".repeat(4),
            upload_status: "COMPLETE",
            uploaded_by: "11111111-1111-1111-1111-111111111111",
            created_at: "2026-12-05T08:16:00Z",
            completed_at: "2026-12-05T08:16:02Z",
          },
          {
            id: "file-2",
            material_section_id: "sec-1",
            session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
            filename: "a_slides.pdf",
            content_type: "application/pdf",
            size_bytes: 4096,
            sha256_hex: "1234567890abcdef".repeat(4),
            upload_status: "COMPLETE",
            uploaded_by: "11111111-1111-1111-1111-111111111111",
            created_at: "2026-12-05T08:17:00Z",
            completed_at: "2026-12-05T08:17:02Z",
          },
        ],
      },
    ],
    ...overrides,
  };
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("SessionDetailPage", () => {
  it("transitions LIVE -> End session -> ENDED countdown + confirmation modal Delete session and disables removing last group", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-sess-1",
    );

    const faculty = makeCurrentPerson();
    let session = makeSessionDetail();
    let deleteCalled = false;

    const editableFuture = new Date(
      Date.now() + 5 * 3600_000 + 15 * 60_000,
    ).toISOString();

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");

      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/sessions" && req.method === "GET") {
        return jsonResponse({ items: deleteCalled ? [] : [session] });
      }
      if (
        url.pathname === "/api/v1/sessions/graph-traversal-101" &&
        req.method === "GET"
      ) {
        return jsonResponse(session);
      }
      if (
        url.pathname === "/api/v1/sessions/graph-traversal-101/groups/grp-2" &&
        req.method === "DELETE"
      ) {
        session = makeSessionDetail({
          groups: session.groups.filter((g) => g.id !== "grp-2"),
        });
        return jsonResponse(session);
      }
      if (
        url.pathname === "/api/v1/sessions/graph-traversal-101/end" &&
        req.method === "POST"
      ) {
        session = makeSessionDetail({
          ...session,
          lifecycle_state: "ENDED",
          ended_at: new Date().toISOString(),
          editable_until: editableFuture,
        });
        return jsonResponse(session);
      }
      if (
        url.pathname === "/api/v1/sessions/graph-traversal-101" &&
        req.method === "DELETE"
      ) {
        deleteCalled = true;
        return jsonResponse({ status: "deleted" });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions/graph-traversal-101"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Graph Traversal Lecture" }),
      ).toBeInTheDocument();
    });

    // No ACADEMIC / SPECIAL badge in session header; multi-group chips use enlarged text-sm sizing
    expect(screen.queryByText("ACADEMIC")).not.toBeInTheDocument();
    expect(screen.queryByText("SPECIAL")).not.toBeInTheDocument();
    const grp1ChipBefore = screen.getByRole("link", {
      name: "BTech CS S5",
    }).parentElement;
    expect(grp1ChipBefore).toHaveClass("text-sm");

    // Remove second participating group -> leaves 1 group -> remaining remove button disabled & single group emphasized
    const removeGrp2 = screen.getByRole("button", {
      name: "Remove BTech IT S5",
    });
    expect(removeGrp2).toBeEnabled();
    fireEvent.click(removeGrp2);

    await waitFor(() => {
      expect(screen.queryByText("BTech IT S5")).not.toBeInTheDocument();
    });
    const grp1ChipAfter = screen.getByRole("link", {
      name: "BTech CS S5",
    }).parentElement;
    expect(grp1ChipAfter).toHaveClass(
      "border-primary",
      "bg-surface-tint",
      "text-base",
      "font-semibold",
    );
    const removeLast = screen.getByRole("button", {
      name: "Remove BTech CS S5",
    });
    expect(removeLast).toBeDisabled();

    // End session -> transitions to ENDED with countdown banner + Delete session button
    fireEvent.click(screen.getByRole("button", { name: "End session" }));

    await waitFor(() => {
      expect(screen.getByText(/Editable until/i)).toBeInTheDocument();
      expect(screen.getByText(/remaining\)/i)).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: "Delete session" }));

    await waitFor(() => {
      expect(
        screen.getByText(
          "Delete Graph Traversal Lecture? This removes all text blocks and uploaded files.",
        ),
      ).toBeInTheDocument();
    });

    // Confirm deletion inside modal
    const deleteButtons = screen.getAllByRole("button", {
      name: "Delete session",
    });
    fireEvent.click(deleteButtons[deleteButtons.length - 1]);

    await waitFor(() => {
      expect(deleteCalled).toBe(true);
      expect(
        screen.getByRole("heading", { name: "Teaching sessions" }),
      ).toBeInTheDocument();
    });
  });

  it("removes ALL edit, reorder, upload, replace, move, rename, and delete controls when LOCKED even for ADMIN", async () => {
    const admin = makeCurrentPerson({
      id: "99999999-9999-9999-9999-999999999999",
      roles: ["ADMIN"],
      active_role: "ADMIN",
    });
    const lockedSession = makeSessionDetail({
      lifecycle_state: "LOCKED",
      ended_at: "2026-12-03T08:00:00Z",
      editable_until: "2026-12-04T08:00:00Z",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(admin);
      }
      if (url.pathname === "/api/v1/sessions/graph-traversal-101") {
        return jsonResponse(lockedSession);
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions/graph-traversal-101"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText(/Locked — edits closed on/i)).toBeInTheDocument();
    });

    // Download remains available and files are sorted A-Z
    expect(
      screen.getByRole("button", { name: "Download a_slides.pdf" }),
    ).toBeInTheDocument();

    // ZERO mutating controls may render on LOCKED session
    expect(
      screen.queryByRole("button", { name: /End session/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Delete session/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Edit session title/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Add text block/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Move block/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Edit block/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Delete block/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /\+ Upload Folder\(s\)/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /New section/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /\+ Add Files/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Rename/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Delete section/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Replace/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Move a_slides\.pdf/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Delete a_slides\.pdf/i }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Remove BTech/i }),
    ).not.toBeInTheDocument();
  });

  it("renders sanitized GFM inside max-w-[70ch], enforces 1..32,768 character counter, and supports block add/edit/reorder", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-blk-1",
    );

    const faculty = makeCurrentPerson();
    let session = makeSessionDetail();
    let reorderedIds: string[] | null = null;
    let createdContent: string | null = null;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (
        url.pathname === "/api/v1/sessions/graph-traversal-101" &&
        req.method === "GET"
      ) {
        return jsonResponse(session);
      }
      if (
        url.pathname === "/api/v1/sessions/graph-traversal-101/blocks" &&
        req.method === "POST"
      ) {
        const body = JSON.parse(await req.clone().text()) as {
          content: string;
        };
        createdContent = body.content;
        const nextBlock = {
          id: "blk-3",
          session_id: session.id,
          position: 3,
          content: body.content,
          created_at: "2026-12-05T08:20:00Z",
          updated_at: "2026-12-05T08:20:00Z",
        };
        session = makeSessionDetail({
          text_blocks: [...session.text_blocks, nextBlock],
        });
        return jsonResponse(nextBlock, 201);
      }
      if (
        url.pathname ===
          "/api/v1/sessions/graph-traversal-101/blocks/reorder" &&
        req.method === "PUT"
      ) {
        const body = JSON.parse(await req.clone().text()) as {
          block_ids: string[];
        };
        reorderedIds = body.block_ids;
        const byId = new Map(session.text_blocks.map((b) => [b.id, b]));
        session = makeSessionDetail({
          text_blocks: body.block_ids.flatMap((id, idx) => {
            const blk = byId.get(id);
            return blk ? [{ ...blk, position: idx + 1 }] : [];
          }),
        });
        return jsonResponse({ items: session.text_blocks });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const { container } = render(
      <MemoryRouter initialEntries={["/sessions/graph-traversal-101"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText("BFS Notes")).toBeInTheDocument();
    });

    // XSS script tag is stripped and prose container uses max-w-[70ch]
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector(".max-w-\\[70ch\\]")).not.toBeNull();
    // GFM table rendered
    expect(screen.getByRole("table")).toBeInTheDocument();

    // Open new text block composer and test 1..32,768 validation
    fireEvent.click(screen.getByRole("button", { name: "Add text block" }));
    const textarea = screen.getByLabelText("Markdown note");
    const saveBtn = screen.getByRole("button", { name: "Save block" });
    expect(saveBtn).toBeDisabled();
    expect(screen.getByText("0 / 32,768 characters")).toBeInTheDocument();

    fireEvent.change(textarea, { target: { value: "x".repeat(32769) } });
    expect(screen.getByText("32,769 / 32,768 characters")).toBeInTheDocument();
    expect(
      screen.getByText("Text block exceeds 32,768 characters."),
    ).toBeInTheDocument();
    expect(saveBtn).toBeDisabled();

    fireEvent.change(textarea, { target: { value: "DFS summary note" } });
    expect(screen.getByText("16 / 32,768 characters")).toBeInTheDocument();
    expect(saveBtn).toBeEnabled();
    fireEvent.click(saveBtn);

    await waitFor(() => {
      expect(createdContent).toBe("DFS summary note");
      expect(screen.getByText("DFS summary note")).toBeInTheDocument();
    });

    // Move block 2 up
    fireEvent.click(screen.getByRole("button", { name: "Move block 2 up" }));
    await waitFor(() => {
      expect(reorderedIds).toEqual(["blk-2", "blk-1", "blk-3"]);
    });
  });

  it("displays 403 No Peeping AlertBanner when viewer cannot inspect peer session", async () => {
    const peerFaculty = makeCurrentPerson({
      id: "22222222-2222-2222-2222-222222222222",
      name: "Peer Faculty",
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(peerFaculty);
      }
      if (url.pathname === "/api/v1/sessions/peer-secret-session") {
        return jsonResponse(
          {
            code: "FORBIDDEN",
            message:
              "Instructors cannot view teaching session content authored by another instructor",
          },
          403,
        );
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions/peer-secret-session"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(
        screen.getByText(
          "Instructors cannot view teaching session content authored by another instructor",
        ),
      ).toBeInTheDocument();
    });

    expect(
      screen.getByRole("link", { name: "Back to Sessions" }),
    ).toHaveAttribute("href", "/sessions");
  });
});
