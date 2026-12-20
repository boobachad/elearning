/// <reference types="vite/client" />

declare global {
  const __PDFJS_VERSION__: string;
}

declare module "react" {
  interface DialogHTMLAttributes<T> extends HTMLAttributes<T> {
    closedby?: "any" | "closerequest" | "none";
  }
}

export {};
