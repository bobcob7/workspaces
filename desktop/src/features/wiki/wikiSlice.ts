import { createSlice, type PayloadAction, type WritableDraft } from "@reduxjs/toolkit";
import {
  toAppError,
  type AppError,
  type WikiCheckResult,
  type WikiGraphResult,
  type WikiLinksResult,
  type WikiMoveResult,
  type WikiPage,
  type WikiPageSummary,
  type WikiPutInput,
  type WikiPutResult,
  type WikiRemoveResult,
  type WikiScopeStatus,
} from "../../api";
import { createAppThunk } from "../../thunk";
import { noticeShown } from "../ui/uiSlice";
import type { WikiMode } from "./wikiTypes";

/** A graph read, with the request it answers so a stale answer is never shown. */
export interface WikiGraphView {
  readonly root: string | null;
  readonly depth: number | null;
  readonly result: WikiGraphResult;
}

export interface WikiState {
  readonly scopes: readonly WikiScopeStatus[];
  /** The scope the sidebar shows, null until the scopes load. */
  readonly scope: string | null;
  readonly pagesByScope: Readonly<Record<string, readonly WikiPageSummary[]>>;
  /** The page id the detail pane shows. */
  readonly selected: string | null;
  /** Pages the detail pane has read, by id. */
  readonly pages: Readonly<Record<string, WikiPage>>;
  /** Each read page's links, by id; the Markdown view renders its links from these. */
  readonly links: Readonly<Record<string, WikiLinksResult>>;
  readonly mode: WikiMode;
  /** The page the graph centres on; null for the whole-wiki graph. */
  readonly graphRoot: string | null;
  readonly graph: WikiGraphView | null;
  readonly check: WikiCheckResult | null;
  readonly warnings: readonly string[];
  readonly error: AppError | null;
}

const initialState: WikiState = {
  scopes: [],
  scope: null,
  pagesByScope: {},
  selected: null,
  pages: {},
  links: {},
  mode: "read",
  graphRoot: null,
  graph: null,
  check: null,
  warnings: [],
  error: null,
};

export const loadScopes = createAppThunk<{ readonly scopes: readonly WikiScopeStatus[]; readonly warnings: readonly string[] }, void>(
  "wiki/loadScopes",
  async (_, { extra, rejectWithValue }) => {
    try {
      const result = await extra.api.wikiScopes(null);
      return { scopes: result.scopes, warnings: result.warnings };
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

export const loadPages = createAppThunk<{ readonly scope: string; readonly pages: readonly WikiPageSummary[]; readonly warnings: readonly string[] }, string>(
  "wiki/loadPages",
  async (scope, { extra, rejectWithValue }) => {
    try {
      const result = await extra.api.wikiList(scope, null, null, null);
      return { scope, pages: result.pages, warnings: result.warnings };
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

/** Reads a page and its links. `reference` is a page's ref or its bare id. */
export const openPage = createAppThunk<{ readonly page: WikiPage; readonly links: WikiLinksResult }, string>(
  "wiki/openPage",
  async (reference, { extra, rejectWithValue }) => {
    try {
      const [shown, links] = await Promise.all([extra.api.wikiShow(reference, null), extra.api.wikiLinks(reference, null)]);
      return { page: shown.page, links };
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

export const loadGraph = createAppThunk<WikiGraphResult, { readonly root: string | null; readonly depth: number | null }>(
  "wiki/loadGraph",
  async ({ root, depth }, { extra, rejectWithValue }) => {
    try {
      return await extra.api.wikiGraph(null, root, depth, null, null);
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

export const loadCheck = createAppThunk<WikiCheckResult, void>("wiki/loadCheck", async (_, { extra, rejectWithValue }) => {
  try {
    return await extra.api.wikiCheck(null, null);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

export const syncGlobal = createAppThunk<void, void>("wiki/syncGlobal", async (_, { extra, dispatch, rejectWithValue }) => {
  try {
    const result = await extra.api.wikiSync();
    dispatch(noticeShown({ severity: "success", message: `Synced ${result.pages} global pages` }));
    await dispatch(loadScopes());
    return undefined;
  } catch (err: unknown) {
    const error = toAppError(err);
    dispatch(noticeShown({ severity: "error", message: error.message }));
    return rejectWithValue(error);
  }
});

export const savePage = createAppThunk<WikiPutResult, WikiPutInput>("wiki/savePage", async (input, { extra, dispatch, rejectWithValue }) => {
  try {
    const result = await extra.api.wikiPut(input, null);
    await dispatch(openPage(result.page.id));
    return result;
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

export const movePage = createAppThunk<WikiMoveResult, { readonly page: WikiPage; readonly newPath: string; readonly rewrite: boolean }>(
  "wiki/movePage",
  async ({ page, newPath, rewrite }, { extra, dispatch, rejectWithValue }) => {
    try {
      const result = await extra.api.wikiMove(page.id, newPath, page.etag, rewrite, null);
      await dispatch(openPage(result.page.id));
      return result;
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

export const removePage = createAppThunk<WikiRemoveResult, WikiPage>("wiki/removePage", async (page, { extra, rejectWithValue }) => {
  try {
    return await extra.api.wikiRemove(page.id, page.etag, null);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

/** Drops a scope's cached list so the sidebar reads it again. */
const forgetScope = (state: WritableDraft<WikiState>, scope: string): void => {
  state.pagesByScope = Object.fromEntries(Object.entries(state.pagesByScope).filter(([name]) => name !== scope));
};

const showWrittenPage = (state: WritableDraft<WikiState>, page: WikiPage, warnings: readonly string[]): void => {
  state.pages[page.id] = page as WritableDraft<WikiPage>;
  state.selected = page.id;
  state.mode = "read";
  state.warnings = [...warnings];
  state.error = null;
  forgetScope(state, page.scope);
};

const wikiSlice = createSlice({
  name: "wiki",
  initialState,
  reducers: {
    /** Shows the page a wiki link names, in read mode. */
    wikiLinkOpened: (state, action: PayloadAction<{ readonly id: string }>) => {
      state.selected = action.payload.id;
      state.mode = "read";
    },
    wikiModeChosen: (state, action: PayloadAction<WikiMode>) => {
      state.mode = action.payload;
      state.graphRoot = null;
    },
    /** Shows the graph centred on one page. */
    wikiPageGraphChosen: (state, action: PayloadAction<string>) => {
      state.graphRoot = action.payload;
      state.mode = "graph";
    },
    wikiScopeChosen: (state, action: PayloadAction<string>) => {
      state.scope = action.payload;
      state.selected = null;
      state.mode = "read";
    },
    /** A tree row was picked: the detail pane shows that page, or nothing for null. */
    pageSelected: (state, action: PayloadAction<string | null>) => {
      state.selected = action.payload;
      state.mode = "read";
    },
  },
  extraReducers: (builder) => {
    builder
      .addCase(loadScopes.fulfilled, (state, action) => {
        state.scopes = [...action.payload.scopes];
        state.scope = state.scope ?? action.payload.scopes[0]?.scope ?? null;
        state.warnings = [...action.payload.warnings];
        state.error = null;
      })
      .addCase(loadScopes.rejected, (state, action) => {
        state.error = action.payload ?? null;
      })
      .addCase(loadPages.fulfilled, (state, action) => {
        state.pagesByScope[action.payload.scope] = [...action.payload.pages] as WritableDraft<WikiPageSummary>[];
        state.warnings = [...action.payload.warnings];
        state.error = null;
      })
      .addCase(loadPages.rejected, (state, action) => {
        state.error = action.payload ?? null;
      })
      .addCase(openPage.fulfilled, (state, action) => {
        const { page, links } = action.payload;
        state.pages[page.id] = page as WritableDraft<WikiPage>;
        state.links[page.id] = links as WritableDraft<WikiLinksResult>;
        state.warnings = [...links.warnings];
        state.error = null;
      })
      .addCase(openPage.rejected, (state, action) => {
        state.error = action.payload ?? null;
      })
      .addCase(savePage.fulfilled, (state, action) => {
        showWrittenPage(state, action.payload.page, action.payload.warnings);
      })
      .addCase(movePage.fulfilled, (state, action) => {
        showWrittenPage(state, action.payload.page, action.payload.warnings);
      })
      .addCase(loadGraph.fulfilled, (state, action) => {
        state.graph = { root: action.meta.arg.root, depth: action.meta.arg.depth, result: action.payload as WritableDraft<WikiGraphResult> };
        state.warnings = [...action.payload.warnings];
        state.error = null;
      })
      .addCase(loadGraph.rejected, (state, action) => {
        state.error = action.payload ?? null;
      })
      .addCase(loadCheck.fulfilled, (state, action) => {
        state.check = action.payload as WritableDraft<WikiCheckResult>;
        state.warnings = [...action.payload.warnings];
        state.error = null;
      })
      .addCase(loadCheck.rejected, (state, action) => {
        state.error = action.payload ?? null;
      })
      .addCase(removePage.fulfilled, (state, action) => {
        const { removed } = action.payload;
        delete state.pages[removed.id];
        delete state.links[removed.id];
        if (state.selected === removed.id) {
          state.selected = null;
        }
        state.mode = "read";
        state.warnings = [...action.payload.warnings];
        state.error = null;
        forgetScope(state, removed.scope);
      });
  },
});

export const { wikiLinkOpened, wikiModeChosen, wikiPageGraphChosen, wikiScopeChosen, pageSelected } = wikiSlice.actions;
export const wikiReducer = wikiSlice.reducer;
