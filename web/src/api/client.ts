import createClient from "openapi-fetch";
import type { paths } from "./schema";

const baseUrl =
  typeof window !== "undefined" && window.location.origin !== "null"
    ? window.location.origin
    : "http://localhost";

export const apiClient = createClient<paths>({
  baseUrl,
  credentials: "same-origin",
  fetch: (request: Request) => globalThis.fetch(request),
});
