import {
  ChevronDown,
  ChevronRight,
  Download,
  Eye,
  FolderPlus,
  MoveRight,
  Pencil,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
  X,
} from "lucide-react";
import { type FormEvent, useCallback, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type FileObject,
  type MaterialSection,
  toApiRequestError,
} from "../api/client";
import { AlertBanner } from "./AlertBanner";
import { FilePreviewDrawer } from "./FilePreviewDrawer";
import { normalizeMaterialName, PreflightUploader } from "./PreflightUploader";

export interface MaterialSectionAccordionProps {
  sessionId: string;
  sessionSlug: string;
  sections: readonly MaterialSection[];
  canEdit: boolean;
  onSessionChanged: () => Promise<void>;
}

function formatFileSize(bytes: number): string {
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

function modalDialogRef(dialog: HTMLDialogElement | null) {
  if (!dialog) {
    return;
  }
  if (!dialog.open) {
    if (typeof dialog.showModal === "function") {
      dialog.showModal();
    } else {
      dialog.setAttribute("open", "");
    }
  }
  return () => {
    if (dialog.open) {
      if (typeof dialog.close === "function") {
        dialog.close();
      } else {
        dialog.removeAttribute("open");
      }
    }
  };
}

/** Flat 1-level MaterialSection accordions with A-Z file rows, SHA-256 badges, download, and unlocked mutations. */
export function MaterialSectionAccordion({
  sessionId,
  sessionSlug,
  sections,
  canEdit,
  onSessionChanged,
}: MaterialSectionAccordionProps) {
  const [collapsedIds, setCollapsedIds] = useState<Set<string>>(
    () => new Set(),
  );
  const [newSectionName, setNewSectionName] = useState("");
  const [creatingSectionOpen, setCreatingSectionOpen] = useState(false);
  const [renamingSectionId, setRenamingSectionId] = useState<string | null>(
    null,
  );
  const [renameDraft, setRenameDraft] = useState("");
  const [addingFilesSectionId, setAddingFilesSectionId] = useState<
    string | null
  >(null);
  const [replacingFile, setReplacingFile] = useState<{
    sectionId: string;
    file: FileObject;
  } | null>(null);
  const [movingFile, setMovingFile] = useState<{
    sourceSectionId: string;
    file: FileObject;
    targetSectionId: string;
  } | null>(null);
  const [deletingSection, setDeletingSection] =
    useState<MaterialSection | null>(null);
  const [previewFileId, setPreviewFileId] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const sortedSections = useMemo(
    () =>
      [...sections].sort((a, b) =>
        a.name.localeCompare(b.name, undefined, { sensitivity: "base" }),
      ),
    [sections],
  );

  const allSortedFiles = useMemo(
    () =>
      sortedSections.flatMap((section) =>
        [...section.files].sort((a, b) =>
          a.filename.localeCompare(b.filename, undefined, {
            sensitivity: "base",
          }),
        ),
      ),
    [sortedSections],
  );

  const toggleSection = useCallback((sectionId: string) => {
    setCollapsedIds((prev) => {
      const next = new Set(prev);
      if (next.has(sectionId)) {
        next.delete(sectionId);
      } else {
        next.add(sectionId);
      }
      return next;
    });
  }, []);

  const handleCreateSection = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);
    const norm = normalizeMaterialName(newSectionName);
    if (norm.error) {
      setErrorMessage(norm.error);
      return;
    }
    setBusy(true);
    try {
      const res = await apiClient.POST("/api/v1/sessions/{slug}/sections", {
        params: { path: { slug: sessionSlug } },
        body: { name: norm.value },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to create material section.",
        );
      }
      setNewSectionName("");
      setCreatingSectionOpen(false);
      toast.success(`Created section ${res.data.name}.`);
      await onSessionChanged();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to create material section.",
      );
    } finally {
      setBusy(false);
    }
  };

  const handleRenameSection = async (
    event: FormEvent<HTMLFormElement>,
    sectionId: string,
  ) => {
    event.preventDefault();
    setErrorMessage(null);
    const norm = normalizeMaterialName(renameDraft);
    if (norm.error) {
      setErrorMessage(norm.error);
      return;
    }
    setBusy(true);
    try {
      const res = await apiClient.PATCH(
        "/api/v1/sessions/{slug}/sections/{sectionId}",
        {
          params: { path: { slug: sessionSlug, sectionId } },
          body: { name: norm.value },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to rename material section.",
        );
      }
      setRenamingSectionId(null);
      setRenameDraft("");
      toast.success(`Renamed section to ${res.data.name}.`);
      await onSessionChanged();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to rename material section.",
      );
    } finally {
      setBusy(false);
    }
  };

  const handleConfirmDeleteSection = async () => {
    if (!deletingSection || busy) {
      return;
    }
    setBusy(true);
    setErrorMessage(null);
    try {
      const res = await apiClient.DELETE(
        "/api/v1/sessions/{slug}/sections/{sectionId}",
        {
          params: {
            path: { slug: sessionSlug, sectionId: deletingSection.id },
          },
        },
      );
      if (res.error) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to delete material section.",
        );
      }
      toast.success(`Deleted section ${deletingSection.name}.`);
      setDeletingSection(null);
      await onSessionChanged();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to delete material section.",
      );
    } finally {
      setBusy(false);
    }
  };

  const handleDownloadFile = async (file: FileObject) => {
    setErrorMessage(null);
    try {
      const res = await apiClient.GET("/api/v1/files/{id}/download", {
        params: { path: { id: file.id } },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          `Unable to download ${file.filename}.`,
        );
      }
      window.open(res.data.download_url, "_blank", "noopener,noreferrer");
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : `Unable to download ${file.filename}.`,
      );
    }
  };

  const handleMoveFile = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!movingFile?.targetSectionId || busy) {
      return;
    }
    setBusy(true);
    setErrorMessage(null);
    try {
      const res = await apiClient.PATCH("/api/v1/files/{id}/move", {
        params: { path: { id: movingFile.file.id } },
        body: { target_section_id: movingFile.targetSectionId },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          `Unable to move ${movingFile.file.filename}.`,
        );
      }
      toast.success(`Moved ${movingFile.file.filename}.`);
      setMovingFile(null);
      await onSessionChanged();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : `Unable to move ${movingFile.file.filename}.`,
      );
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteFile = async (file: FileObject) => {
    if (busy) {
      return;
    }
    setBusy(true);
    setErrorMessage(null);
    try {
      const res = await apiClient.DELETE("/api/v1/files/{id}", {
        params: { path: { id: file.id } },
      });
      if (res.error) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          `Unable to delete ${file.filename}.`,
        );
      }
      toast.success(`Deleted ${file.filename}.`);
      await onSessionChanged();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : `Unable to delete ${file.filename}.`,
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-label="Material sections" className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-xl font-semibold text-ink-strong">Materials</h2>

        {canEdit && !creatingSectionOpen ? (
          <button
            type="button"
            onClick={() => {
              setCreatingSectionOpen(true);
              setErrorMessage(null);
            }}
            className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted"
          >
            <FolderPlus className="h-4 w-4" aria-hidden="true" />
            <span>New section</span>
          </button>
        ) : null}
      </div>

      {errorMessage ? (
        <AlertBanner variant="error" message={errorMessage} />
      ) : null}

      {canEdit && creatingSectionOpen ? (
        <form
          onSubmit={(event) => {
            void handleCreateSection(event);
          }}
          className="rounded-md border border-border-hairline bg-surface p-4 space-y-3"
          noValidate
        >
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-60 flex-1 space-y-1.5">
              <label
                htmlFor="new-material-section-name"
                className="block text-sm font-medium text-ink-strong"
              >
                Section name
              </label>
              <input
                id="new-material-section-name"
                type="text"
                value={newSectionName}
                onChange={(event) => setNewSectionName(event.target.value)}
                placeholder="e.g. Lecture_Slides"
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>

            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setCreatingSectionOpen(false);
                  setNewSectionName("");
                }}
                className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={busy || !newSectionName.trim()}
                className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
              >
                Create section
              </button>
            </div>
          </div>
        </form>
      ) : null}

      {sortedSections.length === 0 ? (
        <div className="rounded-md border border-border-hairline bg-surface p-5">
          <p className="text-sm text-ink-muted">
            No material sections uploaded yet.
          </p>
        </div>
      ) : (
        <div className="space-y-3">
          {sortedSections.map((section) => {
            const isOpen = !collapsedIds.has(section.id);
            const sortedFiles = [...section.files].sort((a, b) =>
              a.filename.localeCompare(b.filename, undefined, {
                sensitivity: "base",
              }),
            );
            const otherSections = sortedSections.filter(
              (other) => other.id !== section.id,
            );
            const isRenaming = canEdit && renamingSectionId === section.id;
            const isAddingFiles =
              canEdit && addingFilesSectionId === section.id;
            const isReplacingInSection =
              canEdit && replacingFile?.sectionId === section.id;

            return (
              <div
                key={section.id}
                className="overflow-hidden rounded-md border border-border-hairline bg-surface"
              >
                <div
                  className={`flex flex-wrap items-center justify-between gap-3 bg-surface-muted px-4 py-3 ${
                    isOpen ? "border-b border-border-hairline" : ""
                  }`}
                >
                  <div className="flex min-w-0 items-center gap-2.5">
                    <button
                      type="button"
                      aria-expanded={isOpen}
                      aria-controls={`section-panel-${section.id}`}
                      onClick={() => toggleSection(section.id)}
                      className="inline-flex items-center gap-2 text-left text-base font-semibold text-ink-strong hover:text-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    >
                      {isOpen ? (
                        <ChevronDown
                          className="h-4 w-4 shrink-0 text-ink-muted"
                          aria-hidden="true"
                        />
                      ) : (
                        <ChevronRight
                          className="h-4 w-4 shrink-0 text-ink-muted"
                          aria-hidden="true"
                        />
                      )}
                      <span className="truncate">{section.name}</span>
                    </button>
                    <span className="rounded-xs border border-border-hairline bg-surface px-2 py-0.5 text-xs font-medium tabular-nums text-ink-muted">
                      {sortedFiles.length}{" "}
                      {sortedFiles.length === 1 ? "file" : "files"}
                    </span>
                  </div>

                  {canEdit ? (
                    <div className="flex flex-wrap items-center gap-1.5">
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => {
                          if (collapsedIds.has(section.id)) {
                            toggleSection(section.id);
                          }
                          setReplacingFile(null);
                          setAddingFilesSectionId((prev) =>
                            prev === section.id ? null : section.id,
                          );
                        }}
                        className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                      >
                        <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                        <span>+ Add Files</span>
                      </button>
                      <button
                        type="button"
                        disabled={busy}
                        aria-label={`Rename ${section.name}`}
                        onClick={() => {
                          setRenamingSectionId(section.id);
                          setRenameDraft(section.name);
                          setErrorMessage(null);
                        }}
                        className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                      >
                        <Pencil className="h-3.5 w-3.5" aria-hidden="true" />
                        <span>Rename</span>
                      </button>
                      <button
                        type="button"
                        disabled={busy}
                        aria-label={`Delete ${section.name}`}
                        onClick={() => setDeletingSection(section)}
                        className="inline-flex h-8 items-center gap-1 rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
                      >
                        <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                        <span>Delete section</span>
                      </button>
                    </div>
                  ) : null}
                </div>

                {isRenaming ? (
                  <form
                    onSubmit={(event) => {
                      void handleRenameSection(event, section.id);
                    }}
                    className="flex flex-wrap items-end gap-2 border-b border-border-hairline bg-canvas px-4 py-3"
                    noValidate
                  >
                    <div className="min-w-52 flex-1 space-y-1">
                      <label
                        htmlFor={`rename-section-${section.id}`}
                        className="block text-xs font-medium text-ink-strong"
                      >
                        Rename section
                      </label>
                      <input
                        id={`rename-section-${section.id}`}
                        type="text"
                        value={renameDraft}
                        onChange={(event) => setRenameDraft(event.target.value)}
                        className="h-9 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong"
                      />
                    </div>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => {
                        setRenamingSectionId(null);
                        setRenameDraft("");
                      }}
                      className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                    >
                      Cancel
                    </button>
                    <button
                      type="submit"
                      disabled={busy || !renameDraft.trim()}
                      className="inline-flex h-9 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
                    >
                      Save name
                    </button>
                  </form>
                ) : null}

                <div
                  id={`section-panel-${section.id}`}
                  className="accordion-grid"
                  data-open={isOpen ? "true" : "false"}
                  aria-hidden={!isOpen}
                  inert={!isOpen ? true : undefined}
                >
                  <div className="divide-y divide-border-hairline">
                    {isAddingFiles ? (
                      <div className="p-4 bg-canvas">
                        <PreflightUploader
                          sessionId={sessionId}
                          mode="section"
                          targetSectionId={section.id}
                          targetSectionName={section.name}
                          existingFilesInSection={section.files.map((f) => ({
                            id: f.id,
                            filename: f.filename,
                          }))}
                          onUploadComplete={async () => {
                            setAddingFilesSectionId(null);
                            await onSessionChanged();
                          }}
                          onCancel={() => setAddingFilesSectionId(null)}
                        />
                      </div>
                    ) : null}

                    {isReplacingInSection && replacingFile ? (
                      <div className="p-4 bg-canvas">
                        <PreflightUploader
                          sessionId={sessionId}
                          mode="section"
                          targetSectionId={section.id}
                          targetSectionName={section.name}
                          existingFilesInSection={section.files.map((f) => ({
                            id: f.id,
                            filename: f.filename,
                          }))}
                          replaceFile={{
                            id: replacingFile.file.id,
                            filename: replacingFile.file.filename,
                          }}
                          onUploadComplete={async () => {
                            setReplacingFile(null);
                            await onSessionChanged();
                          }}
                          onCancel={() => setReplacingFile(null)}
                        />
                      </div>
                    ) : null}

                    {sortedFiles.length === 0 ? (
                      <p className="px-4 py-4 text-sm text-ink-muted">
                        No files in this section.
                      </p>
                    ) : (
                      sortedFiles.map((file) => (
                        <div
                          key={file.id}
                          className="cv-row px-4 py-3 space-y-2"
                        >
                          <div className="flex flex-wrap items-center justify-between gap-3">
                            <div className="min-w-0 flex-1 space-y-1">
                              <div className="flex flex-wrap items-center gap-2">
                                <span className="mono-id text-sm font-medium text-ink-strong break-all">
                                  {file.filename}
                                </span>
                                <span className="text-xs tabular-nums text-ink-muted">
                                  {formatFileSize(file.size_bytes)}
                                </span>
                              </div>
                              <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted">
                                <span
                                  title={file.sha256_hex}
                                  className="mono-id inline-flex items-center gap-1 rounded-xs border border-status-green-border bg-status-green-soft px-1.5 py-0.5 text-status-green-text"
                                >
                                  <ShieldCheck
                                    className="h-3 w-3"
                                    aria-hidden="true"
                                  />
                                  <span>
                                    SHA-256 {file.sha256_hex.slice(0, 12)}
                                  </span>
                                </span>
                                <span>{file.content_type}</span>
                              </div>
                            </div>

                            <div className="flex flex-wrap items-center gap-1.5">
                              <button
                                type="button"
                                onClick={() => setPreviewFileId(file.id)}
                                aria-label={`Preview ${file.filename}`}
                                className="btn-tactile inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                              >
                                <Eye
                                  className="h-3.5 w-3.5"
                                  aria-hidden="true"
                                />
                                <span>Preview</span>
                              </button>

                              <button
                                type="button"
                                onClick={() => {
                                  void handleDownloadFile(file);
                                }}
                                aria-label={`Download ${file.filename}`}
                                className="btn-tactile inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong shadow-control hover:bg-surface-muted"
                              >
                                <Download
                                  className="h-3.5 w-3.5"
                                  aria-hidden="true"
                                />
                                <span>Download</span>
                              </button>

                              {canEdit ? (
                                <>
                                  <button
                                    type="button"
                                    disabled={busy}
                                    aria-label={`Replace ${file.filename}`}
                                    onClick={() => {
                                      setAddingFilesSectionId(null);
                                      setReplacingFile({
                                        sectionId: section.id,
                                        file,
                                      });
                                    }}
                                    className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                                  >
                                    <RefreshCw
                                      className="h-3.5 w-3.5"
                                      aria-hidden="true"
                                    />
                                    <span>Replace</span>
                                  </button>

                                  {otherSections.length > 0 ? (
                                    <button
                                      type="button"
                                      disabled={busy}
                                      aria-label={`Move ${file.filename}`}
                                      onClick={() =>
                                        setMovingFile({
                                          sourceSectionId: section.id,
                                          file,
                                          targetSectionId: otherSections[0].id,
                                        })
                                      }
                                      className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                                    >
                                      <MoveRight
                                        className="h-3.5 w-3.5"
                                        aria-hidden="true"
                                      />
                                      <span>Move</span>
                                    </button>
                                  ) : null}

                                  <button
                                    type="button"
                                    disabled={busy}
                                    aria-label={`Delete ${file.filename}`}
                                    onClick={() => {
                                      void handleDeleteFile(file);
                                    }}
                                    className="inline-flex h-8 items-center gap-1 rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
                                  >
                                    <Trash2
                                      className="h-3.5 w-3.5"
                                      aria-hidden="true"
                                    />
                                    <span>Delete</span>
                                  </button>
                                </>
                              ) : null}
                            </div>
                          </div>

                          {canEdit && movingFile?.file.id === file.id ? (
                            <form
                              onSubmit={(event) => {
                                void handleMoveFile(event);
                              }}
                              className="flex flex-wrap items-end gap-2 rounded-sm border border-border-hairline bg-canvas p-3"
                            >
                              <div className="min-w-48 flex-1 space-y-1">
                                <label
                                  htmlFor={`move-target-${file.id}`}
                                  className="block text-xs font-medium text-ink-strong"
                                >
                                  Move {file.filename} to section
                                </label>
                                <select
                                  id={`move-target-${file.id}`}
                                  value={movingFile.targetSectionId}
                                  onChange={(event) =>
                                    setMovingFile({
                                      ...movingFile,
                                      targetSectionId: event.target.value,
                                    })
                                  }
                                  className="h-9 w-full rounded-sm border border-border-control bg-surface px-2.5 text-sm text-ink-strong"
                                >
                                  {otherSections.map((target) => (
                                    <option key={target.id} value={target.id}>
                                      {target.name}
                                    </option>
                                  ))}
                                </select>
                              </div>
                              <button
                                type="button"
                                disabled={busy}
                                onClick={() => setMovingFile(null)}
                                className="inline-flex h-9 items-center rounded-sm border border-border-control bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
                              >
                                Cancel
                              </button>
                              <button
                                type="submit"
                                disabled={busy}
                                className="inline-flex h-9 items-center rounded-sm bg-primary px-3 text-xs font-medium text-surface hover:bg-primary-hover disabled:opacity-50"
                              >
                                Confirm move
                              </button>
                            </form>
                          ) : null}
                        </div>
                      ))
                    )}
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      <FilePreviewDrawer
        files={allSortedFiles}
        activeFileId={previewFileId}
        onSelectFile={setPreviewFileId}
        onClose={() => setPreviewFileId(null)}
      />

      {canEdit && deletingSection ? (
        <dialog
          ref={modalDialogRef}
          aria-labelledby="delete-section-dialog-title"
          onCancel={(event) => {
            event.preventDefault();
            setDeletingSection(null);
          }}
          className="m-auto w-full max-w-md rounded-md border border-border-hairline bg-surface p-6 text-ink-body shadow-popover backdrop:bg-ink-strong/40 overscroll-contain"
        >
          <div className="space-y-4">
            <div className="flex items-center justify-between border-b border-border-hairline pb-3">
              <h3
                id="delete-section-dialog-title"
                className="text-lg font-semibold text-ink-strong"
              >
                Delete section
              </h3>
              <button
                type="button"
                onClick={() => setDeletingSection(null)}
                aria-label="Close dialog"
                className="inline-flex h-8 w-8 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong"
              >
                <X className="h-4 w-4" aria-hidden="true" />
              </button>
            </div>
            <p className="text-sm text-ink-body">
              Delete {deletingSection.name}? This removes all uploaded files in
              this section.
            </p>
            <div className="flex flex-wrap justify-end gap-2 border-t border-border-hairline pt-4">
              <button
                type="button"
                disabled={busy}
                onClick={() => setDeletingSection(null)}
                className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  void handleConfirmDeleteSection();
                }}
                className="inline-flex h-10 items-center justify-center rounded-sm bg-status-red-text px-4 text-sm font-medium text-surface hover:opacity-90 disabled:opacity-50"
              >
                Delete section
              </button>
            </div>
          </div>
        </dialog>
      ) : null}
    </section>
  );
}
