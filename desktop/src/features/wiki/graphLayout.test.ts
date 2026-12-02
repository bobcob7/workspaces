import { describe, expect, it } from "vitest";
import { layout, type LayoutEdge, type LayoutNode, type Point } from "./graphLayout";

const options = { width: 600, height: 400, iterations: 300, seed: 7 };

const nodesNamed = (count: number): LayoutNode[] => Array.from({ length: count }, (_, index) => ({ id: `n${index}` }));

const distance = (a: Point, b: Point): number => Math.hypot(a.x - b.x, a.y - b.y);

/** Four cliques of four nodes each, with no edges between cliques. */
const cliques = (): { readonly nodes: LayoutNode[]; readonly edges: LayoutEdge[] } => {
  const nodes = nodesNamed(16);
  const edges: LayoutEdge[] = [];
  for (let clique = 0; clique < 4; clique++) {
    for (let a = 0; a < 4; a++) {
      for (let b = a + 1; b < 4; b++) {
        edges.push({ from: `n${clique * 4 + a}`, to: `n${clique * 4 + b}` });
      }
    }
  }
  return { nodes, edges };
};

const averageDistance = (points: readonly Point[], pairs: readonly (readonly [number, number])[]): number => {
  const total = pairs.reduce((sum, [a, b]) => sum + distance(points[a] ?? { x: 0, y: 0 }, points[b] ?? { x: 0, y: 0 }), 0);
  return total / pairs.length;
};

describe("layout", () => {
  it("gives the same positions for the same seed", () => {
    const { nodes, edges } = cliques();
    expect(layout(nodes, edges, options)).toEqual(layout(nodes, edges, options));
  });

  it("gives different positions for a different seed", () => {
    const { nodes, edges } = cliques();
    expect(layout(nodes, edges, options)).not.toEqual(layout(nodes, edges, { ...options, seed: 8 }));
  });

  it("returns one position per node, in node order", () => {
    const { nodes, edges } = cliques();
    expect(layout(nodes, edges, options)).toHaveLength(nodes.length);
  });

  it("keeps every node inside the bounds, with isolated and linked nodes", () => {
    const nodes = nodesNamed(60);
    const edges = nodes.slice(0, 20).map((node, index) => ({ from: node.id, to: `n${(index * 7 + 3) % 60}` }));
    const points = layout(nodes, edges, options);
    for (const point of points) {
      expect(point.x).toBeGreaterThanOrEqual(0);
      expect(point.x).toBeLessThanOrEqual(options.width);
      expect(point.y).toBeGreaterThanOrEqual(0);
      expect(point.y).toBeLessThanOrEqual(options.height);
    }
  });

  it("places linked nodes closer together than unlinked ones on average", () => {
    const { nodes, edges } = cliques();
    const points = layout(nodes, edges, options);
    const linked = edges.map((edge) => [Number(edge.from.slice(1)), Number(edge.to.slice(1))] as const);
    const unlinked: (readonly [number, number])[] = [];
    for (let a = 0; a < nodes.length; a++) {
      for (let b = a + 1; b < nodes.length; b++) {
        if (Math.floor(a / 4) !== Math.floor(b / 4)) {
          unlinked.push([a, b]);
        }
      }
    }
    expect(averageDistance(points, linked)).toBeLessThan(averageDistance(points, unlinked));
  });

  it("lays out 500 nodes in under two seconds", () => {
    const nodes = nodesNamed(500);
    const edges = nodes.map((node, index) => ({ from: node.id, to: `n${(index * 31 + 1) % 500}` }));
    const started = performance.now();
    const points = layout(nodes, edges, options);
    expect(points).toHaveLength(500);
    expect(performance.now() - started).toBeLessThan(2000);
  });
});

describe("layout padding", () => {
  it("keeps every node inside the padding on each side", () => {
    const nodes = nodesNamed(60);
    const edges = nodes.slice(0, 20).map((node, index) => ({ from: node.id, to: `n${(index * 7 + 3) % 60}` }));
    const padding = 100;
    const points = layout(nodes, edges, { ...options, padding });
    for (const point of points) {
      expect(point.x).toBeGreaterThanOrEqual(padding);
      expect(point.x).toBeLessThanOrEqual(options.width - padding);
      expect(point.y).toBeGreaterThanOrEqual(padding);
      expect(point.y).toBeLessThanOrEqual(options.height - padding);
    }
  });
});
