import { Button } from "@mui/material";
import type { JSX } from "react";
import { useEffect, useState } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { Banner } from "../../ui/Banner";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { EmptyState } from "../../ui/EmptyState";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { EnvFilter } from "../agents/EnvFilter";
import { LoopGroup } from "./LoopGroup";
import { creatingStarted, fetchLoops, loopSelected, selectLoopGroups, type LoopGroup as LoopGroupData } from "./loopsSlice";
import styles from "./LoopsList.module.css";
import "./undo";

/** How often the list is refreshed while it's shown. */
export const loopsPollInterval = 10_000;

const sameGroups = (a: readonly LoopGroupData[], b: readonly LoopGroupData[]): boolean => JSON.stringify(a) === JSON.stringify(b);

/** The agent loops of this machine and of each enrolled environment, grouped, refreshed while shown. */
export const LoopsList = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const groups = useAppSelector((s) => selectLoopGroups(s), sameGroups);
  const environments = useAppSelector((s) => s.environments.items.filter((env) => env.state === "enrolled"));
  const selected = useAppSelector((s) => s.loops.selected);
  const selectedEnvironment = useAppSelector((s) => s.loops.selectedEnvironment);
  const loaded = useAppSelector((s) => Object.keys(s.loops.byEnvironment).length > 0);
  const errors = useAppSelector((s) =>
    Object.entries(s.loops.byEnvironment).flatMap(([name, held]) => (held.error === null ? [] : [{ name, message: held.error }])),
    (a, b) => JSON.stringify(a) === JSON.stringify(b),
  );
  const dirty = useAppSelector((s) => s.loops.dirty);
  const [leaving, setLeaving] = useState<{ readonly name: string; readonly environment: string } | null>(null);
  const [filter, setFilter] = useState<string | null>(null);
  // Selecting another loop while the form has unsaved edits asks first.
  const select = (name: string, environment: string): void => {
    if (dirty) {
      setLeaving({ name, environment });
      return;
    }
    dispatch(loopSelected(name, environment));
  };
  useEffect(() => {
    void dispatch(fetchLoops());
    const timer = window.setInterval(() => void dispatch(fetchLoops()), loopsPollInterval);
    return () => window.clearInterval(timer);
  }, [dispatch]);
  const grouped = groups.length > 1;
  const filterGone = filter !== null && !groups.some((g) => g.environment === filter);
  useEffect(() => {
    if (filterGone) {
      setFilter(null);
    }
  }, [filterGone]);
  const shown = grouped && filter !== null ? groups.filter((g) => g.environment === filter) : groups;
  const local = groups[0];
  const newButton = (
    <Button size="small" variant="outlined" onClick={() => dispatch(creatingStarted())}>
      New loop…
    </Button>
  );
  return (
    <div className={styles.root}>
      {grouped && <EnvFilter environments={environments} value={filter} onChange={setFilter} />}
      {errors.length > 0 && (
        <div className={styles.banners}>
          {errors.map(({ name, message }) => (
            <Banner key={name} severity="error">
              {grouped ? `${name}: ${message}` : message}
            </Banner>
          ))}
        </div>
      )}
      {!loaded && errors.length === 0 ? (
        <ListSkeleton rows={6} />
      ) : !grouped && local !== undefined && local.items.length === 0 ? (
        <div className={styles.empty}>
          <EmptyState title="No loops yet" action={newButton}>
            Add a loop to run an agent on a schedule.
          </EmptyState>
        </div>
      ) : (
        <div className={grouped ? styles.groups : styles.plain}>
          {shown.map((group) => (
            <LoopGroup
              key={group.environment}
              group={group}
              heading={grouped}
              selected={group.environment === selectedEnvironment ? selected : null}
              onSelect={select}
            />
          ))}
        </div>
      )}
      <ConfirmDialog
        open={leaving !== null}
        title="Discard changes?"
        confirmLabel="Discard"
        tone="danger"
        onConfirm={() => {
          if (leaving !== null) dispatch(loopSelected(leaving.name, leaving.environment));
        }}
        onClose={() => setLeaving(null)}
      >
        Your edits to this loop won't be saved.
      </ConfirmDialog>
    </div>
  );
};
