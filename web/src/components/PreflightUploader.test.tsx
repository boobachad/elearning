import "@testing-library/jest-dom/vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { PreflightUploader } from "./PreflightUploader";

function makeFileWithPath(
  content: BlobPart,
  relativePath: string,
  type = "application/pdf",
): File {
  const filename = relativePath.split("/").pop() ?? "file.pdf";
  const file = new File([content], filename, { type });
  Object.defineProperty(file, "webkitRelativePath", {
    value: relativePath,
    configurable: true,
  });
  return file;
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

describe("PreflightUploader", () => {
  it("states upfront size, depth-2, and archive constraints and promotes depth-2 folders while omitting empty folders", async () => {
    const fetchSpy = vi.spyOn(globalThis, "fetch");
    const onUploadComplete = vi.fn();

    render(
      <PreflightUploader
        sessionId="sess-1"
        mode="timeline"
        existingSections={[]}
        onUploadComplete={onUploadComplete}
      />,
    );

    expect(
      screen.getByText(
        "Max 200 MB per file. Folders up to 2 levels. No .zip or archive files.",
      ),
    ).toBeInTheDocument();

    // Simulate directory entry tree with:
    // Week_3/Slides/deck 1.pdf (depth 2 -> promoted to Slides, normalized deck_1.pdf)
    // Week_3/Readings/paper.pdf (depth 2 -> promoted to Readings)
    // Week_3/EmptyDir/ (empty -> omitted, no EmptyDir section)
    // Note: Week_3 has NO direct root files, so Week_3 section must NOT appear.
    const slideFile = new File(["%PDF-1.4 slide"], "deck 1.pdf", {
      type: "application/pdf",
    });
    const readingFile = new File(["%PDF-1.4 reading"], "paper.pdf", {
      type: "application/pdf",
    });

    const makeFileEntry = (name: string, file: File) => ({
      isFile: true,
      isDirectory: false,
      name,
      file: (cb: (f: File) => void) => cb(file),
    });

    const makeDirEntry = (name: string, children: unknown[]) => ({
      isFile: false,
      isDirectory: true,
      name,
      createReader: () => {
        let readOnce = false;
        return {
          readEntries: (cb: (entries: unknown[]) => void) => {
            if (!readOnce) {
              readOnce = true;
              cb(children);
            } else {
              cb([]);
            }
          },
        };
      },
    });

    const week3Entry = makeDirEntry("Week_3", [
      makeDirEntry("Slides", [makeFileEntry("deck 1.pdf", slideFile)]),
      makeDirEntry("Readings", [makeFileEntry("paper.pdf", readingFile)]),
      makeDirEntry("EmptyDir", []),
    ]);

    const dropZone = screen.getByTestId("preflight-dropzone");
    fireEvent.drop(dropZone, {
      dataTransfer: {
        items: [{ webkitGetAsEntry: () => week3Entry }],
        files: [],
      },
    });

    await waitFor(() => {
      expect(screen.getByText("deck_1.pdf")).toBeInTheDocument();
      expect(screen.getByText("paper.pdf")).toBeInTheDocument();
    });

    expect(screen.getByText("Slides")).toBeInTheDocument();
    expect(screen.getByText("Readings")).toBeInTheDocument();
    expect(screen.queryByText("EmptyDir")).not.toBeInTheDocument();
    expect(screen.queryByText("Week_3")).not.toBeInTheDocument();
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("creates root parent section only when parent folder has direct root files and normalizes NFC + whitespace", async () => {
    render(
      <PreflightUploader
        sessionId="sess-1"
        mode="timeline"
        existingSections={[]}
        onUploadComplete={vi.fn()}
      />,
    );

    // NFD "Cafe\u0301 Notes" -> NFC "Café_Notes"
    const rootFile = makeFileWithPath(
      "intro",
      "Cafe\u0301  Notes/intro  guide.pdf",
    );
    const subFile = makeFileWithPath(
      "slides",
      "Cafe\u0301  Notes/Week 1/slide deck.pdf",
    );

    const input = screen.getByLabelText("Select folder(s)");
    fireEvent.change(input, { target: { files: [rootFile, subFile] } });

    await waitFor(() => {
      expect(screen.getByText("Café_Notes")).toBeInTheDocument();
      expect(screen.getByText("Week_1")).toBeInTheDocument();
      expect(screen.getByText("intro_guide.pdf")).toBeInTheDocument();
      expect(screen.getByText("slide_deck.pdf")).toBeInTheDocument();
    });
  });

  it("blocks depth >= 3 folders, archive extensions, magic-byte spoofed zip, >200MB files, and 409 collisions with zero presign calls", async () => {
    const fetchSpy = vi.spyOn(globalThis, "fetch");

    render(
      <PreflightUploader
        sessionId="sess-1"
        mode="timeline"
        existingSections={[{ id: "sec-existing", name: "Existing_Section" }]}
        onUploadComplete={vi.fn()}
      />,
    );

    const depth3File = makeFileWithPath("deep", "A/B/C/deep.pdf");
    const zipExtFile = makeFileWithPath("zipdata", "Archives/bundle.zip");
    // Spoofed zip header PK\x03\x04 inside .pdf
    const spoofedZipBytes = new Uint8Array([
      0x50, 0x4b, 0x03, 0x04, 0x14, 0x00,
    ]);
    const spoofedZipFile = makeFileWithPath(
      spoofedZipBytes,
      "Spoofed/notes.pdf",
    );
    const oversizedFile = makeFileWithPath("x", "Large/huge.pdf");
    Object.defineProperty(oversizedFile, "size", {
      value: 200 * 1024 * 1024 + 1,
    });
    const existingSectionCollision = makeFileWithPath(
      "ok",
      "Existing Section/doc.pdf",
    );
    const crossPathCollisionA = makeFileWithPath("a", "FolderA/Notes/a.pdf");
    const crossPathCollisionB = makeFileWithPath("b", "FolderB/Notes/b.pdf");

    const input = screen.getByLabelText("Select folder(s)");
    fireEvent.change(input, {
      target: {
        files: [
          depth3File,
          zipExtFile,
          spoofedZipFile,
          oversizedFile,
          existingSectionCollision,
          crossPathCollisionA,
          crossPathCollisionB,
        ],
      },
    });

    await waitFor(() => {
      expect(screen.getByText(/depth exceeds 2 levels/i)).toBeInTheDocument();
    });

    expect(
      screen.getByText(/prohibited archive extension/i),
    ).toBeInTheDocument();
    expect(screen.getByText(/prohibited archive content/i)).toBeInTheDocument();
    expect(screen.getByText(/exceeds the 200 MB/i)).toBeInTheDocument();
    expect(
      screen.getByText(/already exists in this session/i),
    ).toBeInTheDocument();
    expect(
      screen.getAllByText(/collides across multiple/i).length,
    ).toBeGreaterThanOrEqual(2);

    const uploadButton = screen.getByRole("button", { name: /Upload/i });
    expect(uploadButton).toBeDisabled();
    fireEvent.click(uploadButton);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("blocks section-mode filename collisions and runs full presign -> S3 PUT -> complete pipeline with SHA-256", async () => {
    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "elearning_csrf=csrf-upload-1",
    );

    const calls: Array<{
      url: string;
      method: string;
      hasChecksumHeader: boolean;
      body: string | null;
    }> = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const req = input instanceof Request ? input : new Request(input, init);
      const url = new URL(req.url, "http://localhost");
      const bodyText =
        req.method === "PUT"
          ? null
          : await req
              .clone()
              .text()
              .catch(() => null);
      calls.push({
        url: url.pathname + url.search,
        method: req.method,
        hasChecksumHeader: req.headers.has("x-amz-checksum-sha256"),
        body: bodyText,
      });

      if (url.pathname === "/api/v1/files/presign" && req.method === "POST") {
        return jsonResponse({
          file_id: "file-uuid-1",
          material_section_id: "sec-1",
          object_key: "sessions/sess-1/file-uuid-1/handout_1.pdf",
          upload_url: "https://minio.local/bucket/upload-1?sig=abc",
          method: "PUT",
          expires_at: "2026-12-05T10:00:00Z",
        });
      }
      if (req.url.startsWith("https://minio.local/")) {
        return new Response(null, { status: 200 });
      }
      if (url.pathname === "/api/v1/files/complete" && req.method === "POST") {
        return jsonResponse({
          id: "file-uuid-1",
          material_section_id: "sec-1",
          session_id: "sess-1",
          filename: "handout_1.pdf",
          content_type: "application/pdf",
          size_bytes: 12,
          sha256_hex: "0".repeat(64),
          upload_status: "COMPLETE",
          uploaded_by: "user-1",
          created_at: "2026-12-05T09:00:00Z",
          completed_at: "2026-12-05T09:00:01Z",
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const onUploadComplete = vi.fn();

    render(
      <PreflightUploader
        sessionId="sess-1"
        mode="section"
        targetSectionId="sec-1"
        targetSectionName="Lectures"
        existingFilesInSection={[
          { id: "existing-f", filename: "syllabus.pdf" },
        ]}
        onUploadComplete={onUploadComplete}
      />,
    );

    const collidingFile = new File(["dup"], "syllabus.pdf", {
      type: "application/pdf",
    });
    const validFile = new File(["hello world!"], "handout 1.pdf", {
      type: "application/pdf",
    });

    const input = screen.getByLabelText("Select file(s)");
    fireEvent.change(input, { target: { files: [collidingFile, validFile] } });

    await waitFor(() => {
      expect(screen.getByText(/already exists in/i)).toBeInTheDocument();
    });
    expect(screen.getByRole("button", { name: /Upload/i })).toBeDisabled();

    // Remove the colliding file to unblock the valid file
    fireEvent.click(
      screen.getByRole("button", { name: /Remove syllabus\.pdf/i }),
    );

    const uploadBtn = screen.getByRole("button", { name: /Upload 1 file/i });
    expect(uploadBtn).toBeEnabled();
    fireEvent.click(uploadBtn);

    await waitFor(() => {
      expect(onUploadComplete).toHaveBeenCalledTimes(1);
    });

    const presignCall = calls.find((c) => c.url === "/api/v1/files/presign");
    const putCall = calls.find((c) => c.method === "PUT");
    const completeCall = calls.find((c) => c.url === "/api/v1/files/complete");

    expect(presignCall).toBeDefined();
    const presignPayload = JSON.parse(presignCall?.body ?? "{}") as {
      session_id: string;
      material_section_id: string;
      filename: string;
      sha256_hex: string;
    };
    expect(presignPayload.session_id).toBe("sess-1");
    expect(presignPayload.material_section_id).toBe("sec-1");
    expect(presignPayload.filename).toBe("handout_1.pdf");
    expect(presignPayload.sha256_hex).toMatch(/^[a-f0-9]{64}$/);

    expect(putCall).toBeDefined();
    expect(putCall?.hasChecksumHeader).toBe(false);

    expect(completeCall).toBeDefined();
    expect(JSON.parse(completeCall?.body ?? "{}")).toEqual({
      file_id: "file-uuid-1",
    });
  });

  it("allows legitimate ZIP-backed Office/ODF documents (.pptx, .docx) while still blocking spoofed .pdf with PK header", async () => {
    render(
      <PreflightUploader
        sessionId="sess-1"
        mode="section"
        targetSectionId="sec-1"
        targetSectionName="Slides"
        existingFilesInSection={[]}
        onUploadComplete={vi.fn()}
      />,
    );

    const pkHeader = new Uint8Array([0x50, 0x4b, 0x03, 0x04, 0x14, 0x00]);
    const pptxFile = new File([pkHeader], "lecture 1.pptx", {
      type: "application/vnd.openxmlformats-officedocument.presentationml.presentation",
    });
    const docxFile = new File([pkHeader], "syllabus.docx", {
      type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    });
    const spoofedPdf = new File([pkHeader], "spoofed.pdf", {
      type: "application/pdf",
    });

    const input = screen.getByLabelText("Select file(s)");
    fireEvent.change(input, {
      target: { files: [pptxFile, docxFile, spoofedPdf] },
    });

    await waitFor(() => {
      expect(screen.getByText("lecture_1.pptx")).toBeInTheDocument();
      expect(screen.getByText("syllabus.docx")).toBeInTheDocument();
      expect(screen.getByText("spoofed.pdf")).toBeInTheDocument();
    });

    // Only spoofed.pdf has an archive content error; .pptx and .docx pass client preflight
    expect(screen.getAllByText(/prohibited archive content/i)).toHaveLength(1);

    fireEvent.click(
      screen.getByRole("button", { name: /Remove spoofed\.pdf/i }),
    );
    expect(
      screen.getByRole("button", { name: /Upload 2 files/i }),
    ).toBeEnabled();
  });

  it("offloads streaming SHA-256 to ES Module Web Worker when Worker is available and terminates on unmount", async () => {
    let terminated = false;
    let postedFile: File | null = null;

    class MockWorker {
      onmessage: ((event: MessageEvent) => void) | null = null;
      onerror: ((event: ErrorEvent) => void) | null = null;

      postMessage(data: { type: string; requestId: string; file: File }) {
        postedFile = data.file;
        queueMicrotask(() => {
          this.onmessage?.(
            new MessageEvent("message", {
              data: {
                type: "progress",
                requestId: data.requestId,
                loadedBytes: 6,
                totalBytes: 12,
              },
            }),
          );
          this.onmessage?.(
            new MessageEvent("message", {
              data: {
                type: "result",
                requestId: data.requestId,
                sha256Hex: "a".repeat(64),
              },
            }),
          );
        });
      }

      terminate() {
        terminated = true;
      }
    }

    vi.stubGlobal("Worker", MockWorker);

    let presignedSha = "";
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const req = input instanceof Request ? input : new Request(input, init);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/files/presign" && req.method === "POST") {
        const body = JSON.parse(await req.clone().text()) as {
          sha256_hex: string;
        };
        presignedSha = body.sha256_hex;
        return jsonResponse({
          file_id: "file-w-1",
          material_section_id: "sec-1",
          object_key: "sessions/sess-1/file-w-1/worker.pdf",
          upload_url: "https://minio.local/upload-w",
          method: "PUT",
          expires_at: "2026-12-05T10:00:00Z",
        });
      }
      if (req.url.startsWith("https://minio.local/")) {
        return new Response(null, { status: 200 });
      }
      if (url.pathname === "/api/v1/files/complete" && req.method === "POST") {
        return jsonResponse({
          id: "file-w-1",
          material_section_id: "sec-1",
          session_id: "sess-1",
          filename: "worker.pdf",
          content_type: "application/pdf",
          size_bytes: 12,
          sha256_hex: "a".repeat(64),
          upload_status: "COMPLETE",
          uploaded_by: "user-1",
          created_at: "2026-12-05T09:00:00Z",
          completed_at: "2026-12-05T09:00:01Z",
        });
      }
      return jsonResponse({ code: "NOT_FOUND", message: "Not found" }, 404);
    });

    const onUploadComplete = vi.fn();
    const { unmount } = render(
      <PreflightUploader
        sessionId="sess-1"
        mode="section"
        targetSectionId="sec-1"
        targetSectionName="Slides"
        existingFilesInSection={[]}
        onUploadComplete={onUploadComplete}
      />,
    );

    const file = new File(["hello worker"], "worker.pdf", {
      type: "application/pdf",
    });
    fireEvent.change(screen.getByLabelText("Select file(s)"), {
      target: { files: [file] },
    });

    const uploadBtn = await screen.findByRole("button", {
      name: /Upload 1 file/i,
    });
    fireEvent.click(uploadBtn);

    await waitFor(() => {
      expect(onUploadComplete).toHaveBeenCalledTimes(1);
    });
    expect(postedFile).toBe(file);
    expect(presignedSha).toBe("a".repeat(64));

    unmount();
    expect(terminated).toBe(true);
    vi.unstubAllGlobals();
  });
});
