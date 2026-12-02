import { createRefreshQueue } from "../../refetch";
import { createAction, createSlice, type PayloadAction } from "@reduxjs/toolkit";
import { toAppError, type AppError, type Artifact, type ArtifactSummary } from "../../api";
import type { RootState } from "../../store";
import { createAppThunk } from "../../thunk";
import { noticeShown } from "../ui/uiSlice";
import { failureMessage, uploadFiles } from "./upload";

export type ArtifactFilter = "all" | "image" | "markdown" | "text";

export interface ArtifactsState {
  items: ArtifactSummary[];
  readonly loading: boolean;
  /** A load was asked for while another was in flight: the next one starts when that one ends. */
  readonly refreshQueued: boolean;
  readonly error: AppError | null;
  warnings: string[];
  readonly filter: ArtifactFilter;
  readonly search: string;
  readonly selected: string | null;
  /** The revision a link asked to show for the selected artifact, null for the latest (ADR 0084). */
  readonly requestedRev: number | null;
  /** Counts link opens, so opening the same link again shows its revision again even when the artifact and revision are unchanged. */
  readonly linkNonce: number;
  /** When the last load started (ms since the epoch), so references can throttle their refetches. */
  readonly loadStartedAt: number | null;
  /** Whether the list has loaded once, so a missing id means "not in the store". */
  readonly loaded: boolean;
  /** Files being uploaded, one row each until their batch settles. `done` counts the batch's files that have settled. */
  uploads: UploadRow[];
  /** Why the last upload failed for some files, shown inline until the next upload starts. */
  readonly uploadError: string | null;
}

/** A file in an upload batch: `batch` is the upload's request id; `done` of `total` files are settled. */
export interface UploadRow {
  readonly batch: string;
  readonly name: string;
  readonly total: number;
  done: number;
}

/** An in-app link to an artifact, and the revision it names. */
export interface ArtifactLink {
  readonly id: string;
  readonly rev: number | null;
}

const initialState: ArtifactsState = {
  items: [],
  loading: false,
  refreshQueued: false,
  error: null,
  warnings: [],
  filter: "all",
  search: "",
  selected: null,
  requestedRev: null,
  linkNonce: 0,
  loadStartedAt: null,
  loaded: false,
  uploads: [],
  uploadError: null,
};

/** Records why an upload failed, for the inline message in the list. */
const uploadFailed = createAction<string>("artifacts/uploadFailed");

/** One more file of the upload batch with this request id has settled. */
const uploadFileSettled = createAction<string>("artifacts/uploadFileSettled");

const queue = createRefreshQueue<RootState>("artifacts", (state) => state.artifacts.refreshQueued);

export const loadArtifacts = createAppThunk<readonly ArtifactSummary[], void>(
  "artifacts/load",
  async (_, { extra, getState, dispatch, rejectWithValue }) => {
    try {
      // A change made while this load ran may be missing from it: load again (bounded, see fetchWithFollowUps).
      return await queue.run(() => extra.api.artifactList(null, null), { getState, dispatch }, () => void dispatch(loadArtifacts()));
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
  { condition: (_, { getState }) => !getState().artifacts.loading, dispatchConditionRejection: true },
);

/** Uploads files, then loads the list again, even when a file fails. Resolves to the artifacts made, which stay when a later file fails. */
export const uploadArtifacts = createAppThunk<readonly Artifact[], readonly File[]>(
  "artifacts/upload",
  async (files, { extra, dispatch, requestId, rejectWithValue }) => {
    try {
      const { stored, failures } = await uploadFiles(files, extra.api, () => dispatch(uploadFileSettled(requestId)));
      if (failures.length > 0) {
        const message = failureMessage(failures);
        dispatch(uploadFailed(message));
        dispatch(noticeShown({ severity: "error", message }));
      }
      return stored;
    } catch (err: unknown) {
      const error = toAppError(err);
      dispatch(uploadFailed(error.message));
      dispatch(noticeShown({ severity: "error", message: error.message }));
      return rejectWithValue(error);
    } finally {
      await dispatch(loadArtifacts());
    }
  },
);

export const removeArtifact = createAppThunk<string, string>(
  "artifacts/remove",
  async (id, { extra, dispatch, rejectWithValue }) => {
    try {
      await extra.api.artifactRemove(id);
      return id;
    } catch (err: unknown) {
      const error = toAppError(err);
      dispatch(noticeShown({ severity: "error", message: error.message }));
      return rejectWithValue(error);
    }
  },
);

const artifactsSlice = createSlice({
  name: "artifacts",
  initialState,
  reducers: {
    artifactFilterChosen: (state, action: PayloadAction<ArtifactFilter>) => {
      state.filter = action.payload;
    },
    artifactSearchChanged: (state, action: PayloadAction<string>) => {
      state.search = action.payload;
    },
    artifactSelected: (state, action: PayloadAction<string | null>) => {
      state.selected = action.payload;
      state.requestedRev = null;
    },
    /** Shows an artifact a conversation linked to, at the revision it named. */
    artifactLinkOpened: (state, action: PayloadAction<ArtifactLink>) => {
      state.selected = action.payload.id;
      state.requestedRev = action.payload.rev;
      state.linkNonce += 1;
    },
  },
  extraReducers: (builder) => {
    builder
      .addCase(loadArtifacts.pending, (state) => {
        state.loading = true;
        state.loadStartedAt = Date.now();
        state.error = null;
      })
      .addCase(loadArtifacts.fulfilled, (state, action) => {
        state.loading = false;
        state.loaded = true;
        state.items = [...action.payload];
      })
      .addCase(loadArtifacts.rejected, (state, action) => {
        if (action.meta.condition === true) {
          return;
        }
        state.loading = false;
        state.error = action.payload ?? null;
      })
      .addCase(uploadArtifacts.pending, (state, action) => {
        state.uploadError = null;
        const batch = action.meta.requestId;
        const total = action.meta.arg.length;
        state.uploads = [...state.uploads, ...action.meta.arg.map((file) => ({ batch, name: file.name, total, done: 0 }))];
      })
      .addCase(uploadFailed, (state, action) => {
        state.uploadError = action.payload;
      })
      .addCase(uploadFileSettled, (state, action) => {
        for (const upload of state.uploads) {
          if (upload.batch === action.payload) {
            upload.done += 1;
          }
        }
      })
      .addCase(uploadArtifacts.fulfilled, (state, action) => {
        state.uploads = state.uploads.filter((upload) => upload.batch !== action.meta.requestId);
        state.selected = action.payload.at(-1)?.id ?? state.selected;
      })
      .addCase(uploadArtifacts.rejected, (state, action) => {
        state.uploads = state.uploads.filter((upload) => upload.batch !== action.meta.requestId);
      })
      .addCase(removeArtifact.fulfilled, (state, action) => {
        state.items = state.items.filter((item) => item.id !== action.payload);
        state.selected = state.selected === action.payload ? null : state.selected;
      });
    queue.addCases(builder, loadArtifacts);
  },
});

export const { artifactFilterChosen, artifactSearchChanged, artifactSelected, artifactLinkOpened } = artifactsSlice.actions;
export const { refreshStarted } = queue;
export const artifactsReducer = artifactsSlice.reducer;
