import { useEffect, useRef, useState, type JSX, type KeyboardEvent } from "react";
import { InputAdornment, TextField } from "@mui/material";
import { CloseIcon, SearchIcon } from "./icons";
import { IconButton } from "./IconButton";
import styles from "./blocks.module.css";

export interface SearchFieldProps {
  readonly label: string;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly resultCount?: number;
  readonly resultNoun?: readonly [string, string];
  readonly slashFocus?: boolean;
  readonly debounceMs?: number;
}

// Keys typed into another field, the terminal or an editor belong to them, not to the search.
const isTypingTarget = (target: EventTarget | null): boolean => {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  return (
    target.isContentEditable ||
    target.tagName === "INPUT" ||
    target.tagName === "TEXTAREA" ||
    target.tagName === "SELECT" ||
    target.closest(".xterm") !== null
  );
};

// A filter field: the draft is local and reaches onChange after a pause, so a long list is not re-filtered on every key.
export const SearchField = ({
  label,
  value,
  onChange,
  resultCount,
  resultNoun = ["result", "results"],
  slashFocus = false,
  debounceMs = 150,
}: SearchFieldProps): JSX.Element => {
  const [draft, setDraft] = useState(value);
  const inputRef = useRef<HTMLInputElement | null>(null);

  // A change from outside (a reset, a restored filter) replaces the draft.
  useEffect(() => {
    setDraft(value);
  }, [value]);

  useEffect(() => {
    if (draft === value) {
      return undefined;
    }
    const timer = window.setTimeout(() => onChange(draft), debounceMs);
    return () => window.clearTimeout(timer);
  }, [draft, value, debounceMs, onChange]);

  useEffect(() => {
    if (!slashFocus) {
      return undefined;
    }
    const onKey = (event: globalThis.KeyboardEvent): void => {
      if (event.key !== "/" || event.ctrlKey || event.altKey || event.metaKey || isTypingTarget(event.target)) {
        return;
      }
      event.preventDefault();
      inputRef.current?.focus();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [slashFocus]);

  const clear = (): void => {
    setDraft("");
    onChange("");
    inputRef.current?.focus();
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>): void => {
    if (event.key === "Escape" && draft !== "") {
      event.preventDefault();
      event.stopPropagation();
      clear();
    }
  };

  const status =
    resultCount === undefined
      ? null
      : `${resultCount} ${new Intl.PluralRules("en").select(resultCount) === "one" ? resultNoun[0] : resultNoun[1]}`;

  return (
    <div className={styles.search}>
      <TextField
        type="search"
        size="small"
        label={label}
        value={draft}
        onChange={(event) => setDraft(event.target.value)}
        onKeyDown={onKeyDown}
        inputRef={inputRef}
        className={styles.field}
        slotProps={{
          input: {
            startAdornment: (
              <InputAdornment position="start">
                <SearchIcon />
              </InputAdornment>
            ),
            endAdornment:
              draft !== "" ? <IconButton label="Clear search" icon={<CloseIcon />} onClick={clear} /> : undefined,
          },
        }}
      />
      {status !== null ? (
        <span role="status" className="sr-only">
          {status}
        </span>
      ) : null}
    </div>
  );
};
