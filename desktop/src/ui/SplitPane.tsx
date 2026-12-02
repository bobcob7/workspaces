import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type JSX,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
} from "react";
import { useStoredNumber } from "./useStoredNumber";
import styles from "./SplitPane.module.css";

/** A size in px, or a percentage of the container's size along the split. */
export type SizeSpec = number | `${number}%`;

export interface SplitPaneProps {
  /** Storage key suffix: the size is kept under `ws.layout.<id>`. */
  readonly id: string;
  readonly orientation: "vertical" | "horizontal";
  readonly defaultSize: SizeSpec;
  readonly min: SizeSpec;
  readonly max: SizeSpec;
  readonly label: string;
  readonly primary: ReactNode;
  readonly secondary: ReactNode;
  readonly primaryId?: string;
  /** `end`: the primary pane is on the right or at the bottom, so ArrowLeft and ArrowUp grow it. */
  readonly primarySide?: "start" | "end";
  readonly collapsible?: boolean;
  readonly collapsed?: boolean;
  readonly onCollapsedChange?: (collapsed: boolean) => void;
  /** Px the other pane keeps, for example 360 for a detail pane. */
  readonly secondaryMin?: number;
  /** Phone: the panes stack with no separator. */
  readonly disabled?: boolean;
}

const KEY_STEP = 16;
const KEY_STEP_SHIFT = 64;
const SAVE_DELAY_MS = 300;
const NOT_STORED = -1;

const isStoredSize = (n: number): boolean => n > 0;

/** A percentage resolves against the measured container; before it is measured the value is unknown. */
const toPx = (spec: SizeSpec, total: number): number | undefined => {
  if (typeof spec === "number") return spec;
  return total > 0 ? (total * Number.parseFloat(spec)) / 100 : undefined;
};

/**
 * Two panes with a draggable window splitter between them (WAI-ARIA window splitter pattern).
 * The size is clamped to min, max and the secondary minimum on every render, so a window resize re-clamps it.
 */
export const SplitPane = ({
  id,
  orientation,
  defaultSize,
  min,
  max,
  label,
  primary,
  secondary,
  primaryId,
  primarySide = "start",
  collapsible = false,
  collapsed,
  onCollapsedChange,
  secondaryMin,
  disabled = false,
}: SplitPaneProps): JSX.Element => {
  const vertical = orientation === "vertical";
  const rootRef = useRef<HTMLDivElement>(null);
  const [total, setTotal] = useState(0);
  const [storedPx, storePx] = useStoredNumber(`ws.layout.${id}`, NOT_STORED, isStoredSize);
  const [size, setSize] = useState<number | null>(storedPx === NOT_STORED ? null : storedPx);
  const [innerCollapsed, setInnerCollapsed] = useState(false);
  const drag = useRef<{ readonly pointer: number; readonly origin: number; latest: number } | null>(null);
  const saveTimer = useRef<number | undefined>(undefined);
  const pendingSave = useRef<number | null>(null);

  const isCollapsed = collapsed ?? innerCollapsed;

  useLayoutEffect(() => {
    const el = rootRef.current;
    if (!el) return;
    const measure = (): void => {
      const rect = el.getBoundingClientRect();
      setTotal(vertical ? rect.width : rect.height);
    };
    measure();
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(measure);
    observer?.observe(el);
    window.addEventListener("resize", measure);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [vertical]);

  // Unmounting within the save delay still stores the last size.
  useEffect(
    () => () => {
      window.clearTimeout(saveTimer.current);
      if (pendingSave.current !== null) storePx(pendingSave.current);
    },
    [],
  );

  const defaultPx = toPx(defaultSize, total);
  const minPx = toPx(min, total) ?? 0;
  const maxPx = toPx(max, total) ?? Number.POSITIVE_INFINITY;
  const maxAllowed = total > 0 && secondaryMin !== undefined ? Math.min(maxPx, total - secondaryMin) : maxPx;
  const clamp = (px: number): number => Math.max(minPx, Math.min(px, maxAllowed));

  const base = size ?? defaultPx;
  const effective = base === undefined ? undefined : clamp(base);
  const valueNow = isCollapsed ? 0 : effective;

  const setCollapsed = (next: boolean): void => {
    if (collapsed === undefined) setInnerCollapsed(next);
    onCollapsedChange?.(next);
  };

  const queueSave = (px: number): void => {
    pendingSave.current = px;
    window.clearTimeout(saveTimer.current);
    saveTimer.current = window.setTimeout(() => {
      if (pendingSave.current !== null) storePx(pendingSave.current);
      pendingSave.current = null;
    }, SAVE_DELAY_MS);
  };

  const saveNow = (px: number): void => {
    window.clearTimeout(saveTimer.current);
    storePx(px);
    pendingSave.current = null;
  };

  const resize = (px: number): void => {
    const next = clamp(px);
    setSize(next);
    queueSave(next);
  };

  const growKey = vertical
    ? primarySide === "end" ? "ArrowLeft" : "ArrowRight"
    : primarySide === "end" ? "ArrowUp" : "ArrowDown";
  const shrinkKey = vertical
    ? primarySide === "end" ? "ArrowRight" : "ArrowLeft"
    : primarySide === "end" ? "ArrowDown" : "ArrowUp";

  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>): void => {
    if (disabled) return;
    if (event.key === "Enter") {
      if (!collapsible) return;
      event.preventDefault();
      setCollapsed(!isCollapsed);
      return;
    }
    if (isCollapsed || effective === undefined) return;
    const step = event.shiftKey ? KEY_STEP_SHIFT : KEY_STEP;
    if (event.key === growKey) resize(effective + step);
    else if (event.key === shrinkKey) resize(effective - step);
    else if (event.key === "Home") resize(minPx);
    else if (event.key === "End") {
      if (!Number.isFinite(maxAllowed)) return;
      resize(maxAllowed);
    } else return;
    event.preventDefault();
  };

  const onPointerDown = (event: ReactPointerEvent<HTMLDivElement>): void => {
    if (disabled || event.button > 0 || isCollapsed || effective === undefined) return;
    event.currentTarget.setPointerCapture?.(event.pointerId);
    drag.current = { pointer: vertical ? event.clientX : event.clientY, origin: effective, latest: effective };
  };

  const onPointerMove = (event: ReactPointerEvent<HTMLDivElement>): void => {
    const current = drag.current;
    if (!current) return;
    const delta = (vertical ? event.clientX : event.clientY) - current.pointer;
    const next = clamp(current.origin + (primarySide === "end" ? -delta : delta));
    current.latest = next;
    setSize(next);
  };

  const onPointerEnd = (event: ReactPointerEvent<HTMLDivElement>): void => {
    const current = drag.current;
    if (!current) return;
    drag.current = null;
    event.currentTarget.releasePointerCapture?.(event.pointerId);
    saveNow(current.latest);
  };

  const onDoubleClick = (): void => {
    if (disabled) return;
    if (defaultPx === undefined) {
      setSize(null);
      return;
    }
    const next = clamp(defaultPx);
    setSize(next);
    saveNow(next);
  };

  if (disabled) {
    return (
      <div ref={rootRef} className={`${styles.split} ${vertical ? styles.splitVertical : styles.splitHorizontal}`}>
        <div id={primaryId} className={styles.stackedPane}>
          {primary}
        </div>
        <div className={styles.stackedPane}>{secondary}</div>
      </div>
    );
  }

  const primaryPane = (
    <div
      id={primaryId}
      className={styles.primary}
      hidden={isCollapsed}
      style={{ flexBasis: isCollapsed ? 0 : (effective ?? defaultSize) }}
    >
      {primary}
    </div>
  );
  const secondaryPane = <div className={styles.secondary}>{secondary}</div>;
  const separator = (
    <div
      role="separator"
      tabIndex={0}
      aria-orientation={vertical ? "vertical" : "horizontal"}
      aria-valuenow={valueNow}
      aria-valuemin={minPx}
      aria-valuemax={Number.isFinite(maxAllowed) ? maxAllowed : undefined}
      aria-label={label}
      aria-controls={primaryId}
      className={`${styles.splitter} ${vertical ? styles.splitterVertical : styles.splitterHorizontal}`}
      onKeyDown={onKeyDown}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerEnd}
      onPointerCancel={onPointerEnd}
      onDoubleClick={onDoubleClick}
    />
  );

  return (
    <div ref={rootRef} className={`${styles.split} ${vertical ? styles.splitVertical : styles.splitHorizontal}`}>
      {primarySide === "end" ? (
        <>
          {secondaryPane}
          {separator}
          {primaryPane}
        </>
      ) : (
        <>
          {primaryPane}
          {separator}
          {secondaryPane}
        </>
      )}
    </div>
  );
};
