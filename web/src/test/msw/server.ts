import { getResponse, type RequestHandler } from "msw";
import { setupServer } from "msw/node";
import { handlers } from "./handlers";

const isBunRuntime = "Bun" in globalThis;

function createServer(initialHandlers: RequestHandler[]) {
  if (!isBunRuntime) {
    return setupServer(...initialHandlers);
  }

  // Bun 1.x lacks Node's private tls.TLSSocket.prototype._wrapHandle used by
  // @mswjs/interceptors 3.x SocketInterceptor. Route fetch() through MSW's own
  // getResponse() matcher while preserving the exact setupServer() API surface.
  const baseServer = setupServer(...initialHandlers);
  let onUnhandledRequest: "error" | "warn" | "bypass" = "warn";
  let originalFetch: typeof globalThis.fetch | null = null;
  let activeHandlers: RequestHandler[] = [...initialHandlers];

  const wrappedFetch = async (
    input: RequestInfo | URL,
    init?: RequestInit,
  ): Promise<Response> => {
    const request = input instanceof Request ? input : new Request(input, init);
    const response = await getResponse(activeHandlers, request);
    if (response) {
      return response;
    }
    if (onUnhandledRequest === "error") {
      throw new Error(
        `[MSW] Cannot bypass a request when using the "error" strategy for the "onUnhandledRequest" option.\n  ${request.method} ${request.url}`,
      );
    }
    if (onUnhandledRequest === "warn") {
      console.warn(
        `[MSW] Warning: intercepted a request without a matching request handler:\n  ${request.method} ${request.url}`,
      );
    }
    if (!originalFetch) {
      throw new Error("[MSW] Original fetch is unavailable.");
    }
    return originalFetch(request);
  };

  return {
    ...baseServer,
    listen(options?: { onUnhandledRequest?: "error" | "warn" | "bypass" }) {
      onUnhandledRequest = options?.onUnhandledRequest ?? "warn";
      if (!originalFetch) {
        originalFetch = globalThis.fetch.bind(globalThis);
        globalThis.fetch = wrappedFetch as typeof globalThis.fetch;
      }
    },
    use(...nextHandlers: RequestHandler[]) {
      activeHandlers = [...nextHandlers, ...activeHandlers];
    },
    resetHandlers(...nextHandlers: RequestHandler[]) {
      activeHandlers =
        nextHandlers.length > 0 ? [...nextHandlers] : [...initialHandlers];
    },
    listHandlers() {
      return [...activeHandlers];
    },
    close() {
      if (originalFetch) {
        globalThis.fetch = originalFetch;
        originalFetch = null;
      }
      activeHandlers = [...initialHandlers];
    },
  };
}

export const server = createServer(handlers);
