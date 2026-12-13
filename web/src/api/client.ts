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
export type UpdateAcademicHierarchyRequest =
  components["schemas"]["UpdateAcademicHierarchyRequest"];
export type TierValueMap = components["schemas"]["TierValueMap"];
export type AcademicGroup = components["schemas"]["AcademicGroup"];
export type AcademicGroupDetail = components["schemas"]["AcademicGroupDetail"];
export type AcademicGroupListResponse =
  components["schemas"]["AcademicGroupListResponse"];
export type CreateAcademicGroupRequest =
  components["schemas"]["CreateAcademicGroupRequest"];
export type BatchCreateAcademicGroupsRequest =
  components["schemas"]["BatchCreateAcademicGroupsRequest"];
export type BatchCreateAcademicGroupsResponse =
  components["schemas"]["BatchCreateAcademicGroupsResponse"];
export type TierLevelOptions = components["schemas"]["TierLevelOptions"];
export type TierOptionsResponse = components["schemas"]["TierOptionsResponse"];
export type AllocatedInstructor = components["schemas"]["AllocatedInstructor"];
export type GroupSubjectSummary = components["schemas"]["GroupSubjectSummary"];
export type BulkCloseAcademicGroupsRequest =
  components["schemas"]["BulkCloseAcademicGroupsRequest"];
export type BulkCloseAcademicGroupsResponse =
  components["schemas"]["BulkCloseAcademicGroupsResponse"];
export type BulkAssignInstructorsRequest =
  components["schemas"]["BulkAssignInstructorsRequest"];
export type BulkAssignInstructorsResponse =
  components["schemas"]["BulkAssignInstructorsResponse"];
export type RosterMember = components["schemas"]["RosterMember"];
export type AcademicGroupRosterResponse =
  components["schemas"]["AcademicGroupRosterResponse"];
export type AddRosterMemberRequest =
  components["schemas"]["AddRosterMemberRequest"];
export type CreateInitialPlacementRequest =
  components["schemas"]["CreateInitialPlacementRequest"];
export type PlacementTransitionRequest =
  components["schemas"]["PlacementTransitionRequest"];
export type PlacementCorrectionRequest =
  components["schemas"]["PlacementCorrectionRequest"];
export type PlacementConcludeRequest =
  components["schemas"]["PlacementConcludeRequest"];
export type StudentPlacement = components["schemas"]["StudentPlacement"];
export type SubBatchRef = components["schemas"]["SubBatchRef"];
export type AcademicSubBatch = components["schemas"]["AcademicSubBatch"];
export type AcademicSubBatchListResponse =
  components["schemas"]["AcademicSubBatchListResponse"];
export type CreateSubBatchRequest =
  components["schemas"]["CreateSubBatchRequest"];
export type UpdateSubBatchRequest =
  components["schemas"]["UpdateSubBatchRequest"];
export type SubBatchMembershipAssignmentItem =
  components["schemas"]["SubBatchMembershipAssignmentItem"];
export type AssignSubBatchMembershipsRequest =
  components["schemas"]["AssignSubBatchMembershipsRequest"];
export type AssignSubBatchMembershipsResponse =
  components["schemas"]["AssignSubBatchMembershipsResponse"];
export type SpecialGroup = components["schemas"]["SpecialGroup"];
export type SpecialGroupDetail = components["schemas"]["SpecialGroupDetail"];
export type SpecialGroupListResponse =
  components["schemas"]["SpecialGroupListResponse"];
export type SpecialGroupMember = components["schemas"]["SpecialGroupMember"];
export type CreateSpecialGroupRequest =
  components["schemas"]["CreateSpecialGroupRequest"];
export type UpdateSpecialGroupRequest =
  components["schemas"]["UpdateSpecialGroupRequest"];
export type AddSpecialGroupMembersRequest =
  components["schemas"]["AddSpecialGroupMembersRequest"];
export type AddSpecialGroupInstructorsRequest =
  components["schemas"]["AddSpecialGroupInstructorsRequest"];
export type SpecialGroupRosterMemberOp =
  components["schemas"]["SpecialGroupRosterMemberOp"];
export type SpecialGroupRosterMoveOp =
  components["schemas"]["SpecialGroupRosterMoveOp"];
export type SpecialGroupTargetRosterInput =
  components["schemas"]["SpecialGroupTargetRosterInput"];
export type PreviewSpecialGroupRosterOverhaulRequest =
  components["schemas"]["PreviewSpecialGroupRosterOverhaulRequest"];
export type ApplySpecialGroupRosterOverhaulRequest =
  components["schemas"]["ApplySpecialGroupRosterOverhaulRequest"];
export type SpecialGroupRosterGroupDiff =
  components["schemas"]["SpecialGroupRosterGroupDiff"];
export type SpecialGroupRosterRowError =
  components["schemas"]["SpecialGroupRosterRowError"];
export type PreviewSpecialGroupRosterOverhaulResponse =
  components["schemas"]["PreviewSpecialGroupRosterOverhaulResponse"];
export type ApplySpecialGroupRosterOverhaulResponse =
  components["schemas"]["ApplySpecialGroupRosterOverhaulResponse"];
export type Subject = components["schemas"]["Subject"];
export type SubjectListResponse = components["schemas"]["SubjectListResponse"];
export type CreateSubjectRequest =
  components["schemas"]["CreateSubjectRequest"];
export type UpdateSubjectRequest =
  components["schemas"]["UpdateSubjectRequest"];
export type MapSubjectGroupsRequest =
  components["schemas"]["MapSubjectGroupsRequest"];
export type MapSubjectGroupsResponse =
  components["schemas"]["MapSubjectGroupsResponse"];
export type SessionGroupType = components["schemas"]["SessionGroupType"];
export type SessionLifecycleState =
  components["schemas"]["SessionLifecycleState"];
export type SessionLifecycleFilter =
  components["schemas"]["SessionLifecycleFilter"];
export type FileUploadStatus = components["schemas"]["FileUploadStatus"];
export type SessionGroupSummary = components["schemas"]["SessionGroupSummary"];
export type TeachingSessionSummary =
  components["schemas"]["TeachingSessionSummary"];
export type TeachingSessionListResponse =
  components["schemas"]["TeachingSessionListResponse"];
export type SessionCalendarDaySummary =
  components["schemas"]["SessionCalendarDaySummary"];
export type SessionCalendarSummaryResponse =
  components["schemas"]["SessionCalendarSummaryResponse"];
export type SessionTextBlock = components["schemas"]["SessionTextBlock"];
export type SessionTextBlockListResponse =
  components["schemas"]["SessionTextBlockListResponse"];
export type FileObject = components["schemas"]["FileObject"];
export type MaterialSection = components["schemas"]["MaterialSection"];
export type TeachingSessionDetail =
  components["schemas"]["TeachingSessionDetail"];
export type CreateSessionRequest =
  components["schemas"]["CreateSessionRequest"];
export type UpdateSessionRequest =
  components["schemas"]["UpdateSessionRequest"];
export type UpdateSessionGroupsRequest =
  components["schemas"]["UpdateSessionGroupsRequest"];
export type CreateTextBlockRequest =
  components["schemas"]["CreateTextBlockRequest"];
export type UpdateTextBlockRequest =
  components["schemas"]["UpdateTextBlockRequest"];
export type ReorderTextBlocksRequest =
  components["schemas"]["ReorderTextBlocksRequest"];
export type CreateMaterialSectionRequest =
  components["schemas"]["CreateMaterialSectionRequest"];
export type UpdateMaterialSectionRequest =
  components["schemas"]["UpdateMaterialSectionRequest"];
export type PresignUploadRequest =
  components["schemas"]["PresignUploadRequest"];
export type PresignUploadResponse =
  components["schemas"]["PresignUploadResponse"];
export type CompleteUploadRequest =
  components["schemas"]["CompleteUploadRequest"];
export type PresignDownloadResponse =
  components["schemas"]["PresignDownloadResponse"];
export type MoveFileRequest = components["schemas"]["MoveFileRequest"];
export type CsvOperation = components["schemas"]["CsvOperation"];
export type ImportTemplateFormat =
  components["schemas"]["ImportTemplateFormat"];
export type ParseSpreadsheetResponse =
  components["schemas"]["ParseSpreadsheetResponse"];
export type ImportTemplate = components["schemas"]["ImportTemplate"];
export type ImportTemplateListResponse =
  components["schemas"]["ImportTemplateListResponse"];
export type AutoCreateGroupPreview =
  components["schemas"]["AutoCreateGroupPreview"];
export type AutoCreateSubBatchPreview =
  components["schemas"]["AutoCreateSubBatchPreview"];
export type CohortTransitionSummary =
  components["schemas"]["CohortTransitionSummary"];
export type ImportPreflightRowStatus =
  components["schemas"]["ImportPreflightRowStatus"];
export type ImportPreflightRow = components["schemas"]["ImportPreflightRow"];
export type ImportPreflightResponse =
  components["schemas"]["ImportPreflightResponse"];
export type PreflightImportRequest =
  components["schemas"]["PreflightImportRequest"];
export type ExecuteImportRequest =
  components["schemas"]["ExecuteImportRequest"];
export type ImportExecuteRowStatus =
  components["schemas"]["ImportExecuteRowStatus"];
export type ImportExecuteRow = components["schemas"]["ImportExecuteRow"];
export type ImportExecuteResponse =
  components["schemas"]["ImportExecuteResponse"];
export type AuditOutcome = components["schemas"]["AuditOutcome"];
export type AuditOutcomeFilter = components["schemas"]["AuditOutcomeFilter"];
export type AuditLogEntry = components["schemas"]["AuditLogEntry"];
export type AuditLogListResponse =
  components["schemas"]["AuditLogListResponse"];

export const NONE_TIER_VALUE = "__none__";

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
  const headers = new Headers();
  const csrfToken = readCookie("elearning_csrf");
  if (csrfToken) {
    headers.set("X-CSRF-Token", csrfToken);
  }
  const res = await globalThis.fetch(
    `${baseUrl}/api/v1/imports/spreadsheet/parse`,
    {
      method: "POST",
      body: formData,
      headers,
      credentials: "same-origin",
    },
  );
  if (!res.ok) {
    let errPayload: ErrorResponse | undefined;
    try {
      errPayload = (await res.json()) as ErrorResponse;
    } catch {
      errPayload = undefined;
    }
    throw toApiRequestError(
      res.status,
      errPayload,
      "Unable to parse .xlsx spreadsheet.",
    );
  }
  return (await res.json()) as ParseSpreadsheetResponse;
}
