import { apiClient, toApiRequestError } from "@/api/client";

/** Triggers a browser download for a Blob and cleans up its object URL. */
export function triggerBlobDownload(filename: string, blob: Blob): void {
  if (typeof URL.createObjectURL !== "function") {
    return;
  }
  const objectUrl = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = objectUrl;
  link.download = filename;
  link.style.display = "none";
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  if (typeof URL.revokeObjectURL === "function") {
    globalThis.setTimeout(() => {
      URL.revokeObjectURL(objectUrl);
    }, 1000);
  }
}

/** Extracts a quoted or unquoted filename from a Content-Disposition header value. */
export function parseDownloadFilename(
  headerValue: string | null,
  fallback: string,
): string {
  if (!headerValue) {
    return fallback;
  }
  const match = /filename="?([^";]+)"?/i.exec(headerValue);
  return match?.[1] ? match[1] : fallback;
}

/** Fetches a presigned download URL for a material file and opens it in a new tab. */
export async function downloadMaterialFile(
  fileId: string,
  filename: string,
): Promise<void> {
  const res = await apiClient.GET("/api/v1/files/{id}/download", {
    params: { path: { id: fileId } },
  });
  if (res.error || !res.data) {
    throw toApiRequestError(
      res.response.status,
      res.error,
      `Unable to download ${filename}.`,
    );
  }
  window.open(res.data.download_url, "_blank", "noopener,noreferrer");
}
