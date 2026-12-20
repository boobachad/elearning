import { useMutation } from "@tanstack/react-query";
import { KeyRound, Palette, ShieldCheck } from "lucide-react";
import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import { MIN_PASSWORD_LENGTH } from "@/auth/roles";
import { ApiRequestError, apiClient, toApiRequestError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { AlertBanner } from "../components/AlertBanner";
import { ThemeToggle } from "../components/ThemeToggle";

/** Account settings page for theme preference and optional Argon2id password management. */
export function SettingsPage() {
  const { person, refreshPerson } = useAuth();

  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [showNewPassword, setShowNewPassword] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const updatePasswordMutation = useMutation({
    mutationFn: async (vars: { newPassword: string }) => {
      const res = await apiClient.PUT("/api/v1/auth/password", {
        body: {
          new_password: vars.newPassword,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to save password.",
        );
      }
      return res.data;
    },
    onSuccess: async () => {
      setNewPassword("");
      setConfirmPassword("");
      toast.success("Password saved.");
      await refreshPerson();
    },
    onError: (err) => {
      if (err instanceof ApiRequestError) {
        if (err.code === "WEAK_PASSWORD") {
          setErrorMessage("Password must be at least 12 characters.");
        } else {
          setErrorMessage(err.message);
        }
      } else {
        setErrorMessage("Unable to save password.");
      }
    },
  });

  if (!person) {
    return null;
  }

  const submitting = updatePasswordMutation.isPending;
  const heading = person.has_password ? "Change password" : "Set password";

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (newPassword.length < MIN_PASSWORD_LENGTH) {
      setErrorMessage("Password must be at least 12 characters.");
      return;
    }

    if (newPassword !== confirmPassword) {
      setErrorMessage("New password and confirmation do not match.");
      return;
    }

    updatePasswordMutation.mutate({ newPassword });
  };

  return (
    <div className="mx-auto max-w-2xl space-y-6">
      <header className="space-y-1 border-b border-border-hairline pb-4">
        <h1 className="page-title text-2xl sm:text-3xl">Settings</h1>
        <p className="text-sm text-ink-muted">
          Manage your appearance, sign-in methods, and account security.
        </p>
      </header>

      <section
        aria-labelledby="appearance-heading"
        className="card-surface p-6"
      >
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-start gap-3">
            <span className="mt-0.5 inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm bg-canvas-well text-ink-muted">
              <Palette className="h-4 w-4" aria-hidden="true" />
            </span>
            <div className="space-y-0.5">
              <h2
                id="appearance-heading"
                className="text-sm font-semibold text-ink-strong"
              >
                Appearance
              </h2>
              <p className="text-xs text-ink-muted">
                Choose light mode, dark mode, or follow your system setting.
              </p>
            </div>
          </div>
          <ThemeToggle variant="segmented" />
        </div>
      </section>

      <section
        aria-labelledby="sign-in-methods-heading"
        className="card-surface p-6 space-y-4"
      >
        <div className="flex items-center gap-3">
          <span className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm bg-canvas-well text-ink-muted">
            <ShieldCheck className="h-4 w-4" aria-hidden="true" />
          </span>
          <div>
            <h2
              id="sign-in-methods-heading"
              className="text-sm font-semibold text-ink-strong"
            >
              Sign-in methods
            </h2>
            <p className="text-xs text-ink-muted">
              Authentication credentials active on your account.
            </p>
          </div>
        </div>

        <dl className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="flex items-center justify-between rounded-sm border border-border-hairline bg-canvas/60 px-3.5 py-2.5">
            <dt className="text-xs font-medium text-ink-muted">Google SSO</dt>
            <dd
              className={`rounded-xs px-2 py-0.5 text-xs font-semibold ${
                person.google_linked
                  ? "bg-status-green-soft text-status-green-text"
                  : "bg-status-slate-soft text-status-slate-text"
              }`}
            >
              {person.google_linked ? "Linked" : "Not linked"}
            </dd>
          </div>
          <div className="flex items-center justify-between rounded-sm border border-border-hairline bg-canvas/60 px-3.5 py-2.5">
            <dt className="text-xs font-medium text-ink-muted">Password</dt>
            <dd
              className={`rounded-xs px-2 py-0.5 text-xs font-semibold ${
                person.has_password
                  ? "bg-status-green-soft text-status-green-text"
                  : "bg-status-slate-soft text-status-slate-text"
              }`}
            >
              {person.has_password ? "Set" : "Not set"}
            </dd>
          </div>
        </dl>
      </section>

      <section
        aria-labelledby="password-form-heading"
        className="card-surface p-6 space-y-4"
      >
        <div className="flex items-center gap-3">
          <span className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm bg-canvas-well text-ink-muted">
            <KeyRound className="h-4 w-4" aria-hidden="true" />
          </span>
          <div>
            <h2
              id="password-form-heading"
              className="text-sm font-semibold text-ink-strong"
            >
              {heading}
            </h2>
            <p className="text-xs text-ink-muted">
              Use a strong passphrase of at least 12 characters.
            </p>
          </div>
        </div>

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <label
                htmlFor="new-password"
                className="block text-xs font-medium text-ink-strong"
              >
                New password
              </label>
              <button
                type="button"
                aria-pressed={showNewPassword}
                aria-label={
                  showNewPassword ? "Hide new password" : "Show new password"
                }
                onClick={() => setShowNewPassword((prev) => !prev)}
                className="text-xs font-medium text-primary hover:text-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                {showNewPassword ? "Hide" : "Show"}
              </button>
            </div>
            <input
              id="new-password"
              name="new_password"
              type={showNewPassword ? "text" : "password"}
              autoComplete="new-password"
              minLength={MIN_PASSWORD_LENGTH}
              required
              aria-describedby="new-password-helper"
              value={newPassword}
              onChange={(event) => setNewPassword(event.target.value)}
              className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 text-sm text-ink-strong transition-colors duration-150 focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
            <p id="new-password-helper" className="text-xs text-ink-muted">
              At least 12 characters.
            </p>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="confirm-password"
              className="block text-xs font-medium text-ink-strong"
            >
              Confirm new password
            </label>
            <input
              id="confirm-password"
              name="confirm_password"
              type={showNewPassword ? "text" : "password"}
              autoComplete="new-password"
              minLength={MIN_PASSWORD_LENGTH}
              required
              value={confirmPassword}
              onChange={(event) => setConfirmPassword(event.target.value)}
              className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 text-sm text-ink-strong transition-colors duration-150 focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
          </div>

          <button
            type="submit"
            disabled={submitting}
            className="btn-tactile inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            Save password
          </button>
        </form>
      </section>
    </div>
  );
}
