import { type FormEvent, useState } from "react";
import { toast } from "sonner";
import { ApiRequestError, apiClient, toApiRequestError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { AlertBanner } from "../components/AlertBanner";

const MIN_PASSWORD_LENGTH = 12;

/** Account settings page for setting or changing optional Argon2id password. */
export function SettingsPage() {
  const { person, refreshPerson } = useAuth();

  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [showNewPassword, setShowNewPassword] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [successMessage, setSuccessMessage] = useState<string | null>(null);

  if (!person) {
    return null;
  }

  const heading = person.has_password ? "Change password" : "Set password";

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);
    setSuccessMessage(null);

    if (person.has_password && !currentPassword) {
      setErrorMessage("Enter your current password.");
      return;
    }

    if (newPassword.length < MIN_PASSWORD_LENGTH) {
      setErrorMessage("Password must be at least 12 characters.");
      return;
    }

    setSubmitting(true);
    try {
      const res = await apiClient.PUT("/api/v1/auth/password", {
        body: {
          current_password: person.has_password ? currentPassword : null,
          new_password: newPassword,
        },
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to save password.",
        );
      }

      setCurrentPassword("");
      setNewPassword("");
      setSuccessMessage("Password saved.");
      toast.success("Password saved.");
      await refreshPerson();
    } catch (err) {
      if (err instanceof ApiRequestError) {
        if (err.code === "INVALID_CREDENTIALS") {
          setErrorMessage("Current password is incorrect.");
        } else if (err.code === "WEAK_PASSWORD") {
          setErrorMessage("Password must be at least 12 characters.");
        } else {
          setErrorMessage(err.message);
        }
      } else {
        setErrorMessage("Unable to save password.");
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="max-w-xl space-y-6">
      <header className="border-b border-border-hairline pb-4">
        <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
          Settings
        </h1>
      </header>

      <section
        aria-labelledby="sign-in-methods-heading"
        className="rounded-md border border-border-hairline bg-surface p-6 space-y-3"
      >
        <h2
          id="sign-in-methods-heading"
          className="text-base font-semibold text-ink-strong"
        >
          Sign-in methods
        </h2>
        <dl className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <dt className="text-xs font-medium text-ink-muted">Google SSO</dt>
            <dd className="mt-1 text-sm font-medium text-ink-strong">
              {person.google_linked ? "Linked" : "Not linked"}
            </dd>
          </div>
          <div>
            <dt className="text-xs font-medium text-ink-muted">Password</dt>
            <dd className="mt-1 text-sm font-medium text-ink-strong">
              {person.has_password ? "Set" : "Not set"}
            </dd>
          </div>
        </dl>
      </section>

      <section
        aria-labelledby="password-form-heading"
        className="rounded-md border border-border-hairline bg-surface p-6 space-y-4"
      >
        <h2
          id="password-form-heading"
          className="text-lg font-semibold text-ink-strong"
        >
          {heading}
        </h2>

        {errorMessage ? (
          <AlertBanner variant="error" message={errorMessage} />
        ) : null}

        {successMessage ? (
          <AlertBanner variant="success" message={successMessage} />
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          {person.has_password ? (
            <div className="space-y-1.5">
              <label
                htmlFor="current-password"
                className="block text-sm font-medium text-ink-strong"
              >
                Current password
              </label>
              <input
                id="current-password"
                name="current_password"
                type="password"
                autoComplete="current-password"
                required
                value={currentPassword}
                onChange={(event) => setCurrentPassword(event.target.value)}
                className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              />
            </div>
          ) : null}

          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <label
                htmlFor="new-password"
                className="block text-sm font-medium text-ink-strong"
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
              className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            />
            <p id="new-password-helper" className="text-xs text-ink-muted">
              At least 12 characters.
            </p>
          </div>

          <button
            type="submit"
            disabled={submitting}
            className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            Save password
          </button>
        </form>
      </section>
    </div>
  );
}
