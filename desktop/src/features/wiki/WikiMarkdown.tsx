import { useMemo, type JSX, type MouseEvent, type ReactNode } from "react";
import type { Element } from "hast";
import ReactMarkdown, { type Components, type ExtraProps } from "react-markdown";
import remarkGfm from "remark-gfm";
import { api } from "../../api";
import { useAppDispatch } from "../../store";
import { noticeShown } from "../ui/uiSlice";
import { keepUrl } from "../artifacts/MarkdownViewer";
import { MermaidDiagram } from "./MermaidDiagram";
import { rehypeWikiLinks, wikiLinkMark } from "./rehypeWikiLinks";
import { wikiLinkOpened } from "./wikiSlice";
import type { WikiOutgoingLink } from "./wikiTypes";
import styles from "./WikiMarkdown.module.css";

const wikiUrlPrefix = "ws-wiki:";

/** Keeps the in-app links the wiki plugin made, and the web, mail and anchor links the viewer keeps. */
const keepWikiUrl = (url: string): string => (url.startsWith(wikiUrlPrefix) ? url : keepUrl(url));

interface LinkProps extends ExtraProps {
  readonly href?: string;
  readonly children?: ReactNode;
}

/** A link to a page in the wiki, or to a web, mail or anchor target that opens outside the app. */
const WikiLink = ({ href, children, node }: LinkProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const pageId = node?.properties[wikiLinkMark];
  if (typeof pageId === "string") {
    const open = (event: MouseEvent<HTMLAnchorElement>): void => {
      event.preventDefault();
      dispatch(wikiLinkOpened({ id: pageId }));
    };
    return (
      <a href={href} onClick={open}>
        {children}
      </a>
    );
  }
  if (href === undefined || href === "" || href.startsWith("#") || href.startsWith(wikiUrlPrefix)) {
    return <span>{children}</span>;
  }
  const open = (event: MouseEvent<HTMLAnchorElement>): void => {
    event.preventDefault();
    api.openExternal(href).catch(() => dispatch(noticeShown({ severity: "error", message: "Couldn't open the link" })));
  };
  return (
    <a href={href} onClick={open}>
      {children}
    </a>
  );
};

const isMermaidBlock = (node: Element | undefined): boolean =>
  node?.children.some(
    (child) => child.type === "element" && Array.isArray(child.properties.className) && child.properties.className.includes("language-mermaid"),
  ) === true;

const components: Components = {
  a: (props) => <WikiLink {...props} />,
  img: ({ alt, src }) => <span>{`[image: ${alt ?? ""}](${src ?? ""})`}</span>,
  code: ({ className, children }) => {
    if (className?.includes("language-mermaid") === true) {
      return <MermaidDiagram code={String(children).replace(/\n$/, "")} />;
    }
    return <code className={className}>{children}</code>;
  },
  pre: ({ node, children }) => (isMermaidBlock(node) ? <>{children}</> : <pre>{children}</pre>),
};

const remarkPlugins = [remarkGfm];

export interface WikiMarkdownProps {
  readonly source: string;
  /** The page's resolved links; references in the source are linked from these. */
  readonly outgoing: readonly WikiOutgoingLink[];
}

/** A wiki page's Markdown: GFM, raw HTML dropped, links to pages and diagrams drawn in place. */
export const WikiMarkdown = ({ source, outgoing }: WikiMarkdownProps): JSX.Element => {
  const rehypePlugins = useMemo(() => [() => rehypeWikiLinks(outgoing)], [outgoing]);
  return (
    <div className={styles.root}>
      <ReactMarkdown
        remarkPlugins={remarkPlugins}
        rehypePlugins={rehypePlugins}
        skipHtml
        urlTransform={keepWikiUrl}
        components={components}
      >
        {source}
      </ReactMarkdown>
    </div>
  );
};
