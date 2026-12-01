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
