import { createAction, createSlice, type PayloadAction } from "@reduxjs/toolkit";
import {
  toAppError,
  type AddedUrl,
  type AppError,
  type AskPreflight,
  type AskStarted,
  type ConfiguredHost,
  type ListedProfile,
  type MergeStatus,
  type PullRequest,
  type ReviewPlan,
  type ReviewsView,
  type Started,
} from "../../api";
import type { RootState } from "../../store";
import { createAppThunk } from "../../thunk";
import { fetchEntries } from "../agents/agentsSlice";
import { noticeShown } from "../ui/uiSlice";
import {
  askDialogOpened,
  askDialogShown,
  askStartFailed,
  askStartSucceeded,
  recordAskTimings,
  sendAskQuestion,
  streamAsk,
  watchAskMarks,
} from "./askSlice";
import { noFilters, ownerRepo, type Involves, type PrFilters } from "./groups";

/** The reviewer profiles of one environment, as the Start dialog last read them. */
export interface StartProfiles {
  readonly environment: string;
  readonly items: readonly ListedProfile[];
  readonly error: AppError | null;
}

/** The Edit before starting dialog: the pull request and the plan being edited. */
export interface StartDialog {
  readonly key: string;
  readonly plan: ReviewPlan | null;
  readonly error: AppError | null;
  readonly profiles?: StartProfiles;
}

/** The Review a pull request drawer; its field keeps its own text. */
export interface AddDialog {
  readonly busy: boolean;
  readonly error: AppError | null;
}

export interface ReviewsState {
  readonly view: ReviewsView | null;
  readonly loading: boolean;
  readonly error: AppError | null;
  readonly selectedKey: string | null;
  readonly filter: string;
  /** Not persisted. */
  readonly filters: PrFilters;
  readonly watchedOpen: boolean;
  readonly startDialog: StartDialog | null;
  readonly addDialog: AddDialog | null;
  /** The default plan for each pull request, for the Review will run card. */
  readonly plans: Readonly<Record<string, ReviewPlan>>;
  /** Keys of pull requests with an action in flight. */
  readonly busy: readonly string[];
  /** Keys of pull requests whose Ask Claude agent is starting. */
  readonly asking: readonly string[];
  /** Whether the installed Claude Code can run Ask; null while unknown (the button stays enabled). */
  readonly preflight: AskPreflight | null;
}

const initialState: ReviewsState = {
  view: null,
  loading: false,
  error: null,
  selectedKey: null,
  filter: "",
  filters: noFilters,
  watchedOpen: false,
  startDialog: null,
  addDialog: null,
  plans: {},
  busy: [],
  asking: [],
  preflight: null,
};

const failed = (err: unknown, dispatch: (action: ReturnType<typeof noticeShown>) => unknown): AppError => {
  const error = toAppError(err);
  dispatch(noticeShown({ severity: "error", message: error.message }));
  return error;
};

/** Asks whether Ask can run here. A failure leaves it unknown. */
export const fetchAskPreflight = createAppThunk<AskPreflight, void>("reviews/askPreflight", async (_arg, { extra, rejectWithValue }) => {
  try {
    return await extra.api.askPreflight();
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

/** Reads the last check, joined with the latest agent listing. */
export const fetchReviews = createAppThunk<ReviewsView, void>(
  "reviews/fetch",
  async (_arg, { extra, rejectWithValue }) => {
    try {
      return await extra.api.reviewsView();
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
  { condition: (_arg, { getState }) => !getState().reviews.loading },
);

export const checkNow = createAppThunk<ReviewsView, void>("reviews/checkNow", async (_arg, { extra, dispatch, rejectWithValue }) => {
  try {
    return await extra.api.reviewsCheckNow();
  } catch (err: unknown) {
    return rejectWithValue(failed(err, dispatch));
  }
});

export const loadRepos = createAppThunk<ReviewsView, void>("reviews/loadRepos", async (_arg, { extra, dispatch, rejectWithValue }) => {
  try {
    return await extra.api.reviewsLoadRepos();
  } catch (err: unknown) {
    return rejectWithValue(failed(err, dispatch));
  }
});

export interface WatchChange {
  readonly repo: string;
  readonly watch: boolean;
  readonly autoReview: boolean;
  /** The environment its reviews run on; absent is "local". */
  readonly environment?: string;
}

/** The environment a repo's reviews run on: "local" unless it is watched on a remote. */
export const selectReviewEnvironment = (state: RootState, repo: string): string =>
  state.reviews.view?.repos.find((r) => r.id === repo)?.environment ?? "local";

// A failed save is shown inline by the row that made it (SaveStatus), so this does not also raise a notice.
export const setWatch = createAppThunk<ReviewsView, WatchChange>(
  "reviews/setWatch",
  async ({ repo, watch, autoReview, environment = "local" }, { extra, rejectWithValue }) => {
    try {
      return await extra.api.reviewsSetWatch(repo, watch, autoReview, environment);
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

export const setHosts = createAppThunk<ReviewsView, readonly ConfiguredHost[]>(
  "reviews/setHosts",
  async (hosts, { extra, dispatch, rejectWithValue }) => {
    try {
      return await extra.api.reviewsSetHosts(hosts);
    } catch (err: unknown) {
      return rejectWithValue(failed(err, dispatch));
    }
  },
);

export interface TokenChange {
  readonly host: string;
  readonly token: string;
}

export const setToken = createAppThunk<ReviewsView, TokenChange>(
  "reviews/setToken",
  async ({ host, token }, { extra, dispatch, rejectWithValue }) => {
    try {
      return await extra.api.reviewsSetToken(host, token);
    } catch (err: unknown) {
      return rejectWithValue(failed(err, dispatch));
    }
  },
);

export const dismissPr = createAppThunk<ReviewsView, PullRequest>(
  "reviews/dismiss",
  async (pr, { extra, dispatch, rejectWithValue }) => {
    try {
      return await extra.api.reviewsDismiss(pr.repo, pr.number, pr.headRefOid);
    } catch (err: unknown) {
      return rejectWithValue(failed(err, dispatch));
    }
  },
);

export const restorePr = createAppThunk<ReviewsView, PullRequest>(
  "reviews/restore",
  async (pr, { extra, dispatch, rejectWithValue }) => {
    try {
      return await extra.api.reviewsRestore(pr.repo, pr.number);
    } catch (err: unknown) {
      return rejectWithValue(failed(err, dispatch));
    }
  },
);

/** The plan Review would run now, with the Settings defaults. */
export const fetchPlan = createAppThunk<ReviewPlan, PullRequest>(
  "reviews/plan",
  async (pr, { extra, rejectWithValue }) => {
    try {
      return await extra.api.reviewsPlan(pr.repo, pr.number, pr.environment);
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

export const openStartDialog = createAppThunk<ReviewPlan, PullRequest>(
  "reviews/openStart",
  async (pr, { extra, rejectWithValue }) => {
    try {
      return await extra.api.reviewsPlan(pr.repo, pr.number, pr.environment);
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

/** Reads the reviewer profiles of the environment chosen in the Start dialog. */
export const fetchStartProfiles = createAppThunk<readonly ListedProfile[], string>(
  "reviews/startProfiles",
  async (environment, { extra, rejectWithValue }) => {
    try {
      return await extra.api.reviewsProfiles(environment);
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

export interface StartRequest {
  readonly pr: PullRequest;
  /** An edited plan; without one, the Settings defaults. */
  readonly plan?: ReviewPlan;
}

/** Starts a review (`ws claude`) and keeps the pull request selected. */
export const startReview = createAppThunk<Started, StartRequest>(
  "reviews/start",
  async ({ pr, plan }, { extra, dispatch, rejectWithValue }) => {
    try {
      const { environment } = pr;
      const planned = plan ?? (await extra.api.reviewsPlan(pr.repo, pr.number, environment));
      // A quick start never bypasses permissions on a remote, or on code whose settings aren't loaded.
      const unsafe = environment !== "local" || planned.isolated === true;
      const dropMode = plan === undefined && unsafe && planned.permissionMode === "bypassPermissions";
      const started = await extra.api.reviewsStart(dropMode ? { ...planned, permissionMode: "" } : planned);
      const message = started.already ? `${started.id} is already reviewing it` : `Started ${started.id}`;
      dispatch(noticeShown({ severity: started.already ? "info" : "success", message }));
      await dispatch(fetchEntries());
      void dispatch(fetchReviews());
      return started;
    } catch (err: unknown) {
      const error = toAppError(err);
      if (plan === undefined) {
        dispatch(noticeShown({ severity: "error", message: error.message }));
      }
      return rejectWithValue(error);
    }
  },
);

export interface AddUrlRequest {
  readonly url: string;
  readonly environment: string;
  readonly then: "review" | "options";
}

/** The pull request is in the view: show it, with nothing that could hide its row. */
const urlAdded = createAction<AddedUrl>("reviews/urlAdded");

/**
 * Adds the pull request a URL names, selects it, then does what ADR 0098
 * section 4 says for its state: review it, say why not, or open the options.
 */
export const addPrByUrl = createAppThunk<AddedUrl, AddUrlRequest>(
  "reviews/addUrl",
  async ({ url, environment, then }, { extra, dispatch, rejectWithValue }) => {
    let added: AddedUrl;
    try {
      added = await extra.api.reviewsAddUrl(url, environment);
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
    dispatch(urlAdded(added));
    dispatch(reviewsSlice.actions.reviewSelected(added.key));
    const pr = added.view.prs.find((p) => p.key === added.key);
    if (pr === undefined) {
      return added;
    }
    const about = `${ownerRepo(pr.repo)}#${pr.number}`;
    const say = (message: string): void => {
      dispatch(noticeShown({ severity: "info", message }));
    };
    if (then === "options") {
      void dispatch(openStartDialog(pr));
    } else if (pr.group === "reviewing") {
      say(`${about} is already being reviewed`);
    } else if (pr.group === "reviewed" && !pr.outOfDate) {
      say(`${about} is already reviewed at this commit`);
    } else if (added.state !== "open") {
      say(`${about} is ${added.state}, so no review was started`);
    } else {
      void dispatch(startReview({ pr }));
    }
    return added;
  },
  { condition: (_arg, { getState }) => getState().reviews.addDialog?.busy !== true },
);

/**
 * Opens the Ask dialog at once and starts the pull request's Q&A agent. The
 * user stays where they are: the dialog holds their question until the agent
 * is ready, then types it (or they open the agent from the dialog). A second
 * Ask for the same pull request while the first is starting does not start
 * another agent.
 */
export const askAboutPr = createAppThunk<AskStarted, PullRequest>(
  "reviews/ask",
  async (pr, { extra, dispatch, getState, rejectWithValue }) => {
    const about = `${ownerRepo(pr.repo)}#${pr.number}`;
    const t0 = Date.now();
    dispatch(askDialogOpened({ prKey: pr.key, about, t0 }));
    // The dialog may have closed, or been replaced by a newer Ask (even for this pull request), while the start was in flight.
    const showing = (): boolean => getState().ask.dialog?.marks.t0 === t0;
    const dialogVisible = (): boolean => showing() && getState().ask.dialog?.hidden === false;
    try {
      const started = await extra.api.reviewsAsk(pr.repo, pr.number);
      if (showing()) dispatch(askStartSucceeded({ started, at: Date.now() }));
      // Not awaited: the agent list refresh does not hold up the Ask.
      void dispatch(fetchEntries());
      const held = showing() ? (getState().ask.dialog?.held ?? null) : null;
      if (held !== null && started.session !== null) void dispatch(sendAskQuestion(held));
      void dispatch(recordAskTimings());
      if (started.session !== null) void dispatch(watchAskMarks());
      if (showing() && started.session !== null) void dispatch(streamAsk());
      // The dialog already shows the result: a toast would cover its Timings.
      if (!dialogVisible()) {
        dispatch(
          started.already
            ? noticeShown({ severity: "info", message: `${started.id} already answers questions about ${about}` })
            : noticeShown({ severity: "success", message: `Started ${started.id} to answer questions about ${about}` }),
        );
      }
      return started;
    } catch (err: unknown) {
      // The dialog shows the error itself (it reopens on failure); the toast is for when it is not there.
      if (showing()) {
        const error = toAppError(err);
        dispatch(askStartFailed(error));
        return rejectWithValue(error);
      }
      return rejectWithValue(failed(err, dispatch));
    }
  },
  {
    condition: (pr, { getState }) => {
      const dialog = getState().ask.dialog;
      return !(dialog?.prKey === pr.key && dialog.phase === "starting");
    },
  },
);

/** The Ask Claude button: shows the dialog again while this pull request's Ask is starting, else starts one. */
export const askClicked = createAppThunk<void, PullRequest>("reviews/askClicked", (pr, { dispatch, getState }) => {
  const dialog = getState().ask.dialog;
  if (dialog?.prKey === pr.key && dialog.phase === "starting") {
    dispatch(askDialogShown());
    return;
  }
  void dispatch(askAboutPr(pr));
});

const reviewsSlice = createSlice({
  name: "reviews",
  initialState,
  reducers: {
    reviewSelected: (state, action: PayloadAction<string | null>) => {
      state.selectedKey = action.payload;
    },
    filterChanged: (state, action: PayloadAction<string>) => {
      state.filter = action.payload;
    },
    authorFiltered: (state, action: PayloadAction<string | null>) => {
      state.filters = { ...state.filters, author: action.payload };
    },
    involvesFiltered: (state, action: PayloadAction<Involves>) => {
      state.filters = { ...state.filters, involves: action.payload };
    },
    mergeFiltered: (state, action: PayloadAction<MergeStatus | null>) => {
      state.filters = { ...state.filters, merge: action.payload };
    },
    filtersCleared: (state) => {
      state.filters = noFilters;
    },
    watchedOpened: (state) => {
      state.watchedOpen = true;
    },
    watchedClosed: (state) => {
      state.watchedOpen = false;
    },
    addDialogOpened: (state) => {
      state.addDialog = { busy: false, error: null };
    },
    addDialogClosed: (state) => {
      state.addDialog = null;
    },
    startDialogClosed: (state) => {
      state.startDialog = null;
    },
  },
  extraReducers: (builder) => {
    const setView = (state: ReviewsState, action: PayloadAction<ReviewsView>): ReviewsState => ({
      ...state,
      view: action.payload,
    });
    builder
      .addCase(urlAdded, (state, action): ReviewsState => ({
        ...state,
        view: action.payload.view,
        filter: "",
        filters: noFilters,
        addDialog: null,
      }))
      .addCase(addPrByUrl.pending, (state) => {
        state.addDialog = { busy: true, error: null };
      })
      .addCase(addPrByUrl.rejected, (state, action) => {
        if (state.addDialog !== null) {
          state.addDialog = {
            busy: false,
            error: action.payload ?? { code: "internal", message: action.error.message ?? "failed" },
          };
        }
      })
      .addCase(fetchReviews.pending, (state) => {
        state.loading = true;
      })
      .addCase(fetchReviews.fulfilled, (state, action): ReviewsState => ({
        ...state,
        loading: false,
        error: null,
        view: action.payload,
      }))
      .addCase(fetchReviews.rejected, (state, action) => {
        state.loading = false;
        state.error = action.payload ?? { code: "internal", message: action.error.message ?? "reading reviews failed" };
      })
      .addCase(checkNow.fulfilled, setView)
      .addCase(loadRepos.fulfilled, setView)
      .addCase(setWatch.fulfilled, setView)
      .addCase(setHosts.fulfilled, setView)
      .addCase(setToken.fulfilled, setView)
      .addCase(dismissPr.fulfilled, setView)
      .addCase(restorePr.fulfilled, setView)
      .addCase(fetchPlan.fulfilled, (state, action): ReviewsState => ({
        ...state,
        plans: { ...state.plans, [action.meta.arg.key]: action.payload },
      }))
      .addCase(openStartDialog.pending, (state, action) => {
        state.startDialog = { key: action.meta.arg.key, plan: null, error: null };
      })
      .addCase(openStartDialog.fulfilled, (state, action): ReviewsState =>
        state.startDialog?.key === action.meta.arg.key
          ? { ...state, startDialog: { key: action.meta.arg.key, plan: action.payload, error: null } }
          : state,
      )
      .addCase(openStartDialog.rejected, (state, action) => {
        if (state.startDialog?.key === action.meta.arg.key) {
          state.startDialog = {
            key: action.meta.arg.key,
            plan: null,
            error: action.payload ?? { code: "internal", message: action.error.message ?? "failed" },
          };
        }
      })
      .addCase(fetchStartProfiles.fulfilled, (state, action) =>
        state.startDialog === null
          ? state
          : { ...state, startDialog: { ...state.startDialog, profiles: { environment: action.meta.arg, items: action.payload, error: null } } },
      )
      .addCase(fetchStartProfiles.rejected, (state, action) =>
        state.startDialog === null
          ? state
          : {
              ...state,
              startDialog: {
                ...state.startDialog,
                profiles: {
                  environment: action.meta.arg,
                  items: [],
                  error: action.payload ?? { code: "internal", message: action.error.message ?? "failed" },
                },
              },
            },
      )
      .addCase(startReview.pending, (state, action) => {
        state.busy = [...state.busy, action.meta.arg.pr.key];
        if (state.startDialog !== null) {
          state.startDialog = { ...state.startDialog, error: null };
        }
      })
      .addCase(startReview.fulfilled, (state, action) => {
        state.busy = state.busy.filter((key) => key !== action.meta.arg.pr.key);
        state.selectedKey = action.meta.arg.pr.key;
        state.startDialog = null;
      })
      .addCase(startReview.rejected, (state, action) => {
        state.busy = state.busy.filter((key) => key !== action.meta.arg.pr.key);
        if (state.startDialog?.key === action.meta.arg.pr.key) {
          state.startDialog = {
            ...state.startDialog,
            error: action.payload ?? { code: "internal", message: action.error.message ?? "failed" },
          };
        }
      })
      .addCase(fetchAskPreflight.fulfilled, (state, action) => {
        state.preflight = action.payload;
      })
      .addCase(askAboutPr.pending, (state, action) => {
        state.asking = [...state.asking, action.meta.arg.key];
      })
      .addCase(askAboutPr.fulfilled, (state, action) => {
        state.asking = state.asking.filter((key) => key !== action.meta.arg.key);
      })
      .addCase(askAboutPr.rejected, (state, action) => {
        state.asking = state.asking.filter((key) => key !== action.meta.arg.key);
      });
  },
});

export const {
  reviewSelected,
  filterChanged,
  authorFiltered,
  involvesFiltered,
  mergeFiltered,
  filtersCleared,
  watchedOpened,
  watchedClosed,
  addDialogOpened,
  addDialogClosed,
  startDialogClosed,
} = reviewsSlice.actions;
export const reviewsReducer = reviewsSlice.reducer;
