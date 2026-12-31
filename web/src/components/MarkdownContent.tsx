import { Check, Copy } from "lucide-react";
import { type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import ReactMarkdown, { type Components, type Options } from "react-markdown";
import rehypeSanitize, { defaultSchema } from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import { useCopyToClipboard } from "@/hooks/useCopyToClipboard";

type PluggableList = NonNullable<Options["rehypePlugins"]>;
type RemarkPlugin = NonNullable<Options["remarkPlugins"]>[number];
type RehypePlugin = PluggableList[number];

interface MathPlugins {
  remarkMath: RemarkPlugin;
  rehypeKatex: RehypePlugin;
}

let cachedMathPlugins: MathPlugins | null = null;
let mathPluginsPromise: Promise<MathPlugins> | null = null;

let cachedHighlightPlugin: RehypePlugin | null = null;
let highlightPluginPromise: Promise<RehypePlugin> | null = null;

function loadMathPlugins(): Promise<MathPlugins> {
  if (cachedMathPlugins) {
    return Promise.resolve(cachedMathPlugins);
  }
  if (!mathPluginsPromise) {
    mathPluginsPromise = Promise.all([
      import("remark-math"),
      import("rehype-katex"),
      import("katex/dist/katex.min.css"),
    ]).then(([remarkMathMod, rehypeKatexMod]) => {
      cachedMathPlugins = {
        remarkMath: remarkMathMod.default as RemarkPlugin,
        rehypeKatex: [
          rehypeKatexMod.default,
          { trust: false, strict: false },
        ] as RehypePlugin,
      };
      return cachedMathPlugins;
    });
  }
  return mathPluginsPromise;
}

function loadHighlightPlugin(): Promise<RehypePlugin> {
  if (cachedHighlightPlugin) {
    return Promise.resolve(cachedHighlightPlugin);
  }
  if (!highlightPluginPromise) {
    highlightPluginPromise = import("rehype-highlight").then((mod) => {
      cachedHighlightPlugin = mod.default as RehypePlugin;
      return cachedHighlightPlugin;
    });
  }
  return highlightPluginPromise;
}

const MATH_DELIMITER_RE = /(?:^|[^\\])\$/;
const FENCED_CODE_RE = /(?:^|\n)\s*(?:```|~~~)/;

const SAFE_URL_PROTOCOLS = new Set(["http:", "https:", "mailto:"]);

function sanitizeHref(href: string | undefined): string | undefined {
  if (!href) {
    return undefined;
  }
  if (
    href.startsWith("#") ||
    (href.startsWith("/") && !href.startsWith("//"))
  ) {
    return href;
  }
  try {
    const parsed = new URL(href);
    return SAFE_URL_PROTOCOLS.has(parsed.protocol) ? href : undefined;
  } catch {
    return undefined;
  }
}

function isSameOriginRelativeImage(src: string | undefined): boolean {
  return Boolean(src?.startsWith("/") && !src.startsWith("//"));
}

const MATHML_TAGS = [
  "math",
  "semantics",
  "mrow",
  "mi",
  "mo",
  "mn",
  "ms",
  "mtext",
  "mspace",
  "mfrac",
  "msqrt",
  "mroot",
  "msub",
  "msup",
  "msubsup",
  "munder",
  "mover",
  "munderover",
  "mtable",
  "mtr",
  "mtd",
  "annotation",
  "mstyle",
  "mpadded",
  "menclose",
  "mfenced",
  "merror",
];

const SANITIZE_SCHEMA: Parameters<typeof rehypeSanitize>[0] = {
  ...defaultSchema,
  tagNames: [...(defaultSchema.tagNames ?? []), ...MATHML_TAGS],
  protocols: {
    ...defaultSchema.protocols,
    href: ["http", "https", "mailto"],
    src: ["http", "https"],
  },
  attributes: {
    ...defaultSchema.attributes,
    code: [
      ...(defaultSchema.attributes?.code ?? []),
      ["className", /^language-[a-z0-9-]+$/, /^hljs(-[a-z0-9-]+)?$/],
    ],
    span: [
      ...(defaultSchema.attributes?.span ?? []),
      ["className", /^hljs(-[a-z0-9-]+)?$/, /^katex(-[a-z0-9-]+)?$/],
      "ariaHidden",
    ],
    div: [
      ...(defaultSchema.attributes?.div ?? []),
      ["className", /^katex(-[a-z0-9-]+)?$/],
    ],
    ul: [
      ...(defaultSchema.attributes?.ul ?? []),
      ["className", /^contains-task-list$/],
    ],
    math: ["xmlns", "display"],
    annotation: ["encoding"],
  },
};

function CodeBlockPre({ children }: { children?: ReactNode }) {
  const preRef = useRef<HTMLPreElement | null>(null);
  const { lastCopiedId, copy } = useCopyToClipboard();
  const copied = lastCopiedId === "code-block";

  return (
    <div className="group/code relative my-3">
      <pre
        ref={preRef}
        className="mono-id overflow-x-auto rounded-sm border border-border-hairline bg-canvas-well p-3 pr-16 text-sm text-ink-strong"
      >
        {children}
      </pre>
      <button
        type="button"
        aria-label={copied ? "Code copied" : "Copy code block"}
        onClick={() => {
          const text = preRef.current?.textContent ?? "";
          if (text) {
            void copy(text, "code-block");
          }
        }}
        className="btn-tactile pointer-coarse:min-h-11 pointer-coarse:min-w-11 absolute top-2 right-2 inline-flex h-7 items-center gap-1 rounded-sm border border-border-control bg-surface px-2 text-xs font-medium text-ink-muted shadow-control transition-colors hover:bg-surface-muted hover:text-ink-strong focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        {copied ? (
          <>
            <Check className="h-3.5 w-3.5" aria-hidden="true" />
            <span>Copied</span>
          </>
        ) : (
          <>
            <Copy className="h-3.5 w-3.5" aria-hidden="true" />
            <span>Copy</span>
          </>
        )}
      </button>
    </div>
  );
}

const MARKDOWN_COMPONENTS: Components = {
  h1: ({ children }) => (
    <h2 className="mt-4 mb-2 font-display text-xl font-medium text-ink-strong">
      {children}
    </h2>
  ),
  h2: ({ children }) => (
    <h3 className="mt-4 mb-2 font-sans text-lg font-semibold text-ink-strong">
      {children}
    </h3>
  ),
  h3: ({ children }) => (
    <h4 className="mt-3 mb-1.5 text-base font-semibold text-ink-strong">
      {children}
    </h4>
  ),
  h4: ({ children }) => (
    <h5 className="mt-3 mb-1 text-sm font-semibold text-ink-strong">
      {children}
    </h5>
  ),
  p: ({ children }) => (
    <p className="my-2 text-base text-pretty text-ink-body">{children}</p>
  ),
  ul: ({ className, children }) => {
    const isTaskList = Boolean(className?.includes("contains-task-list"));
    return (
      <ul
        className={
          isTaskList
            ? "my-2 list-none space-y-1 pl-0 text-base text-ink-body"
            : "my-2 list-disc space-y-1 pl-6 text-base text-ink-body"
        }
      >
        {children}
      </ul>
    );
  },
  ol: ({ children }) => (
    <ol className="my-2 list-decimal space-y-1 pl-6 text-base text-ink-body">
      {children}
    </ol>
  ),
  li: ({ children }) => <li className="text-pretty">{children}</li>,
  a: ({ href, children }) => {
    const safeHref = sanitizeHref(href);
    return (
      <a
        href={safeHref}
        target={safeHref ? "_blank" : undefined}
        rel={safeHref ? "noopener noreferrer" : undefined}
        className="wrap-anywhere font-medium text-primary underline hover:text-primary-hover"
      >
        {children}
      </a>
    );
  },
  img: ({ src, alt }) => {
    if (!isSameOriginRelativeImage(src)) {
      return null;
    }
    return (
      <img src={src} alt={alt ?? ""} className="my-3 max-w-full rounded-sm" />
    );
  },
  blockquote: ({ children }) => (
    <blockquote className="my-3 border-l-4 border-border-hairline pl-4 italic text-ink-muted">
      {children}
    </blockquote>
  ),
  code: ({ className, children }) => {
    const isBlock = Boolean(
      className?.includes("language-") || className?.includes("hljs"),
    );
    if (isBlock) {
      return (
        <code
          className={`${className ?? ""} mono-id text-sm text-ink-strong`.trim()}
        >
          {children}
        </code>
      );
    }
    return (
      <code className="mono-id wrap-anywhere rounded-xs bg-surface-muted px-1.5 py-0.5 text-sm text-ink-strong">
        {children}
      </code>
    );
  },
  pre: ({ children }) => <CodeBlockPre>{children}</CodeBlockPre>,
  table: ({ children }) => (
    <div className="my-3 overflow-x-auto">
      <table className="w-full border-separate border-spacing-0 rounded-sm border border-border-hairline text-sm">
        {children}
      </table>
    </div>
  ),
  th: ({ children }) => (
    <th className="border border-border-hairline bg-surface-muted px-3 py-2 text-left font-semibold text-ink-strong">
      {children}
    </th>
  ),
  td: ({ children }) => (
    <td className="border border-border-hairline px-3 py-2 text-ink-body">
      {children}
    </td>
  ),
  hr: () => <hr className="my-4 border-border-hairline" />,
  input: ({ type, checked }) => {
    if (type === "checkbox") {
      const isChecked = Boolean(checked);
      return (
        <input
          type="checkbox"
          checked={isChecked}
          aria-label={isChecked ? "Completed task" : "Incomplete task"}
          readOnly
          disabled
          className="mr-2 align-middle accent-primary"
        />
      );
    }
    return null;
  },
};

/**
 * Shared GFM Markdown renderer with sanitized HTML, lazily-loaded KaTeX math (`$...$` / `$$...$$`),
 * and lazily-loaded syntax-highlighted code blocks.
 */
export default function MarkdownContent({
  content,
  styled = true,
}: {
  content: string;
  styled?: boolean;
}) {
  const needsMath = MATH_DELIMITER_RE.test(content);
  const needsHighlight = FENCED_CODE_RE.test(content);

  const [mathPlugins, setMathPlugins] = useState<MathPlugins | null>(
    cachedMathPlugins,
  );
  const [highlightPlugin, setHighlightPlugin] = useState<RehypePlugin | null>(
    () => cachedHighlightPlugin,
  );

  useEffect(() => {
    if (!needsMath || mathPlugins) return;
    let active = true;
    void loadMathPlugins()
      .then((loaded) => {
        if (active) setMathPlugins(loaded);
      })
      .catch(() => {
        // Fallback gracefully to unformatted math source if chunk fails to load.
      });
    return () => {
      active = false;
    };
  }, [mathPlugins, needsMath]);

  useEffect(() => {
    if (!needsHighlight || highlightPlugin) return;
    let active = true;
    void loadHighlightPlugin()
      .then((loaded) => {
        if (active) setHighlightPlugin(() => loaded);
      })
      .catch(() => {
        // Fallback gracefully to plain code block if highlight chunk fails to load.
      });
    return () => {
      active = false;
    };
  }, [highlightPlugin, needsHighlight]);

  const remarkPlugins = useMemo<NonNullable<Options["remarkPlugins"]>>(
    () =>
      needsMath && mathPlugins
        ? [remarkGfm, mathPlugins.remarkMath]
        : [remarkGfm],
    [mathPlugins, needsMath],
  );

  const rehypePlugins = useMemo<PluggableList>(() => {
    // Sanitize user HTML/Markdown FIRST so KaTeX classes/SVGs and highlight spans are preserved safely.
    const plugins: PluggableList = [[rehypeSanitize, SANITIZE_SCHEMA]];
    if (needsMath && mathPlugins) {
      plugins.push(mathPlugins.rehypeKatex);
    }
    if (needsHighlight && highlightPlugin) {
      plugins.push(highlightPlugin);
    }
    return plugins;
  }, [highlightPlugin, mathPlugins, needsHighlight, needsMath]);

  return (
    <ReactMarkdown
      remarkPlugins={remarkPlugins}
      rehypePlugins={rehypePlugins}
      components={styled ? MARKDOWN_COMPONENTS : undefined}
    >
      {content}
    </ReactMarkdown>
  );
}
