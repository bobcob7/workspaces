export interface Point {
  readonly x: number;
  readonly y: number;
}

export interface LayoutNode {
  readonly id: string;
}

export interface LayoutEdge {
  readonly from: string;
  readonly to: string;
}

export interface LayoutOptions {
  readonly width: number;
  readonly height: number;
  readonly iterations: number;
  readonly seed: number;
  /** Space kept clear inside each edge, so a node drawn at the edge stays whole. Zero when absent. */
  readonly padding?: number;
}

interface Bounds {
  readonly minX: number;
  readonly maxX: number;
  readonly minY: number;
  readonly maxY: number;
}

interface Coordinates {
  readonly x: Float64Array;
  readonly y: Float64Array;
}

type IndexPair = readonly [number, number];

const MIN_DISTANCE = 0.01;

/** A seeded PRNG (mulberry32): the same seed always yields the same sequence in [0, 1). */
const seededRandom = (seed: number): (() => number) => {
  let state = seed >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = Math.imul(state ^ (state >>> 15), state | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
};

const indexPairs = (nodes: readonly LayoutNode[], edges: readonly LayoutEdge[]): readonly IndexPair[] => {
  const indexOf = new Map(nodes.map((node, index) => [node.id, index] as const));
  return edges.flatMap((edge) => {
    const from = indexOf.get(edge.from);
    const to = indexOf.get(edge.to);
    if (from === undefined || to === undefined || from === to) {
      return [];
    }
    return [[from, to] as const];
  });
};

const at = (values: Float64Array, index: number): number => values[index] ?? 0;

const applyRepulsion = (position: Coordinates, force: Coordinates, k: number): void => {
  const count = position.x.length;
  for (let i = 0; i < count; i++) {
    for (let j = i + 1; j < count; j++) {
      const dx = at(position.x, i) - at(position.x, j);
      const dy = at(position.y, i) - at(position.y, j);
      const distance = Math.max(Math.sqrt(dx * dx + dy * dy), MIN_DISTANCE);
      const push = (k * k) / (distance * distance);
      force.x[i] = at(force.x, i) + dx * push;
      force.y[i] = at(force.y, i) + dy * push;
      force.x[j] = at(force.x, j) - dx * push;
      force.y[j] = at(force.y, j) - dy * push;
    }
  }
};

const applyAttraction = (position: Coordinates, force: Coordinates, pairs: readonly IndexPair[], k: number): void => {
  for (const [a, b] of pairs) {
    const dx = at(position.x, a) - at(position.x, b);
    const dy = at(position.y, a) - at(position.y, b);
    const distance = Math.max(Math.sqrt(dx * dx + dy * dy), MIN_DISTANCE);
    const pull = distance / k;
    force.x[a] = at(force.x, a) - dx * pull;
    force.y[a] = at(force.y, a) - dy * pull;
    force.x[b] = at(force.x, b) + dx * pull;
    force.y[b] = at(force.y, b) + dy * pull;
  }
};

const clamp = (value: number, min: number, max: number): number => Math.min(max, Math.max(min, value));

const boundsOf = (options: LayoutOptions): Bounds => {
  const padding = options.padding ?? 0;
  return { minX: padding, maxX: options.width - padding, minY: padding, maxY: options.height - padding };
};

const moveWithinBounds = (position: Coordinates, force: Coordinates, temperature: number, bounds: Bounds): void => {
  for (let i = 0; i < position.x.length; i++) {
    const fx = at(force.x, i);
    const fy = at(force.y, i);
    const length = Math.sqrt(fx * fx + fy * fy);
    if (length === 0) {
      continue;
    }
    const step = Math.min(length, temperature) / length;
    position.x[i] = clamp(at(position.x, i) + fx * step, bounds.minX, bounds.maxX);
    position.y[i] = clamp(at(position.y, i) + fy * step, bounds.minY, bounds.maxY);
  }
};

const toPoints = (position: Coordinates): readonly Point[] =>
  Array.from(position.x, (x, index) => ({ x, y: at(position.y, index) }));

/**
 * Places nodes with Fruchterman-Reingold: nodes repel, linked nodes attract, and the
 * step shrinks as the layout cools. The same seed always gives the same positions,
 * and every position stays inside the width and height.
 */
export const layout = (nodes: readonly LayoutNode[], edges: readonly LayoutEdge[], options: LayoutOptions): readonly Point[] => {
  const random = seededRandom(options.seed);
  const count = nodes.length;
  const bounds = boundsOf(options);
  const position: Coordinates = {
    x: Float64Array.from({ length: count }, () => bounds.minX + random() * (bounds.maxX - bounds.minX)),
    y: Float64Array.from({ length: count }, () => bounds.minY + random() * (bounds.maxY - bounds.minY)),
  };
  const pairs = indexPairs(nodes, edges);
  const k = Math.sqrt((options.width * options.height) / Math.max(count, 1));
  const iterations = Math.max(options.iterations, 1);
  const cooling = options.width / 10 / iterations;
  const force: Coordinates = { x: new Float64Array(count), y: new Float64Array(count) };
  for (let step = 0; step < iterations; step++) {
    force.x.fill(0);
    force.y.fill(0);
    applyRepulsion(position, force, k);
    applyAttraction(position, force, pairs, k);
    moveWithinBounds(position, force, options.width / 10 - cooling * step, bounds);
  }
  return toPoints(position);
};
