import { createSlice, type PayloadAction, type UnknownAction, type WritableDraft } from "@reduxjs/toolkit";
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
  /** The workspace the pane reads as: its repo scopes (and uncommitted pages) show. Null reads with no workspace. */
  readonly workspace: string | null;
  /** True once a workspace, or None, was chosen (or a conversation link opened one): the live-workspace default then never applies. */
  readonly workspaceChosen: boolean;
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
  /** True while a global sync runs: its Sync button shows loading. */
  readonly syncing: boolean;
  /** True while a refresh re-reads the scopes and the selected scope's pages: its button shows loading. */
  readonly refreshing: boolean;
  /** The newest request id per read slice (search, graph, page, or one scope's list); older answers are ignored. */
  readonly requests: Readonly<Record<string, string>>;
  /** Whether the open editor has unsaved changes; the navigation guard holds a leave while this is true. */
  readonly editorDirty: boolean;
  /** A section, mode, scope or page change the guard held because the editor is dirty; null when none waits. */
  readonly heldNavigation: UnknownAction | null;
}

const initialState: WikiState = {
  workspace: null,
  workspaceChosen: false,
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
  syncing: false,
  refreshing: false,
  requests: {},
  editorDirty: false,
  heldNavigation: null,
};

/** The fields of one search: the query, the scopes to search (none means all), and the order. */
export interface WikiSearchRequest {
  readonly query: string;
  readonly scopes: readonly string[];
  readonly sort: WikiSort;
}

const searchSlice = "search";
const graphSlice = "graph";
const pageSlice = "page";
const pagesSlice = (scope: string): string => `pages:${scope}`;

/** The write is saved, but the view it feeds could not be read again. */
const staleViewNotice = { severity: "error", message: "Saved, but the view could not be reloaded and may be stale." } as const;

/** Links that could not be read: the page still opens, with no links and a warning. */
const unreadableLinks = (page: WikiPageSummary, cause: unknown): WikiLinksResult => ({
  page,
  outgoing: [],
  backlinks: [],
  warnings: [`Links for this page could not be loaded: ${toAppError(cause).message}`],
});

export const loadScopes = createAppThunk<
  { readonly workspace: string | null; readonly scopes: readonly WikiScopeStatus[]; readonly warnings: readonly string[] },
  void
>(
  "wiki/loadScopes",
  async (_, { extra, getState, rejectWithValue }) => {
    const workspace = getState().wiki.workspace;
    try {
      const result = await extra.api.wikiScopes(workspace);
      return { workspace, scopes: result.scopes, warnings: result.warnings };
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

export const loadPages = createAppThunk<
  { readonly workspace: string | null; readonly scope: string; readonly pages: readonly WikiPageSummary[]; readonly warnings: readonly string[] },
  string
>(
  "wiki/loadPages",
  async (scope, { extra, getState, rejectWithValue }) => {
    const workspace = getState().wiki.workspace;
    try {
      const result = await extra.api.wikiList(scope, null, null, workspace);
      return { workspace, scope, pages: result.pages, warnings: result.warnings };
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

/** Reads a page, its links and the conversations that used it. `reference` is a page's ref or its bare id. */
export const openPage = createAppThunk<
  { readonly page: WikiPage; readonly links: WikiLinksResult; readonly conversations: readonly WikiConversation[] },
  string
>("wiki/openPage", async (reference, { extra, getState, rejectWithValue }) => {
  const workspace = getState().wiki.workspace;
  const [shown, links] = await Promise.allSettled([extra.api.wikiShow(reference, workspace), extra.api.wikiLinks(reference, workspace)]);
  if (shown.status === "rejected") {
    return rejectWithValue(toAppError(shown.reason));
  }
  const readLinks = links.status === "fulfilled" ? links.value : unreadableLinks(shown.value.page, links.reason);
  return { page: shown.value.page, links: readLinks, conversations: shown.value.conversations };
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
export const runSearch = createAppThunk<WikiSearchResult, WikiSearchRequest>("wiki/runSearch", async (request, { extra, getState, rejectWithValue }) => {
  try {
    return await extra.api.wikiSearch(request.query, request.scopes.length === 0 ? null : request.scopes, null, request.sort, getState().wiki.workspace);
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

/** Reads a workspace's wiki project and the registered project names; the names are empty if only they fail. */
export const loadProject = createAppThunk<
  { readonly workspaceId: string; readonly project: WikiProjectRef | null; readonly names: readonly string[] },
  string
>("wiki/loadProject", async (workspaceId, { extra, dispatch, rejectWithValue }) => {
  const [scopes, listed] = await Promise.allSettled([extra.api.wikiScopes(workspaceId), extra.api.wikiProjects()]);
  if (scopes.status === "rejected") {
    return rejectWithValue(toAppError(scopes.reason));
  }
  if (listed.status === "rejected") {
    dispatch(noticeShown({ severity: "error", message: "Could not load the project names." }));
    return { workspaceId, project: scopes.value.project, names: [] };
  }
  return { workspaceId, project: scopes.value.project, names: listed.value.projects.map((item) => item.name) };
});

export type WikiProjectMode = "set" | "clear" | "unset";

export interface WikiProjectChange {
  readonly workspaceId: string;
  /** The project to set; null for clear and inherit. */
  readonly project: string | null;
  /** `set` names a project, `clear` makes none, `unset` inherits the parent's again. */
  readonly mode: WikiProjectMode;
}

/** Changes a workspace's wiki project, then reads it again. `refreshed` is false when the change saved but the read failed. */
export const setProject = createAppThunk<{ readonly refreshed: boolean }, WikiProjectChange>(
  "wiki/setProject",
  async (change, { extra, dispatch, rejectWithValue }) => {
    try {
      await extra.api.wikiProjectSet(change.workspaceId, change.project, change.mode);
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
    const refreshed = loadProject.fulfilled.match(await dispatch(loadProject(change.workspaceId)));
    if (!refreshed) {
      dispatch(noticeShown(staleViewNotice));
    }
    return { refreshed };
  },
);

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
  async ({ root, depth }, { extra, getState, rejectWithValue }) => {
    try {
      return await extra.api.wikiGraph(null, root, depth, null, getState().wiki.workspace);
    } catch (err: unknown) {
      return rejectWithValue(toAppError(err));
    }
  },
);

export const loadCheck = createAppThunk<WikiCheckResult, void>("wiki/loadCheck", async (_, { extra, getState, rejectWithValue }) => {
  try {
    return await extra.api.wikiCheck(null, getState().wiki.workspace);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

/** One sync toast at a time: running, then done or failed, each replacing the last. */
const syncNoticeKey = "wiki-sync";

export const syncGlobal = createAppThunk<void, void>("wiki/syncGlobal", async (_, { extra, dispatch, rejectWithValue }) => {
  dispatch(noticeShown({ severity: "info", message: "Syncing global pages…", key: syncNoticeKey }));
  try {
    const result = await extra.api.wikiSync();
    dispatch(noticeShown({ severity: "success", message: `Synced ${result.pages} global pages`, key: syncNoticeKey }));
    await dispatch(loadScopes());
    return undefined;
  } catch (err: unknown) {
    const error = toAppError(err);
    dispatch(
      noticeShown({
        severity: "error",
        message: error.message,
        key: syncNoticeKey,
        action: { label: "Retry", command: { kind: "syncGlobal", target: "global" } },
      }),
    );
    return rejectWithValue(error);
  }
});

const refreshNoticeKey = "wiki-refresh";

/**
 * Reads the wiki again, for pages written outside the app: the scopes, then the selected scope's pages, then drops
 * the other scopes' cached lists so they read again when opened. The old lists stay on screen until the new ones
 * arrive, and a failed read keeps them, shows the error and leaves the caches alone.
 */
export const refreshWiki = createAppThunk<void, void>("wiki/refreshWiki", async (_, { dispatch, getState, rejectWithValue }) => {
  let failure: AppError | undefined;
  const scopes = await dispatch(loadScopes());
  if (loadScopes.rejected.match(scopes)) {
    failure = scopes.payload ?? toAppError(scopes.error);
  }
  const scope = getState().wiki.scope;
  if (failure === undefined && scope !== null) {
    const pages = await dispatch(loadPages(scope));
    if (loadPages.rejected.match(pages)) {
      failure = pages.payload ?? toAppError(pages.error);
    }
  }
  if (failure !== undefined) {
    dispatch(noticeShown({ severity: "error", message: `Couldn't refresh the wiki: ${failure.message}`, key: refreshNoticeKey }));
    return rejectWithValue(failure);
  }
  dispatch(wikiPagesInvalidated(scope ?? undefined));
  return undefined;
});

/** A save's result; `refreshed` is false when the page was saved but could not be read again. */
export type WikiSavedPage = WikiPutResult & { readonly refreshed: boolean };

export const savePage = createAppThunk<WikiSavedPage, WikiPutInput>("wiki/savePage", async (input, { extra, getState, dispatch, rejectWithValue }) => {
  let result: WikiPutResult;
  try {
    result = await extra.api.wikiPut(input, getState().wiki.workspace);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
  const refreshed = openPage.fulfilled.match(await dispatch(openPage(result.page.id)));
  if (!refreshed) {
    dispatch(noticeShown(staleViewNotice));
  }
  return { ...result, refreshed };
});

export const movePage = createAppThunk<
  WikiMoveResult & { readonly refreshed: boolean },
  { readonly page: WikiPage; readonly newPath: string; readonly rewrite: boolean }
>("wiki/movePage", async ({ page, newPath, rewrite }, { extra, getState, dispatch, rejectWithValue }) => {
  let result: WikiMoveResult;
  try {
    result = await extra.api.wikiMove(page.id, newPath, page.etag, rewrite, getState().wiki.workspace);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
  const refreshed = openPage.fulfilled.match(await dispatch(openPage(result.page.id)));
  if (!refreshed) {
    dispatch(noticeShown(staleViewNotice));
  }
  return { ...result, refreshed };
});

export const removePage = createAppThunk<WikiRemoveResult, WikiPage>("wiki/removePage", async (page, { extra, getState, rejectWithValue }) => {
  try {
    return await extra.api.wikiRemove(page.id, page.etag, getState().wiki.workspace);
  } catch (err: unknown) {
    return rejectWithValue(toAppError(err));
  }
});

/** Drops a scope's cached list so the sidebar reads it again. */
const forgetScope = (state: WritableDraft<WikiState>, scope: string): void => {
  state.pagesByScope = Object.fromEntries(Object.entries(state.pagesByScope).filter(([name]) => name !== scope));
};

/** Records the request a slice now waits for; answers to any earlier request are ignored. */
const claim = (state: WritableDraft<WikiState>, slice: string, requestId: string): void => {
  state.requests[slice] = requestId;
};

/** True unless a newer request has claimed the slice since this one began. */
const isLatest = (state: WritableDraft<WikiState>, slice: string, requestId: string): boolean =>
  state.requests[slice] === undefined || state.requests[slice] === requestId;

const showWrittenPage = (state: WritableDraft<WikiState>, page: WikiPage, warnings: readonly string[]): void => {
  state.pages[page.id] = page as WritableDraft<WikiPage>;
  state.selected = page.id;
  state.mode = "read";
  state.warnings = [...warnings];
  state.error = null;
  forgetScope(state, page.scope);
};

/** Reads as another workspace: everything read for the old one (ids and repo scopes differ per checkout) is dropped. */
const switchWorkspace = (state: WritableDraft<WikiState>, workspace: string | null): void => {
  state.workspace = workspace;
  state.scopes = [];
  state.scope = null;
  state.pagesByScope = {};
  state.selected = null;
  state.pages = {};
  state.links = {};
  state.conversations = {};
  state.graph = null;
  state.graphRoot = null;
  state.check = null;
  state.search = { result: null, loading: false, error: null };
  state.warnings = [];
  state.error = null;
  state.mode = "read";
};

const wikiSlice = createSlice({
  name: "wiki",
  initialState,
  reducers: {
    /** Shows the page a wiki link names, in read mode. */
    wikiLinkOpened: (state, action: PayloadAction<{ readonly id: string; readonly workspaceId?: string }>) => {
      const { id, workspaceId } = action.payload;
      if (workspaceId !== undefined) {
        state.workspaceChosen = true;
        if (workspaceId !== state.workspace) {
          switchWorkspace(state, workspaceId);
        }
      }
      state.selected = id;
      state.mode = "read";
    },
    /** Reads the wiki as a workspace (its repo scopes show), or with none for null. */
    wikiWorkspaceChosen: (state, action: PayloadAction<string | null>) => {
      state.workspaceChosen = true;
      if (action.payload !== state.workspace) {
        switchWorkspace(state, action.payload);
      }
    },
    /** Reads as a live workspace when none was ever chosen; an explicit choice, None included, is never overridden. */
    wikiWorkspaceDefaulted: (state, action: PayloadAction<string>) => {
      if (!state.workspaceChosen) {
        state.workspaceChosen = true;
        switchWorkspace(state, action.payload);
      }
    },
    /** Drops the cached page lists so they read again; `keep` names a scope whose fresh list stays. */
    wikiPagesInvalidated: (state, action: PayloadAction<string | undefined>) => {
      const keep = action.payload;
      state.pagesByScope = Object.fromEntries(Object.entries(state.pagesByScope).filter(([name]) => name === keep));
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
    /** The graph's "Graph of" choice: a page, or null for the whole wiki. */
    wikiGraphRootChosen: (state, action: PayloadAction<string | null>) => {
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
    /** The mounted editor reports whether its draft differs from the last load or save. */
    wikiEditorDirtyChanged: (state, action: PayloadAction<boolean>) => {
      state.editorDirty = action.payload;
    },
    /** The guard holds a navigation the writer has not decided on yet. */
    navigationHeld: (state, action: PayloadAction<UnknownAction>) => {
      state.heldNavigation = action.payload;
    },
    /** Keep editing: the held navigation is dropped and the draft stays. */
    navigationDismissed: (state) => {
      state.heldNavigation = null;
    },
    /** Discard: the draft is dropped so the held navigation can run. */
    navigationDiscarded: (state) => {
      state.editorDirty = false;
      state.heldNavigation = null;
    },
    /** The editor unmounted: it no longer has a draft, so nothing is dirty or held. */
    editorClosed: (state) => {
      state.editorDirty = false;
      state.heldNavigation = null;
    },
  },
  extraReducers: (builder) => {
    builder
      .addCase(syncGlobal.pending, (state) => {
        state.syncing = true;
      })
      .addCase(syncGlobal.fulfilled, (state) => {
        state.syncing = false;
      })
      .addCase(syncGlobal.rejected, (state) => {
        state.syncing = false;
      })
      .addCase(refreshWiki.pending, (state) => {
        state.refreshing = true;
      })
      .addCase(refreshWiki.fulfilled, (state) => {
        state.refreshing = false;
      })
      .addCase(refreshWiki.rejected, (state) => {
        state.refreshing = false;
      })
      .addCase(loadScopes.fulfilled, (state, action) => {
        if (action.payload.workspace !== state.workspace) {
          return;
        }
        state.scopes = [...action.payload.scopes];
        state.scope = state.scope ?? action.payload.scopes[0]?.scope ?? null;
        state.warnings = [...action.payload.warnings];
        state.error = null;
      })
      .addCase(loadScopes.rejected, (state, action) => {
        state.error = action.payload ?? null;
      })
      .addCase(loadPages.pending, (state, action) => {
        claim(state, pagesSlice(action.meta.arg), action.meta.requestId);
      })
      .addCase(loadPages.fulfilled, (state, action) => {
        if (!isLatest(state, pagesSlice(action.meta.arg), action.meta.requestId) || action.payload.workspace !== state.workspace) {
          return;
        }
        state.pagesByScope[action.payload.scope] = [...action.payload.pages] as WritableDraft<WikiPageSummary>[];
        state.warnings = [...action.payload.warnings];
        state.error = null;
      })
      .addCase(loadPages.rejected, (state, action) => {
        if (!isLatest(state, pagesSlice(action.meta.arg), action.meta.requestId)) {
          return;
        }
        state.error = action.payload ?? null;
      })
      .addCase(openPage.pending, (state, action) => {
        claim(state, pageSlice, action.meta.requestId);
      })
      .addCase(openPage.fulfilled, (state, action) => {
        if (!isLatest(state, pageSlice, action.meta.requestId)) {
          return;
        }
        const { page, links, conversations } = action.payload;
        state.pages[page.id] = page as WritableDraft<WikiPage>;
        state.links[page.id] = links as WritableDraft<WikiLinksResult>;
        state.conversations[page.id] = conversations as WritableDraft<WikiConversation>[];
        state.warnings = [...links.warnings];
        state.error = null;
      })
      .addCase(openPage.rejected, (state, action) => {
        if (!isLatest(state, pageSlice, action.meta.requestId)) {
          return;
        }
        state.error = action.payload ?? null;
      })
      .addCase(savePage.fulfilled, (state, action) => {
        showWrittenPage(state, action.payload.page, action.payload.warnings);
      })
      .addCase(movePage.fulfilled, (state, action) => {
        showWrittenPage(state, action.payload.page, action.payload.warnings);
      })
      .addCase(loadGraph.pending, (state, action) => {
        claim(state, graphSlice, action.meta.requestId);
      })
      .addCase(loadGraph.fulfilled, (state, action) => {
        if (!isLatest(state, graphSlice, action.meta.requestId)) {
          return;
        }
        state.graph = { root: action.meta.arg.root, depth: action.meta.arg.depth, result: action.payload as WritableDraft<WikiGraphResult> };
        state.warnings = [...action.payload.warnings];
        state.error = null;
      })
      .addCase(loadGraph.rejected, (state, action) => {
        if (!isLatest(state, graphSlice, action.meta.requestId)) {
          return;
        }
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
      .addCase(loadConversationPages.rejected, (state, action) => {
        state.error = action.payload ?? null;
      })
      .addCase(citeWikiPages.rejected, (state, action) => {
        state.error = action.payload ?? null;
      })
      .addCase(loadProject.fulfilled, (state, action) => {
        state.projectByWorkspace[action.payload.workspaceId] = action.payload.project as WritableDraft<WikiProjectRef> | null;
        state.projectNames = [...action.payload.names];
      })
      .addCase(loadProject.rejected, (state, action) => {
        state.error = action.payload ?? null;
      })
      .addCase(runSearch.pending, (state, action) => {
        claim(state, searchSlice, action.meta.requestId);
        state.search = { result: state.search.result, loading: true, error: null };
      })
      .addCase(runSearch.fulfilled, (state, action) => {
        if (!isLatest(state, searchSlice, action.meta.requestId)) {
          return;
        }
        state.search = { result: action.payload as WritableDraft<WikiSearchResult>, loading: false, error: null };
        state.warnings = [...action.payload.warnings];
      })
      .addCase(runSearch.rejected, (state, action) => {
        if (!isLatest(state, searchSlice, action.meta.requestId)) {
          return;
        }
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

export const {
  wikiLinkOpened,
  wikiWorkspaceChosen,
  wikiWorkspaceDefaulted,
  wikiPagesInvalidated,
  wikiModeChosen,
  wikiPageGraphChosen,
  wikiGraphRootChosen,
  wikiScopeChosen,
  pageSelected,
  wikiEditorDirtyChanged,
  navigationHeld,
  navigationDismissed,
  navigationDiscarded,
  editorClosed,
} = wikiSlice.actions;
export const wikiReducer = wikiSlice.reducer;
