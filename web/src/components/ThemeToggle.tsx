import { Check, Monitor, Moon, Sun } from "lucide-react";
import { type MouseEvent, useRef, useState } from "react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  type ThemePreference,
  type ThemeTransitionOrigin,
  useThemeStore,
} from "@/stores/useThemeStore";

interface ThemeToggleProps {
  variant?: "compact" | "segmented";
  className?: string;
}

const THEME_OPTIONS: Array<{
  value: ThemePreference;
  label: string;
  Icon: typeof Sun;
}> = [
  { value: "light", label: "Light", Icon: Sun },
  { value: "dark", label: "Dark", Icon: Moon },
  { value: "system", label: "System", Icon: Monitor },
];

function getTransitionOrigin(
  event?: MouseEvent<HTMLElement>,
  fallbackEl?: HTMLElement | null,
): ThemeTransitionOrigin {
  if (event && (event.clientX > 0 || event.clientY > 0)) {
    return { x: event.clientX, y: event.clientY };
  }
  const target = fallbackEl ?? event?.currentTarget ?? null;
  if (!target) {
    return { x: 0, y: 0 };
  }
  const rect = target.getBoundingClientRect();
  return {
    x: Math.round(rect.left + rect.width / 2),
    y: Math.round(rect.top + rect.height / 2),
  };
}

/**
 * Theme switcher supporting:
 * - `compact`: origin-aware Radix DropdownMenu (`Light` / `Dark` / `System`) with blur+scale+rotate icon morph.
 * - `segmented`: inline 3-way `<fieldset>` control with a GPU-translated sliding active pill.
 */
export function ThemeToggle({
  variant = "compact",
  className = "",
}: ThemeToggleProps) {
  const preference = useThemeStore((s) => s.preference);
  const resolvedTheme = useThemeStore((s) => s.resolvedTheme);
  const setPreference = useThemeStore((s) => s.setPreference);
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement | null>(null);

  if (variant === "segmented") {
    const activeIndex = Math.max(
      0,
      THEME_OPTIONS.findIndex((opt) => opt.value === preference),
    );
    return (
      <fieldset
        aria-label="Color theme"
        className={`relative m-0 inline-grid h-9 grid-cols-3 items-center rounded-sm border border-border-hairline bg-surface-muted p-0.5 ${className}`}
      >
        <span
          aria-hidden="true"
          style={{
            transform: `translate3d(${activeIndex * 100}%, 0, 0)`,
          }}
          className="pointer-events-none absolute inset-y-0.5 left-0.5 w-[calc((100%-4px)/3)] rounded-xs border border-border-hairline bg-surface shadow-control transition-transform duration-200 ease-[var(--ease-out)] motion-reduce:transition-none"
        />
        {THEME_OPTIONS.map(({ value, label, Icon }) => {
          const active = preference === value;
          return (
            <button
              key={value}
              type="button"
              aria-pressed={active}
              onClick={(event) => {
                const origin = getTransitionOrigin(event);
                setPreference(value, { origin, animate: true });
              }}
              className={`relative z-10 inline-flex h-full items-center justify-center gap-1.5 rounded-xs px-3 text-xs font-medium transition-colors duration-150 ease-[var(--ease-out)] active:scale-[0.97] motion-reduce:active:scale-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary ${
                active
                  ? "text-ink-strong"
                  : "text-ink-muted hover:text-ink-strong"
              }`}
            >
              <Icon
                className={`h-3.5 w-3.5 shrink-0 transition-colors duration-150 ${
                  active ? "text-primary" : "text-ink-muted"
                }`}
                aria-hidden="true"
              />
              <span>{label}</span>
            </button>
          );
        })}
      </fieldset>
    );
  }

  const isDark = resolvedTheme === "dark";
  const currentLabel =
    preference === "system"
      ? `Theme: System (${isDark ? "Dark" : "Light"})`
      : `Theme: ${isDark ? "Dark" : "Light"}`;

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <button
          ref={triggerRef}
          type="button"
          aria-label={currentLabel}
          title={currentLabel}
          onClick={() => {
            if (!open) {
              setOpen(true);
            }
          }}
          className={`btn-tactile inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-sm border border-border-hairline bg-surface text-ink-muted shadow-control hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary ${className}`}
        >
          <span
            className="relative inline-flex h-4 w-4 items-center justify-center"
            aria-hidden="true"
          >
            <Sun
              data-active={!isDark}
              className="theme-icon-glyph theme-icon-sun absolute h-4 w-4"
            />
            <Moon
              data-active={isDark}
              className="theme-icon-glyph theme-icon-moon absolute h-4 w-4"
            />
          </span>
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        sideOffset={6}
        aria-label="Color theme"
        aria-labelledby={undefined}
        className="w-44 p-1"
      >
        <DropdownMenuRadioGroup
          value={preference}
          onValueChange={(value) => {
            const origin = getTransitionOrigin(undefined, triggerRef.current);
            setOpen(false);
            setPreference(value as ThemePreference, { origin, animate: true });
          }}
        >
          {THEME_OPTIONS.map(({ value, label, Icon }) => {
            const active = preference === value;
            return (
              <DropdownMenuRadioItem
                key={value}
                value={value}
                className={`rounded-xs px-2.5 py-2 text-xs font-medium ${
                  active ? "bg-surface-tint text-ink-strong" : "text-ink-body"
                }`}
              >
                <span className="inline-flex items-center gap-2">
                  <Icon
                    className={`h-3.5 w-3.5 shrink-0 ${
                      active ? "text-primary" : "text-ink-muted"
                    }`}
                    aria-hidden="true"
                  />
                  <span>{label}</span>
                  {value === "system" ? (
                    <span className="font-normal text-ink-muted">
                      ({isDark ? "Dark" : "Light"})
                    </span>
                  ) : null}
                </span>
                {active ? (
                  <Check
                    className="h-3.5 w-3.5 shrink-0 text-primary"
                    aria-hidden="true"
                  />
                ) : null}
              </DropdownMenuRadioItem>
            );
          })}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
