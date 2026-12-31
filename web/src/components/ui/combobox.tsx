import { Check, ChevronDown, X } from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { cn } from "@/lib/utils";

export interface ComboboxOption {
  value: string;
  label: string;
  hint?: string | undefined;
}

export interface ComboboxProps {
  id: string;
  label: string;
  value: string;
  options: ComboboxOption[];
  onChange: (nextValue: string) => void;
  onQueryChange?: (query: string) => void;
  isLoading?: boolean;
  debounceMs?: number;
  placeholder?: string;
  helperText?: string | undefined;
  errorText?: string | undefined;
  disabled?: boolean;
  required?: boolean;
  clearable?: boolean;
  allowCustomValue?: boolean;
  emptyText?: string;
}

/** Accessible searchable combobox wrapping Radix Popover + cmdk Command. */
export function Combobox({
  id,
  label,
  value,
  options,
  onChange,
  onQueryChange,
  isLoading = false,
  debounceMs = 250,
  placeholder = "Select or type...",
  helperText,
  errorText,
  disabled = false,
  required = false,
  clearable = true,
  allowCustomValue = false,
  emptyText = "No matching options",
}: ComboboxProps) {
  const helperId = useId();
  const errorId = useId();
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");

  useEffect(() => {
    return () => {
      if (debounceTimerRef.current !== null) {
        clearTimeout(debounceTimerRef.current);
      }
    };
  }, []);

  const scheduleQueryChange = (nextQuery: string, immediate = false) => {
    if (!onQueryChange) {
      return;
    }
    if (debounceTimerRef.current !== null) {
      clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
    if (immediate || debounceMs <= 0) {
      onQueryChange(nextQuery);
      return;
    }
    debounceTimerRef.current = setTimeout(() => {
      debounceTimerRef.current = null;
      onQueryChange(nextQuery);
    }, debounceMs);
  };

  const selectedLabel = useMemo(() => {
    const found = options.find((opt) => opt.value === value);
    if (found) {
      return found.value === "" ? "" : found.label;
    }
    return value;
  }, [options, value]);

  const trimmedQuery = query.trim();
  const showCustomOption =
    allowCustomValue &&
    trimmedQuery.length > 0 &&
    !options.some(
      (opt) =>
        opt.value === trimmedQuery ||
        opt.label.toLowerCase() === trimmedQuery.toLowerCase(),
    );

  const selectValue = (nextValue: string) => {
    onChange(nextValue);
    setOpen(false);
    setQuery("");
    scheduleQueryChange("", true);
  };

  const handleOpenChange = (nextOpen: boolean) => {
    if (disabled && nextOpen) {
      return;
    }
    setOpen(nextOpen);
    if (!nextOpen) {
      setQuery("");
      scheduleQueryChange("", true);
    }
  };

  const describedBy =
    [helperText ? helperId : null, errorText ? errorId : null]
      .filter(Boolean)
      .join(" ") || undefined;

  return (
    <div className="min-w-0 space-y-1.5">
      <label htmlFor={id} className="block text-sm font-medium text-ink-strong">
        {label}
      </label>

      <div className="relative flex min-w-0 items-center">
        <Popover open={open} onOpenChange={handleOpenChange}>
          <PopoverTrigger asChild>
            <button
              ref={triggerRef}
              id={id}
              type="button"
              role="combobox"
              aria-expanded={open}
              aria-required={required || undefined}
              aria-invalid={errorText ? "true" : undefined}
              aria-describedby={describedBy}
              disabled={disabled}
              className={cn(
                "flex h-9 w-full min-w-0 items-center justify-between rounded-sm border bg-surface pl-2.5 text-left text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary disabled:bg-surface-muted disabled:text-ink-muted",
                clearable && value !== "" && !disabled ? "pr-14" : "pr-8",
                errorText
                  ? "border-status-red-border"
                  : "border-border-control",
              )}
            >
              <span
                className={cn(
                  "min-w-0 flex-1 truncate",
                  !selectedLabel && "text-ink-muted",
                )}
              >
                {selectedLabel || placeholder}
              </span>
              <ChevronDown
                className="pointer-events-none absolute right-2.5 h-4 w-4 shrink-0 text-ink-muted"
                aria-hidden="true"
              />
            </button>
          </PopoverTrigger>

          <PopoverContent
            align="start"
            className="w-[var(--radix-popover-trigger-width)] p-0"
          >
            <Command shouldFilter={!onQueryChange}>
              <CommandInput
                value={query}
                onValueChange={(nextText) => {
                  setQuery(nextText);
                  scheduleQueryChange(nextText);
                }}
                placeholder={placeholder}
              />
              <CommandList>
                {isLoading && options.length === 0 ? (
                  <div className="px-3 py-2 text-sm text-ink-muted">
                    Searching...
                  </div>
                ) : (
                  <CommandEmpty>{emptyText}</CommandEmpty>
                )}
                <CommandGroup>
                  {showCustomOption ? (
                    <CommandItem
                      value={`__custom__:${trimmedQuery}`}
                      onSelect={() => selectValue(trimmedQuery)}
                    >
                      <span className="truncate">Use “{trimmedQuery}”</span>
                    </CommandItem>
                  ) : null}
                  {options.map((opt) => {
                    const isSelected = opt.value === value;
                    const itemKey = opt.value === "" ? "__any__" : opt.value;
                    return (
                      <CommandItem
                        key={itemKey}
                        value={itemKey}
                        keywords={[
                          opt.label,
                          opt.value,
                          ...(opt.hint ? [opt.hint] : []),
                        ]}
                        onSelect={() => selectValue(opt.value)}
                        className="flex items-center justify-between gap-2"
                      >
                        <div className="flex min-w-0 items-center gap-2">
                          <Check
                            className={cn(
                              "h-3.5 w-3.5 shrink-0 text-primary",
                              isSelected ? "opacity-100" : "opacity-0",
                            )}
                            aria-hidden="true"
                          />
                          <span className="truncate">{opt.label}</span>
                        </div>
                        {opt.hint ? (
                          <span className="ml-2 shrink-0 text-xs tabular-nums text-ink-muted">
                            {opt.hint}
                          </span>
                        ) : null}
                      </CommandItem>
                    );
                  })}
                </CommandGroup>
              </CommandList>
            </Command>
          </PopoverContent>
        </Popover>

        {clearable && value !== "" && !disabled ? (
          <button
            type="button"
            onClick={(event) => {
              event.stopPropagation();
              onChange("");
              setQuery("");
              scheduleQueryChange("", true);
              setOpen(false);
              triggerRef.current?.focus();
            }}
            aria-label={`Clear ${label}`}
            className="absolute right-8 inline-flex h-7 w-7 items-center justify-center rounded-sm text-ink-muted hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            <X className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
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
