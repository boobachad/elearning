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

/** Extracts an RFC 5987 (filename*=) or quoted/unquoted filename from Content-Disposition. */
export function parseDownloadFilename(
  headerValue: string | null,
  fallback: string,
): string {
  if (!headerValue) {
    return fallback;
  }
  const extMatch = /filename\*=UTF-8''([^;\s]+)/i.exec(headerValue);
  if (extMatch?.[1]) {
    try {
      return decodeURIComponent(extMatch[1]);
    } catch {
      // Fall through to standard filename= parsing
    }
  }
  const match = /filename="?([^";]+)"?/i.exec(headerValue);
  return match?.[1] ? match[1] : fallback;
}

/** Fetches a presigned download URL for a material file and triggers a popup-safe download. */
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
  const link = document.createElement("a");
  link.href = res.data.download_url;
  link.download = filename;
  link.rel = "noopener noreferrer";
  link.style.display = "none";
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
}
