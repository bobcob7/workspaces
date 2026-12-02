import { useEffect, useId, useState, type JSX } from "react";
import type { Mermaid } from "mermaid";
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
  useEffect(() => {
    if (tooLarge) {
      return;
    }
    let current = true;
    const draw = async (): Promise<void> => {
      try {
        const mermaid = await loadMermaid();
        mermaid.initialize({ startOnLoad: false, securityLevel: "strict", theme: "default", flowchart: { htmlLabels: false } });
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
  }, [code, id, tooLarge]);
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
    return <p className={styles.drawing}>Drawing diagram...</p>;
  }
  const size = state.size === null ? undefined : { width: `${state.size.width}px`, height: `${state.size.height}px` };
  return (
    <div className={styles.frame}>
      <img className={styles.diagram} alt="Diagram" src={state.src} style={size} />
    </div>
  );
};
