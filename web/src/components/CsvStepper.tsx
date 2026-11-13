import { Check } from "lucide-react";

export type CsvImportStep = 1 | 2 | 3 | 4 | 5;

interface StepDef {
  step: CsvImportStep;
  label: string;
}

const STEPS: readonly StepDef[] = [
  { step: 1, label: "Upload" },
  { step: 2, label: "Deduplicate" },
  { step: 3, label: "Review groups" },
  { step: 4, label: "Import" },
  { step: 5, label: "Results" },
];

export interface CsvStepperProps {
  currentStep: CsvImportStep;
}

/** USWDS 5-stage progress indicator for CSV bulk import workflow. */
export function CsvStepper({ currentStep }: CsvStepperProps) {
  return (
    <nav
      aria-label="Import progress"
      className="rounded-md border border-border-hairline bg-surface px-4 py-3"
    >
      <ol className="grid grid-cols-1 gap-2 sm:grid-cols-5 sm:gap-3">
        {STEPS.map((item) => {
          const isCompleted = item.step < currentStep;
          const isCurrent = item.step === currentStep;
          return (
            <li
              key={item.step}
              aria-current={isCurrent ? "step" : undefined}
              className={`flex items-center gap-2.5 rounded-sm border px-3 py-2 text-sm transition-colors duration-150 ${
                isCurrent
                  ? "border-primary bg-surface-tint font-semibold text-rail-navy"
                  : isCompleted
                    ? "border-status-green-border bg-status-green-soft font-medium text-status-green-text"
                    : "border-border-hairline bg-canvas text-ink-muted"
              }`}
            >
              <span
                className={`inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-pill text-xs font-semibold tabular-nums ${
                  isCurrent
                    ? "bg-primary text-surface"
                    : isCompleted
                      ? "bg-status-green-border text-surface"
                      : "border border-border-control bg-surface text-ink-strong"
                }`}
              >
                {isCompleted ? (
                  <Check className="h-3.5 w-3.5" aria-hidden="true" />
                ) : (
                  item.step
                )}
              </span>
              <span className="truncate">
                {item.step}. {item.label}
              </span>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
