import "@testing-library/jest-dom/vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { CurrentPersonResponse } from "../api/client";
import { AuthProvider } from "../auth/AuthProvider";
import { LoginPage } from "./LoginPage";

function makeCurrentPerson(): CurrentPersonResponse {
  return {
    id: "22222222-2222-2222-2222-222222222222",
    name: "Dr. Kabir Rao",
    email: "kabir@inst.edu",
    phone: null,
    account_status: "ACTIVE",
    roles: ["FACULTY"],
    active_role: "FACULTY",
    has_password: true,
    google_linked: true,
    enrollment_number: null,
    employee_id: "EMP-200",
    created_at: "2026-01-01T00:00:00Z",
    academic_group_count: 0,
    special_group_count: 0,
    academic_groups: [],
    special_groups: [],
    session_activity: [],
  };
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function renderLogin() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={["/login"]}>
        <AuthProvider>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/" element={<div>Dashboard Home</div>} />
          </Routes>
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
  delete (window as { google?: unknown }).google;
});

describe("LoginPage", () => {
  it("renders clean USWDS sign-in UI without self-signup, forgot-password, or security fluff", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () =>
      jsonResponse(
        { code: "UNAUTHORIZED", message: "Authentication required" },
        401,
      ),
    );

    renderLogin();

    await waitFor(() => {
      expect(
        screen.getByRole("heading", { name: "Sign in" }),
      ).toBeInTheDocument();
    });
    expect(
      screen.getByRole("button", { name: "Continue with Google" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Email")).toBeInTheDocument();
    expect(screen.getByLabelText("Password")).toBeInTheDocument();
    expect(screen.queryByText(/sign up/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/forgot password/i)).not.toBeInTheDocument();
    expect(
      screen.queryByText(/secure institutional system/i),
    ).not.toBeInTheDocument();
  });

  it("shows plain-language error on ACCOUNT_NOT_REGISTERED", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return jsonResponse(
          { code: "UNAUTHORIZED", message: "Auth required" },
          401,
        );
      }
      if (url.pathname === "/api/v1/auth/login") {
        return jsonResponse(
          { code: "ACCOUNT_NOT_REGISTERED", message: "Unknown email" },
          401,
        );
      }
      return jsonResponse({}, 404);
    });

    renderLogin();
    await waitFor(() => {
      expect(screen.getByLabelText("Email")).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText("Email"), {
      target: { value: "unknown@inst.edu" },
    });
    fireEvent.change(screen.getByLabelText("Password"), {
      target: { value: "some-long-password-123" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));

    await waitFor(() => {
      expect(
        screen.getByText(
          "This email isn't registered. Contact an administrator.",
        ),
      ).toBeInTheDocument();
    });
  });

  it("handles 409 SESSION_ALREADY_ACTIVE for password login and retains credentials for force=true takeover", async () => {
    const loginBodies: Array<Record<string, unknown>> = [];
    let authenticated = false;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/persons/me") {
        return authenticated
          ? jsonResponse(makeCurrentPerson())
          : jsonResponse(
              { code: "UNAUTHORIZED", message: "Auth required" },
              401,
            );
      }
      if (url.pathname === "/api/v1/auth/login") {
        const body = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        loginBodies.push(body);
        if (!body.force) {
          return jsonResponse(
            {
              code: "SESSION_ALREADY_ACTIVE",
              message: "Active session exists",
            },
            409,
          );
        }
        authenticated = true;
        return jsonResponse(makeCurrentPerson());
      }
      return jsonResponse({}, 404);
    });

    renderLogin();
    await waitFor(() => {
      expect(screen.getByLabelText("Email")).toBeInTheDocument();
    });

    // Verify Show/Hide password toggle
    const passwordInput = screen.getByLabelText("Password");
    expect(passwordInput).toHaveAttribute("type", "password");
    fireEvent.click(screen.getByRole("button", { name: "Show password" }));
    expect(passwordInput).toHaveAttribute("type", "text");

    fireEvent.change(screen.getByLabelText("Email"), {
      target: { value: "kabir@inst.edu" },
    });
    fireEvent.change(passwordInput, {
      target: { value: "my-secret-password-99" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));

    await waitFor(() => {
      expect(
        screen.getByText(
          "You're signed in on another browser or device. Signing in here will sign out that session.",
        ),
      ).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("button", { name: "End other session & sign in" }),
    );

    await waitFor(() => {
      expect(screen.getByText("Dashboard Home")).toBeInTheDocument();
    });

    expect(loginBodies).toHaveLength(2);
    expect(loginBodies[0]).toEqual({
      email: "kabir@inst.edu",
      password: "my-secret-password-99",
      force: false,
    });
    expect(loginBodies[1]).toEqual({
      email: "kabir@inst.edu",
      password: "my-secret-password-99",
      force: true,
    });
  });

  it("handles 409 SESSION_ALREADY_ACTIVE for Google GIS login using runtime /api/v1/auth/config and retains credential for force=true takeover", async () => {
    const googleBodies: Array<Record<string, unknown>> = [];
    let authenticated = false;
    let gisCallback: ((response: { credential: string }) => void) | null = null;

    const initializeSpy = vi.fn(
      (opts: {
        client_id: string;
        callback: (r: { credential: string }) => void;
      }) => {
        gisCallback = opts.callback;
      },
    );

    vi.spyOn(document, "cookie", "get").mockReturnValue(
      "g_csrf_token=gis-csrf-token-77",
    );
    Object.defineProperty(window, "google", {
      configurable: true,
      value: {
        accounts: {
          id: {
            initialize: initializeSpy,
            prompt: vi.fn(() => {
              gisCallback?.({ credential: "gis-jwt-credential-abc" });
            }),
            renderButton: vi.fn(),
          },
        },
      },
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const req = input instanceof Request ? input : new Request(input);
      const url = new URL(req.url, "http://localhost");
      if (url.pathname === "/api/v1/auth/config") {
        return jsonResponse({ google_client_id: "runtime-google-client-id" });
      }
      if (url.pathname === "/api/v1/persons/me") {
        return authenticated
          ? jsonResponse(makeCurrentPerson())
          : jsonResponse(
              { code: "UNAUTHORIZED", message: "Auth required" },
              401,
            );
      }
      if (url.pathname === "/api/v1/auth/google") {
        const body = JSON.parse(await req.clone().text()) as Record<
          string,
          unknown
        >;
        googleBodies.push(body);
        if (!body.force) {
          return jsonResponse(
            {
              code: "SESSION_ALREADY_ACTIVE",
              message: "Active session exists",
            },
            409,
          );
        }
        authenticated = true;
        return jsonResponse(makeCurrentPerson());
      }
      return jsonResponse({}, 404);
    });

    renderLogin();
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Continue with Google" }),
      ).toBeInTheDocument();
    });

    await waitFor(() => {
      fireEvent.click(
        screen.getByRole("button", { name: "Continue with Google" }),
      );
      expect(initializeSpy).toHaveBeenCalledWith(
        expect.objectContaining({ client_id: "runtime-google-client-id" }),
      );
    });

    await waitFor(() => {
      expect(
        screen.getByText(
          "You're signed in on another browser or device. Signing in here will sign out that session.",
        ),
      ).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("button", { name: "End other session & sign in" }),
    );

    await waitFor(() => {
      expect(screen.getByText("Dashboard Home")).toBeInTheDocument();
    });

    expect(googleBodies).toHaveLength(2);
    expect(googleBodies[0]).toEqual({
      credential: "gis-jwt-credential-abc",
      g_csrf_token: "gis-csrf-token-77",
      force: false,
    });
    expect(googleBodies[1]).toEqual({
      credential: "gis-jwt-credential-abc",
      g_csrf_token: "gis-csrf-token-77",
      force: true,
    });
  });

  it("does not call gis.initialize and shows info banner when VITE_GOOGLE_CLIENT_ID is empty", async () => {
    vi.stubEnv("VITE_GOOGLE_CLIENT_ID", "");
    const initializeSpy = vi.fn();
    const promptSpy = vi.fn();

    Object.defineProperty(window, "google", {
      configurable: true,
      value: {
        accounts: {
          id: {
            initialize: initializeSpy,
            prompt: promptSpy,
          },
        },
      },
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async () =>
      jsonResponse(
        { code: "UNAUTHORIZED", message: "Authentication required" },
        401,
      ),
    );

    renderLogin();
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Continue with Google" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("button", { name: "Continue with Google" }),
    );

    expect(initializeSpy).not.toHaveBeenCalled();
    expect(promptSpy).not.toHaveBeenCalled();
    expect(
      screen.getByText(
        "Google sign-in is not configured in this build. Use your email and password below.",
      ),
    ).toBeInTheDocument();
  });
});
