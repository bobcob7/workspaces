import { createSlice, type PayloadAction, type WritableDraft } from "@reduxjs/toolkit";
import {
  toAppError,
  type AppError,
  type WikiCheckResult,
  type WikiConversation,
  type WikiConversationPage,
  type WikiGraphResult,
  type WikiLinksResult,
  type WikiMoveResult,
  type WikiPage,
  type WikiPageSummary,
  type WikiPutInput,
  type WikiProjectRef,
  type WikiPutResult,
  type WikiRemoveResult,
  type WikiScopeStatus,
  type WikiSearchResult,
} from "../../api";
import { createAppThunk } from "../../thunk";
import { noticeShown } from "../ui/uiSlice";
import type { WikiMode, WikiSort } from "./wikiTypes";

/** A graph read, with the request it answers so a stale answer is never shown. */
export interface WikiGraphView {
  readonly root: string | null;
  readonly depth: number | null;
  readonly result: WikiGraphResult;
}

/** The last search: its answer, or the error that replaced it. */
export interface WikiSearchView {
  readonly result: WikiSearchResult | null;
  readonly loading: boolean;
  readonly error: AppError | null;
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
  /** The conversations that read or cited each read page, by id. */
  readonly conversations: Readonly<Record<string, readonly WikiConversation[]>>;
  /** The wiki pages each workspace's conversation read or cited, by workspace id. */
  readonly conversationPages: Readonly<Record<string, readonly WikiConversationPage[]>>;
  /** The project each workspace's tag gives, by workspace id; null for none. */
  readonly projectByWorkspace: Readonly<Record<string, WikiProjectRef | null>>;
  /** The names of the registered projects, for the project autocomplete. */
  readonly projectNames: readonly string[];
  readonly mode: WikiMode;
  /** The page the graph centres on; null for the whole-wiki graph. */
  readonly graphRoot: string | null;
  readonly graph: WikiGraphView | null;
  readonly check: WikiCheckResult | null;
  readonly search: WikiSearchView;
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
  conversations: {},
  conversationPages: {},
  projectByWorkspace: {},
  projectNames: [],
  mode: "read",
  graphRoot: null,
  graph: null,
  check: null,
  search: { result: null, loading: false, error: null },
  warnings: [],
  error: null,
};

/** The fields of one search: the query, the scopes to search (none means all), and the order. */
export interface WikiSearchRequest {
  readonly query: string;
  readonly scopes: readonly string[];
  readonly sort: WikiSort;
}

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

/** Reads a page, its links and the conversations that used it. `reference` is a page's ref or its bare id. */
export const openPage = createAppThunk<
  { readonly page: WikiPage; readonly links: WikiLinksResult; readonly conversations: readonly WikiConversation[] },
  string
>("wiki/openPage", async (reference, { extra, rejectWithValue }) => {
  try {
    const [shown, links] = await Promise.all([extra.api.wikiShow(reference, null), extra.api.wikiLinks(reference, null)]);
    return { page: shown.page, links, conversations: shown.conversations };
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

/** Opens the page a `@wiki:` reference names, in read mode. */
export const openReference = createAppThunk<void, string>("wiki/openReference", async (reference, { dispatch }) => {
  const result = await dispatch(openPage(reference));
  if (openPage.fulfilled.match(result)) {
    dispatch(wikiLinkOpened({ id: result.payload.page.id }));
    return undefined;
  }
  dispatch(noticeShown({ severity: "error", message: `Could not open ${reference}` }));
  return undefined;
});

/** Searches the wiki with one query, scopes and order. */
export const runSearch = createAppThunk<WikiSearchResult, WikiSearchRequest>("wiki/runSearch", async (request, { extra, rejectWithValue }) => {
  try {
    return await extra.api.wikiSearch(request.query, request.scopes.length === 0 ? null : request.scopes, null, request.sort, null);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

/** Reads the wiki pages a workspace's conversation read or cited. */
export const loadConversationPages = createAppThunk<
  { readonly workspaceId: string; readonly pages: readonly WikiConversationPage[] },
  string
>("wiki/loadConversationPages", async (workspaceId, { extra, rejectWithValue }) => {
  try {
    const result = await extra.api.wikiConversations(workspaceId);
    return { workspaceId, pages: result.pages };
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

/** Reads a workspace's wiki project and the registered project names. */
export const loadProject = createAppThunk<
  { readonly workspaceId: string; readonly project: WikiProjectRef | null; readonly names: readonly string[] },
  string
>("wiki/loadProject", async (workspaceId, { extra, rejectWithValue }) => {
  try {
    const [scopes, listed] = await Promise.all([extra.api.wikiScopes(workspaceId), extra.api.wikiProjects()]);
    return { workspaceId, project: scopes.project, names: listed.projects.map((item) => item.name) };
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

export type WikiProjectMode = "set" | "clear" | "unset";

export interface WikiProjectChange {
  readonly workspaceId: string;
  /** The project to set; null for clear and inherit. */
  readonly project: string | null;
  /** `set` names a project, `clear` makes none, `unset` inherits the parent's again. */
  readonly mode: WikiProjectMode;
}

/** Changes a workspace's wiki project, then reads it again. */
export const setProject = createAppThunk<void, WikiProjectChange>("wiki/setProject", async (change, { extra, dispatch, rejectWithValue }) => {
  try {
    await extra.api.wikiProjectSet(change.workspaceId, change.project, change.mode);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
  await dispatch(loadProject(change.workspaceId));
  return undefined;
});

/** Records the `@wiki:` references a sent message cited, for a local workspace. */
export const citeWikiPages = createAppThunk<void, { readonly workspaceId: string; readonly refs: readonly string[] }>(
  "wiki/citeWikiPages",
  async ({ workspaceId, refs }, { extra, rejectWithValue }) => {
    try {
      await extra.api.wikiCite(workspaceId, refs);
      return undefined;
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
        const { page, links, conversations } = action.payload;
        state.pages[page.id] = page as WritableDraft<WikiPage>;
        state.links[page.id] = links as WritableDraft<WikiLinksResult>;
        state.conversations[page.id] = conversations as WritableDraft<WikiConversation>[];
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
      .addCase(loadConversationPages.fulfilled, (state, action) => {
        state.conversationPages[action.payload.workspaceId] = action.payload.pages as WritableDraft<WikiConversationPage>[];
      })
      .addCase(loadProject.fulfilled, (state, action) => {
        state.projectByWorkspace[action.payload.workspaceId] = action.payload.project as WritableDraft<WikiProjectRef> | null;
        state.projectNames = [...action.payload.names];
      })
      .addCase(runSearch.pending, (state) => {
        state.search = { result: state.search.result, loading: true, error: null };
      })
      .addCase(runSearch.fulfilled, (state, action) => {
        state.search = { result: action.payload as WritableDraft<WikiSearchResult>, loading: false, error: null };
        state.warnings = [...action.payload.warnings];
      })
      .addCase(runSearch.rejected, (state, action) => {
        state.search = { result: null, loading: false, error: action.payload ?? null };
      })
      .addCase(removePage.fulfilled, (state, action) => {
        const { removed } = action.payload;
        delete state.pages[removed.id];
        delete state.links[removed.id];
        delete state.conversations[removed.id];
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
