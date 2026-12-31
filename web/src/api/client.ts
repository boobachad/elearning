import createClient from "openapi-fetch";
import type { components, paths } from "./schema";

export type Role = components["schemas"]["Role"];
export type AccountStatus = components["schemas"]["AccountStatus"];
export type CurrentPersonResponse =
  components["schemas"]["CurrentPersonResponse"];
export type WorkspaceSummaryResponse =
  components["schemas"]["WorkspaceSummaryResponse"];
export type PersonDashboard = components["schemas"]["PersonDashboard"];
export type PersonSummary = components["schemas"]["PersonSummary"];
export type PeopleListResponse = components["schemas"]["PeopleListResponse"];
export type ErrorResponse = components["schemas"]["ErrorResponse"];

export type GroupLifecycleState = components["schemas"]["GroupLifecycleState"];
export type GroupLifecycleFilter =
  components["schemas"]["GroupLifecycleFilter"];
export type AcademicTierRole = components["schemas"]["AcademicTierRole"];
export type AcademicHierarchyLevel =
  components["schemas"]["AcademicHierarchyLevel"];
export type AcademicHierarchyLevelInput =
  components["schemas"]["AcademicHierarchyLevelInput"];
export type AcademicHierarchyResponse =
  components["schemas"]["AcademicHierarchyResponse"];
export type TierValueMap = components["schemas"]["TierValueMap"];
export type AcademicGroup = components["schemas"]["AcademicGroup"];
export type AcademicGroupDetail = components["schemas"]["AcademicGroupDetail"];
export type TierLevelOptions = components["schemas"]["TierLevelOptions"];
export type RosterMember = components["schemas"]["RosterMember"];
export type AcademicGroupRosterResponse =
  components["schemas"]["AcademicGroupRosterResponse"];
export type PlacementCorrectionRequest =
  components["schemas"]["PlacementCorrectionRequest"];
export type AcademicSubBatch = components["schemas"]["AcademicSubBatch"];
export type SpecialGroup = components["schemas"]["SpecialGroup"];
export type SpecialGroupDetail = components["schemas"]["SpecialGroupDetail"];
export type UpdateSpecialGroupRequest =
  components["schemas"]["UpdateSpecialGroupRequest"];
export type PreviewSpecialGroupRosterOverhaulRequest =
  components["schemas"]["PreviewSpecialGroupRosterOverhaulRequest"];
export type SpecialGroupRosterRowError =
  components["schemas"]["SpecialGroupRosterRowError"];
export type PreviewSpecialGroupRosterOverhaulResponse =
  components["schemas"]["PreviewSpecialGroupRosterOverhaulResponse"];
export type Subject = components["schemas"]["Subject"];
export type SessionGroupType = components["schemas"]["SessionGroupType"];
export type SessionLifecycleState =
  components["schemas"]["SessionLifecycleState"];
export type SessionLifecycleFilter =
  components["schemas"]["SessionLifecycleFilter"];
export type SessionGroupSummary = components["schemas"]["SessionGroupSummary"];
export type TeachingSessionSummary =
  components["schemas"]["TeachingSessionSummary"];
export type TeachingSessionListResponse =
  components["schemas"]["TeachingSessionListResponse"];
export type SessionCalendarDaySummary =
  components["schemas"]["SessionCalendarDaySummary"];
export type SessionTextBlock = components["schemas"]["SessionTextBlock"];
export type FileObject = components["schemas"]["FileObject"];
export type MaterialSection = components["schemas"]["MaterialSection"];
export type TeachingSessionDetail =
  components["schemas"]["TeachingSessionDetail"];
export type CsvOperation = components["schemas"]["CsvOperation"];
export type ImportTemplateFormat =
  components["schemas"]["ImportTemplateFormat"];
export type ParseSpreadsheetResponse =
  components["schemas"]["ParseSpreadsheetResponse"];
export type ImportTemplate = components["schemas"]["ImportTemplate"];
export type ImportPreflightRowStatus =
  components["schemas"]["ImportPreflightRowStatus"];
export type ImportPreflightResponse =
  components["schemas"]["ImportPreflightResponse"];
export type ImportExecuteRowStatus =
  components["schemas"]["ImportExecuteRowStatus"];
export type ImportExecuteResponse =
  components["schemas"]["ImportExecuteResponse"];
export type AuditOutcomeFilter = components["schemas"]["AuditOutcomeFilter"];
export type AuditLogEntry = components["schemas"]["AuditLogEntry"];
export type AuditLogListResponse =
  components["schemas"]["AuditLogListResponse"];
export type SessionAcademicAudienceInput =
  components["schemas"]["SessionAcademicAudienceInput"];
export type AttendanceStatusTone =
  components["schemas"]["AttendanceStatusTone"];
export type AttendanceStatus = components["schemas"]["AttendanceStatus"];
export type SessionAttendanceStudentRow =
  components["schemas"]["SessionAttendanceStudentRow"];
export type SessionAttendanceResponse =
  components["schemas"]["SessionAttendanceResponse"];
export type SessionAttendanceMarkInput =
  components["schemas"]["SessionAttendanceMarkInput"];
export type SaveSessionAttendanceRequest =
  components["schemas"]["SaveSessionAttendanceRequest"];
export type StudentSessionAttendanceResponse =
  components["schemas"]["StudentSessionAttendanceResponse"];
export type AttendanceStatusCount =
  components["schemas"]["AttendanceStatusCount"];
export type StudentAttendanceSummaryResponse =
  components["schemas"]["StudentAttendanceSummaryResponse"];
export type CohortAttendanceResponse =
  components["schemas"]["CohortAttendanceResponse"];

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
  readonly details: Record<string, unknown> | null;

  constructor(
    status: number,
    code: string,
    message: string,
    details: Record<string, unknown> | null = null,
  ) {
    super(message);
    this.name = "ApiRequestError";
    this.status = status;
    this.code = code;
    this.details = details;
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
    error?.details ?? null,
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

export const SESSION_EXPIRED_EVENT = "elearn:session-expired";

const SESSION_EXPIRY_EXEMPT_PATHS = new Set<string>([
  "/api/v1/persons/me",
  "/api/v1/auth/login",
  "/api/v1/auth/google",
  "/api/v1/auth/logout",
]);

let sessionExpiredDispatched = false;

/** Resets the in-flight 401 session-expired deduplication latch after login or navigation. */
export function resetSessionExpiredLatch(): void {
  sessionExpiredDispatched = false;
}

function notifySessionExpiredIfNeeded(
  status: number,
  pathname: string,
  schemaPath?: string,
): void {
  if (status !== 401 || typeof window === "undefined") {
    return;
  }
  if (
    SESSION_EXPIRY_EXEMPT_PATHS.has(pathname) ||
    (schemaPath && SESSION_EXPIRY_EXEMPT_PATHS.has(schemaPath))
  ) {
    return;
  }
  if (sessionExpiredDispatched) {
    return;
  }
  sessionExpiredDispatched = true;
  window.dispatchEvent(new CustomEvent(SESSION_EXPIRED_EVENT));
}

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
  onResponse({ request, response, schemaPath }) {
    const pathname = new URL(request.url, baseUrl).pathname;
    notifySessionExpiredIfNeeded(response.status, pathname, schemaPath);
    return response;
  },
});

/** Uploads an .xlsx workbook via multipart/form-data to normalize into CSV text. */
export async function parseSpreadsheetImport(
  file: File,
  sheetName?: string,
): Promise<ParseSpreadsheetResponse> {
  const formData = new FormData();
  formData.append("file", file);
  if (sheetName) {
    formData.append("sheet_name", sheetName);
  }
  const res = await apiClient.POST("/api/v1/imports/spreadsheet/parse", {
    body: {
      file: "",
      ...(sheetName !== undefined ? { sheet_name: sheetName } : {}),
    },
    bodySerializer: () => formData,
  });
  if (res.error || !res.data) {
    throw toApiRequestError(
      res.response.status,
      res.error,
      "Unable to parse .xlsx spreadsheet.",
    );
  }
  return res.data;
}
