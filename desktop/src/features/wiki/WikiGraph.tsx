import { Button } from "@mui/material";
import { useEffect, useMemo, useState, type JSX, type KeyboardEvent } from "react";
import type { WikiGraphNode, WikiGraphResult, WikiScopeKind } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { layout, type Point } from "./graphLayout";
import { loadGraph, wikiLinkOpened } from "./wikiSlice";
import styles from "./WikiGraph.module.css";

const VIEW_WIDTH = 800;
const VIEW_HEIGHT = 600;
const NODE_RADIUS = 8;
/** The touch target around a node: 40px across, as the phone tap-target rule asks. */
const HIT_RADIUS = 20;
const LABEL_GAP = 4;
/** Clear space inside the drawing: a node's touch target plus room for its label. */
const NODE_PADDING = HIT_RADIUS + 80;
const LAYOUT = { width: VIEW_WIDTH, height: VIEW_HEIGHT, iterations: 300, seed: 1, padding: NODE_PADDING };
const ZOOM_FACTOR = 1.25;
/** The drawing never shrinks below its natural size; a phone scrolls it instead. */
const MIN_ZOOM = 1;
const MAX_ZOOM = 4;
const DEPTHS: readonly number[] = [1, 2, 3];

const kindClass: Readonly<Record<WikiScopeKind, string>> = {
  repo: styles.repo ?? "",
  project: styles.project ?? "",
  local: styles.local ?? "",
  global: styles.global ?? "",
};

const scopeKindOf = (scope: string): WikiScopeKind => {
  if (scope.startsWith("repo:")) {
    return "repo";
  }
  if (scope.startsWith("project:")) {
    return "project";
  }
  if (scope === "global") {
    return "global";
  }
  return "local";
};

interface PlacedNode {
  readonly node: WikiGraphNode;
  readonly point: Point;
}

interface PlacedEdge {
  readonly key: string;
  readonly from: Point;
  readonly to: Point;
}

interface PlacedGraph {
  readonly nodes: readonly PlacedNode[];
  readonly edges: readonly PlacedEdge[];
}

const placeGraph = (result: WikiGraphResult | null): PlacedGraph => {
  const nodes = result?.nodes ?? [];
  const edges = result?.edges ?? [];
  const points = layout(nodes, edges, LAYOUT);
  const pointOf = new Map(nodes.map((node, index) => [node.id, points[index]] as const));
  const placedEdges = edges.flatMap((edge, index) => {
    const from = pointOf.get(edge.from);
    const to = pointOf.get(edge.to);
    if (from === undefined || to === undefined) {
      return [];
    }
    return [{ key: `${edge.from}-${edge.to}-${index}`, from, to }];
  });
  return {
    nodes: nodes.flatMap((node) => {
      const point = pointOf.get(node.id);
      return point === undefined ? [] : [{ node, point }];
    }),
    edges: placedEdges,
  };
};

/** The page graph (around one page, depth 1-3) or the whole-wiki graph, drawn as SVG. */
export const WikiGraph = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const root = useAppSelector((s) => s.wiki.graphRoot);
  const view = useAppSelector((s) => s.wiki.graph);
  const error = useAppSelector((s) => s.wiki.error);
  const [depth, setDepth] = useState(1);
  const [zoom, setZoom] = useState(1);
  const requestedDepth = root === null ? null : depth;
  useEffect(() => {
    void dispatch(loadGraph({ root, depth: requestedDepth }));
  }, [dispatch, root, requestedDepth]);
  const current = view !== null && view.root === root && view.depth === requestedDepth ? view.result : null;
  const placed = useMemo(() => placeGraph(current), [current]);
  if (current === null) {
    return error === null ? <div className={styles.empty}>Loading...</div> : <div className={styles.empty} role="alert">{error.message}</div>;
  }
  const openNode = (node: WikiGraphNode): void => {
    if (!node.missing) {
      dispatch(wikiLinkOpened({ id: node.id }));
    }
  };
  return (
    <section className={styles.root} aria-label="Graph">
      <h2 className={styles.heading}>{root === null ? "Whole-wiki graph" : "Page graph"}</h2>
      <div className={styles.controls}>
        {root !== null && (
          <label className={styles.depth}>
            <span>Depth</span>
            <select aria-label="Depth" className={styles.select} value={depth} onChange={(event) => setDepth(Number(event.target.value))}>
              {DEPTHS.map((option) => (
                <option key={option} value={option}>
                  {option}
                </option>
              ))}
            </select>
          </label>
        )}
        <Button size="small" className={styles.action} onClick={() => setZoom((value) => Math.min(MAX_ZOOM, value * ZOOM_FACTOR))}>
          Zoom in
        </Button>
        <Button size="small" className={styles.action} onClick={() => setZoom((value) => Math.max(MIN_ZOOM, value / ZOOM_FACTOR))}>
          Zoom out
        </Button>
        <Button size="small" className={styles.action} onClick={() => setZoom(1)}>
          Reset zoom
        </Button>
      </div>
      {current.truncated && <p className={styles.note}>{`Showing the ${current.nodes.length} most linked pages`}</p>}
      {placed.nodes.length === 0 && <p className={styles.empty}>No pages to graph.</p>}
      <div className={styles.viewport}>
        <svg className={styles.svg} viewBox={`0 0 ${VIEW_WIDTH} ${VIEW_HEIGHT}`} width={VIEW_WIDTH * zoom} height={VIEW_HEIGHT * zoom}>
          {placed.edges.map((edge) => (
            <line key={edge.key} x1={edge.from.x} y1={edge.from.y} x2={edge.to.x} y2={edge.to.y} className={styles.edge} />
          ))}
          {placed.nodes.map(({ node, point }) => {
            const kind = scopeKindOf(node.scope);
            const labelOnLeft = point.x > VIEW_WIDTH / 2;
            return (
              <g
                key={node.id}
                data-kind={kind}
                className={kindClass[kind]}
                role={node.missing ? undefined : "button"}
                tabIndex={node.missing ? undefined : 0}
                aria-label={node.missing ? undefined : node.title}
                onClick={() => openNode(node)}
                onKeyDown={(event: KeyboardEvent<SVGGElement>) => {
                  if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault();
                    openNode(node);
                  }
                }}
              >
                <circle cx={point.x} cy={point.y} r={HIT_RADIUS} className={styles.hit} />
                <circle cx={point.x} cy={point.y} r={NODE_RADIUS} className={node.missing ? styles.missing : styles.dot} />
                <text
                  x={labelOnLeft ? point.x - NODE_RADIUS - LABEL_GAP : point.x + NODE_RADIUS + LABEL_GAP}
                  y={point.y + 4}
                  textAnchor={labelOnLeft ? "end" : "start"}
                  className={styles.label}
                >
                  {node.title}
                </text>
              </g>
            );
          })}
        </svg>
      </div>
    </section>
  );
};
