import { useMutation, useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  CheckCircle2,
  FolderUp,
  RotateCcw,
  Trash2,
  Upload,
  X,
} from "lucide-react";
import {
  type ChangeEvent,
  type DragEvent,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { ApiRequestError, apiClient, toApiRequestError } from "@/api/client";
import { AlertBanner } from "@/components/AlertBanner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { formatBytes, formatUploadLimit } from "@/lib/format";
import { computeFileSha256 } from "@/lib/sha256";

const DEFAULT_MAX_FILE_SIZE_BYTES = 200 * 1024 * 1024;
const BATCH_CONFIRM_THRESHOLD = 5;
const PROHIBITED_EXTENSIONS = [
  ".zip",
  ".tar",
  ".gz",
  ".tgz",
  ".bz2",
  ".xz",
  ".7z",
  ".rar",
  ".docm",
  ".xlsm",
  ".pptm",
] as const;

export interface FileUploaderProps {
  sessionId: string;
  mode: "timeline" | "section";
  existingSections?: ReadonlyArray<{ id: string; name: string }>;
  targetSectionId?: string;
  targetSectionName?: string;
  existingFilesInSection?: ReadonlyArray<{ id: string; filename: string }>;
  replaceFile?: { id: string; filename: string } | null;
  onUploadComplete: () => Promise<void> | void;
  onCancel?: () => void;
}

type UploadItemStatus =
  | "ready"
  | "uploading"
  | "completing"
  | "done"
  | "failed";

interface StagedFileCandidate {
  id: string;
  file: File;
  rawSectionName: string;
  normalizedSectionName: string;
  rawFilename: string;
  normalizedFilename: string;
  intrinsicErrors: string[];
  uploadStatus: UploadItemStatus;
  uploadError: string | null;
}

/** Applies Unicode NFC normalization, rejects slashes/control chars, trims, and collapses whitespace to underscores. */
export function normalizeMaterialName(raw: string): {
  value: string;
  error: string | null;
} {
  const nfc = raw.normalize("NFC");
  if (/[/\\]/.test(nfc))
    return {
      value: "",
      error: "Material and file names must not contain slashes.",
    };
  for (const ch of nfc) {
    const code = ch.codePointAt(0) ?? 0;
    if ((code < 0x20 || (code >= 0x7f && code <= 0x9f)) && !/\s/.test(ch)) {
      return {
        value: "",
        error: "Material and file names must not contain control characters.",
      };
    }
  }
  const parts = nfc.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return { value: "", error: "Name cannot be empty." };
  const normalized = parts.join("_");
  if (normalized === "." || normalized === "..")
    return { value: "", error: "Invalid file or section name." };
  return { value: normalized, error: null };
}

interface DroppedFileItem {
  file: File;
  relativePath: string;
}

interface WebkitFileSystemEntry {
  isFile: boolean;
  isDirectory: boolean;
  name: string;
  fullPath: string;
  file?: (
    success: (file: File) => void,
    error?: (err: DOMException) => void,
  ) => void;
  createReader?: () => {
    readEntries: (
      success: (entries: WebkitFileSystemEntry[]) => void,
      error?: (err: DOMException) => void,
    ) => void;
  };
}

async function readDirectoryEntry(
  entry: WebkitFileSystemEntry,
): Promise<WebkitFileSystemEntry[]> {
  if (!entry.createReader) return [];
  const reader = entry.createReader();
  const collected: WebkitFileSystemEntry[] = [];
  while (true) {
    const batch = await new Promise<WebkitFileSystemEntry[]>((resolve) => {
      reader.readEntries(
        (entries) => resolve(entries),
        () => resolve([]),
      );
    });
    if (batch.length === 0) break;
    collected.push(...batch);
  }
  return collected;
}

async function collectEntries(
  entries: readonly WebkitFileSystemEntry[],
): Promise<DroppedFileItem[]> {
  const out: DroppedFileItem[] = [];
  const walk = async (entry: WebkitFileSystemEntry): Promise<void> => {
    if (entry.isFile && entry.file) {
      const file = await new Promise<File | null>((resolve) => {
        entry.file?.(
          (f) => resolve(f),
          () => resolve(null),
        );
      });
      if (file) {
        const rel = entry.fullPath.replace(/^\/+/, "") || file.name;
        out.push({ file, relativePath: rel });
      }
      return;
    }
    if (entry.isDirectory) {
      const children = await readDirectoryEntry(entry);
      for (const child of children) {
        await walk(child);
      }
    }
  };
  for (const entry of entries) {
    await walk(entry);
  }
  return out;
}

interface UploadWithProgressParams {
  url: string;
  method: string;
  file: File;
  contentType: string;
  onProgress: (pct: number) => void;
  onRegisterXhr?: (xhr: XMLHttpRequest | null) => void;
}

function uploadWithProgress({
  url,
  method,
  file,
  contentType,
  onProgress,
  onRegisterXhr,
}: UploadWithProgressParams): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    onRegisterXhr?.(xhr);
    const cleanup = () => {
      onRegisterXhr?.(null);
    };
    xhr.open(method || "PUT", url);
    xhr.setRequestHeader("Content-Type", contentType);
    xhr.upload.onprogress = (ev) => {
      if (ev.lengthComputable && ev.total > 0)
        onProgress(Math.min(100, Math.round((ev.loaded / ev.total) * 100)));
    };
    xhr.onload = () => {
      cleanup();
      if (xhr.status >= 200 && xhr.status < 300) {
        onProgress(100);
        resolve();
        return;
      }
      reject(
        new ApiRequestError(
          xhr.status,
          "OBJECT_UPLOAD_FAILED",
          `Storage rejected upload (${xhr.status}).`,
        ),
      );
    };
    xhr.onerror = () => {
      cleanup();
      reject(
        new ApiRequestError(
          0,
          "OBJECT_UPLOAD_FAILED",
          "Network error during upload.",
        ),
      );
    };
    xhr.onabort = () => {
      cleanup();
      reject(new ApiRequestError(0, "UPLOAD_ABORTED", "Upload was cancelled."));
    };
    xhr.send(file);
  });
}

interface BuildCandidateParams {
  file: File;
  relativePath: string;
  mode: "timeline" | "section";
  targetSectionName: string;
  indexSeed: number;
  maxBytes: number;
}

function buildCandidate({
  file,
  relativePath,
  mode,
  targetSectionName,
  indexSeed,
  maxBytes,
}: BuildCandidateParams): StagedFileCandidate {
  const segments = relativePath
    .replaceAll("\\", "/")
    .split("/")
    .filter(Boolean);
  const rawFilename = segments.at(-1) ?? file.name;
  const dirs = segments.length > 1 ? segments.slice(0, -1) : [];
  const intrinsicErrors: string[] = [];
  const fileNorm = normalizeMaterialName(rawFilename);
  if (fileNorm.error) intrinsicErrors.push(fileNorm.error);
  let rawSectionName = targetSectionName;
  let normalizedSectionName = targetSectionName;
  if (mode === "section") {
    if (dirs.length > 0)
      intrinsicErrors.push(
        "Folders cannot be dropped into a section. Drop flat files only.",
      );
    const secNorm = normalizeMaterialName(rawSectionName);
    if (secNorm.value) normalizedSectionName = secNorm.value;
  } else if (dirs.length === 0) {
    intrinsicErrors.push(
      "Timeline folder uploads require a folder. Add loose files inside a section.",
    );
  } else {
    const leafDir = dirs.at(-1) ?? targetSectionName;
    rawSectionName = leafDir;
    if (dirs.length <= 2) {
      const secNorm = normalizeMaterialName(rawSectionName);
      if (secNorm.error) intrinsicErrors.push(secNorm.error);
      normalizedSectionName = secNorm.value || rawSectionName;
    } else {
      intrinsicErrors.push(
        `Folder depth exceeds 2 levels (${dirs.join("/")}).`,
      );
    }
  }
  if (file.size <= 0) intrinsicErrors.push("File cannot be empty (0 bytes).");
  else if (file.size > maxBytes)
    intrinsicErrors.push(
      `File exceeds the ${formatUploadLimit(maxBytes)} size limit.`,
    );
  const badExt = PROHIBITED_EXTENSIONS.find((ext) =>
    rawFilename.trim().toLowerCase().endsWith(ext),
  );
  if (badExt)
    intrinsicErrors.push(
      `Prohibited file extension (${badExt}). Archives and macro-enabled files are not allowed.`,
    );
  return {
    id: `${Date.now()}-${indexSeed}-${Math.random().toString(36).slice(2, 8)}`,
    file,
    rawSectionName,
    normalizedSectionName,
    rawFilename,
    normalizedFilename: fileNorm.value || rawFilename,
    intrinsicErrors,
    uploadStatus: "ready",
    uploadError: null,
  };
}

/** Streamlined material uploader with drag-and-drop folder ingestion, abortable XHR progress, retry, and AlertDialog confirmation. */
export function FileUploader({
  sessionId,
  mode,
  existingSections = [],
  targetSectionId,
  targetSectionName = "",
  existingFilesInSection = [],
  replaceFile = null,
  onUploadComplete,
  onCancel,
}: FileUploaderProps) {
  const inputId = useId();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const activeXhrRef = useRef<XMLHttpRequest | null>(null);
  const cancelledRef = useRef(false);
  const dragDepthRef = useRef(0);

  const [candidates, setCandidates] = useState<StagedFileCandidate[]>([]);
  const [dragActive, setDragActive] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [progressById, setProgressById] = useState<Record<string, number>>({});
  const [globalError, setGlobalError] = useState<string | null>(null);

  useEffect(() => {
    return () => {
      cancelledRef.current = true;
      activeXhrRef.current?.abort();
    };
  }, []);

  const { data: authConfig } = useQuery({
    queryKey: ["auth", "config"],
    queryFn: async ({ signal }) => {
      const res = await apiClient.GET("/api/v1/auth/config", { signal });
      return res.error || !res.data ? null : res.data;
    },
    staleTime: 5 * 60 * 1000,
  });
  const maxBytes =
    authConfig?.max_upload_bytes && authConfig.max_upload_bytes > 0
      ? authConfig.max_upload_bytes
      : DEFAULT_MAX_FILE_SIZE_BYTES;

  const setInputRef = useCallback(
    (el: HTMLInputElement | null) => {
      inputRef.current = el;
      if (el) el.webkitdirectory = mode === "timeline";
    },
    [mode],
  );

  const validatedItems = useMemo(() => {
    const existingSec = new Set(
      existingSections.map((s) => s.name.trim().toLowerCase()),
    );
    const existingFiles = new Set(
      existingFilesInSection
        .filter((f) => f.id !== replaceFile?.id)
        .map((f) => f.filename.trim().toLowerCase()),
    );
    const counts = new Map<string, number>();
    for (const c of candidates) {
      const key = `${c.normalizedSectionName.trim().toLowerCase()}::${c.normalizedFilename.trim().toLowerCase()}`;
      counts.set(key, (counts.get(key) ?? 0) + 1);
    }
    return candidates.map((item) => {
      const errors = [...item.intrinsicErrors];
      const secKey = item.normalizedSectionName.trim().toLowerCase();
      const fileKey = item.normalizedFilename.trim().toLowerCase();
      if (mode === "timeline" && secKey && existingSec.has(secKey))
        errors.push(`Section "${item.normalizedSectionName}" already exists.`);
      if (mode === "section" && fileKey && existingFiles.has(fileKey))
        errors.push(`File "${item.normalizedFilename}" already exists.`);
      if (mode === "section" && replaceFile && candidates.length > 1)
        errors.push(
          `Select only 1 file when replacing ${replaceFile.filename}.`,
        );
      if (fileKey && (counts.get(`${secKey}::${fileKey}`) ?? 0) > 1)
        errors.push(`Duplicate file "${item.normalizedFilename}".`);
      return { ...item, errors };
    });
  }, [candidates, existingFilesInSection, existingSections, mode, replaceFile]);

  const hasBlockingErrors = validatedItems.some(
    (item) => item.errors.length > 0,
  );
  const readyCount = validatedItems.filter(
    (item) => item.uploadStatus !== "done",
  ).length;
  const failedItems = validatedItems.filter(
    (item) => item.uploadStatus === "failed",
  );
  const needsConfirmation =
    Boolean(replaceFile) || readyCount >= BATCH_CONFIRM_THRESHOLD;

  const ingestItems = (items: readonly DroppedFileItem[]) => {
    setGlobalError(null);
    const next = items.map((entry, i) =>
      buildCandidate({
        file: entry.file,
        relativePath: entry.relativePath,
        mode,
        targetSectionName,
        indexSeed: i,
        maxBytes,
      }),
    );
    setCandidates((prev) => (replaceFile ? next : [...prev, ...next]));
  };

  const ingest = (files: FileList | File[]) => {
    ingestItems(
      Array.from(files).map((file) => ({
        file,
        relativePath: file.webkitRelativePath || file.name,
      })),
    );
  };

  const presignMutation = useMutation({
    mutationFn: async (p: {
      item: StagedFileCandidate;
      contentType: string;
      sha256Hex: string;
    }) => {
      const res = await apiClient.POST("/api/v1/files/presign", {
        body: {
          session_id: sessionId,
          material_section_id:
            mode === "section" ? (targetSectionId ?? null) : null,
          section_name:
            mode === "timeline" ? p.item.normalizedSectionName : null,
          filename: p.item.normalizedFilename,
          content_type: p.contentType,
          size_bytes: p.item.file.size,
          sha256_hex: p.sha256Hex,
          replace_file_id: replaceFile?.id ?? null,
        },
      });
      if (res.error || !res.data)
        throw toApiRequestError(
          res.response.status,
          res.error,
          `Unable to prepare upload for ${p.item.normalizedFilename}.`,
        );
      return res.data;
    },
  });

  const completeMutation = useMutation({
    mutationFn: async (p: { fileId: string; filename: string }) => {
      const res = await apiClient.POST("/api/v1/files/complete", {
        body: { file_id: p.fileId },
      });
      if (res.error || !res.data)
        throw toApiRequestError(
          res.response.status,
          res.error,
          `Unable to finalize upload for ${p.filename}.`,
        );
      return res.data;
    },
  });

  const setItemStatus = (
    id: string,
    uploadStatus: UploadItemStatus,
    uploadError: string | null = null,
  ) =>
    setCandidates((prev) =>
      prev.map((c) => (c.id === id ? { ...c, uploadStatus, uploadError } : c)),
    );

  const runUploadQueue = async (
    itemsToUpload: readonly StagedFileCandidate[],
  ) => {
    if (uploading || itemsToUpload.length === 0 || hasBlockingErrors) return;
    cancelledRef.current = false;
    setUploading(true);
    setGlobalError(null);
    let anyFailed = false;
    try {
      for (const item of itemsToUpload) {
        if (cancelledRef.current) {
          break;
        }
        try {
          setItemStatus(item.id, "uploading");
          setProgressById((prev) => ({ ...prev, [item.id]: 0 }));
          const contentType =
            item.file.type.trim() || "application/octet-stream";
          const resetCancelledItem = () => {
            setItemStatus(item.id, "ready");
            setProgressById((prev) => ({ ...prev, [item.id]: 0 }));
          };
          const sha256Hex = await computeFileSha256(item.file);
          if (cancelledRef.current) {
            resetCancelledItem();
            break;
          }
          const presign = await presignMutation.mutateAsync({
            item,
            contentType,
            sha256Hex,
          });
          if (cancelledRef.current) {
            resetCancelledItem();
            break;
          }
          await uploadWithProgress({
            url: presign.upload_url,
            method: presign.method,
            file: item.file,
            contentType,
            onProgress: (pct) =>
              setProgressById((prev) => ({ ...prev, [item.id]: pct })),
            onRegisterXhr: (xhr) => {
              activeXhrRef.current = xhr;
            },
          });
          if (cancelledRef.current) {
            resetCancelledItem();
            break;
          }
          setItemStatus(item.id, "completing");
          await completeMutation.mutateAsync({
            fileId: presign.file_id,
            filename: item.normalizedFilename,
          });
          setItemStatus(item.id, "done");
        } catch (err) {
          if (cancelledRef.current) {
            setItemStatus(item.id, "ready");
            setProgressById((prev) => ({ ...prev, [item.id]: 0 }));
            break;
          }
          anyFailed = true;
          setItemStatus(
            item.id,
            "failed",
            err instanceof Error
              ? err.message
              : `Upload failed for ${item.normalizedFilename}.`,
          );
        }
      }
      if (cancelledRef.current) {
        setGlobalError("Upload cancelled.");
      } else if (anyFailed) {
        setGlobalError(
          "One or more files failed to upload. Review item status below.",
        );
      } else {
        setCandidates([]);
        await onUploadComplete();
      }
    } finally {
      activeXhrRef.current = null;
      setUploading(false);
    }
  };

  const handleUploadClick = () => {
    if (uploading || validatedItems.length === 0 || hasBlockingErrors) return;
    if (needsConfirmation) {
      setConfirmOpen(true);
      return;
    }
    void runUploadQueue(
      validatedItems.filter((item) => item.uploadStatus !== "done"),
    );
  };

  const handleCancelUpload = () => {
    if (uploading) {
      cancelledRef.current = true;
      activeXhrRef.current?.abort();
      return;
    }
    onCancel?.();
  };

  return (
    <div className="space-y-4 rounded-md border border-border-hairline bg-surface p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="space-y-1">
          <h3 className="text-sm font-semibold text-ink-strong">
            {replaceFile
              ? `Replace ${replaceFile.filename}`
              : mode === "timeline"
                ? "Upload material folders"
                : `Add files to ${targetSectionName}`}
          </h3>
          <p className="text-xs text-ink-muted">
            Max {formatUploadLimit(maxBytes)} per file. No archives (.zip, .tar,
            .gz, .7z, .rar) or macro-enabled (.docm/.xlsm/.pptm) files.
          </p>
        </div>
        {onCancel ? (
          <button
            type="button"
            onClick={handleCancelUpload}
            aria-label={uploading ? "Cancel active upload" : "Close uploader"}
            className="btn-tactile inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        ) : null}
      </div>
      <section
        aria-label="Material upload drop zone"
        onDragEnter={(e: DragEvent<HTMLElement>) => {
          e.preventDefault();
          dragDepthRef.current += 1;
          setDragActive(true);
        }}
        onDragOver={(e: DragEvent<HTMLElement>) => {
          e.preventDefault();
        }}
        onDragLeave={() => {
          dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
          if (dragDepthRef.current === 0) {
            setDragActive(false);
          }
        }}
        onDrop={(e: DragEvent<HTMLElement>) => {
          e.preventDefault();
          dragDepthRef.current = 0;
          setDragActive(false);
          const rawItems = Array.from(e.dataTransfer.items ?? []);
          const entries: WebkitFileSystemEntry[] = [];
          for (const item of rawItems) {
            const rawEntry = item.webkitGetAsEntry?.();
            if (rawEntry) {
              entries.push(rawEntry as unknown as WebkitFileSystemEntry);
            }
          }
          if (entries.length > 0) {
            void collectEntries(entries)
              .then((dropped) => {
                if (dropped.length > 0) ingestItems(dropped);
              })
              .catch(() => {
                setGlobalError(
                  "Unable to read dropped folder contents. Try dragging again or use the folder picker.",
                );
              });
            return;
          }
          if (e.dataTransfer.files.length) ingest(e.dataTransfer.files);
        }}
        className={`rounded-sm border border-dashed p-5 text-center transition-colors ${dragActive ? "border-primary bg-surface-tint" : "border-border-control bg-canvas"}`}
      >
        <FolderUp
          className="mx-auto h-6 w-6 text-ink-muted"
          aria-hidden="true"
        />
        <p className="mt-2 text-sm font-medium text-ink-strong">
          {mode === "timeline"
            ? "Drag and drop folder(s) here"
            : "Drop files or choose from your computer"}
        </p>
        <div className="mt-3 flex flex-col items-center gap-1.5">
          <label
            htmlFor={inputId}
            className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
          >
            <Upload className="h-4 w-4" aria-hidden="true" />
            <span>
              {replaceFile
                ? "Choose replacement file"
                : mode === "timeline"
                  ? "Browse folder…"
                  : "Select file(s)"}
            </span>
          </label>
          {mode === "timeline" ? (
            <p className="text-xs text-ink-muted">
              Tip: Dragging a folder avoids your browser&apos;s native folder
              upload confirmation prompt.
            </p>
          ) : null}
          <input
            id={inputId}
            ref={setInputRef}
            type="file"
            multiple={!replaceFile}
            disabled={uploading}
            onChange={(e: ChangeEvent<HTMLInputElement>) => {
              if (e.target.files?.length) ingest(e.target.files);
              e.target.value = "";
            }}
            className="sr-only"
          />
        </div>
      </section>
      {globalError ? (
        <AlertBanner variant="error" message={globalError} />
      ) : null}
      {validatedItems.length > 0 ? (
        <section
          aria-label="Upload preview"
          className="space-y-3 rounded-sm border border-border-hairline bg-canvas p-3"
        >
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border-hairline pb-2">
            <p className="text-xs font-semibold uppercase tracking-wide text-ink-muted">
              Staged files ({validatedItems.length})
            </p>
            <div className="flex items-center gap-3">
              {failedItems.length > 1 && !uploading ? (
                <button
                  type="button"
                  onClick={() => void runUploadQueue(failedItems)}
                  className="btn-tactile inline-flex items-center gap-1 text-xs font-medium text-primary hover:text-primary-hover"
                >
                  <RotateCcw className="h-3 w-3" aria-hidden="true" />
                  <span>Retry failed ({failedItems.length})</span>
                </button>
              ) : null}
              <button
                type="button"
                disabled={uploading}
                onClick={() => {
                  setCandidates([]);
                  setGlobalError(null);
                }}
                className="btn-tactile text-xs font-medium text-ink-muted hover:text-ink-strong disabled:opacity-50"
              >
                Clear
              </button>
            </div>
          </div>
          <ul className="divide-y divide-border-hairline">
            {validatedItems.map((item) => {
              const pct = progressById[item.id] ?? 0;
              return (
                <li
                  key={item.id}
                  className="flex items-start justify-between gap-3 py-2 text-sm"
                >
                  <div className="min-w-0 flex-1 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-2">
                      {item.normalizedSectionName ? (
                        <span className="rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-strong">
                          {item.normalizedSectionName}
                        </span>
                      ) : null}
                      <span className="break-all font-mono text-xs font-medium text-ink-strong">
                        {item.normalizedFilename}
                      </span>
                      <span className="text-xs tabular-nums text-ink-muted">
                        {formatBytes(item.file.size)}
                      </span>
                    </div>
                    {item.errors.map((errText) => (
                      <p
                        key={errText}
                        role="alert"
                        className="flex items-center gap-1.5 text-xs font-medium text-status-red-text"
                      >
                        <AlertCircle
                          className="h-3.5 w-3.5 shrink-0"
                          aria-hidden="true"
                        />
                        <span>{errText}</span>
                      </p>
                    ))}
                    {item.uploadStatus === "done" ? (
                      <p className="flex items-center gap-1.5 text-xs font-medium text-status-green-text">
                        <CheckCircle2
                          className="h-3.5 w-3.5 shrink-0"
                          aria-hidden="true"
                        />
                        <span>Uploaded</span>
                      </p>
                    ) : item.uploadStatus === "failed" && item.uploadError ? (
                      <div className="flex flex-wrap items-center gap-2">
                        <p
                          role="alert"
                          className="text-xs font-medium text-status-red-text"
                        >
                          {item.uploadError}
                        </p>
                        {!uploading && item.errors.length === 0 ? (
                          <button
                            type="button"
                            onClick={() => void runUploadQueue([item])}
                            className="btn-tactile inline-flex items-center gap-1 rounded-xs border border-border-control bg-surface px-2 py-0.5 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                          >
                            <RotateCcw className="h-3 w-3" aria-hidden="true" />
                            <span>Retry</span>
                          </button>
                        ) : null}
                      </div>
                    ) : item.uploadStatus !== "ready" ? (
                      <div className="space-y-1">
                        <p className="text-xs tabular-nums text-primary">
                          {item.uploadStatus === "uploading"
                            ? `Uploading… ${pct}%`
                            : "Finalizing…"}
                        </p>
                        <div
                          role="progressbar"
                          aria-valuemin={0}
                          aria-valuemax={100}
                          aria-valuenow={
                            item.uploadStatus === "completing" ? 100 : pct
                          }
                          aria-label={`Upload progress for ${item.normalizedFilename}`}
                          className="h-1.5 w-full overflow-hidden rounded-pill bg-surface-muted"
                        >
                          <div
                            style={{
                              width: `${item.uploadStatus === "completing" ? 100 : pct}%`,
                            }}
                            className="h-full rounded-pill bg-primary transition-[width] duration-150"
                          />
                        </div>
                      </div>
                    ) : null}
                  </div>
                  <button
                    type="button"
                    disabled={uploading}
                    aria-label={`Remove ${item.rawFilename}`}
                    onClick={() =>
                      setCandidates((prev) =>
                        prev.filter((c) => c.id !== item.id),
                      )
                    }
                    className="btn-tactile inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-status-red-text disabled:opacity-50"
                  >
                    <Trash2 className="h-4 w-4" aria-hidden="true" />
                  </button>
                </li>
              );
            })}
          </ul>
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border-hairline pt-2">
            <p className="text-xs text-ink-muted">
              {hasBlockingErrors
                ? "Resolve blocked items before uploading."
                : "Ready to upload."}
            </p>
            <div className="flex items-center gap-2">
              {uploading ? (
                <button
                  type="button"
                  onClick={handleCancelUpload}
                  className="btn-tactile inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
                >
                  Cancel upload
                </button>
              ) : null}
              <button
                type="button"
                disabled={hasBlockingErrors || readyCount === 0 || uploading}
                onClick={handleUploadClick}
                className="btn-tactile inline-flex h-9 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
              >
                {uploading
                  ? "Uploading…"
                  : replaceFile
                    ? "Replace file"
                    : `Upload ${readyCount} ${readyCount === 1 ? "file" : "files"}`}
              </button>
            </div>
          </div>
        </section>
      ) : null}

      <AlertDialog open={confirmOpen} onOpenChange={setConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {replaceFile
                ? `Replace ${replaceFile.filename}?`
                : `Upload ${readyCount} files?`}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {replaceFile
                ? `This will overwrite "${replaceFile.filename}" in ${targetSectionName || "this section"} with the newly selected file.`
                : `You are about to upload ${readyCount} files to this session.`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setConfirmOpen(false);
                void runUploadQueue(
                  validatedItems.filter((item) => item.uploadStatus !== "done"),
                );
              }}
            >
              {replaceFile ? "Replace file" : `Upload ${readyCount} files`}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
