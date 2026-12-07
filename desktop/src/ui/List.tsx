import { Fragment, useId, type JSX, type ReactNode } from "react";
import { useRovingFocus } from "./useRovingFocus";
import styles from "./List.module.css";

export interface ListGroupSpec {
  readonly id: string;
  readonly label: ReactNode;
  readonly keys: readonly string[];
}

export interface ListProps<T> {
  readonly label: string;
  readonly items: readonly T[];
  readonly getKey: (item: T) => string;
  readonly selectedKey: string | null;
  readonly onSelect: (key: string) => void;
  readonly renderItem: (item: T, state: { readonly selected: boolean }) => ReactNode;
  readonly groups?: readonly ListGroupSpec[];
  readonly empty?: ReactNode;
}

// A heading and the options under it. The heading names the group (aria-labelledby).
export const ListGroup = ({ label, children }: { readonly label: ReactNode; readonly children: ReactNode }): JSX.Element => {
  const headingId = useId();
  return (
    <div role="presentation">
      <div id={headingId} className={styles.groupLabel}>
        {label}
      </div>
      <div role="group" aria-labelledby={headingId}>
        {children}
      </div>
    </div>
  );
};

// The one-line content of a row: leading slot, primary and secondary text (ellipsis), meta and trailing slots.
export interface ListRowProps {
  readonly leading?: ReactNode;
  readonly primary: ReactNode;
  readonly secondary?: ReactNode;
  readonly meta?: ReactNode;
  readonly trailing?: ReactNode;
  /** Under the secondary text, across the text column (a progress bar). */
  readonly footer?: ReactNode;
  readonly muted?: boolean;
}

export const ListRow = ({ leading, primary, secondary, meta, trailing, footer, muted = false }: ListRowProps): JSX.Element => (
  <div className={muted ? `${styles.rowContent} ${styles.muted}` : styles.rowContent}>
    {leading !== undefined ? <div className={styles.leading}>{leading}</div> : null}
    <div className={styles.text}>
      <div className={styles.primary}>{primary}</div>
      {secondary !== undefined ? <div className={styles.secondary}>{secondary}</div> : null}
      {footer !== undefined ? <div className={styles.footer}>{footer}</div> : null}
    </div>
    {meta !== undefined || trailing !== undefined ? (
      <div className={styles.trailing}>
        {meta}
        {trailing}
      </div>
    ) : null}
  </div>
);

interface Entry<T> {
  readonly key: string;
  readonly item: T;
}

interface Section<T> {
  readonly id: string | null;
  readonly label: ReactNode;
  readonly entries: readonly Entry<T>[];
}

// Groups in their given order, each item in the first group that names it; items in no group follow without a heading.
const sectionsFor = <T,>(entries: readonly Entry<T>[], groups: readonly ListGroupSpec[] | undefined): Section<T>[] => {
  if (groups === undefined) {
    return [{ id: null, label: null, entries }];
  }
  const byKey = new Map(entries.map((entry) => [entry.key, entry]));
  const placed = new Set<string>();
  const sections: Section<T>[] = [];
  for (const group of groups) {
    const groupEntries: Entry<T>[] = [];
    for (const key of group.keys) {
      const entry = byKey.get(key);
      if (entry && !placed.has(key)) {
        placed.add(key);
        groupEntries.push(entry);
      }
    }
    if (groupEntries.length > 0) {
      sections.push({ id: group.id, label: group.label, entries: groupEntries });
    }
  }
  const rest = entries.filter((entry) => !placed.has(entry.key));
  if (rest.length > 0) {
    sections.push({ id: null, label: null, entries: rest });
  }
  return sections;
};

export const List = <T,>({
  label,
  items,
  getKey,
  selectedKey,
  onSelect,
  renderItem,
  groups,
  empty,
}: ListProps<T>): JSX.Element => {
  const entries = items.map((item) => ({ key: getKey(item), item }));
  const sections = sectionsFor(entries, groups);
  const roving = useRovingFocus(
    sections.flatMap((section) => section.entries.map((entry) => entry.key)),
    selectedKey,
  );

  if (items.length === 0 && empty !== undefined) {
    return <>{empty}</>;
  }

  const option = ({ key, item }: Entry<T>): JSX.Element => {
    const selected = key === selectedKey;
    return (
      <div
        key={key}
        role="option"
        aria-selected={selected}
        tabIndex={roving.tabIndexFor(key)}
        ref={roving.register(key)}
        className={styles.option}
        onClick={() => onSelect(key)}
        onKeyDown={(e) => {
          // Keys typed in a control inside the row (a button, a field) are not list keys.
          if (e.target !== e.currentTarget) {
            return;
          }
          const next = roving.onKeyDown(e);
          if (next !== null) {
            onSelect(next);
          }
        }}
      >
        {renderItem(item, { selected })}
      </div>
    );
  };

  return (
    <div role="listbox" aria-label={label} className={styles.list}>
      {sections.map((section, index) =>
        section.id === null ? (
          <Fragment key={`ungrouped-${index}`}>{section.entries.map(option)}</Fragment>
        ) : (
          <ListGroup key={section.id} label={section.label}>
            {section.entries.map(option)}
          </ListGroup>
        ),
      )}
    </div>
  );
};
