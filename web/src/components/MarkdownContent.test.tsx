import "@testing-library/jest-dom/vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import MarkdownContent from "./MarkdownContent";

afterEach(() => {
  cleanup();
});

describe("MarkdownContent XSS immunity", () => {
  it("strips raw <script> tags and inline onerror attributes", () => {
    const payload = [
      "Safe text",
      "<script>window.__xss = true;</script>",
      '<img src="x" onerror="window.__xss = true;" alt="bad" />',
    ].join("\n\n");

    const { container } = render(<MarkdownContent content={payload} />);

    expect(screen.getByText("Safe text")).toBeInTheDocument();
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("[onerror]")).toBeNull();
    expect(container.querySelectorAll("img")).toHaveLength(0);
    expect((window as Window & { __xss?: boolean }).__xss).toBeUndefined();
  });

  it("blocks javascript: markdown links and external images", () => {
    const payload = [
      "[click me](javascript:alert(1))",
      "![external](https://evil.example/pixel.png)",
    ].join("\n\n");

    const { container } = render(<MarkdownContent content={payload} />);
    const link = screen.getByText("click me").closest("a");

    expect(link?.getAttribute("href")).toBeNull();
    expect(container.querySelector("img")).toBeNull();
  });

  it("blocks KaTeX \\href{javascript:...} with trust: false", async () => {
    const payload = "$\\href{javascript:alert(1)}{click}$";

    const { container } = render(<MarkdownContent content={payload} />);

    await waitFor(() => {
      expect(container.querySelector(".katex")).not.toBeNull();
    });

    for (const anchor of container.querySelectorAll("a")) {
      const href = anchor.getAttribute("href") ?? "";
      expect(href.toLowerCase()).not.toContain("javascript:");
    }
    expect(container.querySelector("[onclick]")).toBeNull();
  });

  it("preserves safe math and syntax-highlighted code blocks", async () => {
    const payload = [
      "Inline math: $E = mc^2$",
      "",
      "```ts",
      "const x: number = 42;",
      "```",
    ].join("\n");

    const { container } = render(<MarkdownContent content={payload} />);

    await waitFor(() => {
      expect(container.querySelector(".katex")).not.toBeNull();
      expect(container.querySelector("pre code .hljs-keyword")).not.toBeNull();
    });
  });
});
