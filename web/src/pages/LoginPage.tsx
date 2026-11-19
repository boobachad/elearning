import { useQuery } from "@tanstack/react-query";
import { type FormEvent, useCallback, useEffect, useState } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import { ApiRequestError, apiClient, readCookie } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { AlertBanner } from "../components/AlertBanner";

const GIS_SCRIPT_ID = "google-gsi-client";
const GIS_SCRIPT_SRC = "https://accounts.google.com/gsi/client";

interface GoogleCredentialResponse {
  credential: string;
}

interface GoogleIdentityClient {
  initialize: (config: {
    client_id: string;
    callback: (response: GoogleCredentialResponse) => void;
  }) => void;
  prompt: () => void;
  renderButton?: (
    parent: HTMLElement,
    options: Record<string, unknown>,
  ) => void;
}

interface GoogleWindow extends Window {
  google?: {
    accounts?: {
      id?: GoogleIdentityClient;
    };
  };
}

type PendingTakeover =
  | {
      kind: "google";
      credential: string;
      gCsrfToken: string;
    }
  | {
      kind: "password";
      email: string;
      password: string;
    };

function mapLoginError(err: unknown): string {
  if (err instanceof ApiRequestError) {
    switch (err.code) {
      case "ACCOUNT_NOT_REGISTERED":
        return "This email isn't registered. Contact an administrator.";
      case "ACCOUNT_DEACTIVATED":
        return "This account is deactivated. Contact an administrator.";
      case "INVALID_CREDENTIALS":
        return "Email or password is incorrect.";
      case "INVALID_ID_TOKEN":
        return "Google sign-in could not be verified. Try again.";
      case "CSRF_MISMATCH":
        return "Verification check failed. Refresh the page and try again.";
      case "NO_ROLES_ASSIGNED":
        return "No role is assigned to this account. Contact an administrator.";
      default:
        return err.message || "Unable to sign in. Try again.";
    }
  }
  return "Unable to sign in. Try again.";
}

/** USWDS single-card sign-in page with Google SSO, optional password login, and 409 takeover. */
export function LoginPage() {
  const { isAuthenticated, isLoading, loginWithGoogle, loginWithPassword } =
    useAuth();
  const navigate = useNavigate();

  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [infoMessage, setInfoMessage] = useState<string | null>(null);
  const [pendingTakeover, setPendingTakeover] =
    useState<PendingTakeover | null>(null);

  const { data: authConfig } = useQuery({
    queryKey: ["auth", "config"],
    queryFn: async () => {
      const res = await apiClient.GET("/api/v1/auth/config");
      if (res.error || !res.data) {
        return null;
      }
      return res.data;
    },
    retry: false,
    staleTime: 5 * 60 * 1000,
  });

  const googleClientId = (
    authConfig?.google_client_id ??
    import.meta.env.VITE_GOOGLE_CLIENT_ID ??
    ""
  ).trim();

  useEffect(() => {
    if (!googleClientId || typeof document === "undefined") {
      return;
    }
    if ((window as GoogleWindow).google?.accounts?.id) {
      return;
    }
    if (document.getElementById(GIS_SCRIPT_ID)) {
      return;
    }
    const script = document.createElement("script");
    script.id = GIS_SCRIPT_ID;
    script.src = GIS_SCRIPT_SRC;
    script.async = true;
    document.head.appendChild(script);
  }, [googleClientId]);

  const submitGoogleCredential = useCallback(
    async (credential: string, gCsrfToken: string, force: boolean) => {
      setSubmitting(true);
      setErrorMessage(null);
      setInfoMessage(null);
      try {
        await loginWithGoogle(credential, gCsrfToken, force);
        setPendingTakeover(null);
        navigate("/", { replace: true });
      } catch (err) {
        if (
          err instanceof ApiRequestError &&
          err.status === 409 &&
          err.code === "SESSION_ALREADY_ACTIVE"
        ) {
          setPendingTakeover({ kind: "google", credential, gCsrfToken });
          return;
        }
        setPendingTakeover(null);
        setErrorMessage(mapLoginError(err));
      } finally {
        setSubmitting(false);
      }
    },
    [loginWithGoogle, navigate],
  );

  const handleGoogleSignIn = () => {
    setErrorMessage(null);
    setInfoMessage(null);
    if (!googleClientId) {
      setInfoMessage(
        "Google sign-in is not configured in this build. Use your email and password below.",
      );
      return;
    }

    const gis = (window as GoogleWindow).google?.accounts?.id;
    if (!gis) {
      setInfoMessage(
        "Google sign-in is unavailable in this browser session. Use your email and password below.",
      );
      return;
    }

    const gCsrfToken = readCookie("g_csrf_token") ?? "";

    gis.initialize({
      client_id: googleClientId,
      callback: (response) => {
        const tokenFromCookie = readCookie("g_csrf_token") ?? gCsrfToken;
        void submitGoogleCredential(
          response.credential,
          tokenFromCookie,
          false,
        );
      },
    });
    gis.prompt();
  };

  const handlePasswordSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);
    setInfoMessage(null);

    const trimmedEmail = email.trim();
    if (!trimmedEmail || !password) {
      setErrorMessage("Enter both email and password.");
      return;
    }

    setSubmitting(true);
    try {
      await loginWithPassword(trimmedEmail, password, false);
      setPendingTakeover(null);
      navigate("/", { replace: true });
    } catch (err) {
      if (
        err instanceof ApiRequestError &&
        err.status === 409 &&
        err.code === "SESSION_ALREADY_ACTIVE"
      ) {
        setPendingTakeover({
          kind: "password",
          email: trimmedEmail,
          password,
        });
        return;
      }
      setErrorMessage(mapLoginError(err));
    } finally {
      setSubmitting(false);
    }
  };

  const handleForceTakeover = async () => {
    if (!pendingTakeover || submitting) {
      return;
    }
    if (pendingTakeover.kind === "google") {
      await submitGoogleCredential(
        pendingTakeover.credential,
        pendingTakeover.gCsrfToken,
        true,
      );
      return;
    }

    setSubmitting(true);
    setErrorMessage(null);
    try {
      await loginWithPassword(
        pendingTakeover.email,
        pendingTakeover.password,
        true,
      );
      setPendingTakeover(null);
      navigate("/", { replace: true });
    } catch (err) {
      setPendingTakeover(null);
      setErrorMessage(mapLoginError(err));
    } finally {
      setSubmitting(false);
    }
  };

  if (!isLoading && isAuthenticated) {
    return <Navigate to="/" replace />;
  }

  return (
    <div className="min-h-screen bg-canvas px-4 py-12 text-ink-body flex flex-col items-center justify-center">
      <div className="w-full max-w-[460px] space-y-4">
        <div className="text-center">
          <span className="text-lg font-semibold tracking-tight text-ink-strong">
            elearning
          </span>
        </div>

        <main className="rounded-md border border-border-hairline bg-surface p-6 sm:p-8 space-y-6">
          <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
            Sign in
          </h1>

          {errorMessage ? (
            <AlertBanner variant="error" message={errorMessage} />
          ) : null}

          {infoMessage ? (
            <AlertBanner variant="info" message={infoMessage} />
          ) : null}

          {pendingTakeover ? (
            <AlertBanner
              variant="warning"
              message="You're signed in on another browser or device. Signing in here will sign out that session."
              action={
                <>
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={() => {
                      void handleForceTakeover();
                    }}
                    className="inline-flex h-10 items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  >
                    End other session &amp; sign in
                  </button>
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={() => {
                      setPendingTakeover(null);
                    }}
                    className="inline-flex h-10 items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  >
                    Cancel
                  </button>
                </>
              }
            />
          ) : (
            <>
              <div>
                <button
                  type="button"
                  disabled={submitting}
                  onClick={handleGoogleSignIn}
                  className="inline-flex h-10 w-full items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                >
                  Continue with Google
                </button>
              </div>

              <div className="relative flex items-center py-1">
                <div className="grow border-t border-border-hairline" />
                <span className="mx-3 text-xs font-medium uppercase tracking-wide text-ink-muted">
                  or
                </span>
                <div className="grow border-t border-border-hairline" />
              </div>

              <form
                onSubmit={handlePasswordSubmit}
                className="space-y-4"
                noValidate
              >
                <h2 className="text-sm font-semibold text-ink-strong">
                  Sign in with password
                </h2>

                <div className="space-y-1.5">
                  <label
                    htmlFor="login-email"
                    className="block text-sm font-medium text-ink-strong"
                  >
                    Email
                  </label>
                  <input
                    id="login-email"
                    name="email"
                    type="email"
                    autoComplete="email"
                    autoCorrect="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    required
                    value={email}
                    onChange={(event) => setEmail(event.target.value)}
                    className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  />
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-center justify-between">
                    <label
                      htmlFor="login-password"
                      className="block text-sm font-medium text-ink-strong"
                    >
                      Password
                    </label>
                    <button
                      type="button"
                      aria-pressed={showPassword}
                      aria-label={
                        showPassword ? "Hide password" : "Show password"
                      }
                      onClick={() => setShowPassword((prev) => !prev)}
                      className="text-xs font-medium text-primary hover:text-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    >
                      {showPassword ? "Hide" : "Show"}
                    </button>
                  </div>
                  <input
                    id="login-password"
                    name="password"
                    type={showPassword ? "text" : "password"}
                    autoComplete="current-password"
                    required
                    value={password}
                    onChange={(event) => setPassword(event.target.value)}
                    className="h-10 w-full rounded-sm border border-border-control bg-surface px-3 text-sm text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  />
                </div>

                <button
                  type="submit"
                  disabled={submitting}
                  className="inline-flex h-10 w-full items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                >
                  Sign in
                </button>
              </form>
            </>
          )}
        </main>
      </div>
    </div>
  );
}
