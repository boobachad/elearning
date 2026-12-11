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

const pdfjsMock = vi.hoisted(() => {
  const renderCancel = vi.fn();
  const pageCleanup = vi.fn();
  const docCleanup = vi.fn(async () => undefined);
  const loadingDestroy = vi.fn(async () => undefined);
  const render = vi.fn(() => ({
    promise: Promise.resolve(),
    cancel: renderCancel,
  }));
  const getViewport = vi.fn(({ scale }: { scale: number }) => ({
    width: 600 * scale,
    height: 800 * scale,
  }));
  const getPage = vi.fn(async (_pageNumber: number) => ({
    getViewport,
    render,
    cleanup: pageCleanup,
  }));
  const getDocument = vi.fn(() => ({
    promise: Promise.resolve({
      numPages: 2,
      getPage,
      cleanup: docCleanup,
    }),
    destroy: loadingDestroy,
  }));
  const GlobalWorkerOptions = { workerSrc: "" };
  class RenderingCancelledException extends Error {
    constructor(message = "Rendering cancelled") {
      super(message);
      this.name = "RenderingCancelledException";
    }
  }
  return {
    GlobalWorkerOptions,
    RenderingCancelledException,
    getDocument,
    getPage,
    getViewport,
    render,
    renderCancel,
    pageCleanup,
    docCleanup,
    loadingDestroy,
  };
});

vi.mock("pdfjs-dist", () => ({
  GlobalWorkerOptions: pdfjsMock.GlobalWorkerOptions,
  RenderingCancelledException: pdfjsMock.RenderingCancelledException,
  getDocument: pdfjsMock.getDocument,
}));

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
  vi.useRealTimers();
  try {
    window.sessionStorage.clear();
  } catch {
    // Ignore storage unavailability in restricted test environments.
  }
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
        return jsonResponse({
          items: deleteCalled ? [] : [session],
          total_count: deleteCalled ? 0 : 1,
        });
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

    await waitFor(
      () => {
        expect(
          screen.getByRole("heading", { name: "Graph Traversal Lecture" }),
        ).toBeInTheDocument();
      },
      { timeout: 3000 },
    );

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

    await waitFor(
      () => {
        expect(
          screen.getByText(/Locked — edits closed on/i),
        ).toBeInTheDocument();
      },
      { timeout: 3000 },
    );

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

    await waitFor(
      () => {
        expect(screen.getByText("BFS Notes")).toBeInTheDocument();
      },
      { timeout: 3000 },
    );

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

    await waitFor(
      () => {
        expect(
          screen.getByText(
            "Instructors cannot view teaching session content authored by another instructor",
          ),
        ).toBeInTheDocument();
      },
      { timeout: 3000 },
    );

    expect(
      screen.getByRole("link", { name: "Back to Sessions" }),
    ).toHaveAttribute("href", "/sessions");
  });

  it("renders Newsreader reading sheet, 'In this session' jump pill for >=3 blocks, and isolated CountdownClock", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const now = new Date("2026-12-06T10:00:00Z");
    vi.setSystemTime(now);

    const faculty = makeCurrentPerson();
    const endedSession = makeSessionDetail({
      lifecycle_state: "ENDED",
      ended_at: "2026-12-06T09:00:00Z",
      editable_until: "2026-12-06T10:00:45Z",
      text_blocks: [
        {
          id: "blk-1",
          session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
          position: 1,
          content: "# Graph Basics\n\nIntro",
          created_at: "2026-12-05T08:05:00Z",
          updated_at: "2026-12-05T08:05:00Z",
        },
        {
          id: "blk-2",
          session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
          position: 2,
          content: "## Shortest Paths\n\nDijkstra",
          created_at: "2026-12-05T08:06:00Z",
          updated_at: "2026-12-05T08:06:00Z",
        },
        {
          id: "blk-3",
          session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
          position: 3,
          content: "## Minimum Spanning Trees\n\nKruskal",
          created_at: "2026-12-05T08:07:00Z",
          updated_at: "2026-12-05T08:07:00Z",
        },
      ],
    });

    let detailFetches = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/sessions/graph-traversal-101") {
        detailFetches += 1;
        return jsonResponse(endedSession);
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions/graph-traversal-101"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const h1 = await screen.findByRole(
      "heading",
      { name: "Graph Traversal Lecture", level: 1 },
      { timeout: 3000 },
    );
    expect(h1).toHaveClass("font-display");

    // Sticky sub-nav links exist
    expect(
      screen.getByRole("link", { name: /Session notes \(3\)/i }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Materials \(1\)/i }),
    ).toBeInTheDocument();

    // "In this session" jump pill renders for >=3 blocks
    const jumpToggle = screen.getByRole("button", {
      name: /In this session/i,
    });
    fireEvent.click(jumpToggle);
    expect(screen.getByRole("link", { name: "Graph Basics" })).toHaveAttribute(
      "href",
      "#block-blk-1",
    );

    // Isolated CountdownClock ticks without triggering parent fetches
    const initialCountdown = screen.getAllByText(/4[0-5]s remaining/i)[0];
    const initialMatch = /(\d+)s remaining/i.exec(
      initialCountdown.textContent ?? "",
    );
    expect(initialMatch).not.toBeNull();
    const initialSeconds = Number(initialMatch?.[1]);
    const fetchesBeforeTick = detailFetches;
    await vi.advanceTimersByTimeAsync(2000);
    expect(
      screen.getAllByText(new RegExp(`${initialSeconds - 2}s remaining`, "i"))
        .length,
    ).toBeGreaterThan(0);
    expect(detailFetches).toBe(fetchesBeforeTick);
  });

  it("persists local sessionStorage draft on TextBlockEditor, supports Cmd+E preview, Cmd+S save, and Alt+ArrowDown reorder", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-editor-1",
    );

    const faculty = makeCurrentPerson();
    let session = makeSessionDetail();
    let patchCalls = 0;
    let reorderedIds: string[] | null = null;
    let lockMidEdit = true;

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
        url.pathname === "/api/v1/sessions/graph-traversal-101/blocks/blk-1" &&
        req.method === "PATCH"
      ) {
        patchCalls += 1;
        if (lockMidEdit) {
          return jsonResponse(
            { code: "SESSION_LOCKED", message: "Session is locked." },
            409,
          );
        }
        const body = JSON.parse(await req.clone().text()) as {
          content: string;
        };
        session = makeSessionDetail({
          text_blocks: session.text_blocks.map((b) =>
            b.id === "blk-1" ? { ...b, content: body.content } : b,
          ),
        });
        return jsonResponse(session.text_blocks[0]);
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
        return jsonResponse({ items: session.text_blocks });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions/graph-traversal-101"]}>
        <AppShell />
      </MemoryRouter>,
    );

    await waitFor(
      () => {
        expect(screen.getByText("BFS Notes")).toBeInTheDocument();
      },
      { timeout: 3000 },
    );

    // Alt+ArrowDown reorders block 1 down
    const block1Item = screen.getByText("BFS Notes").closest("li");
    expect(block1Item).not.toBeNull();
    if (block1Item) {
      fireEvent.keyDown(block1Item, { key: "ArrowDown", altKey: true });
    }
    await waitFor(() => {
      expect(reorderedIds).toEqual(["blk-2", "blk-1"]);
    });

    // Open Edit block 1 -> edit -> verify sessionStorage draft + zero keystroke server PATCH
    fireEvent.click(screen.getByRole("button", { name: "Edit block 1" }));
    const editArea = screen.getByLabelText("Edit markdown note");
    fireEvent.change(editArea, { target: { value: "# Updated Draft Note" } });

    expect(patchCalls).toBe(0);
    expect(screen.getByText("Unsaved changes")).toBeInTheDocument();
    expect(
      window.sessionStorage.getItem(
        "newelearn_block_draft:graph-traversal-101:blk-1",
      ),
    ).toBe("# Updated Draft Note");

    // Cmd+E toggles preview tab
    fireEvent.keyDown(editArea, { key: "e", metaKey: true });
    expect(screen.getByText("Updated Draft Note")).toBeInTheDocument();
    fireEvent.keyDown(document, { key: "e", metaKey: true });

    // Cmd+S triggers explicit PATCH; failed LOCKED response keeps local draft intact
    const editAreaBack = screen.getByLabelText("Edit markdown note");
    fireEvent.keyDown(editAreaBack, { key: "s", metaKey: true });
    await waitFor(() => {
      expect(patchCalls).toBe(1);
      expect(screen.getByText("Session is locked.")).toBeInTheDocument();
    });
    expect(
      window.sessionStorage.getItem(
        "newelearn_block_draft:graph-traversal-101:blk-1",
      ),
    ).toBe("# Updated Draft Note");

    // Retry save succeeds and clears draft
    lockMidEdit = false;
    fireEvent.keyDown(editAreaBack, { key: "s", metaKey: true });
    await waitFor(() => {
      expect(patchCalls).toBe(2);
      expect(screen.getByText("Updated Draft Note")).toBeInTheDocument();
    });
    expect(
      window.sessionStorage.getItem(
        "newelearn_block_draft:graph-traversal-101:blk-1",
      ),
    ).toBeNull();
  });

  it("opens FilePreviewDrawer with lazy pdfjs canvas preview, page navigation, J/K stepping, >10 MB cap, and image blob URL cleanup", async () => {
    pdfjsMock.GlobalWorkerOptions.workerSrc = "";
    pdfjsMock.getDocument.mockClear();
    pdfjsMock.getPage.mockClear();
    pdfjsMock.render.mockClear();
    pdfjsMock.renderCancel.mockClear();
    pdfjsMock.pageCleanup.mockClear();
    pdfjsMock.docCleanup.mockClear();
    pdfjsMock.loadingDestroy.mockClear();

    const student = makeCurrentPerson({
      id: "stu-1",
      roles: ["STUDENT"],
      active_role: "STUDENT",
      enrollment_number: "ENR-1",
      employee_id: null,
    });

    const diagramImage = {
      id: "file-img",
      material_section_id: "sec-1",
      session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
      filename: "b_diagram.png",
      content_type: "image/png",
      size_bytes: 1024,
      sha256_hex: "b".repeat(64),
      upload_status: "COMPLETE" as const,
      uploaded_by: "11111111-1111-1111-1111-111111111111",
      created_at: "2026-12-05T08:17:30Z",
      completed_at: "2026-12-05T08:17:32Z",
    };

    const largePdf = {
      id: "file-big",
      material_section_id: "sec-1",
      session_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
      filename: "zz_huge_textbook.pdf",
      content_type: "application/pdf",
      size_bytes: 11 * 1024 * 1024,
      sha256_hex: "f".repeat(64),
      upload_status: "COMPLETE" as const,
      uploaded_by: "11111111-1111-1111-1111-111111111111",
      created_at: "2026-12-05T08:18:00Z",
      completed_at: "2026-12-05T08:18:02Z",
    };

    const baseSession = makeSessionDetail();
    const sessionWithExtras = makeSessionDetail({
      material_sections: [
        {
          ...baseSession.material_sections[0],
          files: [
            ...baseSession.material_sections[0].files,
            diagramImage,
            largePdf,
          ],
        },
      ],
    });

    let bigDownloadRequested = false;
    const createObjectUrlSpy = vi
      .spyOn(URL, "createObjectURL")
      .mockReturnValue("blob:http://localhost/mock-image");
    const revokeObjectUrlSpy = vi
      .spyOn(URL, "revokeObjectURL")
      .mockImplementation(() => undefined);
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(student);
      }
      if (url.pathname === "/api/v1/sessions/graph-traversal-101") {
        return jsonResponse(sessionWithExtras);
      }
      if (url.pathname === "/api/v1/files/file-2/download") {
        return jsonResponse({
          file_id: "file-2",
          filename: "a_slides.pdf",
          content_type: "application/pdf",
          size_bytes: 4096,
          sha256_hex: "1234567890abcdef".repeat(4),
          download_url: "https://minio.local/a_slides.pdf",
          expires_at: "2026-12-06T12:00:00Z",
        });
      }
      if (url.pathname === "/api/v1/files/file-img/download") {
        return jsonResponse({
          file_id: "file-img",
          filename: "b_diagram.png",
          content_type: "image/png",
          size_bytes: 1024,
          sha256_hex: diagramImage.sha256_hex,
          download_url: "https://minio.local/b_diagram.png",
          expires_at: "2026-12-06T12:00:00Z",
        });
      }
      if (url.pathname === "/api/v1/files/file-1/download") {
        return jsonResponse({
          file_id: "file-1",
          filename: "z_notes.pdf",
          content_type: "application/pdf",
          size_bytes: 2048,
          sha256_hex: "abcdef1234567890".repeat(4),
          download_url: "https://minio.local/z_notes.pdf",
          expires_at: "2026-12-06T12:00:00Z",
        });
      }
      if (url.pathname === "/api/v1/files/file-big/download") {
        bigDownloadRequested = true;
        return jsonResponse({
          file_id: "file-big",
          filename: "zz_huge_textbook.pdf",
          content_type: "application/pdf",
          size_bytes: largePdf.size_bytes,
          sha256_hex: largePdf.sha256_hex,
          download_url: "https://minio.local/zz_huge_textbook.pdf",
          expires_at: "2026-12-06T12:00:00Z",
        });
      }
      if (req.url === "https://minio.local/b_diagram.png") {
        return new Response(new Blob(["PNGDATA"], { type: "image/png" }), {
          status: 200,
          headers: { "Content-Type": "image/png" },
        });
      }
      if (req.url.startsWith("https://minio.local/")) {
        return new Response(new Uint8Array([0x25, 0x50, 0x44, 0x46]), {
          status: 200,
          headers: { "Content-Type": "application/pdf" },
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    render(
      <MemoryRouter initialEntries={["/sessions/graph-traversal-101"]}>
        <AppShell />
      </MemoryRouter>,
    );

    const previewBtn = await screen.findByRole(
      "button",
      { name: "Preview a_slides.pdf" },
      { timeout: 3000 },
    );
    fireEvent.click(previewBtn);

    const drawer = await screen.findByRole("dialog", { name: "File preview" });
    await waitFor(() => {
      expect(drawer.querySelector("iframe")).toBeNull();
      const canvas = drawer.querySelector("canvas");
      expect(canvas).not.toBeNull();
      expect(drawer).toHaveTextContent("Page 1 of 2");
    });
    expect(createObjectUrlSpy).not.toHaveBeenCalled();
    expect(pdfjsMock.GlobalWorkerOptions.workerSrc).toBe(
      "/pdfjs/pdf.worker.min.mjs",
    );
    expect(pdfjsMock.getDocument).toHaveBeenCalledWith(
      expect.objectContaining({
        data: expect.any(Uint8Array),
        cMapUrl: "/pdfjs/cmaps/",
        cMapPacked: true,
        standardFontDataUrl: "/pdfjs/standard_fonts/",
        wasmUrl: "/pdfjs/wasm/",
        iccUrl: "/pdfjs/iccs/",
        enableXfa: false,
      }),
    );

    // Navigate to page 2 and back to page 1
    fireEvent.click(screen.getByRole("button", { name: "Next page" }));
    await waitFor(() => {
      expect(drawer).toHaveTextContent("Page 2 of 2");
      expect(pdfjsMock.getPage).toHaveBeenCalledWith(2);
    });
    expect(pdfjsMock.pageCleanup).toHaveBeenCalled();

    // Press J to step to b_diagram.png (image/* uses URL.createObjectURL; destroys previous PDF doc)
    fireEvent.keyDown(drawer, { key: "j" });
    await waitFor(() => {
      expect(drawer).toHaveTextContent("b_diagram.png");
      const img = drawer.querySelector("img");
      expect(img).not.toBeNull();
      expect(img?.getAttribute("src")).toBe("blob:http://localhost/mock-image");
    });
    expect(createObjectUrlSpy).toHaveBeenCalledTimes(1);
    expect(pdfjsMock.docCleanup).toHaveBeenCalled();
    expect(pdfjsMock.loadingDestroy).toHaveBeenCalled();

    // Press J to step to z_notes.pdf (revokes image blob URL and renders PDF canvas)
    fireEvent.keyDown(drawer, { key: "j" });
    await waitFor(() => {
      expect(drawer).toHaveTextContent("z_notes.pdf");
      expect(drawer.querySelector("canvas")).not.toBeNull();
    });
    expect(revokeObjectUrlSpy).toHaveBeenCalledWith(
      "blob:http://localhost/mock-image",
    );

    // Press J again to step to >10 MB zz_huge_textbook.pdf -> blocks auto-fetch
    fireEvent.keyDown(drawer, { key: "j" });
    await waitFor(() => {
      expect(drawer).toHaveTextContent("zz_huge_textbook.pdf");
      expect(drawer).toHaveTextContent(/10 MB/i);
    });
    expect(bigDownloadRequested).toBe(false);

    // Escape closes drawer
    fireEvent.keyDown(drawer, { key: "Escape" });
    await waitFor(() => {
      expect(
        screen.queryByRole("dialog", { name: "File preview" }),
      ).not.toBeInTheDocument();
    });
  });

  it("displays sub_batch badge and locks participating groups when session has sub_batch != null", async () => {
    const faculty = makeCurrentPerson();
    const subBatchSession = makeSessionDetail({
      sub_batch: { id: "sb-1", name: "A1" },
      groups: [
        {
          id: "grp-1",
          anchor_id: "AG-1",
          slug: "btech-cs-s5",
          name: "BTech CS S5",
          group_type: "ACADEMIC",
        },
      ],
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(faculty);
      }
      if (url.pathname === "/api/v1/sessions/graph-traversal-101") {
        return jsonResponse(subBatchSession);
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

    expect(screen.getByText("Sub-batch: A1")).toBeInTheDocument();
    expect(screen.getByText("Locked to sub-batch A1")).toBeInTheDocument();
    expect(
      screen.getByText(/Participating groups are locked to sub-batch/i),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Add group" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Remove BTech/i }),
    ).not.toBeInTheDocument();
  });
});
