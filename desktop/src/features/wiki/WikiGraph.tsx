import { Button, MenuItem, TextField } from "@mui/material";
import { useEffect, useMemo, useState, type JSX, type KeyboardEvent } from "react";
import type { WikiGraphNode, WikiGraphResult, WikiScopeKind } from "../../api";
import { ErrorState } from "../../ui/ErrorState";
import { Spinner } from "../../ui/Spinner";
import { Tag } from "../../ui/Tag";
import { useAppDispatch, useAppSelector } from "../../store";
import { layout, type Point } from "./graphLayout";
import { loadGraph, wikiGraphRootChosen, wikiLinkOpened } from "./wikiSlice";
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
/** The "Graph of" option for the whole wiki. */
const WHOLE_WIKI = "whole-wiki";

const kindLabels: Readonly<Record<WikiScopeKind, string>> = {
  repo: "Repo",
  project: "Project",
  local: "Local",
  global: "Global",
};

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

/**
 * A node's shape for its scope: circle for repo, square for project, triangle for local, diamond for global.
 * Shape carries the kind as well as colour (A91).
 */
const shapeFor = (kind: WikiScopeKind, x: number, y: number, radius: number, className: string | undefined): JSX.Element => {
  switch (kind) {
    case "repo":
      return <circle cx={x} cy={y} r={radius} className={className} />;
    case "project":
      return <rect x={x - radius} y={y - radius} width={2 * radius} height={2 * radius} className={className} />;
    case "local":
      return <polygon points={`${x},${y - radius} ${x + radius},${y + radius} ${x - radius},${y + radius}`} className={className} />;
    case "global":
      return <polygon points={`${x},${y - radius} ${x + radius},${y} ${x},${y + radius} ${x - radius},${y}`} className={className} />;
  }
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

const Legend = (): JSX.Element => (
  <div className={styles.legend} aria-label="Legend">
    {(Object.keys(kindLabels) as WikiScopeKind[]).map((kind) => (
      <Tag
        key={kind}
        icon={
          <svg width="12" height="12" viewBox="0 0 12 12" focusable="false">
            {shapeFor(kind, 6, 6, 5, styles.legendShape)}
          </svg>
        }
      >
        {kindLabels[kind]}
      </Tag>
    ))}
  </div>
);

/** The page graph (around one page, depth 1-3) or the whole-wiki graph, drawn as SVG and listed as text. */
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
  const linkCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const edge of current?.edges ?? []) {
      counts.set(edge.from, (counts.get(edge.from) ?? 0) + 1);
      counts.set(edge.to, (counts.get(edge.to) ?? 0) + 1);
    }
    return counts;
  }, [current]);
  if (current === null) {
    return error === null ? (
      <div className={styles.loading}>
        <Spinner label="Loading graph" />
      </div>
    ) : (
      <div className={styles.empty}>
        <ErrorState title="Couldn't load the graph" detail={error.message} onRetry={() => void dispatch(loadGraph({ root, depth: requestedDepth }))} />
      </div>
    );
  }
  const openNode = (node: WikiGraphNode): void => {
    if (!node.missing) {
      dispatch(wikiLinkOpened({ id: node.id }));
    }
  };
  const rootTitle = current.nodes.find((node) => node.id === root)?.title ?? root ?? "";
  const linkWord = (count: number): string => (count === 1 ? "link" : "links");
  return (
    <section className={styles.root} aria-label="Graph">
      <h2 className={styles.heading}>{root === null ? "Whole-wiki graph" : "Page graph"}</h2>
      <div className={styles.controls}>
        <TextField
          select
          size="small"
          label="Graph of"
          value={root ?? WHOLE_WIKI}
          onChange={(event) => dispatch(wikiGraphRootChosen(event.target.value === WHOLE_WIKI ? null : event.target.value))}
          className={styles.field}
        >
          <MenuItem value={WHOLE_WIKI}>Whole wiki</MenuItem>
          {root !== null && <MenuItem value={root}>{rootTitle}</MenuItem>}
        </TextField>
        {root !== null && (
          <TextField
            select
            size="small"
            label="Depth"
            value={depth}
            onChange={(event) => setDepth(Number(event.target.value))}
            className={styles.field}
          >
            {DEPTHS.map((option) => (
              <MenuItem key={option} value={option}>
                {option}
              </MenuItem>
            ))}
          </TextField>
        )}
        <Button variant="outlined" size="small" className={styles.action} onClick={() => setZoom((value) => Math.min(MAX_ZOOM, value * ZOOM_FACTOR))}>
          Zoom in
        </Button>
        <Button variant="outlined" size="small" className={styles.action} onClick={() => setZoom((value) => Math.max(MIN_ZOOM, value / ZOOM_FACTOR))}>
          Zoom out
        </Button>
        <Button variant="outlined" size="small" className={styles.action} onClick={() => setZoom(1)}>
          Reset zoom
        </Button>
      </div>
      <Legend />
      {current.truncated && <p className={styles.note}>{`Showing the ${current.nodes.length} most linked pages`}</p>}
      {placed.nodes.length === 0 && <p className={styles.empty}>No pages to graph.</p>}
      <div className={styles.viewport}>
        <svg
          className={styles.svg}
          viewBox={`0 0 ${VIEW_WIDTH} ${VIEW_HEIGHT}`}
          width={VIEW_WIDTH * zoom}
          height={VIEW_HEIGHT * zoom}
        >
          {placed.edges.map((edge) => (
            <line key={edge.key} x1={edge.from.x} y1={edge.from.y} x2={edge.to.x} y2={edge.to.y} className={styles.edge} />
          ))}
          {placed.nodes.map(({ node, point }) => {
            const kind = scopeKindOf(node.scope);
            const labelOnLeft = point.x > VIEW_WIDTH / 2;
            const shapeClass = node.missing ? styles.missing : styles.dot;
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
                {shapeFor(kind, point.x, point.y, NODE_RADIUS, shapeClass)}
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
      <h2 className={styles.heading}>Pages in this graph</h2>
      <ul className={styles.list} aria-label="Graph pages">
        {placed.nodes.map(({ node }) => {
          const count = linkCounts.get(node.id) ?? 0;
          const meta = `${node.scope} · ${count} ${linkWord(count)}`;
          return (
            <li key={node.id} className={styles.item}>
              {node.missing ? (
                <span className={styles.name}>{node.title} (missing)</span>
              ) : (
                <Button variant="text" size="small" className={styles.action} onClick={() => openNode(node)}>
                  {node.title}
                </Button>
              )}
              <span className={styles.meta}>{meta}</span>
            </li>
          );
        })}
      </ul>
    </section>
  );
};
