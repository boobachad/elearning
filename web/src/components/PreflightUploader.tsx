import { sha256 } from "@noble/hashes/sha2.js";
import { bytesToHex } from "@noble/hashes/utils.js";
import {
  AlertCircle,
  CheckCircle2,
  FolderUp,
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
import { ApiRequestError, apiClient, toApiRequestError } from "../api/client";
import type {
  HashWorkerRequest,
  HashWorkerResponse,
} from "../workers/preflight.worker";
import { AlertBanner } from "./AlertBanner";

const MAX_FILE_SIZE_BYTES = 200 * 1024 * 1024;
const MAGIC_READ_BYTES = 265;

const PROHIBITED_ARCHIVE_EXTENSIONS = [
  ".zip",
  ".tar",
  ".gz",
  ".tgz",
  ".bz2",
  ".xz",
  ".7z",
  ".rar",
] as const;

const ZIP_CONTAINER_DOCUMENT_EXTENSIONS = [
  ".docx",
  ".xlsx",
  ".pptx",
  ".docm",
  ".xlsm",
  ".pptm",
  ".odt",
  ".ods",
  ".odp",
  ".epub",
] as const;

function isZipContainerDocumentFilename(filename: string): boolean {
  const lower = filename.trim().toLowerCase();
  return ZIP_CONTAINER_DOCUMENT_EXTENSIONS.some((ext) => lower.endsWith(ext));
}

export interface PreflightUploaderProps {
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
  | "hashing"
  | "uploading"
  | "completing"
  | "done"
  | "failed";

interface StagedFileCandidate {
  id: string;
  file: File;
  relativePath: string;
  rawSectionName: string;
  normalizedSectionName: string;
  rawFilename: string;
  normalizedFilename: string;
  sourceFolderPath: string;
  promoted: boolean;
  intrinsicErrors: string[];
  uploadStatus: UploadItemStatus;
  uploadError: string | null;
}

interface ValidatedStagedItem extends StagedFileCandidate {
  errors: string[];
}

interface FileWithRelativePath {
  file: File;
  relativePath: string;
}

function isFileEntry(entry: FileSystemEntry): entry is FileSystemFileEntry {
  return entry.isFile;
}

function isDirectoryEntry(
  entry: FileSystemEntry,
): entry is FileSystemDirectoryEntry {
  return entry.isDirectory;
}

/** Applies Unicode NFC normalization, rejects slashes/control chars, trims, and collapses whitespace to underscores. */
export function normalizeMaterialName(raw: string): {
  value: string;
  error: string | null;
} {
  const nfc = raw.normalize("NFC");
  if (/[/\\]/.test(nfc)) {
    return {
      value: "",
      error: "Material and file names must not contain slashes.",
    };
  }
  for (const ch of nfc) {
    const code = ch.codePointAt(0) ?? 0;
    const isControl = code < 0x20 || (code >= 0x7f && code <= 0x9f);
    if (isControl && !/\s/.test(ch)) {
      return {
        value: "",
        error: "Material and file names must not contain control characters.",
      };
    }
  }
  const parts = nfc.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) {
    return { value: "", error: "Name cannot be empty." };
  }
  const normalized = parts.join("_");
  if (normalized === "." || normalized === "..") {
    return { value: "", error: "Invalid file or section name." };
  }
  return { value: normalized, error: null };
}

function findProhibitedArchiveExtension(filename: string): string | null {
  const lower = filename.trim().toLowerCase();
  for (const ext of PROHIBITED_ARCHIVE_EXTENSIONS) {
    if (lower.endsWith(ext)) {
      return ext;
    }
  }
  return null;
}

async function readSliceArrayBuffer(blob: Blob): Promise<ArrayBuffer> {
  if (typeof blob.arrayBuffer === "function") {
    return blob.arrayBuffer();
  }
  return new Promise<ArrayBuffer>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      if (reader.result instanceof ArrayBuffer) {
        resolve(reader.result);
      } else {
        reject(new Error("Unable to read file bytes."));
      }
    };
    reader.onerror = () => {
      reject(reader.error ?? new Error("Unable to read file bytes."));
    };
    reader.readAsArrayBuffer(blob);
  });
}

function detectArchiveMagicBytes(bytes: Uint8Array): string | null {
  if (
    bytes.length >= 4 &&
    bytes[0] === 0x50 &&
    bytes[1] === 0x4b &&
    ((bytes[2] === 0x03 && bytes[3] === 0x04) ||
      (bytes[2] === 0x05 && bytes[3] === 0x06) ||
      (bytes[2] === 0x07 && bytes[3] === 0x08))
  ) {
    return "ZIP";
  }
  if (bytes.length >= 2 && bytes[0] === 0x1f && bytes[1] === 0x8b) {
    return "GZIP";
  }
  if (
    bytes.length >= 4 &&
    bytes[0] === 0x52 &&
    bytes[1] === 0x61 &&
    bytes[2] === 0x72 &&
    bytes[3] === 0x21
  ) {
    return "RAR";
  }
  if (
    bytes.length >= 6 &&
    bytes[0] === 0x37 &&
    bytes[1] === 0x7a &&
    bytes[2] === 0xbc &&
    bytes[3] === 0xaf &&
    bytes[4] === 0x27 &&
    bytes[5] === 0x1c
  ) {
    return "7z";
  }
  if (
    bytes.length >= 3 &&
    bytes[0] === 0x42 &&
    bytes[1] === 0x5a &&
    bytes[2] === 0x68
  ) {
    return "BZIP2";
  }
  if (
    bytes.length >= 6 &&
    bytes[0] === 0xfd &&
    bytes[1] === 0x37 &&
    bytes[2] === 0x7a &&
    bytes[3] === 0x58 &&
    bytes[4] === 0x5a &&
    bytes[5] === 0x00
  ) {
    return "XZ";
  }
  // TAR "ustar" magic starts at byte offset 257.
  if (
    bytes.length >= 262 &&
    bytes[257] === 0x75 &&
    bytes[258] === 0x73 &&
    bytes[259] === 0x74 &&
    bytes[260] === 0x61 &&
    bytes[261] === 0x72
  ) {
    return "TAR";
  }
  return null;
}

async function computeSha256Fallback(
  file: File,
  onProgress?: (percent: number) => void,
): Promise<string> {
  const hasher = sha256.create();
  if (typeof file.stream === "function") {
    const reader = file.stream().getReader();
    let loadedBytes = 0;
    let lastProgressAt = 0;
    while (true) {
      const { done, value } = await reader.read();
      if (done) {
        break;
      }
      if (value && value.byteLength > 0) {
        hasher.update(value);
        loadedBytes += value.byteLength;
        const now = Date.now();
        if (onProgress && file.size > 0 && now - lastProgressAt >= 100) {
          lastProgressAt = now;
          onProgress(
            Math.min(100, Math.round((loadedBytes / file.size) * 100)),
          );
        }
      }
    }
  } else {
    const buf = await readSliceArrayBuffer(file);
    hasher.update(new Uint8Array(buf));
  }
  onProgress?.(100);
  return bytesToHex(hasher.digest());
}

async function computeSha256WithWorker(
  file: File,
  worker: Worker,
  onProgress?: (percent: number) => void,
): Promise<string> {
  const requestId = `${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  return new Promise<string>((resolve, reject) => {
    const handleMessage = (event: MessageEvent<HashWorkerResponse>) => {
      const data = event.data;
      if (!data || data.requestId !== requestId) {
        return;
      }
      if (data.type === "progress") {
        if (onProgress && data.totalBytes > 0) {
          onProgress(
            Math.min(
              100,
              Math.round((data.loadedBytes / data.totalBytes) * 100),
            ),
          );
        }
        return;
      }
      worker.onmessage = null;
      worker.onerror = null;
      if (data.type === "result") {
        onProgress?.(100);
        resolve(data.sha256Hex);
        return;
      }
      reject(new Error(data.message || "Worker SHA-256 hashing failed."));
    };

    const handleError = (event: ErrorEvent) => {
      worker.onmessage = null;
      worker.onerror = null;
      reject(new Error(event.message || "Worker SHA-256 hashing failed."));
    };

    worker.onmessage = handleMessage;
    worker.onerror = handleError;
    const req: HashWorkerRequest = { type: "hash", requestId, file };
    worker.postMessage(req);
  });
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  const kb = bytes / 1024;
  if (kb < 1024) {
    return `${kb.toFixed(1)} KB`;
  }
  const mb = kb / 1024;
  return `${mb.toFixed(1)} MB`;
}

async function readAllDirectoryEntries(
  reader: FileSystemDirectoryReader,
): Promise<FileSystemEntry[]> {
  const all: FileSystemEntry[] = [];
  while (true) {
    const batch = await new Promise<FileSystemEntry[]>((resolve, reject) => {
      reader.readEntries(resolve, reject);
    });
    if (batch.length === 0) {
      break;
    }
    all.push(...batch);
  }
  return all;
}

async function readEntryFiles(
  entry: FileSystemEntry,
  parentPath = "",
): Promise<FileWithRelativePath[]> {
  const currentPath = parentPath ? `${parentPath}/${entry.name}` : entry.name;
  if (isFileEntry(entry)) {
    const file = await new Promise<File>((resolve, reject) => {
      entry.file(resolve, reject);
    });
    return [{ file, relativePath: currentPath }];
  }
  if (isDirectoryEntry(entry)) {
    const children = await readAllDirectoryEntries(entry.createReader());
    const nested: FileWithRelativePath[] = [];
    for (const child of children) {
      const childFiles = await readEntryFiles(child, currentPath);
      nested.push(...childFiles);
    }
    return nested;
  }
  return [];
}

async function extractDroppedFiles(
  dataTransfer: DataTransfer,
): Promise<FileWithRelativePath[]> {
  const items = dataTransfer.items;
  if (items && items.length > 0) {
    const entries: FileSystemEntry[] = [];
    for (const item of Array.from(items)) {
      if (typeof item.webkitGetAsEntry === "function") {
        const entry = item.webkitGetAsEntry();
        if (entry) {
          entries.push(entry);
        }
      }
    }
    if (entries.length > 0) {
      const collected: FileWithRelativePath[] = [];
      for (const entry of entries) {
        const entryFiles = await readEntryFiles(entry);
        collected.push(...entryFiles);
      }
      return collected;
    }
  }

  return Array.from(dataTransfer.files).map((file) => ({
    file,
    relativePath: file.webkitRelativePath || file.name,
  }));
}

async function buildCandidate(
  input: FileWithRelativePath,
  mode: "timeline" | "section",
  targetSectionName: string | undefined,
  indexSeed: number,
): Promise<StagedFileCandidate> {
  const normalizedRel = input.relativePath.replaceAll("\\", "/");
  const segments = normalizedRel.split("/").filter(Boolean);
  const rawFilename =
    segments.length > 0 ? segments[segments.length - 1] : input.file.name;
  const dirs = segments.length > 1 ? segments.slice(0, -1) : [];

  const intrinsicErrors: string[] = [];
  const fileNorm = normalizeMaterialName(rawFilename);
  if (fileNorm.error) {
    intrinsicErrors.push(fileNorm.error);
  }
  const normalizedFilename = fileNorm.value || rawFilename;

  let rawSectionName = targetSectionName ?? "";
  let normalizedSectionName = targetSectionName ?? "";
  let sourceFolderPath = "";
  let promoted = false;

  if (mode === "section") {
    if (dirs.length > 0) {
      intrinsicErrors.push(
        "Folders cannot be dropped into a section. Drop flat files only.",
      );
    }
    const secNorm = normalizeMaterialName(rawSectionName);
    if (secNorm.value) {
      normalizedSectionName = secNorm.value;
    }
  } else if (dirs.length === 0) {
    intrinsicErrors.push(
      "Timeline folder uploads require a folder. Add loose files inside a section.",
    );
  } else if (dirs.length === 1) {
    rawSectionName = dirs[0];
    sourceFolderPath = dirs[0];
    const secNorm = normalizeMaterialName(rawSectionName);
    if (secNorm.error) {
      intrinsicErrors.push(secNorm.error);
    }
    normalizedSectionName = secNorm.value || rawSectionName;
  } else if (dirs.length === 2) {
    rawSectionName = dirs[1];
    sourceFolderPath = `${dirs[0]}/${dirs[1]}`;
    promoted = true;
    const secNorm = normalizeMaterialName(rawSectionName);
    if (secNorm.error) {
      intrinsicErrors.push(secNorm.error);
    }
    normalizedSectionName = secNorm.value || rawSectionName;
  } else {
    rawSectionName = dirs[dirs.length - 1];
    sourceFolderPath = dirs.join("/");
    normalizedSectionName = rawSectionName;
    intrinsicErrors.push(
      `Folder depth exceeds 2 levels (${dirs.join("/")}). Flatten folders to at most 2 levels.`,
    );
  }

  if (input.file.size <= 0) {
    intrinsicErrors.push("File cannot be empty (0 bytes).");
  } else if (input.file.size > MAX_FILE_SIZE_BYTES) {
    intrinsicErrors.push("File exceeds the 200 MB size limit.");
  }

  const badExt = findProhibitedArchiveExtension(rawFilename);
  if (badExt) {
    intrinsicErrors.push(
      `Prohibited archive extension (${badExt}). Archives are not allowed.`,
    );
  } else if (input.file.size > 0) {
    const headerBuf = await readSliceArrayBuffer(
      input.file.slice(0, MAGIC_READ_BYTES),
    );
    const detectedArchive = detectArchiveMagicBytes(new Uint8Array(headerBuf));
    if (
      detectedArchive &&
      !(
        detectedArchive === "ZIP" && isZipContainerDocumentFilename(rawFilename)
      )
    ) {
      intrinsicErrors.push(
        `Prohibited archive content detected (${detectedArchive}). Archives are not allowed.`,
      );
    }
  }

  return {
    id: `${Date.now()}-${indexSeed}-${Math.random().toString(36).slice(2, 8)}`,
    file: input.file,
    relativePath: input.relativePath,
    rawSectionName,
    normalizedSectionName,
    rawFilename,
    normalizedFilename,
    sourceFolderPath,
    promoted,
    intrinsicErrors,
    uploadStatus: "ready",
    uploadError: null,
  };
}

function validateStagedBatch(
  candidates: readonly StagedFileCandidate[],
  mode: "timeline" | "section",
  existingSections: ReadonlyArray<{ id: string; name: string }>,
  existingFilesInSection: ReadonlyArray<{ id: string; filename: string }>,
  replaceFile: { id: string; filename: string } | null,
): ValidatedStagedItem[] {
  const existingSectionLower = new Set(
    existingSections.map((s) => s.name.trim().toLowerCase()),
  );
  const existingFileLower = new Set(
    existingFilesInSection
      .filter((f) => f.id !== replaceFile?.id)
      .map((f) => f.filename.trim().toLowerCase()),
  );

  const sectionSources = new Map<string, Set<string>>();
  const batchFileCounts = new Map<string, number>();

  for (const item of candidates) {
    const secKey = item.normalizedSectionName.trim().toLowerCase();
    const fileKey = item.normalizedFilename.trim().toLowerCase();

    if (mode === "timeline" && secKey && item.sourceFolderPath) {
      const sources = sectionSources.get(secKey) ?? new Set<string>();
      sources.add(item.sourceFolderPath);
      sectionSources.set(secKey, sources);
    }

    if (fileKey) {
      const compositeKey = `${secKey}::${fileKey}`;
      batchFileCounts.set(
        compositeKey,
        (batchFileCounts.get(compositeKey) ?? 0) + 1,
      );
    }
  }

  return candidates.map((item) => {
    const errors = [...item.intrinsicErrors];
    const secKey = item.normalizedSectionName.trim().toLowerCase();
    const fileKey = item.normalizedFilename.trim().toLowerCase();

    if (mode === "timeline" && secKey) {
      if (existingSectionLower.has(secKey)) {
        errors.push(
          `Section "${item.normalizedSectionName}" already exists in this session (409 collision).`,
        );
      }
      const sources = sectionSources.get(secKey);
      if (sources && sources.size > 1) {
        errors.push(
          `Promoted section "${item.normalizedSectionName}" collides across multiple folder paths (${Array.from(sources).join(", ")}).`,
        );
      }
    }

    if (mode === "section" && fileKey && existingFileLower.has(fileKey)) {
      errors.push(
        `File "${item.normalizedFilename}" already exists in "${item.normalizedSectionName}" (409 collision).`,
      );
    }

    if (mode === "section" && replaceFile && candidates.length > 1) {
      errors.push(`Select only 1 file when replacing ${replaceFile.filename}.`);
    }

    if (fileKey) {
      const compositeKey = `${secKey}::${fileKey}`;
      if ((batchFileCounts.get(compositeKey) ?? 0) > 1) {
        errors.push(
          `Duplicate file "${item.normalizedFilename}" in section "${item.normalizedSectionName}".`,
        );
      }
    }

    return { ...item, errors };
  });
}

/** Depth-2 folder & flat section material uploader with client-side preflight validation and SHA-256 pipeline. */
export function PreflightUploader({
  sessionId,
  mode,
  existingSections = [],
  targetSectionId,
  targetSectionName = "",
  existingFilesInSection = [],
  replaceFile = null,
  onUploadComplete,
  onCancel,
}: PreflightUploaderProps) {
  const inputId = useId();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const workerRef = useRef<Worker | null>(null);
  const [candidates, setCandidates] = useState<StagedFileCandidate[]>([]);
  const [dragActive, setDragActive] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [hashProgress, setHashProgress] = useState<Record<string, number>>({});
  const [globalError, setGlobalError] = useState<string | null>(null);

  const terminateWorker = useCallback(() => {
    if (workerRef.current) {
      workerRef.current.terminate();
      workerRef.current = null;
    }
  }, []);

  useEffect(() => {
    return () => {
      terminateWorker();
    };
  }, [terminateWorker]);

  const setInputDirectoryAttribute = useCallback(
    (el: HTMLInputElement | null) => {
      inputRef.current = el;
      if (el) {
        el.webkitdirectory = mode === "timeline";
      }
    },
    [mode],
  );

  const validatedItems = useMemo(
    () =>
      validateStagedBatch(
        candidates,
        mode,
        existingSections,
        existingFilesInSection,
        replaceFile,
      ),
    [candidates, mode, existingSections, existingFilesInSection, replaceFile],
  );

  const hasBlockingErrors = validatedItems.some(
    (item) => item.errors.length > 0,
  );
  const readyCount = validatedItems.filter(
    (item) => item.uploadStatus !== "done",
  ).length;

  const ingestFiles = useCallback(
    async (filesWithPaths: FileWithRelativePath[]) => {
      if (filesWithPaths.length === 0) {
        return;
      }
      setGlobalError(null);
      const nextCandidates: StagedFileCandidate[] = [];
      for (let idx = 0; idx < filesWithPaths.length; idx += 1) {
        const built = await buildCandidate(
          filesWithPaths[idx],
          mode,
          targetSectionName,
          idx,
        );
        nextCandidates.push(built);
      }
      setCandidates((prev) =>
        replaceFile ? nextCandidates : [...prev, ...nextCandidates],
      );
    },
    [mode, replaceFile, targetSectionName],
  );

  const handleInputChange = async (event: ChangeEvent<HTMLInputElement>) => {
    const fileList = event.target.files;
    if (!fileList || fileList.length === 0) {
      return;
    }
    const items: FileWithRelativePath[] = Array.from(fileList).map((file) => ({
      file,
      relativePath: file.webkitRelativePath || file.name,
    }));
    event.target.value = "";
    await ingestFiles(items);
  };

  const handleDrop = async (event: DragEvent<HTMLElement>) => {
    event.preventDefault();
    setDragActive(false);
    const extracted = await extractDroppedFiles(event.dataTransfer);
    await ingestFiles(extracted);
  };

  const updateItemState = (
    id: string,
    status: UploadItemStatus,
    uploadError: string | null = null,
  ) => {
    setCandidates((prev) =>
      prev.map((item) =>
        item.id === id ? { ...item, uploadStatus: status, uploadError } : item,
      ),
    );
  };

  const handleUpload = async () => {
    if (uploading || validatedItems.length === 0 || hasBlockingErrors) {
      return;
    }
    setUploading(true);
    setGlobalError(null);
    let anyFailed = false;

    try {
      for (const item of validatedItems) {
        if (item.uploadStatus === "done") {
          continue;
        }
        try {
          updateItemState(item.id, "hashing");
          setHashProgress((prev) => ({ ...prev, [item.id]: 0 }));

          const updateProgress = (pct: number) => {
            setHashProgress((prev) => ({ ...prev, [item.id]: pct }));
          };

          let sha256Hex: string;
          if (typeof Worker !== "undefined") {
            if (!workerRef.current) {
              workerRef.current = new Worker(
                new URL("../workers/preflight.worker.ts", import.meta.url),
                { type: "module" },
              );
            }
            sha256Hex = await computeSha256WithWorker(
              item.file,
              workerRef.current,
              updateProgress,
            );
          } else {
            sha256Hex = await computeSha256Fallback(item.file, updateProgress);
          }

          updateItemState(item.id, "uploading");
          const contentType =
            item.file.type.trim() || "application/octet-stream";
          const presignRes = await apiClient.POST("/api/v1/files/presign", {
            body: {
              session_id: sessionId,
              material_section_id:
                mode === "section" ? (targetSectionId ?? null) : null,
              section_name:
                mode === "timeline" ? item.normalizedSectionName : null,
              filename: item.normalizedFilename,
              content_type: contentType,
              size_bytes: item.file.size,
              sha256_hex: sha256Hex,
              replace_file_id: replaceFile?.id ?? null,
            },
          });

          if (presignRes.error || !presignRes.data) {
            throw toApiRequestError(
              presignRes.response.status,
              presignRes.error,
              `Unable to prepare upload for ${item.normalizedFilename}.`,
            );
          }

          const putResponse = await globalThis.fetch(
            presignRes.data.upload_url,
            {
              method: presignRes.data.method || "PUT",
              headers: {
                "Content-Type": contentType,
              },
              body: item.file,
            },
          );
          if (!putResponse.ok) {
            throw new ApiRequestError(
              putResponse.status,
              "OBJECT_UPLOAD_FAILED",
              `Object storage rejected upload for ${item.normalizedFilename} (${putResponse.status}).`,
            );
          }

          updateItemState(item.id, "completing");
          const completeRes = await apiClient.POST("/api/v1/files/complete", {
            body: {
              file_id: presignRes.data.file_id,
            },
          });

          if (completeRes.error || !completeRes.data) {
            throw toApiRequestError(
              completeRes.response.status,
              completeRes.error,
              `Unable to verify upload for ${item.normalizedFilename}.`,
            );
          }

          updateItemState(item.id, "done");
        } catch (err) {
          anyFailed = true;
          const message =
            err instanceof Error
              ? err.message
              : `Upload failed for ${item.normalizedFilename}.`;
          updateItemState(item.id, "failed", message);
        }
      }

      if (anyFailed) {
        setGlobalError(
          "One or more files failed to upload. Review the item status below.",
        );
      } else {
        setCandidates([]);
        await onUploadComplete();
      }
    } finally {
      setUploading(false);
    }
  };

  const pickerLabel =
    mode === "timeline" ? "Select folder(s)" : "Select file(s)";
  const actionButtonText = replaceFile
    ? "Replace file"
    : `+ ${mode === "timeline" ? "Upload Folder(s)" : "Add Files"}`;

  return (
    <div className="rounded-md border border-border-hairline bg-surface p-4 space-y-4">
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
            Max 200 MB per file. Folders up to 2 levels. No .zip or archive
            files.
          </p>
        </div>

        {onCancel ? (
          <button
            type="button"
            disabled={uploading}
            onClick={() => {
              terminateWorker();
              onCancel();
            }}
            aria-label="Close uploader"
            className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong disabled:opacity-50"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        ) : null}
      </div>

      <section
        aria-label="Material upload drop zone"
        data-testid="preflight-dropzone"
        onDragOver={(event) => {
          event.preventDefault();
          setDragActive(true);
        }}
        onDragLeave={() => setDragActive(false)}
        onDrop={(event) => {
          void handleDrop(event);
        }}
        className={`rounded-sm border border-dashed p-5 text-center transition-colors duration-150 ${
          dragActive
            ? "border-primary bg-surface-tint"
            : "border-border-control bg-canvas"
        }`}
      >
        <FolderUp
          className="mx-auto h-6 w-6 text-ink-muted"
          aria-hidden="true"
        />
        <p className="mt-2 text-sm font-medium text-ink-strong">
          {mode === "timeline"
            ? "Drop folder(s) here or choose from your computer"
            : "Drop flat files here or choose from your computer"}
        </p>
        <p className="mt-1 text-xs text-ink-muted">
          {mode === "timeline"
            ? "Depth-2 subfolders promote to top-level sections; empty folders are omitted."
            : "Files are added directly to this section with Unicode NFC and space-to-underscore normalization."}
        </p>

        <div className="mt-3 flex justify-center">
          <label
            htmlFor={inputId}
            className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-primary"
          >
            <Upload className="h-4 w-4" aria-hidden="true" />
            <span>{actionButtonText}</span>
          </label>
          <input
            id={inputId}
            ref={setInputDirectoryAttribute}
            aria-label={pickerLabel}
            type="file"
            multiple={!replaceFile}
            disabled={uploading}
            onChange={(event) => {
              void handleInputChange(event);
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
          aria-label="Preflight Preview"
          className="rounded-sm border border-border-hairline bg-canvas p-3 space-y-3"
        >
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border-hairline pb-2">
            <p className="text-xs font-semibold uppercase tracking-wide text-ink-muted">
              Preflight preview ({validatedItems.length}{" "}
              {validatedItems.length === 1 ? "item" : "items"})
            </p>
            <button
              type="button"
              disabled={uploading}
              onClick={() => {
                setCandidates([]);
                setGlobalError(null);
              }}
              className="text-xs font-medium text-ink-muted hover:text-ink-strong disabled:opacity-50"
            >
              Clear
            </button>
          </div>

          <ul className="divide-y divide-border-hairline">
            {validatedItems.map((item) => {
              const itemHasError = item.errors.length > 0;
              return (
                <li
                  key={item.id}
                  className="flex flex-wrap items-start justify-between gap-3 py-2.5 text-sm"
                >
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      {item.normalizedSectionName ? (
                        <span className="rounded-xs border border-border-hairline bg-surface-muted px-2 py-0.5 text-xs font-medium text-ink-strong">
                          {item.normalizedSectionName}
                        </span>
                      ) : null}
                      <span className="font-mono text-xs font-medium text-ink-strong break-all">
                        {item.normalizedFilename}
                      </span>
                      {item.rawFilename !== item.normalizedFilename ? (
                        <span className="text-xs text-ink-muted">
                          (from {item.rawFilename})
                        </span>
                      ) : null}
                      <span className="text-xs tabular-nums text-ink-muted">
                        {formatBytes(item.file.size)}
                      </span>
                    </div>

                    {item.promoted ? (
                      <p className="text-xs text-ink-muted">
                        Promoted from {item.sourceFolderPath}
                      </p>
                    ) : null}

                    {itemHasError ? (
                      <div className="space-y-0.5">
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
                      </div>
                    ) : null}

                    {item.uploadStatus === "done" ? (
                      <p className="flex items-center gap-1.5 text-xs font-medium text-status-green-text">
                        <CheckCircle2
                          className="h-3.5 w-3.5 shrink-0"
                          aria-hidden="true"
                        />
                        <span>Uploaded and verified</span>
                      </p>
                    ) : item.uploadStatus === "failed" && item.uploadError ? (
                      <p
                        role="alert"
                        className="text-xs font-medium text-status-red-text"
                      >
                        {item.uploadError}
                      </p>
                    ) : item.uploadStatus !== "ready" ? (
                      <p className="text-xs text-primary tabular-nums">
                        {item.uploadStatus === "hashing"
                          ? `Computing SHA-256... (${hashProgress[item.id] ?? 0}%)`
                          : item.uploadStatus === "uploading"
                            ? "Uploading to storage..."
                            : "Verifying integrity..."}
                      </p>
                    ) : null}
                  </div>

                  <button
                    type="button"
                    disabled={uploading}
                    aria-label={`Remove ${item.rawFilename}`}
                    onClick={() => {
                      setCandidates((prev) =>
                        prev.filter((candidate) => candidate.id !== item.id),
                      );
                    }}
                    className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-status-red-text disabled:opacity-50"
                  >
                    <Trash2 className="h-4 w-4" aria-hidden="true" />
                  </button>
                </li>
              );
            })}
          </ul>

          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border-hairline pt-2">
            <p className="text-xs text-ink-muted">
              {hasBlockingErrors
                ? "Resolve or remove blocked items before uploading."
                : "Ready to upload."}
            </p>
            <button
              type="button"
              disabled={hasBlockingErrors || readyCount === 0 || uploading}
              onClick={() => {
                void handleUpload();
              }}
              className="inline-flex h-9 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
            >
              {uploading
                ? "Uploading..."
                : replaceFile
                  ? "Replace file"
                  : `Upload ${readyCount} ${readyCount === 1 ? "file" : "files"}`}
            </button>
          </div>
        </section>
      ) : null}
    </div>
  );
}
