import { ChevronDown, X } from "lucide-react";
import {
  type KeyboardEvent,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";

export interface ComboboxOption {
  value: string;
  label: string;
  hint?: string;
}

export interface ComboboxProps {
  id: string;
  label: string;
  value: string;
  options: ComboboxOption[];
  onChange: (nextValue: string) => void;
  placeholder?: string;
  helperText?: string;
  errorText?: string;
  disabled?: boolean;
  required?: boolean;
  clearable?: boolean;
  allowCustomValue?: boolean;
  emptyText?: string;
}

/** Accessible USWDS-style searchable combobox with keyboard navigation and clear button. */
export function Combobox({
  id,
  label,
  value,
  options,
  onChange,
  placeholder = "Select or type...",
  helperText,
  errorText,
  disabled = false,
  required = false,
  clearable = true,
  allowCustomValue = false,
  emptyText = "No matching options",
}: ComboboxProps) {
  const listboxId = useId();
  const helperId = useId();
  const errorId = useId();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);

  const [open, setOpen] = useState(false);
  const [isFiltering, setIsFiltering] = useState(false);
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(-1);

  const selectedLabel = useMemo(() => {
    const found = options.find((opt) => opt.value === value);
    if (found) {
      return found.value === "" ? "" : found.label;
    }
    return value;
  }, [options, value]);

  const filteredOptions = useMemo(() => {
    if (!isFiltering || !query.trim()) {
      return options;
    }
    const needle = query.trim().toLowerCase();
    return options.filter(
      (opt) =>
        opt.label.toLowerCase().includes(needle) ||
        opt.value.toLowerCase().includes(needle),
    );
  }, [isFiltering, options, query]);

  useEffect(() => {
    if (!open) {
      return;
    }
    const handlePointerDown = (event: MouseEvent) => {
      const target = event.target as Node | null;
      if (
        containerRef.current &&
        target &&
        !containerRef.current.contains(target)
      ) {
        setOpen(false);
        setIsFiltering(false);
        setActiveIndex(-1);
      }
    };
    document.addEventListener("mousedown", handlePointerDown);
    return () => {
      document.removeEventListener("mousedown", handlePointerDown);
    };
  }, [open]);

  const selectOption = (opt: ComboboxOption) => {
    onChange(opt.value);
    setOpen(false);
    setIsFiltering(false);
    setQuery("");
    setActiveIndex(-1);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (disabled) {
      return;
    }
    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (!open) {
        setOpen(true);
        setActiveIndex(filteredOptions.length > 0 ? 0 : -1);
        return;
      }
      if (filteredOptions.length > 0) {
        setActiveIndex((prev) =>
          prev < filteredOptions.length - 1 ? prev + 1 : 0,
        );
      }
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      if (!open) {
        setOpen(true);
        setActiveIndex(
          filteredOptions.length > 0 ? filteredOptions.length - 1 : -1,
        );
        return;
      }
      if (filteredOptions.length > 0) {
        setActiveIndex((prev) =>
          prev > 0 ? prev - 1 : filteredOptions.length - 1,
        );
      }
      return;
    }
    if (event.key === "Enter") {
      if (open && activeIndex >= 0 && filteredOptions[activeIndex]) {
        event.preventDefault();
        selectOption(filteredOptions[activeIndex]);
      } else if (allowCustomValue && isFiltering) {
        event.preventDefault();
        onChange(query.trim());
        setOpen(false);
        setIsFiltering(false);
      }
      return;
    }
    if (event.key === "Escape") {
      if (open) {
        event.preventDefault();
        setOpen(false);
        setIsFiltering(false);
        setQuery("");
        setActiveIndex(-1);
      }
    }
  };

  const describedBy =
    [helperText ? helperId : null, errorText ? errorId : null]
      .filter(Boolean)
      .join(" ") || undefined;

  const displayValue = isFiltering ? query : selectedLabel;
  const activeDescendantId =
    open && activeIndex >= 0 && filteredOptions[activeIndex]
      ? `${id}-option-${activeIndex}`
      : undefined;

  return (
    <div ref={containerRef} className="space-y-1.5">
      <label htmlFor={id} className="block text-sm font-medium text-ink-strong">
        {label}
      </label>

      <div className="relative">
        <input
          ref={inputRef}
          id={id}
          type="text"
          role="combobox"
          aria-expanded={open}
          aria-controls={listboxId}
          aria-activedescendant={activeDescendantId}
          aria-autocomplete="list"
          aria-invalid={errorText ? "true" : undefined}
          aria-describedby={describedBy}
          autoComplete="off"
          autoCorrect="off"
          autoCapitalize="none"
          spellCheck={false}
          required={required}
          disabled={disabled}
          value={displayValue}
          placeholder={placeholder}
          onFocus={() => {
            if (!disabled) {
              setOpen(true);
            }
          }}
          onClick={() => {
            if (!disabled) {
              setOpen(true);
            }
          }}
          onChange={(event) => {
            const nextText = event.target.value;
            setQuery(nextText);
            setIsFiltering(true);
            setOpen(true);
            setActiveIndex(0);
            if (allowCustomValue) {
              onChange(nextText);
            }
          }}
          onKeyDown={handleKeyDown}
          className={`h-10 w-full rounded-sm border bg-surface pl-2.5 ${
            clearable && value !== "" && !disabled ? "pr-14" : "pr-8"
          } text-sm text-ink-strong placeholder:text-ink-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary disabled:bg-surface-muted disabled:text-ink-muted ${
            errorText ? "border-status-red-border" : "border-border-control"
          }`}
        />

        <div className="absolute inset-y-0 right-1 flex items-center gap-0.5">
          {clearable && value !== "" && !disabled ? (
            <button
              type="button"
              onClick={() => {
                onChange("");
                setQuery("");
                setIsFiltering(false);
                setActiveIndex(-1);
                setOpen(false);
                inputRef.current?.focus();
              }}
              aria-label={`Clear ${label}`}
              className="inline-flex h-7 w-7 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <X className="h-3.5 w-3.5" aria-hidden="true" />
            </button>
          ) : null}

          <button
            type="button"
            tabIndex={-1}
            disabled={disabled}
            onClick={() => {
              if (!disabled) {
                setOpen((prev) => !prev);
                setIsFiltering(false);
                inputRef.current?.focus();
              }
            }}
            aria-label={`Toggle ${label} options`}
            className="inline-flex h-7 w-7 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong disabled:opacity-50"
          >
            <ChevronDown className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

        {open ? (
          <div
            id={listboxId}
            role="listbox"
            aria-label={`${label} options`}
            className="absolute z-30 mt-1 max-h-60 w-full overflow-auto rounded-sm border border-border-hairline bg-surface py-1 shadow-popover"
          >
            {filteredOptions.length === 0 ? (
              <div className="px-3 py-2 text-sm text-ink-muted">
                {emptyText}
              </div>
            ) : (
              filteredOptions.map((opt, idx) => {
                const isSelected = opt.value === value;
                const isActive = idx === activeIndex;
                return (
                  <div
                    key={opt.value === "" ? "__any__" : opt.value}
                    id={`${id}-option-${idx}`}
                    role="option"
                    tabIndex={-1}
                    aria-label={opt.label}
                    aria-selected={isSelected}
                    onMouseDown={(event) => {
                      event.preventDefault();
                    }}
                    onClick={() => selectOption(opt)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter" || event.key === " ") {
                        event.preventDefault();
                        selectOption(opt);
                      }
                    }}
                    onMouseEnter={() => setActiveIndex(idx)}
                    className={`flex cursor-pointer items-center justify-between px-3 py-2 text-sm ${
                      isActive
                        ? "bg-primary-soft text-ink-strong"
                        : isSelected
                          ? "bg-surface-tint font-medium text-primary"
                          : "text-ink-strong hover:bg-surface-muted"
                    }`}
                  >
                    <span className="truncate">{opt.label}</span>
                    {opt.hint ? (
                      <span
                        aria-hidden="true"
                        className="ml-2 shrink-0 text-xs tabular-nums text-ink-muted"
                      >
                        {opt.hint}
                      </span>
                    ) : null}
                  </div>
                );
              })
            )}
          </div>
        ) : null}
      </div>

      {helperText ? (
        <p id={helperId} className="text-xs text-ink-muted">
          {helperText}
        </p>
      ) : null}
      {errorText ? (
        <p id={errorId} className="text-xs font-medium text-status-red-text">
          {errorText}
        </p>
      ) : null}
    </div>
  );
}
