import { sha256 } from "@noble/hashes/sha2.js";
import { bytesToHex } from "@noble/hashes/utils.js";

export interface HashWorkerRequest {
  type: "hash";
  requestId: string;
  file: File;
}

export type HashWorkerResponse =
  | {
      type: "progress";
      requestId: string;
      loadedBytes: number;
      totalBytes: number;
    }
  | {
      type: "result";
      requestId: string;
      sha256Hex: string;
    }
  | {
      type: "error";
      requestId: string;
      message: string;
    };

const PROGRESS_THROTTLE_MS = 100;

function emitWorkerMessage(message: HashWorkerResponse): void {
  Reflect.apply(self.postMessage, self, [message]);
}

async function hashFileStreaming(
  requestId: string,
  file: File,
): Promise<string> {
  const hasher = sha256.create();
  const totalBytes = file.size;

  if (typeof file.stream === "function") {
    const reader = file.stream().getReader();
    let loadedBytes = 0;
    let lastProgressAt = 0;

    while (true) {
      const { done, value } = await reader.read();
      if (done) {
        break;
      }
      if (value && value.byteLength > 0) {
        hasher.update(value);
        loadedBytes += value.byteLength;
        const now = Date.now();
        if (now - lastProgressAt >= PROGRESS_THROTTLE_MS) {
          lastProgressAt = now;
          emitWorkerMessage({
            type: "progress",
            requestId,
            loadedBytes,
            totalBytes,
          });
        }
      }
    }
  } else {
    const buffer = await file.arrayBuffer();
    hasher.update(new Uint8Array(buffer));
  }

  emitWorkerMessage({
    type: "progress",
    requestId,
    loadedBytes: totalBytes,
    totalBytes,
  });

  return bytesToHex(hasher.digest());
}

self.addEventListener("message", (event: MessageEvent<HashWorkerRequest>) => {
  const payload = event.data;
  if (payload?.type !== "hash") {
    return;
  }

  void hashFileStreaming(payload.requestId, payload.file)
    .then((sha256Hex) => {
      emitWorkerMessage({
        type: "result",
        requestId: payload.requestId,
        sha256Hex,
      });
    })
    .catch((err: unknown) => {
      emitWorkerMessage({
        type: "error",
        requestId: payload.requestId,
        message:
          err instanceof Error
            ? err.message
            : "Unable to compute SHA-256 digest.",
      });
    });
});
