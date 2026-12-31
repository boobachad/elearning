import { useMutation, useQuery } from "@tanstack/react-query";
import { Eye, EyeOff, GraduationCap } from "lucide-react";
import {
  type FormEvent,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { Navigate, useNavigate, useSearchParams } from "react-router-dom";
import { getGoogleIdentityClient } from "@/auth/googleIdentity";
import { useThemeStore } from "@/stores/useThemeStore";
import { ApiRequestError, apiClient, readCookie } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { AlertBanner } from "../components/AlertBanner";
import { ThemeToggle } from "../components/ThemeToggle";

const GIS_SCRIPT_ID = "google-gsi-client";
const GIS_SCRIPT_SRC = "https://accounts.google.com/gsi/client";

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

/** Focused, refined institutional sign-in page with Google SSO, password auth, theme toggle, and 409 takeover. */
export function LoginPage() {
  const { isAuthenticated, isLoading, loginWithGoogle, loginWithPassword } =
    useAuth();
  const resolvedTheme = useThemeStore((s) => s.resolvedTheme);
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const sessionExpiredReason = searchParams.get("reason") === "session_expired";

  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [touched, setTouched] = useState<{ email: boolean; password: boolean }>(
    {
      email: false,
      password: false,
    },
  );
  const [showPassword, setShowPassword] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [infoMessage, setInfoMessage] = useState<string | null>(null);
  const [gisUnavailable, setGisUnavailable] = useState(false);
  const [gisReady, setGisReady] = useState(
    () => typeof window !== "undefined" && Boolean(getGoogleIdentityClient()),
  );
  const [pendingTakeover, setPendingTakeover] =
    useState<PendingTakeover | null>(null);
  const googleBtnContainerRef = useRef<HTMLDivElement | null>(null);
  const initializedClientIdRef = useRef<string>("");

  const authConfigQuery = useQuery({
    queryKey: ["auth", "config"],
    queryFn: async ({ signal }) => {
      const res = await apiClient.GET("/api/v1/auth/config", { signal });
      if (res.error || !res.data) {
        return null;
      }
      return res.data;
    },
    staleTime: 5 * 60 * 1000,
  });

  const googleClientId = (
    authConfigQuery.data?.google_client_id ??
    import.meta.env.VITE_GOOGLE_CLIENT_ID ??
    ""
  ).trim();

  const googleMutation = useMutation({
    mutationFn: ({
      credential,
      gCsrfToken,
      force,
    }: {
      credential: string;
      gCsrfToken: string;
      force: boolean;
    }) => loginWithGoogle(credential, gCsrfToken, force),
    onSuccess: () => {
      setPendingTakeover(null);
      void navigate("/", { replace: true });
    },
    onError: (err, vars) => {
      if (
        !vars.force &&
        err instanceof ApiRequestError &&
        err.status === 409 &&
        err.code === "SESSION_ALREADY_ACTIVE"
      ) {
        setPendingTakeover({
          kind: "google",
          credential: vars.credential,
          gCsrfToken: vars.gCsrfToken,
        });
        return;
      }
      setPendingTakeover(null);
      setErrorMessage(mapLoginError(err));
    },
  });

  const passwordMutation = useMutation({
    mutationFn: ({
      email: submitEmail,
      password: submitPassword,
      force,
    }: {
      email: string;
      password: string;
      force: boolean;
    }) => loginWithPassword(submitEmail, submitPassword, force),
    onSuccess: () => {
      setPendingTakeover(null);
      void navigate("/", { replace: true });
    },
    onError: (err, vars) => {
      if (
        err instanceof ApiRequestError &&
        err.status === 409 &&
        err.code === "SESSION_ALREADY_ACTIVE"
      ) {
        if (vars.force) {
          setPendingTakeover(null);
          setErrorMessage(mapLoginError(err));
          return;
        }
        setPendingTakeover({
          kind: "password",
          email: vars.email,
          password: vars.password,
        });
        return;
      }
      if (vars.force) {
        setPendingTakeover(null);
      }
      setErrorMessage(mapLoginError(err));
    },
  });

  const submitting = googleMutation.isPending || passwordMutation.isPending;

  const { mutate: mutateGoogle } = googleMutation;

  const submitGoogleCredential = useCallback(
    (credential: string, gCsrfToken: string, force: boolean) => {
      setErrorMessage(null);
      setInfoMessage(null);
      mutateGoogle({ credential, gCsrfToken, force });
    },
    [mutateGoogle],
  );

  const submitGoogleCredentialRef = useRef(submitGoogleCredential);
  useEffect(() => {
    submitGoogleCredentialRef.current = submitGoogleCredential;
  }, [submitGoogleCredential]);

  useEffect(() => {
    if (!googleClientId || typeof document === "undefined") {
      return;
    }
    if (getGoogleIdentityClient()) {
      setGisReady(true);
      return;
    }
    const existing = document.getElementById(GIS_SCRIPT_ID);
    let script = existing instanceof HTMLScriptElement ? existing : null;
    const handleLoad = () => setGisReady(true);
    const handleError = () => setGisUnavailable(true);

    if (!script) {
      script = document.createElement("script");
      script.id = GIS_SCRIPT_ID;
      script.src = GIS_SCRIPT_SRC;
      script.async = true;
      script.addEventListener("load", handleLoad);
      script.addEventListener("error", handleError);
      document.head.appendChild(script);
    } else {
      script.addEventListener("load", handleLoad);
      script.addEventListener("error", handleError);
    }
    return () => {
      script?.removeEventListener("load", handleLoad);
      script?.removeEventListener("error", handleError);
    };
  }, [googleClientId]);

  const readyToRenderCard =
    !isLoading && !authConfigQuery.isPending && !isAuthenticated;
  const showGisButton =
    gisReady && typeof getGoogleIdentityClient()?.renderButton === "function";

  useEffect(() => {
    if (!readyToRenderCard || !googleClientId || !gisReady || pendingTakeover) {
      return;
    }
    const gis = getGoogleIdentityClient();
    if (!gis) {
      return;
    }
    if (initializedClientIdRef.current !== googleClientId) {
      gis.initialize({
        client_id: googleClientId,
        auto_select: false,
        use_fedcm_for_button: true,
        callback: (response) => {
          const tokenFromCookie = readCookie("g_csrf_token") ?? "";
          void submitGoogleCredentialRef.current(
            response.credential,
            tokenFromCookie,
            false,
          );
        },
      });
      initializedClientIdRef.current = googleClientId;
    }
    if (
      googleBtnContainerRef.current &&
      typeof gis.renderButton === "function"
    ) {
      googleBtnContainerRef.current.replaceChildren();
      gis.renderButton(googleBtnContainerRef.current, {
        theme: resolvedTheme === "dark" ? "filled_black" : "outline",
        size: "large",
        text: "continue_with",
        width: Math.min(
          340,
          Math.max(240, googleBtnContainerRef.current.clientWidth || 320),
        ),
      });
    }
  }, [
    googleClientId,
    gisReady,
    pendingTakeover,
    readyToRenderCard,
    resolvedTheme,
  ]);

  const handleGoogleSignInFallback = () => {
    setErrorMessage(null);
    setInfoMessage(null);
    if (!googleClientId) {
      return;
    }
    const gis = getGoogleIdentityClient();
    if (!gis) {
      setInfoMessage(
        "Google sign-in is unavailable in this network environment. Use your email and password below.",
      );
      return;
    }
    gis.prompt();
  };

  const handlePasswordSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setErrorMessage(null);
    setInfoMessage(null);

    const trimmedEmail = email.trim();
    if (!trimmedEmail || !password) {
      setTouched({ email: true, password: true });
      setErrorMessage("Enter both email and password.");
      const firstId = !trimmedEmail ? "login-email" : "login-password";
      document.getElementById(firstId)?.focus();
      return;
    }

    passwordMutation.mutate({
      email: trimmedEmail,
      password,
      force: false,
    });
  };

  const handleForceTakeover = () => {
    if (!pendingTakeover || submitting) {
      return;
    }
    if (pendingTakeover.kind === "google") {
      submitGoogleCredential(
        pendingTakeover.credential,
        pendingTakeover.gCsrfToken,
        true,
      );
      return;
    }

    setErrorMessage(null);
    passwordMutation.mutate({
      email: pendingTakeover.email,
      password: pendingTakeover.password,
      force: true,
    });
  };

  if (!isLoading && isAuthenticated) {
    return <Navigate to="/" replace />;
  }

  if (isLoading || authConfigQuery.isPending) {
    return (
      <section
        className="flex min-h-dvh items-center justify-center bg-canvas px-4 py-12"
        aria-busy="true"
        aria-label="Loading sign-in"
      >
        <div className="card-surface w-full max-w-sm space-y-3 p-6">
          <div className="h-5 w-24 rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          <div className="h-9 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
          <div className="h-9 w-full rounded-xs bg-surface-muted animate-pulse motion-reduce:animate-none" />
        </div>
      </section>
    );
  }

  return (
    <div className="flex min-h-dvh flex-col bg-canvas text-ink-body">
      <header className="flex items-center justify-between px-5 py-4 sm:px-8">
        <div className="flex items-center gap-2.5">
          <span className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-sm bg-primary text-surface shadow-primary">
            <GraduationCap className="h-4 w-4" aria-hidden="true" />
          </span>
          <span className="font-display text-lg font-medium tracking-tight text-ink-strong">
            eLearn
          </span>
        </div>
        <ThemeToggle variant="compact" />
      </header>

      <div className="flex flex-1 items-center justify-center px-4 py-8">
        <main className="card-surface w-full max-w-sm space-y-6 p-6 sm:p-8">
          <div className="space-y-1.5">
            <p className="eyebrow-label">Academic Workspace</p>
            <h1 className="page-title text-2xl">Sign in</h1>
            <p className="text-sm text-ink-muted">
              Use your institutional account to continue.
            </p>
          </div>

          {errorMessage ? (
            <AlertBanner variant="error" message={errorMessage} />
          ) : null}

          {!errorMessage && !infoMessage && sessionExpiredReason ? (
            <AlertBanner
              variant="info"
              message="Your session expired. Sign in again to continue."
            />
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
                    className="btn-tactile inline-flex h-9 items-center justify-center rounded-sm bg-primary px-3.5 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  >
                    End other session &amp; sign in
                  </button>
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={() => {
                      setPendingTakeover(null);
                    }}
                    className="btn-tactile inline-flex h-9 items-center justify-center rounded-sm border border-border-control bg-surface px-3.5 text-sm font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  >
                    Cancel
                  </button>
                </>
              }
            />
          ) : (
            <>
              {googleClientId ? (
                <>
                  <div className="min-h-10">
                    {gisUnavailable ? (
                      <p
                        role="status"
                        className="flex h-10 w-full items-center justify-center rounded-sm border border-border-hairline bg-canvas-well px-3 text-xs text-ink-muted"
                      >
                        Google sign-in unavailable — use email and password
                        below.
                      </p>
                    ) : (
                      <>
                        <div
                          ref={googleBtnContainerRef}
                          className={
                            showGisButton
                              ? "flex min-h-10 items-center justify-center"
                              : "hidden"
                          }
                        />
                        {!showGisButton ? (
                          <button
                            type="button"
                            disabled={submitting}
                            onClick={handleGoogleSignInFallback}
                            className="btn-tactile inline-flex h-10 w-full items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                          >
                            Continue with Google
                          </button>
                        ) : null}
                      </>
                    )}
                  </div>

                  <div className="relative flex items-center">
                    <div className="grow border-t border-border-hairline" />
                    <span className="mx-3 text-xs text-ink-muted">or</span>
                    <div className="grow border-t border-border-hairline" />
                  </div>
                </>
              ) : null}

              <form
                onSubmit={handlePasswordSubmit}
                className="space-y-4"
                noValidate
              >
                <div className="space-y-1.5">
                  <label
                    htmlFor="login-email"
                    className="block text-xs font-medium text-ink-strong"
                  >
                    Email
                  </label>
                  <input
                    id="login-email"
                    name="email"
                    type="email"
                    inputMode="email"
                    enterKeyHint="next"
                    autoComplete="email"
                    autoCorrect="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    placeholder="name@institution.edu"
                    required
                    value={email}
                    aria-invalid={
                      touched.email && email.trim() === "" ? true : undefined
                    }
                    aria-describedby={
                      touched.email && email.trim() === ""
                        ? "login-email-error"
                        : undefined
                    }
                    onBlur={() =>
                      setTouched((prev) => ({ ...prev, email: true }))
                    }
                    onChange={(event) => setEmail(event.target.value)}
                    className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 text-sm text-ink-strong placeholder:text-ink-muted transition-colors duration-150 focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary aria-[invalid=true]:border-status-red-border"
                  />
                  {touched.email && email.trim() === "" ? (
                    <p
                      id="login-email-error"
                      className="text-xs text-status-red-text"
                    >
                      Email is required.
                    </p>
                  ) : null}
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-center justify-between">
                    <label
                      htmlFor="login-password"
                      className="block text-xs font-medium text-ink-strong"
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
                      className="inline-flex items-center gap-1 rounded-xs px-1 py-0.5 text-xs font-medium text-ink-muted transition-colors duration-150 hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    >
                      {showPassword ? (
                        <EyeOff
                          className="h-3.5 w-3.5 shrink-0"
                          aria-hidden="true"
                        />
                      ) : (
                        <Eye
                          className="h-3.5 w-3.5 shrink-0"
                          aria-hidden="true"
                        />
                      )}
                      <span>{showPassword ? "Hide" : "Show"}</span>
                    </button>
                  </div>
                  <input
                    id="login-password"
                    name="password"
                    type={showPassword ? "text" : "password"}
                    enterKeyHint="go"
                    autoComplete="current-password"
                    autoCorrect="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    placeholder="Enter your password"
                    required
                    value={password}
                    aria-invalid={
                      touched.password && password === "" ? true : undefined
                    }
                    aria-describedby={
                      touched.password && password === ""
                        ? "login-password-error"
                        : undefined
                    }
                    onBlur={() =>
                      setTouched((prev) => ({ ...prev, password: true }))
                    }
                    onChange={(event) => setPassword(event.target.value)}
                    className="h-10 w-full rounded-sm border border-border-control bg-canvas px-3 text-sm text-ink-strong placeholder:text-ink-muted transition-colors duration-150 focus:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary aria-[invalid=true]:border-status-red-border"
                  />
                  {touched.password && password === "" ? (
                    <p
                      id="login-password-error"
                      className="text-xs text-status-red-text"
                    >
                      Password is required.
                    </p>
                  ) : null}
                </div>

                <button
                  type="submit"
                  disabled={submitting}
                  className={
                    showGisButton
                      ? "btn-tactile inline-flex h-10 w-full items-center justify-center rounded-sm border border-border-control bg-surface px-4 text-sm font-medium text-ink-strong shadow-control hover:bg-surface-muted disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      : "btn-tactile inline-flex h-10 w-full items-center justify-center rounded-sm bg-primary px-4 text-sm font-medium text-surface shadow-primary hover:bg-primary-hover disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                  }
                >
                  {submitting ? "Signing in…" : "Sign in"}
                </button>
              </form>
            </>
          )}
        </main>
      </div>

      <footer className="px-4 py-5 text-center text-xs text-ink-muted">
        Need access? Contact your administrator.
      </footer>
    </div>
  );
}
