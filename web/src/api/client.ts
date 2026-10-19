import createClient from "openapi-fetch";
import type { components, paths } from "./schema";

export type Role = components["schemas"]["Role"];
export type AccountStatus = components["schemas"]["AccountStatus"];
export type CurrentPersonResponse =
  components["schemas"]["CurrentPersonResponse"];
export type PersonDashboard = components["schemas"]["PersonDashboard"];
export type PersonSummary = components["schemas"]["PersonSummary"];
export type AcademicGroupSummary =
  components["schemas"]["AcademicGroupSummary"];
export type SpecialGroupSummary = components["schemas"]["SpecialGroupSummary"];
export type SessionActivityItem = components["schemas"]["SessionActivityItem"];
export type ErrorResponse = components["schemas"]["ErrorResponse"];

const MUTATING_METHODS = new Set(["POST", "PUT", "PATCH", "DELETE"]);
const CSRF_EXEMPT_PATHS = new Set([
  "/api/v1/auth/login",
  "/api/v1/auth/google",
]);

/** Reads a named cookie value from document.cookie, returning null when unavailable. */
export function readCookie(name: string): string | null {
  if (typeof document === "undefined" || !document.cookie) {
    return null;
  }
  const prefix = `${name}=`;
  for (const part of document.cookie.split(";")) {
    const trimmed = part.trim();
    if (trimmed.startsWith(prefix)) {
      const raw = trimmed.slice(prefix.length);
      try {
        return decodeURIComponent(raw);
      } catch {
        return raw;
      }
    }
  }
  return null;
}

/** Represents a structured API error response with HTTP status and domain error code. */
export class ApiRequestError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = "ApiRequestError";
    this.status = status;
    this.code = code;
  }
}

/** Normalizes an openapi-fetch error payload into a typed ApiRequestError. */
export function toApiRequestError(
  status: number,
  error: ErrorResponse | undefined,
  fallbackMessage: string,
): ApiRequestError {
  return new ApiRequestError(
    status,
    error?.code ?? "REQUEST_FAILED",
    error?.message ?? fallbackMessage,
  );
}

const baseUrl =
  typeof window !== "undefined" && window.location.origin !== "null"
    ? window.location.origin
    : "http://localhost";

export const apiClient = createClient<paths>({
  baseUrl,
  credentials: "same-origin",
  fetch: (request: Request) => globalThis.fetch(request),
});

apiClient.use({
  onRequest({ request, schemaPath }) {
    if (!MUTATING_METHODS.has(request.method.toUpperCase())) {
      return request;
    }
    const pathname = new URL(request.url, baseUrl).pathname;
    if (CSRF_EXEMPT_PATHS.has(schemaPath) || CSRF_EXEMPT_PATHS.has(pathname)) {
      return request;
    }
    const csrfToken = readCookie("elearning_csrf");
    if (csrfToken) {
      request.headers.set("X-CSRF-Token", csrfToken);
    }
    return request;
  },
});
