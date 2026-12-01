export type {
  WikiBacklink,
  WikiCheckResult,
  WikiConversation,
  WikiGraphResult,
  WikiLinksResult,
  WikiListResult,
  WikiOutgoingLink,
  WikiPage,
  WikiPageSummary,
  WikiPutInput,
  WikiScopeKind,
  WikiScopeRef,
  WikiScopeStatus,
  WikiScopesResult,
  WikiSearchHit,
  WikiSearchResult,
  WikiShowResult,
  WikiSyncResult,
} from "../../api";

/** What the detail pane shows: a page, or one of the wiki's other views (T18-T20). */
export type WikiMode = "read" | "edit" | "new" | "graph" | "search" | "check";

/** The views the top bar and the phone's mode switcher offer, in order. */
export const wikiModeViews: readonly { readonly mode: WikiMode; readonly label: string }[] = [
  { mode: "new", label: "New page" },
  { mode: "search", label: "Search" },
  { mode: "graph", label: "Graph" },
  { mode: "check", label: "Check" },
];

/** The orders `ws wiki search --sort` takes (design.md Ranking). */
export const wikiSorts = ["relevance", "updated", "title"] as const;
export type WikiSort = (typeof wikiSorts)[number];
