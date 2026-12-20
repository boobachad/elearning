import { HttpResponse, http } from "msw";
import {
  AUTH_CONFIG,
  EMPTY_PEOPLE_RESPONSE,
  EMPTY_SESSIONS_RESPONSE,
  makeAdmin,
  SAMPLE_AUDIT_LOGS,
  WORKSPACE_SUMMARY,
} from "./fixtures";

export const handlers = [
  http.get("*/api/v1/persons/me", () => HttpResponse.json(makeAdmin())),
  http.get("*/api/v1/auth/config", () => HttpResponse.json(AUTH_CONFIG)),
  http.post(
    "*/api/v1/auth/logout",
    () => new HttpResponse(null, { status: 204 }),
  ),
  http.get("*/api/v1/workspace-summary", () =>
    HttpResponse.json(WORKSPACE_SUMMARY),
  ),
  http.get("*/api/v1/sessions", () =>
    HttpResponse.json(EMPTY_SESSIONS_RESPONSE),
  ),
  http.get("*/api/v1/persons", () => HttpResponse.json(EMPTY_PEOPLE_RESPONSE)),
  http.get("*/api/v1/audit-logs", () => HttpResponse.json(SAMPLE_AUDIT_LOGS)),
];
