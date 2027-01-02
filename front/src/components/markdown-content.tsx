import { createElement, memo, useMemo, type ComponentType, type ReactNode } from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";

interface MarkdownContentProps {
  content: string;
  className?: string;
  /**
   * For text that people outside Butter wrote: nothing in it loads by itself,
   * so an image shows as its description, and only web and mail links lead
   * anywhere. HTML is never rendered, here or elsewhere.
   */
  untrusted?: boolean;
}

const remarkPlugins = [remarkGfm];

// Hoisted so the ~25 component closures aren't reallocated on every render
// (matters during streaming, where this re-renders on each token).
const markdownComponents: Components = {
  h1: ({ children }) => <h1 className="text-xl font-bold mt-4 mb-2 first:mt-0">{children}</h1>,
  h2: ({ children }) => <h2 className="text-lg font-semibold mt-4 mb-2 first:mt-0">{children}</h2>,
  h3: ({ children }) => <h3 className="text-base font-semibold mt-3 mb-1 first:mt-0">{children}</h3>,
  h4: ({ children }) => <h4 className="text-sm font-semibold mt-2 mb-1 first:mt-0">{children}</h4>,
  p: ({ children }) => <p className="mb-3 last:mb-0">{children}</p>,
  ul: ({ children }) => <ul className="list-disc list-outside pl-5 mb-3 space-y-1">{children}</ul>,
  ol: ({ children }) => <ol className="list-decimal list-outside pl-5 mb-3 space-y-1">{children}</ol>,
  li: ({ children }) => <li className="leading-6">{children}</li>,
  blockquote: ({ children }) => (
    <blockquote className="border-l-4 border-muted-foreground/30 pl-4 italic text-muted-foreground mb-3">
      {children}
    </blockquote>
  ),
  code: ({ className: cls, children, ...props }) => {
    const isInline = !cls;
    if (isInline) {
      return (
        <code className="bg-muted px-1.5 py-0.5 rounded font-mono text-[0.8em]" {...props}>
          {children}
        </code>
      );
    }
    return (
      <code className="font-mono text-[0.85em]" {...props}>
        {children}
      </code>
    );
  },
  pre: ({ children }) => (
    <pre className="bg-muted rounded-md p-4 overflow-x-auto mb-3 text-[0.85em] font-mono leading-5">
      {children}
    </pre>
  ),
  a: ({ href, children }) => (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className="text-primary underline underline-offset-2 hover:opacity-80"
    >
      {children}
    </a>
  ),
  strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
  em: ({ children }) => <em className="italic">{children}</em>,
  hr: () => <hr className="border-border my-4" />,
  table: ({ children }) => (
    <div className="overflow-x-auto mb-3">
      <table className="w-full border-collapse text-sm">{children}</table>
    </div>
  ),
  thead: ({ children }) => <thead className="bg-muted">{children}</thead>,
  th: ({ children }) => (
    <th className="border border-border px-3 py-2 text-left font-semibold">{children}</th>
  ),
  td: ({ children }) => <td className="border border-border px-3 py-2">{children}</td>,
  tr: ({ children }) => <tr className="even:bg-muted/30">{children}</tr>,
};

const untrustedComponents: Components = {
  ...markdownComponents,
  img: ({ alt }) => (
    <span className="text-muted-foreground">[Image{alt ? `: ${alt}` : ""}]</span>
  ),
  a: ({ href, children }) =>
    href && /^(https?|mailto):/i.test(href) ? (
      <a
        href={href}
        target="_blank"
        rel="noopener noreferrer nofollow"
        title={href}
        className="text-primary underline underline-offset-2 hover:opacity-80 break-words"
      >
        {children}
      </a>
    ) : (
      <>{children}</>
    ),
};

export const MarkdownContent = memo(function MarkdownContent({
  content,
  className = "",
  untrusted = false,
}: MarkdownContentProps) {
  return (
    <div className={`markdown-content text-sm leading-6 ${className}`}>
      <ReactMarkdown remarkPlugins={remarkPlugins} components={untrusted ? untrustedComponents : markdownComponents}>
        {content}
      </ReactMarkdown>
    </div>
  );
});

// Elements with a style above, and those that need none. Of any other element
// only the text stays, and of these not even that.
const PLAIN_TAGS = new Set(["tbody", "s", "u", "sub", "sup"]);
const DROPPED_TAGS = new Set(["script", "style", "template", "iframe", "object", "embed", "svg", "math", "noscript", "title", "textarea", "select"]);
const NO_TEXT_IN = new Set(["table", "thead", "tbody", "tr", "ul", "ol"]);
const ALIASES = new Map([["b", "strong"], ["i", "em"], ["del", "s"], ["h5", "h4"], ["h6", "h4"]]);
// A map, because a tag can have any name: "constructor" is not one of these.
const STYLED_TAGS = new Map(Object.entries(untrustedComponents)) as Map<string, ComponentType<Record<string, unknown>>>;

function renderNodes(parent: Node): ReactNode[] {
  const container = parent.nodeName.toLowerCase();
  return Array.from(parent.childNodes, (node, key): ReactNode => {
    if (node.nodeType === Node.TEXT_NODE) {
      const text = node.textContent ?? "";
      return NO_TEXT_IN.has(container) && !text.trim() ? null : text;
    }
    if (!(node instanceof Element)) return null;
    const name = node.nodeName.toLowerCase();
    if (DROPPED_TAGS.has(name)) return null;
    if (name === "br") return <br key={key} />;
    if (name === "input") {
      return node.getAttribute("type") === "checkbox" ? (
        <input key={key} type="checkbox" disabled checked={node.hasAttribute("checked")} className="me-2 align-middle" />
      ) : null;
    }
    const tag = ALIASES.get(name) ?? name;
    const styled = STYLED_TAGS.get(tag);
    const children = renderNodes(node);
    if (tag === "li" && node.getAttribute("data-type") === "taskItem") {
      return <li key={key} className="-ms-5 flex list-none items-baseline">{children}</li>;
    }
    if (!styled) {
      return PLAIN_TAGS.has(tag) ? createElement(tag, { key }, children) : <span key={key}>{children}</span>;
    }
    // Only these attributes get through, and the components check the address.
    return createElement(
      styled,
      {
        key,
        href: node.getAttribute("href") ?? undefined,
        alt: node.getAttribute("alt") ?? undefined,
        className: tag === "code" && container === "pre" ? "block" : undefined,
      },
      ...children,
    );
  });
}

/**
 * HTML that people outside Butter wrote, under the rules of `untrusted` above.
 * It is read in a document of its own, where no script runs and nothing loads,
 * and only the elements known here are built anew from it.
 */
export const HtmlContent = memo(function HtmlContent({ content, className = "" }: { content: string; className?: string }) {
  const nodes = useMemo(() => renderNodes(new DOMParser().parseFromString(content, "text/html").body), [content]);
  return <div className={`markdown-content text-sm leading-6 ${className}`}>{nodes}</div>;
});
