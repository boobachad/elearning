import { ChevronLeft, ChevronRight, ZoomIn, ZoomOut } from "lucide-react";
import type { PDFDocumentProxy, RenderTask } from "pdfjs-dist";
import * as pdfjs from "pdfjs-dist";
import { useEffect, useRef, useState } from "react";
import { AlertBanner } from "@/components/AlertBanner";

if (typeof __PDFJS_VERSION__ === "undefined" || !__PDFJS_VERSION__) {
  throw new Error("Missing build-time __PDFJS_VERSION__ define");
}
const PDFJS_VERSION = __PDFJS_VERSION__;
const PDFJS_ASSET_BASE = `/pdfjs/${PDFJS_VERSION}`;

pdfjs.GlobalWorkerOptions.workerSrc = `${PDFJS_ASSET_BASE}/pdf.worker.min.mjs`;

interface PdfCanvasPreviewProps {
  bytes: Uint8Array;
  filename: string;
}

/**
 * Lazy-loaded pdfjs-dist canvas preview with zoom controls, pagination, DPR clamping,
 * and v6-safe cleanup (`loadedDoc.cleanup()` + `loadingTask.destroy()`).
 */
function PdfCanvasPreview({ bytes, filename }: PdfCanvasPreviewProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const renderTaskRef = useRef<RenderTask | null>(null);
  const [pdfDoc, setPdfDoc] = useState<PDFDocumentProxy | null>(null);
  const [numPages, setNumPages] = useState(0);
  const [pageNumber, setPageNumber] = useState(1);
  const [zoomScale, setZoomScale] = useState<number | "fit">("fit");
  const [containerWidth, setContainerWidth] = useState(0);
  const [loadingDoc, setLoadingDoc] = useState(true);
  const [renderingPage, setRenderingPage] = useState(false);
  const [renderError, setRenderError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    let loadedDoc: PDFDocumentProxy | null = null;

    const loadingTask = pdfjs.getDocument({
      data: bytes.slice(),
      cMapUrl: `${PDFJS_ASSET_BASE}/cmaps/`,
      cMapPacked: true,
      standardFontDataUrl: `${PDFJS_ASSET_BASE}/standard_fonts/`,
      wasmUrl: `${PDFJS_ASSET_BASE}/wasm/`,
      iccUrl: `${PDFJS_ASSET_BASE}/iccs/`,
      enableXfa: false,
    });

    void loadingTask.promise
      .then((doc) => {
        if (cancelled) {
          void doc.cleanup().catch(() => undefined);
          void loadingTask.destroy().catch(() => undefined);
          return;
        }
        loadedDoc = doc;
        setPdfDoc(doc);
        setNumPages(doc.numPages);
        setLoadingDoc(false);
      })
      .catch((err: unknown) => {
        if (cancelled) {
          return;
        }
        setLoadingDoc(false);
        setRenderError(
          err instanceof Error ? err.message : `Unable to render ${filename}.`,
        );
      });

    return () => {
      cancelled = true;
      if (renderTaskRef.current) {
        renderTaskRef.current.cancel();
        renderTaskRef.current = null;
      }
      if (loadedDoc) {
        void loadedDoc.cleanup().catch(() => undefined);
      }
      void loadingTask.destroy().catch(() => undefined);
    };
  }, [bytes, filename]);

  useEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }
    setContainerWidth(Math.floor(container.clientWidth));
    if (typeof ResizeObserver === "undefined") {
      return;
    }
    const observer = new ResizeObserver((entries) => {
      const width = Math.floor(entries[0]?.contentRect.width ?? 0);
      setContainerWidth((prev) => (prev === width ? prev : width));
    });
    observer.observe(container);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!pdfDoc || !canvas) {
      return;
    }
    let cancelled = false;
    if (renderTaskRef.current) {
      renderTaskRef.current.cancel();
      renderTaskRef.current = null;
    }
    setRenderingPage(true);

    const renderPage = async () => {
      const page = await pdfDoc.getPage(pageNumber);
      if (cancelled) {
        page.cleanup();
        return;
      }

      try {
        const baseViewport = page.getViewport({ scale: 1 });
        const effectiveWidth =
          containerWidth > 0
            ? containerWidth
            : (containerRef.current?.clientWidth ?? 0);
        const fitScale =
          effectiveWidth > 32 && baseViewport.width > 0
            ? Math.min(
                2,
                Math.max(0.5, (effectiveWidth - 24) / baseViewport.width),
              )
            : 1;
        const MAX_CANVAS_AREA = 16_777_216;
        const cssScale = zoomScale === "fit" ? fitScale : zoomScale;
        const dpr = Math.min(window.devicePixelRatio || 1, 2);
        const cssViewport = page.getViewport({ scale: cssScale });
        const baseArea = Math.max(1, baseViewport.width * baseViewport.height);
        const maxSafeScale = Math.sqrt(MAX_CANVAS_AREA / baseArea);
        const renderScale = Math.min(cssScale * dpr, maxSafeScale);
        const renderViewport = page.getViewport({ scale: renderScale });

        canvas.width = Math.max(1, Math.floor(renderViewport.width));
        canvas.height = Math.max(1, Math.floor(renderViewport.height));
        canvas.style.width = `${Math.floor(cssViewport.width)}px`;
        canvas.style.height = `${Math.floor(cssViewport.height)}px`;

        const context = canvas.getContext("2d");
        const renderTask = page.render({
          canvas,
          canvasContext: context ?? undefined,
          viewport: renderViewport,
        });
        renderTaskRef.current = renderTask;
        await renderTask.promise;
      } finally {
        page.cleanup();
      }
    };

    void renderPage()
      .catch((err: unknown) => {
        if (
          cancelled ||
          err instanceof pdfjs.RenderingCancelledException ||
          (err instanceof Error && err.name === "RenderingCancelledException")
        ) {
          return;
        }
        setRenderError(
          err instanceof Error
            ? err.message
            : `Unable to render page ${pageNumber} of ${filename}.`,
        );
      })
      .finally(() => {
        if (!cancelled) {
          setRenderingPage(false);
        }
      });

    return () => {
      cancelled = true;
      if (renderTaskRef.current) {
        renderTaskRef.current.cancel();
        renderTaskRef.current = null;
      }
      canvas.width = 0;
      canvas.height = 0;
    };
  }, [containerWidth, filename, pageNumber, pdfDoc, zoomScale]);

  if (renderError) {
    return <AlertBanner variant="error" message={renderError} />;
  }

  return (
    <div className="flex h-full flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-sm border border-border-hairline bg-surface px-3 py-2 text-xs text-ink-muted">
        <span className="tabular-nums">
          {loadingDoc ? "Loading PDF..." : `Page ${pageNumber} of ${numPages}`}
        </span>
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            aria-label="Zoom out"
            disabled={loadingDoc}
            onClick={() => {
              setZoomScale((prev) =>
                Math.max(
                  0.5,
                  Math.round(((prev === "fit" ? 1 : prev) - 0.25) * 100) / 100,
                ),
              );
            }}
            className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
          >
            <ZoomOut className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
          <button
            type="button"
            aria-label="Reset PDF zoom"
            disabled={loadingDoc}
            onClick={() => setZoomScale("fit")}
            className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2 text-xs font-medium tabular-nums text-ink-strong hover:bg-surface-muted disabled:opacity-50"
          >
            {zoomScale === "fit" ? "Fit" : `${Math.round(zoomScale * 100)}%`}
          </button>
          <button
            type="button"
            aria-label="Zoom in"
            disabled={loadingDoc}
            onClick={() => {
              setZoomScale((prev) =>
                Math.min(
                  2.5,
                  Math.round(((prev === "fit" ? 1 : prev) + 0.25) * 100) / 100,
                ),
              );
            }}
            className="inline-flex h-7 items-center rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
          >
            <ZoomIn className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
          <button
            type="button"
            aria-label="Previous page"
            disabled={loadingDoc || pageNumber <= 1}
            onClick={() => {
              setPageNumber((prev) => Math.max(1, prev - 1));
            }}
            className="inline-flex h-7 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
          >
            <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
            <span>Prev</span>
          </button>
          <button
            type="button"
            aria-label="Next page"
            disabled={loadingDoc || pageNumber >= numPages}
            onClick={() => {
              setPageNumber((prev) => Math.min(numPages, prev + 1));
            }}
            className="inline-flex h-7 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-strong hover:bg-surface-muted disabled:opacity-50"
          >
            <span>Next</span>
            <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        </div>
      </div>

      <div
        ref={containerRef}
        className="flex-1 overflow-auto rounded-sm border border-border-hairline bg-surface-muted p-3"
      >
        {renderingPage && numPages === 0 ? (
          <div className="h-64 w-full rounded-xs bg-surface animate-pulse motion-reduce:animate-none" />
        ) : null}
        <canvas
          ref={canvasRef}
          aria-label={`${filename} page ${pageNumber}`}
          className="mx-auto block border border-border-hairline bg-surface shadow-control"
        />
      </div>
    </div>
  );
}

export default PdfCanvasPreview;
