import { createSlice, type PayloadAction } from "@reduxjs/toolkit";
import { fetchEntries } from "./agentsSlice";

export interface SelectionState {
  readonly active: boolean;
  readonly keys: readonly string[];
  readonly anchor: string | null;
}

const initialState: SelectionState = { active: false, keys: [], anchor: null };

const unique = (keys: readonly string[]): string[] => [...new Set(keys)];

const selectionSlice = createSlice({
  name: "selection",
  initialState,
  reducers: {
    selectionStarted: (_state, action: PayloadAction<readonly string[]>): SelectionState => ({
      active: true,
      keys: unique(action.payload),
      anchor: action.payload.at(-1) ?? null,
    }),
    selectionEnded: (): SelectionState => ({ active: false, keys: [], anchor: null }),
    /** Toggles key and its subtree (the descendant keys, in tree order): a selected key removes them all, else they are appended. The anchor is key. */
    keyToggled: (state, action: PayloadAction<{ readonly key: string; readonly subtree: readonly string[] }>) => {
      const { key, subtree } = action.payload;
      const group = new Set([key, ...subtree]);
      state.keys = state.keys.includes(key)
        ? state.keys.filter((k) => !group.has(k))
        : [...state.keys, ...[...group].filter((k) => !state.keys.includes(k))];
      state.anchor = key;
    },
    rangeSelected: (state, action: PayloadAction<readonly string[]>) => {
      state.keys = unique([...state.keys, ...action.payload]);
    },
    allSelected: (state, action: PayloadAction<readonly string[]>) => {
      state.keys = unique(action.payload);
    },
    selectionCleared: (state) => {
      state.keys = [];
      state.anchor = null;
    },
    /** Keeps only the keys on screen. Returns the same state when nothing is dropped and the anchor stays. */
    selectionPruned: (state, action: PayloadAction<readonly string[]>) => {
      const onScreen = new Set(action.payload);
      const kept = state.keys.filter((key) => onScreen.has(key));
      const anchorKept = state.anchor !== null && onScreen.has(state.anchor);
      if (kept.length === state.keys.length && (state.anchor === null || anchorKept)) {
        return;
      }
      state.keys = kept;
      state.anchor = anchorKept ? state.anchor : null;
    },
  },
  extraReducers: (builder) => {
    builder.addCase(fetchEntries.fulfilled, (state, action) => {
      const listed = new Set(action.payload.entries.map((e) => e.key));
      const anchorGone = state.anchor !== null && !listed.has(state.anchor);
      if (!anchorGone && state.keys.every((key) => listed.has(key))) {
        return;
      }
      state.keys = state.keys.filter((key) => listed.has(key));
      if (anchorGone) {
        state.anchor = null;
      }
    });
  },
});

export const {
  selectionStarted,
  selectionEnded,
  keyToggled,
  rangeSelected,
  allSelected,
  selectionCleared,
  selectionPruned,
} = selectionSlice.actions;

export const selectionReducer = selectionSlice.reducer;
