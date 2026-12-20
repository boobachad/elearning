/** Form fields for bulk closing selected OPEN terms now or on a scheduled future date. */
export function CloseTermsPanel({
  closeNow,
  effectiveTo,
  businessToday,
  onCloseNowChange,
  onEffectiveToChange,
}: {
  closeNow: boolean;
  effectiveTo: string;
  businessToday: string;
  onCloseNowChange: (nextCloseNow: boolean) => void;
  onEffectiveToChange: (value: string) => void;
}) {
  return (
    <div className="space-y-3">
      <fieldset className="space-y-1.5">
        <legend className="block text-sm font-medium text-ink-strong">
          Close timing
        </legend>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <label className="flex cursor-pointer items-center gap-2 rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong">
            <input
              type="radio"
              name="bulk-close-timing"
              checked={closeNow}
              onChange={() => onCloseNowChange(true)}
              className="h-4 w-4 accent-primary"
            />
            <span>Close now (immediate)</span>
          </label>
          <label className="flex cursor-pointer items-center gap-2 rounded-sm border border-border-control bg-surface px-3 py-2 text-sm text-ink-strong">
            <input
              type="radio"
              name="bulk-close-timing"
              checked={!closeNow}
              onChange={() => onCloseNowChange(false)}
              className="h-4 w-4 accent-primary"
            />
            <span>Schedule future close</span>
          </label>
        </div>
      </fieldset>

      <div className="space-y-1.5">
        <label
          htmlFor="bulk-close-date"
          className="block text-sm font-medium text-ink-strong"
        >
          Close date (effective_to)
        </label>
        <input
          id="bulk-close-date"
          type="date"
          required={!closeNow}
          value={effectiveTo}
          onChange={(event) => onEffectiveToChange(event.target.value)}
          className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        />
        <p className="text-xs text-ink-muted">
          {closeNow
            ? businessToday
              ? `Optional. Leave blank to close immediately, or choose a date on or before ${businessToday}.`
              : "Optional. Leave blank to close immediately without setting an end date."
            : businessToday
              ? `Required. Must be a future date after ${businessToday}.`
              : "Required future close date."}
        </p>
      </div>
    </div>
  );
}
