import { useQuery } from "@tanstack/react-query";
import {
  ChevronLeft,
  ChevronRight,
  Download,
  FileText,
  ShieldCheck,
  X,
} from "lucide-react";
import {
  type KeyboardEvent,
  lazy,
  type PointerEvent as ReactPointerEvent,
  Suspense,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { downloadMaterialFile } from "@/lib/download";
import {
  clampFilePreviewWidth,
  DEFAULT_FILE_PREVIEW_WIDTH,
  MAX_FILE_PREVIEW_WIDTH,
  MIN_FILE_PREVIEW_WIDTH,
  useUiStore,
} from "@/stores/useUiStore";
import {
  ApiRequestError,
  apiClient,
  type FileObject,
  toApiRequestError,
} from "../api/client";
import { formatBytes } from "../lib/format";
import { AlertBanner } from "./AlertBanner";

const MAX_PREVIEW_BYTES = 10 * 1024 * 1024;
const DESKTOP_LG_MEDIA_QUERY = "(min-width: 1024px)";

const LazyMarkdownContent = lazy(() => import("./MarkdownContent"));
const LazyPdfCanvasPreview = lazy(
  () => import("@/features/sessions/PdfCanvasPreview"),
);

const LazyMarkdownPreview = ({ content }: { content: string }) => (
  <div className="prose-ledger">
    <Suspense
      fallback={
        <p className="text-sm text-ink-muted">Loading formatted preview…</p>
      }
    >
      <LazyMarkdownContent content={content} />
    </Suspense>
  </div>
);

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

type PreviewPayload =
  | { kind: "pdf"; bytes: Uint8Array }
  | { kind: "image"; blob: Blob }
  | { kind: "markdown" | "text"; content: string };

function ImageBlobPreview({ blob, alt }: { blob: Blob; alt: string }) {
  const [blobUrl, setBlobUrl] = useState<string | null>(null);

  useEffect(() => {
    const url = URL.createObjectURL(blob);
    setBlobUrl(url);
    return () => {
      URL.revokeObjectURL(url);
    };
  }, [blob]);

  if (!blobUrl) {
    return null;
  }

  return (
    <div className="flex h-full items-center justify-center rounded-sm border border-border-hairline bg-surface p-4">
      <img
        src={blobUrl}
        alt={alt}
        className="max-h-full max-w-full object-contain"
      />
    </div>
  );
}

function useIsDesktopLg(): boolean {
  const [matches, setMatches] = useState(() => {
    if (
      typeof window === "undefined" ||
      typeof window.matchMedia !== "function"
    ) {
      return false;
    }
    return window.matchMedia(DESKTOP_LG_MEDIA_QUERY).matches;
  });

  useEffect(() => {
    if (
      typeof window === "undefined" ||
      typeof window.matchMedia !== "function"
    ) {
      return;
    }
    const mql = window.matchMedia(DESKTOP_LG_MEDIA_QUERY);
    const onChange = (event: MediaQueryListEvent) => setMatches(event.matches);
    setMatches(mql.matches);
    mql.addEventListener("change", onChange);
    return () => mql.removeEventListener("change", onChange);
  }, []);

  return matches;
}

/** Docked lg+ right split-pane (auto-collapsing desktop sidebar) and mobile Radix Sheet preview drawer with 10 MB cap, lazy PdfCanvasPreview, and J/K stepping. */
export function FilePreviewDrawer({
  files,
  activeFileId,
  onSelectFile,
  onClose,
}: FilePreviewDrawerProps) {
  const activeIndex = files.findIndex((f) => f.id === activeFileId);
  const activeFile = activeIndex >= 0 ? files[activeIndex] : null;
  const [downloadError, setDownloadError] = useState<string | null>(null);
  const [downloading, setDownloading] = useState(false);
  const isDesktopLg = useIsDesktopLg();
  const setSidebarPreviewAutoCollapsed = useUiStore(
    (state) => state.setSidebarPreviewAutoCollapsed,
  );
  const setFilePreviewDocked = useUiStore(
    (state) => state.setFilePreviewDocked,
  );
  const storedWidth = useUiStore((state) => state.filePreviewWidth);
  const setFilePreviewWidth = useUiStore((state) => state.setFilePreviewWidth);
  const [dragWidth, setDragWidth] = useState<number | null>(null);
  const displayWidth = dragWidth ?? storedWidth;
  const previousFocusRef = useRef<HTMLElement | null>(null);
  const wasOpenRef = useRef(false);

  const handleClose = useCallback(() => {
    onClose();
    const opener = previousFocusRef.current;
    previousFocusRef.current = null;
    if (opener?.isConnected) {
      window.requestAnimationFrame(() => opener.focus());
    }
  }, [onClose]);

  useEffect(() => {
    const isOpen = Boolean(activeFile);
    if (isOpen && !wasOpenRef.current) {
      const current = document.activeElement;
      previousFocusRef.current =
        current instanceof HTMLElement ? current : null;
    }
    wasOpenRef.current = isOpen;
  }, [activeFile]);

  const handleResizePointerDown = (event: ReactPointerEvent<HTMLHRElement>) => {
    if (event.button !== 0) {
      return;
    }
    event.preventDefault();
    const startX = event.clientX;
    const startWidth = displayWidth;
    let latestWidth = startWidth;

    const handleMove = (moveEvent: PointerEvent) => {
      const delta = startX - moveEvent.clientX;
      latestWidth = clampFilePreviewWidth(startWidth + delta);
      setDragWidth(latestWidth);
    };

    const handleUp = () => {
      window.removeEventListener("pointermove", handleMove);
      window.removeEventListener("pointerup", handleUp);
      setDragWidth(null);
      setFilePreviewWidth(latestWidth);
    };

    window.addEventListener("pointermove", handleMove);
    window.addEventListener("pointerup", handleUp);
  };

  const handleResizeKeyDown = (event: KeyboardEvent<HTMLHRElement>) => {
    const step = event.shiftKey ? 48 : 24;
    if (event.key === "ArrowLeft") {
      event.preventDefault();
      setFilePreviewWidth(displayWidth + step);
    } else if (event.key === "ArrowRight") {
      event.preventDefault();
      setFilePreviewWidth(displayWidth - step);
    } else if (event.key === "Home") {
      event.preventDefault();
      setFilePreviewWidth(MAX_FILE_PREVIEW_WIDTH);
    } else if (event.key === "End") {
      event.preventDefault();
      setFilePreviewWidth(MIN_FILE_PREVIEW_WIDTH);
    } else if (event.key === "Enter") {
      event.preventDefault();
      setFilePreviewWidth(DEFAULT_FILE_PREVIEW_WIDTH);
    }
  };

  useEffect(() => {
    const docked = Boolean(activeFile) && isDesktopLg;
    setSidebarPreviewAutoCollapsed(docked);
    setFilePreviewDocked(docked);
    return () => {
      setSidebarPreviewAutoCollapsed(false);
      setFilePreviewDocked(false);
    };
  }, [
    activeFile,
    isDesktopLg,
    setFilePreviewDocked,
    setSidebarPreviewAutoCollapsed,
  ]);

  const kind = activeFile ? getPreviewKind(activeFile) : null;
  const blockedReason = !activeFile
    ? null
    : kind === "unsupported"
      ? `Inline preview is not available for ${activeFile.content_type || "this file type"}. Use Download to open locally.`
      : activeFile.size_bytes > MAX_PREVIEW_BYTES
        ? `File size (${formatBytes(activeFile.size_bytes)}) exceeds the 10 MB inline preview limit. Use Download to open locally.`
        : null;
  const canFetchPreview = Boolean(
    activeFile && kind && kind !== "unsupported" && !blockedReason,
  );

  const previewQuery = useQuery({
    queryKey: ["file-preview", activeFile?.id, kind],
    enabled: canFetchPreview,
    staleTime: 5 * 60 * 1000,
    gcTime: 10 * 60 * 1000,
    queryFn: async ({ signal }): Promise<PreviewPayload> => {
      if (!activeFile || !kind || kind === "unsupported") {
        throw new Error("Preview unavailable.");
      }
      const presignRes = await apiClient.GET("/api/v1/files/{id}/download", {
        params: { path: { id: activeFile.id } },
        signal,
      });
      if (presignRes.error || !presignRes.data) {
        throw toApiRequestError(
          presignRes.response.status,
          presignRes.error,
          `Unable to load preview for ${activeFile.filename}.`,
        );
      }

      const fileRes = await globalThis.fetch(presignRes.data.download_url, {
        signal,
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
        return { kind: "pdf", bytes: new Uint8Array(buf) };
      }

      if (kind === "image") {
        const blob = await fileRes.blob();
        return { kind: "image", blob };
      }

      const content = await fileRes.text();
      return { kind, content };
    },
  });

  const handleDownload = async () => {
    if (!activeFile || downloading) {
      return;
    }
    setDownloadError(null);
    setDownloading(true);
    try {
      await downloadMaterialFile(activeFile.id, activeFile.filename);
    } catch (err) {
      setDownloadError(
        err instanceof Error
          ? err.message
          : `Unable to download ${activeFile.filename}.`,
      );
    } finally {
      setDownloading(false);
    }
  };

  const stepFile = useCallback(
    (delta: -1 | 1) => {
      if (files.length <= 1 || activeIndex < 0) {
        return;
      }
      const nextIndex = (activeIndex + delta + files.length) % files.length;
      const nextFile = files[nextIndex];
      if (nextFile) {
        setDownloadError(null);
        onSelectFile(nextFile.id);
      }
    },
    [activeIndex, files, onSelectFile],
  );

  useEffect(() => {
    if (!activeFile || !isDesktopLg) {
      return;
    }
    const handleGlobalKeyDown = (event: globalThis.KeyboardEvent) => {
      if (event.metaKey || event.ctrlKey || event.altKey) {
        return;
      }
      const target = event.target;
      if (
        target instanceof HTMLInputElement ||
        target instanceof HTMLTextAreaElement ||
        target instanceof HTMLSelectElement ||
        (target instanceof HTMLElement && target.isContentEditable)
      ) {
        return;
      }
      if (event.key === "Escape") {
        event.preventDefault();
        handleClose();
      } else if (event.key.toLowerCase() === "j") {
        event.preventDefault();
        stepFile(1);
      } else if (event.key.toLowerCase() === "k") {
        event.preventDefault();
        stepFile(-1);
      }
    };
    window.addEventListener("keydown", handleGlobalKeyDown);
    return () => window.removeEventListener("keydown", handleGlobalKeyDown);
  }, [activeFile, handleClose, isDesktopLg, stepFile]);

  const handleSheetKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.metaKey || event.ctrlKey || event.altKey) {
      return;
    }
    const target = event.target;
    if (
      target instanceof HTMLInputElement ||
      target instanceof HTMLTextAreaElement ||
      target instanceof HTMLSelectElement ||
      (target instanceof HTMLElement && target.isContentEditable)
    ) {
      return;
    }
    if (event.key.toLowerCase() === "j") {
      event.preventDefault();
      stepFile(1);
      return;
    }
    if (event.key.toLowerCase() === "k") {
      event.preventDefault();
      stepFile(-1);
    }
  };

  const renderBodyAndFooter = (file: FileObject) => (
    <>
      <div className="scrollbar-stable flex-1 overflow-auto bg-canvas p-4">
        {downloadError ? (
          <div className="mb-3">
            <AlertBanner variant="error" message={downloadError} />
          </div>
        ) : null}
        {blockedReason ? (
          <div className="space-y-4 rounded-md border border-border-hairline bg-surface p-6">
            <p className="text-sm text-ink-body">{blockedReason}</p>
            <button
              type="button"
              disabled={downloading}
              onClick={() => {
                void handleDownload();
              }}
              className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
            >
              <Download className="h-4 w-4" aria-hidden="true" />
              <span>Download {file.filename}</span>
            </button>
          </div>
        ) : previewQuery.isPending ? (
          <div className="space-y-3 rounded-md border border-border-hairline bg-surface p-5">
            <div className="h-4 w-40 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
            <div className="h-64 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          </div>
        ) : previewQuery.error ? (
          <AlertBanner
            variant="error"
            message={
              previewQuery.error instanceof Error
                ? previewQuery.error.message
                : `Unable to preview ${file.filename}.`
            }
          />
        ) : previewQuery.data?.kind === "pdf" ? (
          <Suspense
            fallback={
              <div className="space-y-3 rounded-md border border-border-hairline bg-surface p-5">
                <div className="h-4 w-40 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                <div className="h-64 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
              </div>
            }
          >
            <LazyPdfCanvasPreview
              key={file.id}
              bytes={previewQuery.data.bytes}
              filename={file.filename}
            />
          </Suspense>
        ) : previewQuery.data?.kind === "image" ? (
          <ImageBlobPreview
            key={file.id}
            blob={previewQuery.data.blob}
            alt={file.filename}
          />
        ) : previewQuery.data?.kind === "markdown" ? (
          <div className="rounded-sm border border-border-hairline bg-surface p-5">
            <LazyMarkdownPreview content={previewQuery.data.content} />
          </div>
        ) : previewQuery.data?.kind === "text" ? (
          <pre className="mono-id overflow-x-auto rounded-sm border border-border-hairline bg-surface p-4 text-xs leading-relaxed text-ink-strong">
            {previewQuery.data.content}
          </pre>
        ) : null}
      </div>

      <footer className="flex items-center justify-between border-t border-border-hairline bg-surface-muted px-5 py-2 text-xs text-ink-muted">
        <span className="tabular-nums">
          File {activeIndex + 1} of {files.length}
        </span>
        <span className="mono-id hidden pointer-fine:inline">
          J/K step · Esc close
        </span>
      </footer>
    </>
  );

  const renderHeaderActions = () => (
    <div className="flex items-center gap-1.5">
      {files.length > 1 ? (
        <>
          <button
            type="button"
            onClick={() => stepFile(-1)}
            aria-label="Previous file"
            title="Previous file (K)"
            className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
          >
            <ChevronLeft className="h-4 w-4" aria-hidden="true" />
          </button>
          <button
            type="button"
            onClick={() => stepFile(1)}
            aria-label="Next file"
            title="Next file (J)"
            className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 w-8 items-center justify-center rounded-sm border border-border-control bg-surface text-ink-strong hover:bg-surface-muted"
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
        className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 items-center gap-1.5 rounded-sm bg-primary px-3 text-xs font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
      >
        <Download className="h-3.5 w-3.5" aria-hidden="true" />
        <span>Download</span>
      </button>

      <button
        type="button"
        onClick={handleClose}
        aria-label="Close preview"
        className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-rail-hover hover:text-ink-strong"
      >
        <X className="h-4 w-4" aria-hidden="true" />
      </button>
    </div>
  );

  if (isDesktopLg) {
    if (!activeFile) {
      return null;
    }
    return (
      <aside
        aria-label="File preview"
        style={{ width: `${displayWidth}px` }}
        className="fixed inset-y-0 right-0 z-30 flex h-dvh max-w-full shrink-0 flex-col border-l border-border-hairline bg-surface text-ink-body shadow-card"
      >
        <hr
          tabIndex={0}
          aria-orientation="vertical"
          aria-label="Resize preview pane"
          aria-valuemin={MIN_FILE_PREVIEW_WIDTH}
          aria-valuemax={MAX_FILE_PREVIEW_WIDTH}
          aria-valuenow={displayWidth}
          title="Drag to resize · Double-click to reset"
          onPointerDown={handleResizePointerDown}
          onDoubleClick={() => setFilePreviewWidth(DEFAULT_FILE_PREVIEW_WIDTH)}
          onKeyDown={handleResizeKeyDown}
          className="m-0 border-0 absolute inset-y-0 -left-1.5 z-40 h-full w-3 cursor-col-resize touch-none bg-transparent transition-colors hover:bg-primary/20 focus-visible:bg-primary/30"
        />
        <header className="flex flex-wrap items-center justify-between gap-3 border-b border-border-hairline bg-surface-muted px-5 py-3.5">
          <div className="min-w-0 flex-1 space-y-1">
            <div className="flex min-w-0 items-center gap-2">
              <FileText
                className="h-4 w-4 shrink-0 text-ink-muted"
                aria-hidden="true"
              />
              <h2
                title={activeFile.filename}
                className="mono-id truncate text-sm font-semibold text-ink-strong"
              >
                {activeFile.filename}
              </h2>
            </div>
            <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted tabular-nums">
              <span>{formatBytes(activeFile.size_bytes)}</span>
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
          {renderHeaderActions()}
        </header>
        {renderBodyAndFooter(activeFile)}
      </aside>
    );
  }

  return (
    <Sheet
      open={Boolean(activeFile)}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) {
          handleClose();
        }
      }}
    >
      <SheetContent
        side="right"
        showCloseButton={false}
        aria-label="File preview"
        onKeyDown={handleSheetKeyDown}
        className="flex h-full w-full flex-col gap-0 p-0 text-ink-body sm:max-w-xl"
      >
        {activeFile ? (
          <>
            <SheetHeader className="flex-row flex-wrap items-center justify-between gap-3 space-y-0 bg-surface-muted px-5 py-3.5">
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex min-w-0 items-center gap-2">
                  <FileText
                    className="h-4 w-4 shrink-0 text-ink-muted"
                    aria-hidden="true"
                  />
                  <SheetTitle
                    title={activeFile.filename}
                    className="mono-id truncate text-sm font-semibold text-ink-strong"
                  >
                    {activeFile.filename}
                  </SheetTitle>
                </div>
                <SheetDescription asChild>
                  <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted tabular-nums">
                    <span>{formatBytes(activeFile.size_bytes)}</span>
                    <span aria-hidden="true">·</span>
                    <span
                      title={activeFile.sha256_hex}
                      className="mono-id inline-flex items-center gap-1 rounded-xs border border-status-green-border bg-status-green-soft px-1.5 py-0.5 text-status-green-text"
                    >
                      <ShieldCheck className="h-3 w-3" aria-hidden="true" />
                      <span>SHA-256 {activeFile.sha256_hex.slice(0, 12)}</span>
                    </span>
                  </div>
                </SheetDescription>
              </div>
              {renderHeaderActions()}
            </SheetHeader>
            {renderBodyAndFooter(activeFile)}
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  );
}
