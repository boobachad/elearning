import { ArrowDown, ArrowUp, Pencil, Plus, Trash2 } from "lucide-react";
import {
  type FormEvent,
  type KeyboardEvent as ReactKeyboardEvent,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from "react";
import Markdown, { type Components } from "react-markdown";
import rehypeSanitize from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import { toast } from "sonner";
import {
  ApiRequestError,
  apiClient,
  type SessionTextBlock,
  toApiRequestError,
} from "../api/client";
import { AlertBanner } from "./AlertBanner";

const MAX_TEXT_BLOCK_LENGTH = 32768;

export interface TextBlockEditorProps {
  sessionSlug: string;
  blocks: readonly SessionTextBlock[];
  canEdit: boolean;
  onSessionChanged: () => Promise<void>;
}

function countCharacters(value: string): number {
  return Array.from(value).length;
}

function getDraftKey(sessionSlug: string, blockId: string): string {
  return `newelearn_block_draft:${sessionSlug}:${blockId}`;
}

function readLocalDraft(key: string): string | null {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return null;
  }
  try {
    return window.sessionStorage.getItem(key);
  } catch {
    // Ignore storage access failures in restricted browser/test contexts.
    return null;
  }
}

function writeLocalDraft(key: string, value: string): void {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return;
  }
  try {
    window.sessionStorage.setItem(key, value);
  } catch {
    // Ignore storage access failures in restricted browser/test contexts.
  }
}

function clearLocalDraft(key: string): void {
  if (typeof window === "undefined" || !window.sessionStorage) {
    return;
  }
  try {
    window.sessionStorage.removeItem(key);
  } catch {
    // Ignore storage access failures in restricted browser/test contexts.
  }
}

const MARKDOWN_COMPONENTS: Components = {
  h1: ({ children }) => (
    <h2 className="mt-4 mb-2 font-display text-xl font-medium text-ink-strong">
      {children}
    </h2>
  ),
  h2: ({ children }) => (
    <h3 className="mt-4 mb-2 font-sans text-lg font-semibold text-ink-strong">
      {children}
    </h3>
  ),
  h3: ({ children }) => (
    <h4 className="mt-3 mb-1.5 text-base font-semibold text-ink-strong">
      {children}
    </h4>
  ),
  h4: ({ children }) => (
    <h5 className="mt-3 mb-1 text-sm font-semibold text-ink-strong">
      {children}
    </h5>
  ),
  p: ({ children }) => (
    <p className="my-2 text-base leading-relaxed text-ink-body">{children}</p>
  ),
  ul: ({ children }) => (
    <ul className="my-2 list-disc space-y-1 pl-6 text-base text-ink-body">
      {children}
    </ul>
  ),
  ol: ({ children }) => (
    <ol className="my-2 list-decimal space-y-1 pl-6 text-base text-ink-body">
      {children}
    </ol>
  ),
  li: ({ children }) => <li className="leading-relaxed">{children}</li>,
  a: ({ href, children }) => (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className="font-medium text-primary underline hover:text-primary-hover"
    >
      {children}
    </a>
  ),
  blockquote: ({ children }) => (
    <blockquote className="my-3 border-l-4 border-border-hairline pl-4 italic text-ink-muted">
      {children}
    </blockquote>
  ),
  code: ({ className, children }) => {
    const isBlock = Boolean(className?.includes("language-"));
    if (isBlock) {
      return (
        <code className="mono-id text-sm text-ink-strong">{children}</code>
      );
    }
    return (
      <code className="mono-id rounded-xs bg-surface-muted px-1.5 py-0.5 text-sm text-ink-strong">
        {children}
      </code>
    );
  },
  pre: ({ children }) => (
    <pre className="mono-id my-3 overflow-x-auto rounded-sm border border-border-hairline bg-canvas-well p-3 text-sm text-ink-strong">
      {children}
    </pre>
  ),
  table: ({ children }) => (
    <div className="my-3 overflow-x-auto">
      <table className="w-full border-collapse border border-border-hairline text-sm">
        {children}
      </table>
    </div>
  ),
  th: ({ children }) => (
    <th className="border border-border-hairline bg-surface-muted px-3 py-2 text-left font-semibold text-ink-strong">
      {children}
    </th>
  ),
  td: ({ children }) => (
    <td className="border border-border-hairline px-3 py-2 text-ink-body">
      {children}
    </td>
  ),
  hr: () => <hr className="my-4 border-border-hairline" />,
  input: ({ type, checked }) => {
    if (type === "checkbox") {
      return (
        <input
          type="checkbox"
          checked={Boolean(checked)}
          readOnly
          className="mr-2 align-middle accent-primary"
        />
      );
    }
    return null;
  },
};

function getDraftValidationError(draft: string): string | null {
  const trimmedEmpty = draft.trim().length === 0;
  const charCount = countCharacters(draft);
  if (trimmedEmpty) {
    return "Text block content cannot be empty.";
  }
  if (charCount > MAX_TEXT_BLOCK_LENGTH) {
    return "Text block exceeds 32,768 characters.";
  }
  return null;
}

/** Chronological GFM Markdown text block viewer and calm authoring editor with local sessionStorage drafts. */
export function TextBlockEditor({
  sessionSlug,
  blocks,
  canEdit,
  onSessionChanged,
}: TextBlockEditorProps) {
  const [composerOpen, setComposerOpen] = useState(false);
  const [composerPreview, setComposerPreview] = useState(false);
  const [newContent, setNewContent] = useState("");
  const [newTouched, setNewTouched] = useState(false);
  const [editingBlockId, setEditingBlockId] = useState<string | null>(null);
  const [editPreview, setEditPreview] = useState(false);
  const [editContent, setEditContent] = useState("");
  const [editTouched, setEditTouched] = useState(false);
  const [busy, setBusy] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const sortedBlocks = useMemo(
    () => [...blocks].sort((a, b) => a.position - b.position),
    [blocks],
  );

  const newCharCount = countCharacters(newContent);
  const newError = getDraftValidationError(newContent);
  const editCharCount = countCharacters(editContent);
  const editError = getDraftValidationError(editContent);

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

  const submitNewBlock = useCallback(async () => {
    setNewTouched(true);
    setErrorMessage(null);
    if (newError || busy) {
      return;
    }
    setBusy(true);
    try {
      const res = await apiClient.POST("/api/v1/sessions/{slug}/blocks", {
        params: { path: { slug: sessionSlug } },
        body: { content: newContent },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to add text block.",
        );
      }
      clearLocalDraft(getDraftKey(sessionSlug, "new"));
      setNewContent("");
      setNewTouched(false);
      setComposerPreview(false);
      setComposerOpen(false);
      toast.success("Text block added.");
      await onSessionChanged();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to add text block.",
      );
    } finally {
      setBusy(false);
    }
  }, [busy, newContent, newError, onSessionChanged, sessionSlug]);

  const handleCreateBlock = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    await submitNewBlock();
  };

  const submitSaveEdit = useCallback(
    async (blockId: string) => {
      setEditTouched(true);
      setErrorMessage(null);
      if (editError || busy) {
        return;
      }
      setBusy(true);
      try {
        const res = await apiClient.PATCH(
          "/api/v1/sessions/{slug}/blocks/{blockId}",
          {
            params: { path: { slug: sessionSlug, blockId } },
            body: { content: editContent },
          },
        );
        if (res.error || !res.data) {
          throw toApiRequestError(
            res.response.status,
            res.error,
            "Unable to update text block.",
          );
        }
        clearLocalDraft(getDraftKey(sessionSlug, blockId));
        setEditingBlockId(null);
        setEditContent("");
        setEditTouched(false);
        setEditPreview(false);
        toast.success("Text block saved.");
        await onSessionChanged();
      } catch (err) {
        setErrorMessage(
          err instanceof ApiRequestError
            ? err.message
            : "Unable to update text block.",
        );
      } finally {
        setBusy(false);
      }
    },
    [busy, editContent, editError, onSessionChanged, sessionSlug],
  );

  const handleSaveEdit = async (
    event: FormEvent<HTMLFormElement>,
    blockId: string,
  ) => {
    event.preventDefault();
    await submitSaveEdit(blockId);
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
          void submitSaveEdit(editingBlockId);
        } else if (composerOpen) {
          void submitNewBlock();
        }
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [canEdit, composerOpen, editingBlockId, submitNewBlock, submitSaveEdit]);

  const handleDeleteBlock = async (blockId: string) => {
    if (busy) {
      return;
    }
    setBusy(true);
    setErrorMessage(null);
    try {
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
      clearLocalDraft(getDraftKey(sessionSlug, blockId));
      if (editingBlockId === blockId) {
        setEditingBlockId(null);
      }
      toast.success("Text block deleted.");
      await onSessionChanged();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to delete text block.",
      );
    } finally {
      setBusy(false);
    }
  };

  const handleMoveBlock = async (index: number, delta: -1 | 1) => {
    const targetIndex = index + delta;
    if (busy || targetIndex < 0 || targetIndex >= sortedBlocks.length) {
      return;
    }
    const reordered = [...sortedBlocks];
    const [moved] = reordered.splice(index, 1);
    reordered.splice(targetIndex, 0, moved);

    setBusy(true);
    setErrorMessage(null);
    try {
      const res = await apiClient.PUT(
        "/api/v1/sessions/{slug}/blocks/reorder",
        {
          params: { path: { slug: sessionSlug } },
          body: { block_ids: reordered.map((b) => b.id) },
        },
      );
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to reorder text blocks.",
        );
      }
      await onSessionChanged();
    } catch (err) {
      setErrorMessage(
        err instanceof ApiRequestError
          ? err.message
          : "Unable to reorder text blocks.",
      );
    } finally {
      setBusy(false);
    }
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
      void handleMoveBlock(index, -1);
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      void handleMoveBlock(index, 1);
    }
  };

  const draftStatusText = busy
    ? "Saving..."
    : isDirty
      ? "Unsaved changes"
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
              const restored = readLocalDraft(getDraftKey(sessionSlug, "new"));
              setNewContent(restored ?? "");
              setComposerOpen(true);
              setComposerPreview(false);
              setNewTouched(false);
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
          onSubmit={(event) => {
            void handleCreateBlock(event);
          }}
          className="max-w-[70ch] rounded-md border border-border-hairline bg-surface p-4 space-y-3"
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
              className="rounded-sm border border-border-hairline bg-canvas-well px-2.5 py-1 text-xs font-medium text-ink-strong hover:bg-rail-hover"
            >
              {composerPreview ? "Write (⌘E)" : "Preview (⌘E)"}
            </button>
          </div>

          {composerPreview ? (
            <div className="prose-ledger min-h-28 rounded-sm border border-border-hairline bg-canvas p-3">
              {newContent.trim() ? (
                <Markdown
                  remarkPlugins={[remarkGfm]}
                  rehypePlugins={[rehypeSanitize]}
                  components={MARKDOWN_COMPONENTS}
                >
                  {newContent}
                </Markdown>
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
                const next = event.target.value;
                setNewContent(next);
                setNewTouched(true);
                writeLocalDraft(getDraftKey(sessionSlug, "new"), next);
              }}
              placeholder="Write session notes in GitHub-Flavored Markdown..."
              className="w-full rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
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
                clearLocalDraft(getDraftKey(sessionSlug, "new"));
                setComposerOpen(false);
                setComposerPreview(false);
                setNewContent("");
                setNewTouched(false);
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
        <div className="max-w-[70ch] rounded-md border border-border-hairline bg-surface p-5">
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
                className="cv-block group max-w-[70ch] rounded-md border border-border-hairline bg-surface p-5"
              >
                {isEditing ? (
                  <form
                    onSubmit={(event) => {
                      void handleSaveEdit(event, block.id);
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
                        className="rounded-sm border border-border-hairline bg-canvas-well px-2.5 py-1 text-xs font-medium text-ink-strong hover:bg-rail-hover"
                      >
                        {editPreview ? "Write (⌘E)" : "Preview (⌘E)"}
                      </button>
                    </div>

                    {editPreview ? (
                      <div className="prose-ledger min-h-32 rounded-sm border border-border-hairline bg-canvas p-3">
                        <Markdown
                          remarkPlugins={[remarkGfm]}
                          rehypePlugins={[rehypeSanitize]}
                          components={MARKDOWN_COMPONENTS}
                        >
                          {editContent}
                        </Markdown>
                      </div>
                    ) : (
                      <textarea
                        id={`edit-block-${block.id}`}
                        rows={6}
                        value={editContent}
                        onChange={(event) => {
                          const next = event.target.value;
                          setEditContent(next);
                          setEditTouched(true);
                          writeLocalDraft(
                            getDraftKey(sessionSlug, block.id),
                            next,
                          );
                        }}
                        className="w-full rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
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
                          clearLocalDraft(getDraftKey(sessionSlug, block.id));
                          setEditingBlockId(null);
                          setEditPreview(false);
                          setEditContent("");
                          setEditTouched(false);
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
                      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border-hairline pb-2 opacity-60 transition-opacity duration-150 group-hover:opacity-100 group-focus-within:opacity-100">
                        <span className="mono-id text-xs text-ink-muted">
                          Alt+↑/↓ reorder
                        </span>
                        <div className="flex flex-wrap items-center gap-1.5">
                          <button
                            type="button"
                            disabled={busy || index === 0}
                            aria-label={`Move block ${index + 1} up`}
                            onClick={() => {
                              void handleMoveBlock(index, -1);
                            }}
                            className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-40"
                          >
                            <ArrowUp
                              className="h-3.5 w-3.5"
                              aria-hidden="true"
                            />
                            <span>Move up</span>
                          </button>
                          <button
                            type="button"
                            disabled={busy || index === sortedBlocks.length - 1}
                            aria-label={`Move block ${index + 1} down`}
                            onClick={() => {
                              void handleMoveBlock(index, 1);
                            }}
                            className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-40"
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
                              const restored = readLocalDraft(
                                getDraftKey(sessionSlug, block.id),
                              );
                              setEditingBlockId(block.id);
                              setEditContent(restored ?? block.content);
                              setEditPreview(false);
                              setEditTouched(false);
                              setErrorMessage(null);
                            }}
                            className="inline-flex h-8 items-center gap-1 rounded-sm border border-border-control bg-surface px-2.5 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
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
                              void handleDeleteBlock(block.id);
                            }}
                            className="inline-flex h-8 items-center gap-1 rounded-sm border border-status-red-border bg-surface px-2.5 text-xs font-medium text-status-red-text hover:bg-status-red-soft disabled:opacity-50"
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

                    <div className="prose-ledger max-w-[70ch]">
                      <Markdown
                        remarkPlugins={[remarkGfm]}
                        rehypePlugins={[rehypeSanitize]}
                        components={MARKDOWN_COMPONENTS}
                      >
                        {block.content}
                      </Markdown>
                    </div>
                  </div>
                )}
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
}
