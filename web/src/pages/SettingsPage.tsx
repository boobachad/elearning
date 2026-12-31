import { useMutation, useQuery } from "@tanstack/react-query";
import {
  ArrowRight,
  ClipboardCheck,
  Clock,
  KeyRound,
  Palette,
  ShieldCheck,
  User,
} from "lucide-react";
import { type FormEvent, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "sonner";
import { MIN_PASSWORD_LENGTH } from "@/auth/roles";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { formatTimestamp } from "@/lib/date";
import { formatRole } from "@/lib/format";
import { queryKeys } from "@/lib/queryKeys";
import {
  ApiRequestError,
  apiClient,
  type PersonDashboard,
  toApiRequestError,
} from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { AlertBanner } from "../components/AlertBanner";
import { ThemeToggle } from "../components/ThemeToggle";
import { AttendanceStatusesSection } from "../features/settings/AttendanceStatusesSection";

/** Account settings page with tabbed Security, Appearance, and Account sections plus relocated Sign-in Activity. */
export function SettingsPage() {
  const { person, refreshPerson } = useAuth();

  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [touched, setTouched] = useState<{
    newPassword: boolean;
    confirmPassword: boolean;
  }>({ newPassword: false, confirmPassword: false });
  const [showNewPassword, setShowNewPassword] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);

  const dashboardQuery = useQuery({
    queryKey: queryKeys.personDashboard(person?.id ?? ""),
    enabled: Boolean(person?.id),
    queryFn: async ({ signal }): Promise<PersonDashboard> => {
      if (!person?.id) {
        throw new Error("Person ID is required");
      }
      const res = await apiClient.GET("/api/v1/persons/{id}", {
        params: { path: { id: person.id } },
        signal,
      });
      if (res.error || !res.data) {
        throw toApiRequestError(
          res.response.status,
          res.error,
          "Unable to load sign-in activity.",
        );
      }
      return res.data;
    },
  });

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
  const canManageAttendance =
    person.active_role === "ADMIN" || person.active_role === "MANAGEMENT";
  const sessionActivity = dashboardQuery.data?.session_activity ?? [];

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);

    if (newPassword.length < MIN_PASSWORD_LENGTH) {
      setTouched((prev) => ({ ...prev, newPassword: true }));
      setErrorMessage("Password must be at least 12 characters.");
      document.getElementById("new-password")?.focus();
      return;
    }

    if (newPassword !== confirmPassword) {
      setTouched((prev) => ({ ...prev, confirmPassword: true }));
      setErrorMessage("New password and confirmation do not match.");
      document.getElementById("confirm-password")?.focus();
      return;
    }

    updatePasswordMutation.mutate({ newPassword });
  };

  return (
    <div className="mx-auto max-w-2xl space-y-6">
      <header className="space-y-1 border-b border-border-hairline pb-4">
        <h1 className="page-title text-2xl sm:text-3xl">Settings</h1>
        <p className="text-sm text-ink-muted">
          Manage your security credentials, appearance, and account details.
        </p>
      </header>

      <Tabs defaultValue="security" className="space-y-5">
        <TabsList className="w-full justify-start gap-0.5 overflow-x-auto border-b border-border-hairline sm:gap-1">
          <TabsTrigger
            value="security"
            className="inline-flex h-10 shrink-0 items-center gap-1 border-b-2 border-transparent px-2 text-xs font-medium text-ink-muted transition-colors duration-150 hover:text-ink-strong data-[state=active]:border-primary data-[state=active]:text-ink-strong sm:gap-1.5 sm:px-3 sm:text-sm"
          >
            <ShieldCheck
              className="hidden h-3.5 w-3.5 sm:inline"
              aria-hidden="true"
            />
            <span>Security</span>
          </TabsTrigger>
          <TabsTrigger
            value="appearance"
            className="inline-flex h-10 shrink-0 items-center gap-1 border-b-2 border-transparent px-2 text-xs font-medium text-ink-muted transition-colors duration-150 hover:text-ink-strong data-[state=active]:border-primary data-[state=active]:text-ink-strong sm:gap-1.5 sm:px-3 sm:text-sm"
          >
            <Palette
              className="hidden h-3.5 w-3.5 sm:inline"
              aria-hidden="true"
            />
            <span>Appearance</span>
          </TabsTrigger>
          <TabsTrigger
            value="account"
            className="inline-flex h-10 shrink-0 items-center gap-1 border-b-2 border-transparent px-2 text-xs font-medium text-ink-muted transition-colors duration-150 hover:text-ink-strong data-[state=active]:border-primary data-[state=active]:text-ink-strong sm:gap-1.5 sm:px-3 sm:text-sm"
          >
            <User className="hidden h-3.5 w-3.5 sm:inline" aria-hidden="true" />
            <span>Account</span>
          </TabsTrigger>
          {canManageAttendance ? (
            <TabsTrigger
              value="attendance"
              className="inline-flex h-10 shrink-0 items-center gap-1 border-b-2 border-transparent px-2 text-xs font-medium text-ink-muted transition-colors duration-150 hover:text-ink-strong data-[state=active]:border-primary data-[state=active]:text-ink-strong sm:gap-1.5 sm:px-3 sm:text-sm"
            >
              <ClipboardCheck
                className="hidden h-3.5 w-3.5 sm:inline"
                aria-hidden="true"
              />
              <span>Attendance</span>
            </TabsTrigger>
          ) : null}
        </TabsList>

        <TabsContent value="security" className="space-y-5">
          <section
            aria-labelledby="sign-in-methods-heading"
            className="card-surface space-y-4 p-6"
          >
            <div className="flex items-center gap-3">
              <span className="inline-flex h-8 pointer-coarse:min-h-11 w-8 shrink-0 items-center justify-center rounded-sm bg-canvas-well text-ink-muted">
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
                <dt className="text-xs font-medium text-ink-muted">
                  Google SSO
                </dt>
                <dd
                  className={`rounded-xs px-2 py-0.5 text-xs font-medium ${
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
                  className={`rounded-xs px-2 py-0.5 text-xs font-medium ${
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
            className="card-surface space-y-4 p-6"
          >
            <div className="flex items-center gap-3">
              <span className="inline-flex h-8 pointer-coarse:min-h-11 w-8 shrink-0 items-center justify-center rounded-sm bg-canvas-well text-ink-muted">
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
                      showNewPassword
                        ? "Hide new password"
                        : "Show new password"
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
                  aria-invalid={
                    touched.newPassword &&
                    newPassword.length < MIN_PASSWORD_LENGTH
                      ? true
                      : undefined
                  }
                  aria-describedby={
                    touched.newPassword &&
                    newPassword.length < MIN_PASSWORD_LENGTH
                      ? "new-password-error new-password-helper"
                      : "new-password-helper"
                  }
                  value={newPassword}
                  onBlur={() =>
                    setTouched((prev) => ({ ...prev, newPassword: true }))
                  }
                  onChange={(event) => setNewPassword(event.target.value)}
                  className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 text-sm text-ink-strong transition-colors duration-150 focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary aria-[invalid=true]:border-status-red-border"
                />
                {touched.newPassword &&
                newPassword.length < MIN_PASSWORD_LENGTH ? (
                  <p
                    id="new-password-error"
                    className="text-xs text-status-red-text"
                  >
                    Password must be at least 12 characters.
                  </p>
                ) : null}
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
                  aria-invalid={
                    touched.confirmPassword && confirmPassword !== newPassword
                      ? true
                      : undefined
                  }
                  aria-describedby={
                    touched.confirmPassword && confirmPassword !== newPassword
                      ? "confirm-password-error"
                      : undefined
                  }
                  value={confirmPassword}
                  onBlur={() =>
                    setTouched((prev) => ({ ...prev, confirmPassword: true }))
                  }
                  onChange={(event) => setConfirmPassword(event.target.value)}
                  className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 text-sm text-ink-strong transition-colors duration-150 focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary aria-[invalid=true]:border-status-red-border"
                />
                {touched.confirmPassword && confirmPassword !== newPassword ? (
                  <p
                    id="confirm-password-error"
                    className="text-xs text-status-red-text"
                  >
                    New password and confirmation do not match.
                  </p>
                ) : null}
              </div>

              <button
                type="submit"
                disabled={submitting}
                className="btn-tactile inline-flex h-10 pointer-coarse:min-h-11 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              >
                {submitting ? "Saving…" : "Save password"}
              </button>
            </form>
          </section>

          <section
            aria-labelledby="sign-in-activity-heading"
            className="card-surface overflow-hidden"
          >
            <div className="flex items-center justify-between border-b border-border-hairline px-5 py-3.5">
              <div className="flex items-center gap-2.5">
                <Clock
                  className="h-4 w-4 shrink-0 text-ink-muted"
                  aria-hidden="true"
                />
                <h2
                  id="sign-in-activity-heading"
                  className="text-sm font-semibold text-ink-strong"
                >
                  Sign-in activity
                </h2>
              </div>
              <span className="text-xs text-ink-muted">
                Visible only to you
              </span>
            </div>

            {dashboardQuery.isPending ? (
              <div className="space-y-2.5 p-5" aria-busy="true">
                <div className="h-4 w-2/3 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
                <div className="h-4 w-1/2 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
              </div>
            ) : dashboardQuery.isError ? (
              <div className="p-5">
                <AlertBanner
                  variant="error"
                  message="Unable to load recent sign-in activity."
                />
              </div>
            ) : sessionActivity.length === 0 ? (
              <p className="px-5 py-4 text-sm text-ink-muted">
                No recent sign-in sessions recorded.
              </p>
            ) : (
              <ul className="divide-y divide-border-hairline">
                {sessionActivity.map((entry) => (
                  <li
                    key={entry.id}
                    className="flex flex-wrap items-center justify-between gap-3 px-5 py-3 text-xs"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <p className="font-medium text-ink-strong">
                        {formatRole(entry.active_role)}
                      </p>
                      <p className="text-ink-muted tabular-nums">
                        Signed in {formatTimestamp(entry.created_at)} · Last
                        seen {formatTimestamp(entry.last_seen_at)}
                      </p>
                    </div>
                    <span
                      className={`inline-flex shrink-0 items-center rounded-sm border px-2 py-0.5 text-xs font-medium ${
                        entry.revoked_at
                          ? "border-status-slate-border bg-status-slate-soft text-status-slate-text"
                          : "border-status-green-border bg-status-green-soft text-status-green-text"
                      }`}
                    >
                      {entry.revoked_at ? "Ended" : "Active"}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </TabsContent>

        <TabsContent value="appearance">
          <section
            aria-labelledby="appearance-heading"
            className="card-surface p-6"
          >
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div className="flex items-start gap-3">
                <span className="mt-0.5 inline-flex h-8 pointer-coarse:min-h-11 w-8 shrink-0 items-center justify-center rounded-sm bg-canvas-well text-ink-muted">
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
        </TabsContent>

        <TabsContent value="account">
          <section
            aria-labelledby="account-summary-heading"
            className="card-surface space-y-4 p-6"
          >
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h2
                  id="account-summary-heading"
                  className="text-sm font-semibold text-ink-strong"
                >
                  Account details
                </h2>
                <p className="text-xs text-ink-muted">
                  Your institutional identity and granted workspace roles.
                </p>
              </div>
              <Link
                to={`/persons/${person.id}`}
                className="btn-tactile inline-flex h-8 pointer-coarse:min-h-11 items-center gap-1.5 rounded-sm border border-border-hairline bg-surface px-3 text-xs font-medium text-ink-strong hover:bg-surface-muted"
              >
                <span>View profile</span>
                <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
              </Link>
            </div>

            <dl className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="rounded-sm border border-border-hairline bg-canvas/60 px-3.5 py-2.5">
                <dt className="text-xs font-medium text-ink-muted">Name</dt>
                <dd className="mt-0.5 text-sm font-medium text-ink-strong">
                  {person.name}
                </dd>
              </div>
              <div className="rounded-sm border border-border-hairline bg-canvas/60 px-3.5 py-2.5">
                <dt className="text-xs font-medium text-ink-muted">Email</dt>
                <dd className="mt-0.5 text-sm font-medium text-ink-strong [overflow-wrap:anywhere]">
                  {person.email}
                </dd>
              </div>
              <div className="rounded-sm border border-border-hairline bg-canvas/60 px-3.5 py-2.5">
                <dt className="text-xs font-medium text-ink-muted">
                  Active role
                </dt>
                <dd className="mt-0.5 text-sm font-medium text-ink-strong">
                  {formatRole(person.active_role)}
                </dd>
              </div>
              <div className="rounded-sm border border-border-hairline bg-canvas/60 px-3.5 py-2.5">
                <dt className="text-xs font-medium text-ink-muted">
                  Granted roles
                </dt>
                <dd className="mt-0.5 text-sm font-medium text-ink-strong">
                  {person.roles.map(formatRole).join(", ")}
                </dd>
              </div>
            </dl>
          </section>
        </TabsContent>

        {canManageAttendance ? (
          <TabsContent value="attendance">
            <AttendanceStatusesSection />
          </TabsContent>
        ) : null}
      </Tabs>
    </div>
  );
}
