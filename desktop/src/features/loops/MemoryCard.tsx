import { Alert, Button, TextField } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import type { Loop, LoopMemoryEntry } from "../../api";
import { asError, errorCode } from "../../errors";
import { age, count, formatSize } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { InlineEditor } from "../../ui/InlineEditor";
import { noticeShown, type Notice } from "../ui/uiSlice";
import { Card } from "./Card";
import { loopLabel } from "./formValues";
import { clearLoopMemory, fetchLoopMemory, loopKey, removeLoopMemory, saveErrorCleared, saveLoopMemory } from "./loopDataSlice";
import { selectLoopBusy } from "./loopsSlice";
import styles from "./MemoryCard.module.css";

const keyPattern = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/;
const keyHelp = "Start with a letter or _, then letters, digits or _ (64 at most).";
const valueLimit = 65_536;
/** The expectRev of a key that must not exist yet. */
const noRev = 0;
const redactedMarker = "[redacted]";
const redactedNote = "This value holds a secret and is hidden; set a new value to replace it";

const bytesOf = (value: string): number => new TextEncoder().encode(value).length;
const sizeNote = (value: string): string => `${bytesOf(value).toLocaleString("en-US")} / ${valueLimit.toLocaleString("en-US")} bytes`;
/** Why a value can't be saved for its size, or null. */
const sizeProblem = (value: string): string | null => (bytesOf(value) > valueLimit ? `Too large: ${sizeNote(value)}` : null);
const isRedacted = (value: string): boolean => value.includes(redactedMarker);

/** The entry's first line, cut to 120 characters. */
const preview = (value: string): string => (value.split("\n")[0] ?? "").slice(0, 120);

type MemoryRow = { readonly kind: "new" } | { readonly kind: "entry"; readonly entry: LoopMemoryEntry };

/**
 * The loop's remembered values as a table. Add opens a row at its top; a value is edited in place, saved on Enter or
 * when the field is left, and reverted with Escape; Delete removes it with an Undo; Clear memory asks first.
 */
export const MemoryCard = ({ loop }: { readonly loop: Loop }): JSX.Element => {
  const dispatch = useAppDispatch();
  const data = useAppSelector((s) => s.loopData);
  const busy = useAppSelector((s) => selectLoopBusy(s, loop.name, loop.environment));
  const saving = useAppSelector((s) => s.loopData.saving);
  const saveError = useAppSelector((s) => s.loopData.saveError);
  const [adding, setAdding] = useState(false);
  const [newKey, setNewKey] = useState("");
  const [newValue, setNewValue] = useState("");
  const [editingKey, setEditingKey] = useState<string | null>(null);
  const [conflictKey, setConflictKey] = useState<string | null>(null);
  const [confirming, setConfirming] = useState(false);
  const held = data.loop === loopKey(loop.name, loop.environment);
  const memory = held ? data.memory : null;
  const error = held ? data.memoryError : null;

  const load = (): void => {
    void dispatch(fetchLoopMemory({ name: loop.name, environment: loop.environment }));
  };

  useEffect(() => {
    void dispatch(fetchLoopMemory({ name: loop.name, environment: loop.environment }));
  }, [dispatch, loop.name, loop.environment]);

  useEffect(
    () => () => {
      dispatch(saveErrorCleared());
    },
    [dispatch],
  );

  const openAdd = (): void => {
    dispatch(saveErrorCleared());
    setConflictKey(null);
    setEditingKey(null);
    setNewKey("");
    setNewValue("");
    setAdding(true);
  };

  const cancelAdd = (): void => {
    dispatch(saveErrorCleared());
    setAdding(false);
  };

  const saveNew = async (): Promise<void> => {
    const result = await dispatch(saveLoopMemory({ name: loop.name, key: newKey, value: newValue, expectRev: noRev, environment: loop.environment }));
    if (saveLoopMemory.fulfilled.match(result)) {
      setAdding(false);
    }
  };

  const saveEntry = async (entry: LoopMemoryEntry, value: string): Promise<void> => {
    const result = await dispatch(saveLoopMemory({ name: loop.name, key: entry.key, value, expectRev: entry.rev, environment: loop.environment }));
    if (saveLoopMemory.fulfilled.match(result)) {
      setEditingKey(null);
      setConflictKey(null);
      return;
    }
    if (errorCode(result.payload) === "memory_conflict") {
      setConflictKey(entry.key);
      throw new Error("Changed by a run. Reload to edit it.");
    }
    throw asError(result.payload ?? result.error);
  };

  const cancelEdit = (): void => {
    setEditingKey(null);
    setConflictKey(null);
  };

  const reload = (): void => {
    setConflictKey(null);
    load();
  };

  const remove = async (entry: LoopMemoryEntry): Promise<void> => {
    const result = await dispatch(removeLoopMemory({ name: loop.name, key: entry.key, environment: loop.environment }));
    if (!removeLoopMemory.fulfilled.match(result)) {
      return;
    }
    // A redacted value has no text to put back, so its delete has no Undo.
    const notice: Notice = isRedacted(entry.value)
      ? { severity: "success", message: `Deleted ${entry.key}` }
      : { severity: "success", message: `Deleted ${entry.key}`, undo: { kind: "restoreMemory", target: entry.key, value: entry.value } };
    dispatch(noticeShown(notice));
  };

  const rows: readonly MemoryRow[] = [
    ...(adding ? [{ kind: "new" } as const] : []),
    ...(memory?.entries ?? []).map((entry): MemoryRow => ({ kind: "entry", entry })),
  ];

  const keyInvalid = newKey !== "" && !keyPattern.test(newKey);

  const columns: readonly DataTableColumn<MemoryRow>[] = [
    {
      key: "key",
      header: "Key",
      render: (row) =>
        row.kind === "new" ? (
          <TextField
            size="small"
            label="Key"
            value={newKey}
            onChange={(event) => setNewKey(event.target.value)}
            error={keyInvalid}
            helperText={keyInvalid ? keyHelp : " "}
            slotProps={{ htmlInput: { className: styles.mono } }}
          />
        ) : (
          <span className={styles.mono}>{row.entry.key}</span>
        ),
    },
    {
      key: "value",
      header: "Value",
      render: (row) => {
        if (row.kind === "new") {
          const problem = sizeProblem(newValue);
          return (
            <>
              <TextField
                size="small"
                label="Value"
                multiline
                minRows={2}
                maxRows={8}
                fullWidth
                value={newValue}
                onChange={(event) => setNewValue(event.target.value)}
                error={problem !== null}
                helperText={sizeNote(newValue)}
                className={styles.mono}
              />
              {saveError !== null && (
                <Alert severity="error" className={styles.alert}>
                  {saveError.message}
                </Alert>
              )}
            </>
          );
        }
        const { entry } = row;
        const redacted = isRedacted(entry.value);
        if (editingKey === entry.key) {
          return (
            <>
              <InlineEditor
                value={redacted ? "" : entry.value}
                label={`Value ${entry.key}`}
                multiline
                autoFocus
                validate={sizeProblem}
                onSave={(value) => saveEntry(entry, value)}
                onCancel={cancelEdit}
              />
              {redacted && <p className={styles.muted}>{redactedNote}</p>}
            </>
          );
        }
        return redacted ? (
          <>
            <span className={styles.mono}>{preview(entry.value)}</span>
            <p className={styles.muted}>{redactedNote}</p>
          </>
        ) : (
          <span className={styles.mono}>{preview(entry.value)}</span>
        );
      },
    },
    {
      key: "updated",
      header: "Updated",
      render: (row) => (row.kind === "new" ? <span className={styles.muted}>New</span> : `${age(row.entry.updatedAt)} by ${row.entry.updatedBy ?? "you"}`),
    },
    {
      key: "actions",
      header: "Actions",
      render: (row) =>
        row.kind === "new" ? (
          <div className={styles.actions}>
            <Button
              size="small"
              variant="contained"
              disabled={saving || newKey === "" || keyInvalid || sizeProblem(newValue) !== null}
              onClick={() => void saveNew()}
            >
              Save
            </Button>
            <Button size="small" onClick={cancelAdd}>
              Cancel
            </Button>
          </div>
        ) : (
          <div className={styles.actions}>
            <Button
              size="small"
              aria-label={`Edit ${row.entry.key}`}
              disabled={busy}
              onClick={() => {
                dispatch(saveErrorCleared());
                setConflictKey(null);
                setEditingKey(row.entry.key);
              }}
            >
              Edit
            </Button>
            <Button size="small" color="error" aria-label={`Delete ${row.entry.key}`} disabled={busy} onClick={() => void remove(row.entry)}>
              Delete
            </Button>
          </div>
        ),
    },
  ];

  return (
    <Card title="Memory">
      <div className={styles.content}>
        <div className={styles.toolbar}>
          <Button size="small" disabled={busy || adding} onClick={openAdd}>
            Add memory…
          </Button>
          <Button size="small" color="error" disabled={busy || memory === null || memory.entries.length === 0} onClick={() => setConfirming(true)}>
            Clear memory…
          </Button>
        </div>
        {error !== null && (
          <ErrorState title="Couldn't load memory." onRetry={load}>
            {error.message}
          </ErrorState>
        )}
        {conflictKey !== null && (
          <Alert
            severity="warning"
            action={
              // Mousedown keeps focus in the field, so leaving it does not save the same conflicting draft again.
              <Button color="inherit" size="small" onMouseDown={(event) => event.preventDefault()} onClick={reload}>
                Reload
              </Button>
            }
          >
            A run changed {conflictKey} since you opened it.
          </Alert>
        )}
        {memory !== null && rows.length > 0 && (
          <DataTable label="Memory" columns={columns} rows={rows} rowKey={(row) => (row.kind === "new" ? "new" : `key:${row.entry.key}`)} />
        )}
        {memory !== null && rows.length === 0 && (
          <EmptyState
            title="Nothing remembered yet"
            action={
              <Button variant="outlined" disabled={busy} onClick={openAdd}>
                Add memory…
              </Button>
            }
            secondary={<span className={styles.muted}>Runs write here with ws machine memory set.</span>}
          >
            Runs save notes here as they work.
          </EmptyState>
        )}
        {memory !== null && (
          <p className={styles.muted}>
            {formatSize(memory.bytes)} of 256 KiB · {count(memory.entries.length, "key")} of 100
          </p>
        )}
      </div>
      <ConfirmDialog
        open={confirming}
        title={`Clear the memory of ${loopLabel(loop)}?`}
        confirmLabel="Clear memory"
        tone="danger"
        onClose={() => setConfirming(false)}
        onConfirm={async () => {
          const result = await dispatch(clearLoopMemory({ name: loop.name, environment: loop.environment, confirmed: true }));
          if (!clearLoopMemory.fulfilled.match(result)) {
            throw asError(result.payload ?? result.error);
          }
        }}
      >
        Every remembered key is deleted.
      </ConfirmDialog>
    </Card>
  );
};
