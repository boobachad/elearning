import { useMutation } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, Pencil, Plus, Trash2 } from "lucide-react";
import {
  type FormEvent,
  type KeyboardEvent as ReactKeyboardEvent,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from "react";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type SessionTextBlock,
  toApiRequestError,
} from "@/api/client";
import { useOptionalPersonId } from "@/auth/AuthProvider";
import { AlertBanner } from "@/components/AlertBanner";
import MarkdownContent from "@/components/MarkdownContent";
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
import { Kbd } from "@/components/ui/kbd";
import {
  clearLocalDraft,
  getDraftKey,
  MAX_TEXT_BLOCK_LENGTH,
  useBlockDraft,
} from "./useBlockDraft";

export interface TextBlockEditorProps {
  sessionSlug: string;
  blocks: readonly SessionTextBlock[];
  canEdit: boolean;
  onSessionChanged: () => Promise<void>;
}

/** Chronological GFM Markdown text block viewer and calm authoring editor with local sessionStorage drafts. */
export function TextBlockEditor({
  sessionSlug,
  blocks,
  canEdit,
  onSessionChanged,
}: TextBlockEditorProps) {
  const personId = useOptionalPersonId();
  const [composerOpen, setComposerOpen] = useState(false);
  const [composerPreview, setComposerPreview] = useState(false);
  const [editingBlockId, setEditingBlockId] = useState<string | null>(null);
  const [editPreview, setEditPreview] = useState(false);
  const [deletingBlockId, setDeletingBlockId] = useState<string | null>(null);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const newDraft = useBlockDraft(
    personId,
    sessionSlug,
    composerOpen ? "new" : null,
  );
  const editDraft = useBlockDraft(personId, sessionSlug, editingBlockId);

  const sortedBlocks = useMemo(
    () => [...blocks].sort((a, b) => a.position - b.position),
    [blocks],
  );

  const newContent = newDraft.content;
  const newTouched = newDraft.touched;
  const newCharCount = newDraft.charCount;
  const newError = newDraft.validationError;
  const editContent = editDraft.content;
  const editTouched = editDraft.touched;
  const editCharCount = editDraft.charCount;
  const editError = editDraft.validationError;

  const editingOriginalContent = useMemo(() => {
    if (!editingBlockId) {
      return "";
    }
    return sortedBlocks.find((b) => b.id === editingBlockId)?.content ?? "";
  }, [editingBlockId, sortedBlocks]);

  const isComposerDirty = composerOpen && newContent.trim().length > 0;
  const isEditDirty =
    editingBlockId !== null && editContent !== editingOriginalContent;
  const isDirty = isComposerDirty || isEditDirty;

  useEffect(() => {
    if (!isDirty) {
      return;
    }
    const handleBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
    };
    window.addEventListener("beforeunload", handleBeforeUnload);
    return () => {
      window.removeEventListener("beforeunload", handleBeforeUnload);
    };
  }, [isDirty]);

  const createBlockMutation = useMutation({
    mutationFn: async (content: string) => {
      const res = await apiClient.POST("/api/v1/sessions/{slug}/blocks", {
        params: { path: { slug: sessionSlug } },
        body: { content },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to add text block.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      newDraft.clear("new");
      setComposerPreview(false);
      setComposerOpen(false);
      toast.success("Text block added.");
      await onSessionChanged();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to add text block.",
      );
    },
  });

  const saveEditMutation = useMutation({
    mutationFn: async ({
      blockId,
      content,
    }: {
      blockId: string;
      content: string;
    }) => {
      const res = await apiClient.PATCH(
        "/api/v1/sessions/{slug}/blocks/{blockId}",
        {
          params: { path: { slug: sessionSlug, blockId } },
          body: { content },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to update text block.",
        );
      }
      return { data: res.data, blockId };
    },
    onSuccess: async ({ blockId }) => {
      editDraft.clear(blockId);
      setEditingBlockId(null);
      setEditPreview(false);
      toast.success("Text block saved.");
      await onSessionChanged();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to update text block.",
      );
    },
  });

  const deleteBlockMutation = useMutation({
    mutationFn: async (blockId: string) => {
      const res = await apiClient.DELETE(
        "/api/v1/sessions/{slug}/blocks/{blockId}",
        {
          params: { path: { slug: sessionSlug, blockId } },
        },
      );
      if (res.error) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to delete text block.",
        );
      }
      return blockId;
    },
    onSuccess: async (blockId) => {
      clearLocalDraft(getDraftKey(personId, sessionSlug, blockId));
      if (editingBlockId === blockId) {
        setEditingBlockId(null);
      }
      setDeletingBlockId(null);
      toast.success("Text block deleted.");
      await onSessionChanged();
    },
    onError: (err) => {
      setDeletingBlockId(null);
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to delete text block.",
      );
    },
  });

  const reorderBlocksMutation = useMutation({
    mutationFn: async (blockIds: string[]) => {
      const res = await apiClient.PUT(
        "/api/v1/sessions/{slug}/blocks/reorder",
        {
          params: { path: { slug: sessionSlug } },
          body: { block_ids: blockIds },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to reorder text blocks.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      await onSessionChanged();
    },
    onError: (err) => {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to reorder text blocks.",
      );
    },
  });

  const busy =
    createBlockMutation.isPending ||
    saveEditMutation.isPending ||
    deleteBlockMutation.isPending ||
    reorderBlocksMutation.isPending;

  const { mutate: mutateCreateBlock } = createBlockMutation;
  const { mutate: mutateSaveEdit } = saveEditMutation;

  const submitNewBlock = useCallback(() => {
    newDraft.setTouched(true);
    setErrorMessage(null);
    if (newError || busy) {
      return;
    }
    mutateCreateBlock(newContent);
  }, [busy, mutateCreateBlock, newContent, newDraft, newError]);

  const handleCreateBlock = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    submitNewBlock();
  };

  const submitSaveEdit = useCallback(
    (blockId: string) => {
      editDraft.setTouched(true);
      setErrorMessage(null);
      if (editError || busy) {
        return;
      }
      mutateSaveEdit({ blockId, content: editContent });
    },
    [busy, editContent, editDraft, editError, mutateSaveEdit],
  );

  const handleSaveEdit = (
    event: FormEvent<HTMLFormElement>,
    blockId: string,
  ) => {
    event.preventDefault();
    submitSaveEdit(blockId);
  };

  useEffect(() => {
    if (!canEdit || (!composerOpen && editingBlockId === null)) {
      return;
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey)) {
        return;
      }
      const key = event.key.toLowerCase();
      if (key === "e") {
        event.preventDefault();
        if (editingBlockId !== null) {
          setEditPreview((prev) => !prev);
        } else if (composerOpen) {
          setComposerPreview((prev) => !prev);
        }
        return;
      }
      if (key === "s") {
        event.preventDefault();
        if (editingBlockId !== null) {
          submitSaveEdit(editingBlockId);
        } else if (composerOpen) {
          submitNewBlock();
        }
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [canEdit, composerOpen, editingBlockId, submitNewBlock, submitSaveEdit]);

  const handleConfirmDeleteBlock = () => {
    if (busy || !deletingBlockId) {
      return;
    }
    setErrorMessage(null);
    deleteBlockMutation.mutate(deletingBlockId);
  };

  const handleMoveBlock = (index: number, delta: -1 | 1) => {
    const targetIndex = index + delta;
    if (busy || targetIndex < 0 || targetIndex >= sortedBlocks.length) {
      return;
    }
    const reordered = [...sortedBlocks];
    const [moved] = reordered.splice(index, 1);
    if (!moved) {
      return;
    }
    reordered.splice(targetIndex, 0, moved);

    setErrorMessage(null);
    reorderBlocksMutation.mutate(reordered.map((b) => b.id));
  };

  const handleBlockKeyDown = (
    event: ReactKeyboardEvent<HTMLLIElement>,
    index: number,
    isEditing: boolean,
  ) => {
    if (!canEdit || isEditing || !event.altKey) {
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      handleMoveBlock(index, -1);
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      handleMoveBlock(index, 1);
    }
  };

  const draftStatusText = busy
    ? "Saving…"
    : isDirty
      ? "Draft saved locally"
      : "Saved";

  return (
    <section
      id="session-notes"
      aria-label="Session notes"
      className="space-y-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <h2 className="text-xl font-semibold text-ink-strong">
            Session notes
          </h2>
          {canEdit && (composerOpen || editingBlockId !== null) ? (
            <span
              aria-live="polite"
              className={`rounded-xs border px-2 py-0.5 text-xs font-medium ${
                busy
                  ? "border-border-hairline bg-surface-muted text-ink-muted"
                  : isDirty
                    ? "border-status-amber-border bg-status-amber-soft text-status-amber-text"
                    : "border-status-green-border bg-status-green-soft text-status-green-text"
              }`}
            >
              {draftStatusText}
            </span>
          ) : null}
        </div>

        {canEdit && !composerOpen ? (
          <button
            type="button"
            onClick={() => {
              newDraft.initialize("new", "");
              setComposerOpen(true);
              setComposerPreview(false);
              setErrorMessage(null);
            }}
            className="btn-tactile inline-flex h-9 items-center gap-1.5 rounded-sm bg-primary px-3 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover"
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            <span>Add text block</span>
          </button>
        ) : null}
      </div>

      {errorMessage ? (
        <AlertBanner variant="error" message={errorMessage} />
      ) : null}

      {canEdit && composerOpen ? (
        <form
          onSubmit={handleCreateBlock}
          className="space-y-3 rounded-md border border-border-hairline bg-surface p-4"
          noValidate
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <label
              htmlFor="new-text-block-content"
              className="block text-sm font-medium text-ink-strong"
            >
              Markdown note
            </label>
            <button
              type="button"
              onClick={() => setComposerPreview((prev) => !prev)}
              className="btn-tactile inline-flex items-center gap-1.5 rounded-sm border border-border-hairline bg-canvas-well px-2.5 py-1 text-xs font-medium text-ink-strong hover:bg-rail-hover"
            >
              <span>{composerPreview ? "Write" : "Preview"}</span>
              <Kbd meta>E</Kbd>
            </button>
          </div>

          {composerPreview ? (
            <div className="prose-ledger min-h-28 rounded-sm border border-border-hairline bg-canvas p-3">
              {newContent.trim() ? (
                <MarkdownContent content={newContent} />
              ) : (
                <p className="text-sm text-ink-muted">Nothing to preview.</p>
              )}
            </div>
          ) : (
            <textarea
              id="new-text-block-content"
              rows={5}
              value={newContent}
              onChange={(event) => {
                newDraft.setContent(event.target.value);
              }}
              placeholder="Write session notes in GitHub-Flavored Markdown..."
              className="field-sizing-content w-full rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          )}

          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span
              className={`tabular-nums ${
                newCharCount > MAX_TEXT_BLOCK_LENGTH
                  ? "font-medium text-status-red-text"
                  : "text-ink-muted"
              }`}
            >
              {newCharCount.toLocaleString()} / 32,768 characters
            </span>
            {(newTouched || newCharCount > MAX_TEXT_BLOCK_LENGTH) &&
            newError ? (
              <span role="alert" className="font-medium text-status-red-text">
                {newError}
              </span>
            ) : null}
          </div>

          <div className="flex flex-wrap justify-end gap-2">
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                newDraft.clear("new");
                setComposerOpen(false);
                setComposerPreview(false);
              }}
              className="btn-tactile inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={busy || Boolean(newError)}
              className="btn-tactile inline-flex h-9 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
            >
              Save block
            </button>
          </div>
        </form>
      ) : null}

      {sortedBlocks.length === 0 ? (
        <div className="rounded-md border border-border-hairline bg-surface p-5">
          <p className="text-sm text-ink-muted">
            No notes added to this session yet.
          </p>
        </div>
      ) : (
        <ol className="space-y-4">
          {sortedBlocks.map((block, index) => {
            const isEditing = canEdit && editingBlockId === block.id;
            return (
              <li
                key={block.id}
                id={`block-${block.id}`}
                onKeyDown={(event) =>
                  handleBlockKeyDown(event, index, isEditing)
                }
                className="cv-block group rounded-md border border-border-hairline bg-surface p-5"
              >
                {isEditing ? (
                  <form
                    onSubmit={(event) => {
                      handleSaveEdit(event, block.id);
                    }}
                    className="space-y-3"
                    noValidate
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <label
                        htmlFor={`edit-block-${block.id}`}
                        className="block text-sm font-medium text-ink-strong"
                      >
                        Edit markdown note
                      </label>
                      <button
                        type="button"
                        onClick={() => setEditPreview((prev) => !prev)}
                        className="btn-tactile inline-flex items-center gap-1.5 rounded-sm border border-border-hairline bg-canvas-well px-2.5 py-1 text-xs font-medium text-ink-strong hover:bg-rail-hover"
                      >
                        <span>{editPreview ? "Write" : "Preview"}</span>
                        <Kbd meta>E</Kbd>
                      </button>
                    </div>

                    {editPreview ? (
                      <div className="prose-ledger min-h-32 rounded-sm border border-border-hairline bg-canvas p-3">
                        <MarkdownContent content={editContent} />
                      </div>
                    ) : (
                      <textarea
                        id={`edit-block-${block.id}`}
                        rows={6}
                        value={editContent}
                        onChange={(event) => {
                          editDraft.setContent(event.target.value);
                        }}
                        className="field-sizing-content w-full rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      />
                    )}

                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                      <span
                        className={`tabular-nums ${
                          editCharCount > MAX_TEXT_BLOCK_LENGTH
                            ? "font-medium text-status-red-text"
                            : "text-ink-muted"
                        }`}
                      >
                        {editCharCount.toLocaleString()} / 32,768 characters
                      </span>
                      {(editTouched || editCharCount > MAX_TEXT_BLOCK_LENGTH) &&
                      editError ? (
                        <span
                          role="alert"
                          className="font-medium text-status-red-text"
                        >
                          {editError}
                        </span>
                      ) : null}
                    </div>

                    <div className="flex flex-wrap justify-end gap-2">
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => {
                          editDraft.clear(block.id);
                          setEditingBlockId(null);
                          setEditPreview(false);
                        }}
                        className="btn-tactile inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-50"
                      >
                        Cancel
                      </button>
                      <button
                        type="submit"
                        disabled={busy || Boolean(editError)}
                        className="btn-tactile inline-flex h-9 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-50"
                      >
                        Save changes
                      </button>
                    </div>
                  </form>
                ) : (
                  <div className="space-y-3">
                    {canEdit ? (
                      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border-hairline pb-2">
                        <span className="mono-id hidden text-xs text-ink-muted pointer-fine:inline">
                          Alt+Up/Down reorder
                        </span>
                        <div className="flex flex-wrap items-center gap-1.5">
                          <button
                            type="button"
                            aria-disabled={busy || index === 0}
                            aria-label={`Move block ${index + 1} up`}
                            onClick={() => {
                              if (busy || index === 0) {
                                return;
                              }
                              handleMoveBlock(index, -1);
                            }}
                            className="btn-tactile inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted aria-disabled:cursor-not-allowed aria-disabled:opacity-40"
                          >
                            <ArrowUp
                              className="h-3.5 w-3.5"
                              aria-hidden="true"
                            />
                            <span>Move up</span>
                          </button>
                          <button
                            type="button"
                            aria-disabled={
                              busy || index === sortedBlocks.length - 1
                            }
                            aria-label={`Move block ${index + 1} down`}
                            onClick={() => {
                              if (busy || index === sortedBlocks.length - 1) {
                                return;
                              }
                              handleMoveBlock(index, 1);
                            }}
                            className="btn-tactile inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted aria-disabled:cursor-not-allowed aria-disabled:opacity-40"
                          >
                            <ArrowDown
                              className="h-3.5 w-3.5"
                              aria-hidden="true"
                            />
                            <span>Move down</span>
                          </button>
                          <button
                            type="button"
                            disabled={busy}
                            aria-label={`Edit block ${index + 1}`}
                            onClick={() => {
                              setEditingBlockId(block.id);
                              editDraft.initialize(block.id, block.content);
                              setEditPreview(false);
                              setErrorMessage(null);
                            }}
                            className="btn-tactile inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
                          >
                            <Pencil
                              className="h-3.5 w-3.5"
                              aria-hidden="true"
                            />
                            <span>Edit</span>
                          </button>
                          <button
                            type="button"
                            disabled={busy}
                            aria-label={`Delete block ${index + 1}`}
                            onClick={() => {
                              setDeletingBlockId(block.id);
                            }}
                            className="btn-tactile inline-flex h-8 items-center gap-1 rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
                          >
                            <Trash2
                              className="h-3.5 w-3.5"
                              aria-hidden="true"
                            />
                            <span>Delete</span>
                          </button>
                        </div>
                      </div>
                    ) : null}

                    <div className="prose-ledger">
                      <MarkdownContent content={block.content} />
                    </div>
                  </div>
                )}
              </li>
            );
          })}
        </ol>
      )}

      <AlertDialog
        open={Boolean(deletingBlockId)}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            setDeletingBlockId(null);
          }
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete text block?</AlertDialogTitle>
            <AlertDialogDescription>
              This removes the note block from the session. This action cannot
              be undone.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy}>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={busy}
              onClick={handleConfirmDeleteBlock}
            >
              Delete block
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
