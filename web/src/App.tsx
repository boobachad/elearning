import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";
import { StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import { apiClient } from "./api/client";
import "./index.css";

interface ServiceStatusProps {
  queryKey?: string[];
}

function ServiceStatus({ queryKey = ["health"] }: ServiceStatusProps) {
  const { data, isPending, isError } = useQuery({
    queryKey,
    queryFn: async () => {
      const response = await apiClient.GET("/api/v1/health");
      if (response.error || !response.data) {
        throw new Error(response.error?.message ?? "Service unavailable");
      }
      return response.data;
    },
    retry: false,
  });

  if (isPending) {
    return (
      <div className="inline-flex items-center gap-2 rounded-xs border border-status-slate-border bg-status-slate-soft px-3 py-1 text-sm font-medium text-status-slate-text">
        <span>Checking service</span>
      </div>
    );
  }

  if (isError || !data) {
    return (
      <div className="inline-flex items-center gap-2 rounded-xs border border-status-red-border bg-status-red-soft px-3 py-1 text-sm font-medium text-status-red-text">
        <span>Service unavailable</span>
      </div>
    );
  }

  return (
    <div className="inline-flex items-center gap-2 rounded-xs border border-status-green-border bg-status-green-soft px-3 py-1 text-sm font-medium text-status-green-text">
      <span>Service ready</span>
      <span className="font-mono text-xs tabular-nums">
        DB: {data.database}
      </span>
    </div>
  );
}

export function App() {
  const [queryClient] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: {
            refetchOnWindowFocus: false,
          },
        },
      }),
  );

  return (
    <QueryClientProvider client={queryClient}>
      <div className="min-h-screen bg-canvas text-ink-body flex flex-col md:flex-row">
        <aside
          aria-label="Primary navigation"
          className="w-full md:w-60 shrink-0 bg-rail-navy text-surface flex flex-col border-b md:border-b-0 md:border-r border-border-hairline"
        >
          <div className="px-5 py-4 border-b border-rail-navy-hover">
            <span className="text-base font-bold tracking-tight text-surface">
              elearning
            </span>
          </div>
          <nav className="p-3">
            <a
              href="/"
              className="block rounded-xs bg-rail-navy-hover px-3 py-2 text-sm font-medium text-surface"
            >
              Home
            </a>
          </nav>
        </aside>

        <main className="flex-1 p-6 md:p-8">
          <div className="mx-auto max-w-4xl space-y-6">
            <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
              <h1 className="text-2xl font-bold tracking-tight text-ink-strong">
                Home
              </h1>
              <ServiceStatus />
            </header>

            <section className="rounded-md border border-border-hairline bg-surface p-6">
              <h2 className="text-lg font-semibold text-ink-strong">
                Platform status
              </h2>
              <p className="mt-2 text-sm text-ink-muted">
                Backend API and database readiness are monitored at{" "}
                <code className="rounded-xs bg-surface-muted px-1.5 py-0.5 font-mono text-xs text-ink-strong">
                  /api/v1/health
                </code>
                .
              </p>
            </section>
          </div>
        </main>
      </div>
    </QueryClientProvider>
  );
}

const rootElement = document.getElementById("root");
if (rootElement) {
  createRoot(rootElement).render(
    <StrictMode>
      <App />
    </StrictMode>,
  );
}

export default App;
