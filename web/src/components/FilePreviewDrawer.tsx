import {
  ChevronLeft,
  ChevronRight,
  Download,
  FileText,
  ShieldCheck,
  X,
} from "lucide-react";
import type { PDFDocumentProxy, RenderTask } from "pdfjs-dist";
import {
  type KeyboardEvent,
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import {
  ApiRequestError,
  apiClient,
  type FileObject,
  toApiRequestError,
} from "../api/client";
import { AlertBanner } from "./AlertBanner";

const MAX_PREVIEW_BYTES = 10 * 1024 * 1024;

const LazyMarkdownPreview = lazy(async () => {
  const [
    { default: Markdown },
    { default: rehypeSanitize },
    { default: remarkGfm },
  ] = await Promise.all([
    import("react-markdown"),
    import("rehype-sanitize"),
    import("remark-gfm"),
  ]);

  return {
    default: function MarkdownPreviewInner({ content }: { content: string }) {
      return (
        <div className="prose-ledger">
          <Markdown
            remarkPlugins={[remarkGfm]}
            rehypePlugins={[rehypeSanitize]}
          >
            {content}
          </Markdown>
        </div>
      );
    },
  };
});

const LazyPdfCanvasPreview = lazy(async () => {
  const pdfjs = await import("pdfjs-dist");
  pdfjs.GlobalWorkerOptions.workerSrc = "/pdfjs/pdf.worker.min.mjs";

  return {
    default: function PdfCanvasPreviewInner({
      bytes,
      filename,
    }: {
      bytes: Uint8Array;
      filename: string;
    }) {
      const containerRef = useRef<HTMLDivElement | null>(null);
      const canvasRef = useRef<HTMLCanvasElement | null>(null);
      const renderTaskRef = useRef<RenderTask | null>(null);
      const [pdfDoc, setPdfDoc] = useState<PDFDocumentProxy | null>(null);
      const [numPages, setNumPages] = useState(0);
      const [pageNumber, setPageNumber] = useState(1);
      const [loadingDoc, setLoadingDoc] = useState(true);
      const [renderingPage, setRenderingPage] = useState(false);
      const [renderError, setRenderError] = useState<string | null>(null);

      useEffect(() => {
        let cancelled = false;
        let loadedDoc: PDFDocumentProxy | null = null;

        setLoadingDoc(true);
        setRenderError(null);
        setPdfDoc(null);
        setNumPages(0);
        setPageNumber(1);

        const loadingTask = pdfjs.getDocument({
          data: bytes.slice(),
          cMapUrl: "/pdfjs/cmaps/",
          cMapPacked: true,
          standardFontDataUrl: "/pdfjs/standard_fonts/",
          wasmUrl: "/pdfjs/wasm/",
          iccUrl: "/pdfjs/iccs/",
          enableXfa: false,
        });

        void loadingTask.promise
          .then((doc) => {
            if (cancelled) {
              void doc.cleanup().catch(() => undefined);
              void loadingTask.destroy().catch(() => undefined);
              return;
            }
            loadedDoc = doc;
            setPdfDoc(doc);
            setNumPages(doc.numPages);
            setLoadingDoc(false);
          })
          .catch((err: unknown) => {
            if (cancelled) {
              return;
            }
            setLoadingDoc(false);
            setRenderError(
              err instanceof Error
                ? err.message
                : `Unable to render ${filename}.`,
            );
          });

        return () => {
          cancelled = true;
          if (renderTaskRef.current) {
            renderTaskRef.current.cancel();
            renderTaskRef.current = null;
          }
          setPdfDoc(null);
          if (loadedDoc) {
            void loadedDoc.cleanup().catch(() => undefined);
          }
          void loadingTask.destroy().catch(() => undefined);
        };
      }, [bytes, filename]);

      useEffect(() => {
        const canvas = canvasRef.current;
        if (!pdfDoc || !canvas) {
          return;
        }
        let cancelled = false;
        if (renderTaskRef.current) {
          renderTaskRef.current.cancel();
          renderTaskRef.current = null;
        }
        setRenderingPage(true);

        const renderPage = async () => {
          const page = await pdfDoc.getPage(pageNumber);
          if (cancelled) {
            page.cleanup();
            return;
          }

          try {
            const baseViewport = page.getViewport({ scale: 1 });
            const containerWidth = containerRef.current?.clientWidth ?? 0;
            const cssScale =
              containerWidth > 32 && baseViewport.width > 0
                ? Math.min(
                    2,
                    Math.max(0.5, (containerWidth - 24) / baseViewport.width),
                  )
                : 1;
            const dpr = Math.min(window.devicePixelRatio || 1, 2);
            const cssViewport = page.getViewport({ scale: cssScale });
            const renderViewport = page.getViewport({ scale: cssScale * dpr });

            canvas.width = Math.max(1, Math.floor(renderViewport.width));
            canvas.height = Math.max(1, Math.floor(renderViewport.height));
            canvas.style.width = `${Math.floor(cssViewport.width)}px`;
            canvas.style.height = `${Math.floor(cssViewport.height)}px`;

            const context = canvas.getContext("2d");
            const renderTask = page.render({
              canvas,
              canvasContext: context ?? undefined,
              viewport: renderViewport,
            });
            renderTaskRef.current = renderTask;
            await renderTask.promise;
          } finally {
            page.cleanup();
          }
        };

        void renderPage()
          .catch((err: unknown) => {
            if (
              cancelled ||
              err instanceof pdfjs.RenderingCancelledException ||
              (err instanceof Error &&
                err.name === "RenderingCancelledException")
            ) {
              return;
            }
            setRenderError(
              err instanceof Error
                ? err.message
                : `Unable to render page ${pageNumber} of ${filename}.`,
            );
          })
          .finally(() => {
            if (!cancelled) {
              setRenderingPage(false);
            }
          });

        return () => {
          cancelled = true;
          if (renderTaskRef.current) {
            renderTaskRef.current.cancel();
            renderTaskRef.current = null;
          }
        };
      }, [filename, pageNumber, pdfDoc]);

      if (renderError) {
        return <AlertBanner variant="error" message={renderError} />;
      }

      return (
        <div className="flex h-full flex-col gap-3">
          <div className="flex items-center justify-between rounded-sm border border-border-hairline bg-surface px-3 py-2 text-xs text-ink-muted">
            <span className="tabular-nums">
              {loadingDoc
                ? "Loading PDF..."
                : `Page ${pageNumber} of ${numPages}`}
            </span>
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                aria-label="Previous page"
                disabled={loadingDoc || pageNumber <= 1}
                onClick={() => {
                  setPageNumber((prev) => Math.max(1, prev - 1));
                }}
                className="inline-flex h-7 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
              >
                <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
                <span>Prev</span>
              </button>
              <button
                type="button"
                aria-label="Next page"
                disabled={loadingDoc || pageNumber >= numPages}
                onClick={() => {
                  setPageNumber((prev) => Math.min(numPages, prev + 1));
                }}
                className="inline-flex h-7 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
              >
                <span>Next</span>
                <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
              </button>
            </div>
          </div>

          <div
            ref={containerRef}
            className="flex-1 overflow-auto rounded-sm border border-border-hairline bg-surface-muted p-3"
          >
            {renderingPage && numPages === 0 ? (
              <div className="h-64 w-full rounded-xs bg-surface animate-pulse motion-reduce:animate-none" />
            ) : null}
            <canvas
              ref={canvasRef}
              aria-label={`${filename} page ${pageNumber}`}
              className="mx-auto block bg-surface shadow-sm"
            />
          </div>
        </div>
      );
    },
  };
});

export interface FilePreviewDrawerProps {
  files: readonly FileObject[];
  activeFileId: string | null;
  onSelectFile: (fileId: string) => void;
  onClose: () => void;
}

type PreviewKind = "pdf" | "image" | "markdown" | "text" | "unsupported";

const TEXT_EXTENSIONS = [
  ".txt",
  ".log",
  ".json",
  ".csv",
  ".ts",
  ".tsx",
  ".js",
  ".jsx",
  ".py",
  ".go",
  ".rs",
  ".java",
  ".c",
  ".cpp",
  ".h",
  ".sql",
  ".yaml",
  ".yml",
  ".toml",
  ".sh",
  ".css",
  ".html",
  ".xml",
] as const;

function getPreviewKind(file: FileObject): PreviewKind {
  const ct = file.content_type.toLowerCase();
  const name = file.filename.toLowerCase();
  if (ct === "application/pdf" || name.endsWith(".pdf")) {
    return "pdf";
  }
  if (ct.startsWith("image/")) {
    return "image";
  }
  if (
    ct === "text/markdown" ||
    name.endsWith(".md") ||
    name.endsWith(".markdown")
  ) {
    return "markdown";
  }
  if (
    ct.startsWith("text/") ||
    ct === "application/json" ||
    TEXT_EXTENSIONS.some((ext) => name.endsWith(ext))
  ) {
    return "text";
  }
  return "unsupported";
}

function formatFileSize(bytes: number): string {
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  const kb = bytes / 1024;
  if (kb < 1024) {
    return `${kb.toFixed(1)} KB`;
  }
  return `${(kb / 1024).toFixed(1)} MB`;
}

type PreviewState =
  | { status: "idle" }
  | { status: "loading" }
  | { status: "blocked"; reason: string }
  | { status: "error"; message: string }
  | { status: "pdf"; bytes: Uint8Array }
  | { status: "blob"; kind: "image"; blobUrl: string }
  | { status: "text"; kind: "markdown" | "text"; content: string };

/** Right-aligned slide-over preview drawer with 10 MB cap, lazy pdfjs canvas preview, J/K stepping, and image blob URL revocation. */
export function FilePreviewDrawer({
  files,
  activeFileId,
  onSelectFile,
  onClose,
}: FilePreviewDrawerProps) {
  const activeIndex = files.findIndex((f) => f.id === activeFileId);
  const activeFile = activeIndex >= 0 ? files[activeIndex] : null;
  const previousFocusRef = useRef<HTMLElement | null>(null);
  const [previewState, setPreviewState] = useState<PreviewState>({
    status: "idle",
  });
  const [downloading, setDownloading] = useState(false);

  const dialogRef = useCallback(
    (dialog: HTMLDialogElement | null) => {
      if (!dialog) {
        return;
      }
      if (!dialog.open) {
        previousFocusRef.current =
          document.activeElement instanceof HTMLElement
            ? document.activeElement
            : null;
        if (typeof dialog.showModal === "function") {
          dialog.showModal();
        } else {
          dialog.setAttribute("open", "");
        }
      }
      const handleBackdropClick = (event: MouseEvent) => {
        if (event.target === dialog) {
          onClose();
        }
      };
      dialog.addEventListener("click", handleBackdropClick);
      return () => {
        dialog.removeEventListener("click", handleBackdropClick);
        if (dialog.open) {
          if (typeof dialog.close === "function") {
            dialog.close();
          } else {
            dialog.removeAttribute("open");
          }
        }
        previousFocusRef.current?.focus();
      };
    },
    [onClose],
  );

  useEffect(() => {
    if (!activeFile) {
      setPreviewState({ status: "idle" });
      return;
    }

    const kind = getPreviewKind(activeFile);
    if (kind === "unsupported") {
      setPreviewState({
        status: "blocked",
        reason: `Inline preview is not available for ${activeFile.content_type || "this file type"}. Use Download to open locally.`,
      });
      return;
    }

    if (activeFile.size_bytes > MAX_PREVIEW_BYTES) {
      setPreviewState({
        status: "blocked",
        reason: `File size (${formatFileSize(activeFile.size_bytes)}) exceeds the 10 MB inline preview limit. Use Download to open locally.`,
      });
      return;
    }

    const controller = new AbortController();
    let createdBlobUrl: string | null = null;
    setPreviewState({ status: "loading" });

    const loadPreview = async () => {
      const presignRes = await apiClient.GET("/api/v1/files/{id}/download", {
        params: { path: { id: activeFile.id } },
        signal: controller.signal,
      });
      if (presignRes.error || !presignRes.data) {
        throw toApiRequestError(
          presignRes.response.status,
          presignRes.error,
          `Unable to load preview for ${activeFile.filename}.`,
        );
      }

      const fileRes = await globalThis.fetch(presignRes.data.download_url, {
        signal: controller.signal,
      });
      if (!fileRes.ok) {
        throw new ApiRequestError(
          fileRes.status,
          "PREVIEW_FETCH_FAILED",
          `Unable to fetch ${activeFile.filename} (${fileRes.status}).`,
        );
      }

      if (kind === "pdf") {
        const buf = await fileRes.arrayBuffer();
        if (controller.signal.aborted) {
          return;
        }
        setPreviewState({ status: "pdf", bytes: new Uint8Array(buf) });
        return;
      }

      if (kind === "image") {
        const blob = await fileRes.blob();
        if (controller.signal.aborted) {
          return;
        }
        createdBlobUrl = URL.createObjectURL(blob);
        setPreviewState({ status: "blob", kind, blobUrl: createdBlobUrl });
        return;
      }

      const text = await fileRes.text();
      if (controller.signal.aborted) {
        return;
      }
      setPreviewState({ status: "text", kind, content: text });
    };

    void loadPreview().catch((err: unknown) => {
      if (controller.signal.aborted) {
        return;
      }
      setPreviewState({
        status: "error",
        message:
          err instanceof Error
            ? err.message
            : `Unable to preview ${activeFile.filename}.`,
      });
    });

    return () => {
      controller.abort();
      if (createdBlobUrl) {
        URL.revokeObjectURL(createdBlobUrl);
      }
    };
  }, [activeFile]);

  const handleDownload = async () => {
    if (!activeFile || downloading) {
      return;
    }
    setDownloading(true);
    try {
      const res = await apiClient.GET("/api/v1/files/{id}/download", {
        params: { path: { id: activeFile.id } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          `Unable to download ${activeFile.filename}.`,
        );
      }
      window.open(res.data.download_url, "_blank", "noopener,noreferrer");
    } catch (err) {
      setPreviewState({
        status: "error",
        message:
          err instanceof Error
            ? err.message
            : `Unable to download ${activeFile.filename}.`,
      });
    } finally {
      setDownloading(false);
    }
  };

  const stepFile = (delta: -1 | 1) => {
    if (files.length <= 1 || activeIndex < 0) {
      return;
    }
    const nextIndex = (activeIndex + delta + files.length) % files.length;
    const nextFile = files[nextIndex];
    if (nextFile) {
      onSelectFile(nextFile.id);
    }
  };

  const handleDialogKeyDown = (event: KeyboardEvent<HTMLDialogElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      onClose();
      return;
    }
    if (event.key.toLowerCase() === "j" || event.key === "ArrowRight") {
      event.preventDefault();
      stepFile(1);
      return;
    }
    if (event.key.toLowerCase() === "k" || event.key === "ArrowLeft") {
      event.preventDefault();
      stepFile(-1);
    }
  };

  if (!activeFile) {
    return null;
  }

  return (
    <dialog
      ref={dialogRef}
      aria-label="File preview"
      onKeyDown={handleDialogKeyDown}
      onClose={onClose}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="m-0 ml-auto flex h-full max-h-none w-full max-w-xl flex-col rounded-none border-l border-border-hairline bg-surface p-0 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
    >
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline bg-surface-muted px-5 py-3.5">
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex items-center gap-2">
            <FileText
              className="h-4 w-4 shrink-0 text-ink-muted"
              aria-hidden="true"
            />
            <h3 className="mono-id truncate text-sm font-semibold text-ink-strong">
              {activeFile.filename}
            </h3>
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted tabular-nums">
            <span>{formatFileSize(activeFile.size_bytes)}</span>
            <span aria-hidden="true">·</span>
            <span
              title={activeFile.sha256_hex}
              className="mono-id inline-flex items-center gap-1 rounded-xs border border-status-green-border bg-status-green-soft px-1.5 py-0.5 text-status-green-text"
            >
              <ShieldCheck className="h-3 w-3" aria-hidden="true" />
              <span>SHA-256 {activeFile.sha256_hex.slice(0, 12)}</span>
            </span>
          </div>
        </div>

        <div className="flex items-center gap-1.5">
          {files.length > 1 ? (
            <>
              <button
                type="button"
                onClick={() => stepFile(-1)}
                aria-label="Previous file"
                title="Previous file (K)"
                className="inline-flex h-8 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
              >
                <ChevronLeft className="h-4 w-4" aria-hidden="true" />
              </button>
              <button
                type="button"
                onClick={() => stepFile(1)}
                aria-label="Next file"
                title="Next file (J)"
                className="inline-flex h-8 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
              >
                <ChevronRight className="h-4 w-4" aria-hidden="true" />
              </button>
            </>
          ) : null}

          <button
            type="button"
            disabled={downloading}
            onClick={() => {
              void handleDownload();
            }}
            className="btn-tactile inline-flex h-8 items-center gap-1.5 rounded-sm bg-primary px-3 text-xs font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
          >
            <Download className="h-3.5 w-3.5" aria-hidden="true" />
            <span>Download</span>
          </button>

          <button
            type="button"
            onClick={onClose}
            aria-label="Close preview"
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-rail-hover hover:text-ink-strong"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>
      </header>

      <div className="flex-1 overflow-auto bg-canvas p-4">
        {previewState.status === "loading" ? (
          <div className="space-y-3 rounded-md border border-border-hairline bg-surface p-5">
            <div className="h-4 w-40 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
            <div className="h-64 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          </div>
        ) : previewState.status === "blocked" ? (
          <div className="space-y-4 rounded-md border border-border-hairline bg-surface p-6">
            <p className="text-sm text-ink-body">{previewState.reason}</p>
            <button
              type="button"
              disabled={downloading}
              onClick={() => {
                void handleDownload();
              }}
              className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
            >
              <Download className="h-4 w-4" aria-hidden="true" />
              <span>Download {activeFile.filename}</span>
            </button>
          </div>
        ) : previewState.status === "error" ? (
          <AlertBanner variant="error" message={previewState.message} />
        ) : previewState.status === "pdf" ? (
          <Suspense
            fallback={
              <div className="space-y-3 rounded-md border border-border-hairline bg-surface p-5">
                <div className="h-4 w-40 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                <div className="h-64 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
              </div>
            }
          >
            <LazyPdfCanvasPreview
              bytes={previewState.bytes}
              filename={activeFile.filename}
            />
          </Suspense>
        ) : previewState.status === "blob" && previewState.kind === "image" ? (
          <div className="flex h-full items-center justify-center rounded-sm border border-border-hairline bg-surface p-4">
            <img
              src={previewState.blobUrl}
              alt={activeFile.filename}
              className="max-h-full max-w-full object-contain"
            />
          </div>
        ) : previewState.status === "text" &&
          previewState.kind === "markdown" ? (
          <div className="rounded-sm border border-border-hairline bg-surface p-5">
            <Suspense
              fallback={
                <p className="text-sm text-ink-muted">Rendering preview...</p>
              }
            >
              <LazyMarkdownPreview content={previewState.content} />
            </Suspense>
          </div>
        ) : previewState.status === "text" ? (
          <pre className="mono-id overflow-x-auto rounded-sm border border-border-hairline bg-surface p-4 text-xs leading-relaxed text-ink-strong">
            {previewState.content}
          </pre>
        ) : null}
      </div>

      <footer className="flex items-center justify-between border-t border-border-hairline bg-surface-muted px-5 py-2 text-xs text-ink-muted">
        <span className="tabular-nums">
          File {activeIndex + 1} of {files.length}
        </span>
        <span className="mono-id">J/K step · Esc close</span>
      </footer>
    </dialog>
  );
}
