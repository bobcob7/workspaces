import { useEffect, useId, useState, type JSX } from "react";
import type { Mermaid } from "mermaid";
import { Disclosure } from "../../ui/Disclosure";
import styles from "./MermaidDiagram.module.css";

/** Diagrams over this many characters are shown as code, not drawn (C11). */
export const maxMermaidSource = 50_000;

let mermaidModule: Promise<Mermaid> | null = null;

/** The mermaid library, imported once and shared by every diagram. */
const loadMermaid = (): Promise<Mermaid> => {
  if (mermaidModule === null) {
    mermaidModule = import("mermaid").then((loaded) => loaded.default);
  }
  return mermaidModule;
};

/** An SVG as a data URI, so the diagram is an image and runs no script. */
export const svgDataUri = (svg: string): string => {
  const binary = Array.from(new TextEncoder().encode(svg), (byte) => String.fromCharCode(byte)).join("");
  return `data:image/svg+xml;base64,${btoa(binary)}`;
};

const viewBoxPattern = /viewBox="\s*[-\d.]+[\s,]+[-\d.]+[\s,]+([\d.]+)[\s,]+([\d.]+)\s*"/;

/** The width and height an SVG's viewBox gives it, or null when it has no viewBox. */
export const naturalSize = (svg: string): { readonly width: number; readonly height: number } | null => {
  const match = viewBoxPattern.exec(svg);
  if (match === null) {
    return null;
  }
  return { width: Number(match[1]), height: Number(match[2]) };
};

/** The Mermaid theme that matches the app's theme: dark when the document is dark, the default theme otherwise. */
const mermaidThemeOf = (): "dark" | "default" => (document.documentElement.dataset.theme === "dark" ? "dark" : "default");

/** The Mermaid theme, re-read whenever the app's theme changes (the root's data-theme attribute). */
const useMermaidTheme = (): "dark" | "default" => {
  const [theme, setTheme] = useState(mermaidThemeOf);
  useEffect(() => {
    const observer = new MutationObserver(() => setTheme(mermaidThemeOf()));
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    return () => observer.disconnect();
  }, []);
  return theme;
};

/** The alt text and caption: the diagram's first line, such as "flowchart LR". */
export const firstLineOf = (code: string): string => code.trim().split("\n")[0] ?? "";

type DiagramState =
  | { readonly status: "drawing" }
  | { readonly status: "drawn"; readonly src: string; readonly size: ReturnType<typeof naturalSize> }
  | { readonly status: "failed"; readonly message: string };

export interface MermaidDiagramProps {
  readonly code: string;
}

/** A Mermaid diagram drawn as an image. Failed or oversized diagrams show their source instead. */
export const MermaidDiagram = ({ code }: MermaidDiagramProps): JSX.Element => {
  const id = `mermaid-${useId().replace(/[^a-zA-Z0-9]/g, "")}`;
  const [state, setState] = useState<DiagramState>({ status: "drawing" });
  const tooLarge = code.length > maxMermaidSource;
  const theme = useMermaidTheme();
  const sourceId = `${id}-source`;
  useEffect(() => {
    if (tooLarge) {
      return;
    }
    let current = true;
    const draw = async (): Promise<void> => {
      try {
        const mermaid = await loadMermaid();
        mermaid.initialize({
          startOnLoad: false,
          securityLevel: "strict",
          theme,
          themeVariables: { background: "transparent" },
          flowchart: { htmlLabels: false },
        });
        const { svg } = await mermaid.render(id, code);
        if (current) {
          setState({ status: "drawn", src: svgDataUri(svg), size: naturalSize(svg) });
        }
      } catch (err: unknown) {
        if (current) {
          setState({ status: "failed", message: err instanceof Error ? err.message : String(err) });
        }
      }
    };
    void draw();
    return () => {
      current = false;
    };
  }, [code, id, theme, tooLarge]);
  if (tooLarge) {
    return <pre className={styles.source}>{code}</pre>;
  }
  if (state.status === "failed") {
    return (
      <div className={styles.failed}>
        <p role="alert">{`Diagram failed: ${state.message}`}</p>
        <pre className={styles.source}>{code}</pre>
      </div>
    );
  }
  if (state.status === "drawing") {
    return <p className={styles.drawing}>Drawing diagram…</p>;
  }
  const size = state.size === null ? undefined : { width: `${state.size.width}px`, height: `${state.size.height}px` };
  const label = firstLineOf(code);
  return (
    <figure className={styles.figure}>
      <div className={styles.frame}>
        <img className={styles.diagram} alt={label === "" ? "Diagram" : `Diagram: ${label}`} src={state.src} style={size} />
      </div>
      <figcaption className={styles.caption}>{label}</figcaption>
      <Disclosure id={sourceId} title="Show source">
        <pre className={styles.source}>{code}</pre>
      </Disclosure>
    </figure>
  );
};
