import { isWeb } from "./platform";
import { transport } from "./transport";

export type Status =
  | "working"
  | "needsInput"
  | "idle"
  | "done"
  | "starting"
  | "stopped"
  | "running"
  | "pending"
  | "unknown";

export type EntryKind = "agent" | "shell" | "pending" | "unknown";

/**
 * What runs an agent: `claude`, `ws`, `claude-headless` (a `claude -p` the ws
 * daemon holds), or "" for a shell or a workspace with no agent (ADR 0063).
 */
export type EntryRunner = "claude" | "ws" | "claude-headless" | "";

export interface Repo {
  readonly id: string;
  readonly path: string;
  readonly ref: string | null;
  readonly refKind: string | null;
}

export interface Link {
  readonly href: string;
  readonly kind: string;
}

/** The workspace a cross-environment child was started from (ADR 0082). */
export interface ScopeParent {
  readonly environment: string;
  readonly workspaceId: string;
}

/** An environment a workspace may start children on: online, offline, removed or unknown (ADR 0082). */
export type ScopeState = "online" | "offline" | "removed" | "unknown";

/** One environment of a workspace's scope (ADR 0082). */
export interface ScopeEnvironment {
  readonly id: string;
  readonly name: string;
  readonly state: ScopeState;
  readonly current: boolean;
}

/** A workspace, or a background session outside any workspace. */
export interface Entry {
  readonly key: string;
  readonly kind: EntryKind;
  readonly name: string;
  readonly workspaceId: string | null;
  readonly sessionId: string | null;
  readonly path: string;
  readonly status: Status;
  readonly stale: boolean | null;
  readonly createdAt: string | null;
  readonly updatedAt: string | null;
  readonly detail: string | null;
  readonly intent: string | null;
  readonly result: string | null;
  readonly links: readonly Link[];
  readonly repos: readonly Repo[];
  /** What a workspace `ws review start` made reviews (ADR 0039). */
  readonly review: ReviewRecord | null;
  /** Left out of the Agents list unless Show hidden is on, and not counted as waiting (ADR 0043, 0058).
   * Never true for a raised loop run (ADR 0057). */
  readonly hidden: boolean;
  /** The workspace this one was started from, and is removed with (ADR 0044). */
  readonly parentId: string | null;
  /** Set for a loop run's workspace (ADR 0057). */
  readonly loopRun: EntryLoopRun | null;
  /** What runs the agent, quietly labelled in the list (ADR 0063). */
  readonly runner: EntryRunner;
  /** The agent's model for display: a `claude-` prefix dropped, any other id whole. */
  readonly model: string | null;
  /** "local" or the name of the environment the entry runs in. */
  readonly environment: string;
  /** The entry's environment is connected (always true for local). */
  readonly environmentOnline: boolean;
  /** The entry's snapshot of a remote environment is old. */
  readonly snapshotStale: boolean;
  /** The parent of a cross-environment child, from the scope ledger (ADR 0082). */
  readonly scopeParent: ScopeParent | null;
  /** The environments a workspace may start children on, when wider than its own (ADR 0082). */
  readonly scope: readonly ScopeEnvironment[] | null;
  /** A `ws` runner's progress and endpoint; null for anything else. */
  readonly wsRunner: WsRunner | null;
  /** A headless Claude child's own details (ADR 0093); null for anything else. */
  readonly claudeHeadless: ClaudeHeadless | null;
  /** The workspace's own step record, null without one (ADR 0077). */
  readonly progress: EntryProgress | null;
  /** The steps of the workspace and its descendants, null when there are none. */
  readonly rollup: EntryRollup | null;
  /** Messages that wait for an answer to or from the person (design §7.3). */
  readonly openMessages: number;
  /** The text of the approval or input dialog Claude Code shows; null without one. */
  readonly dialog: string | null;
}

/** A workspace's step record: what it is doing and how far it has got. */
export interface EntryProgress {
  readonly name: string | null;
  readonly total: number;
  readonly done: number;
  readonly note: string | null;
  readonly updatedAt: string | null;
}

/** The steps of a workspace and of everything it started. */
export interface EntryRollup {
  readonly total: number;
  readonly done: number;
  readonly fraction: number;
  /** The done steps that removed agents keep in this rollup (ADR 0092). */
  readonly retained: number;
}

/** What `ws progress reset --removed` forgot (ADR 0092 D3). */
export interface ProgressReset {
  readonly id: string;
  readonly reset: { readonly own: boolean; readonly forgotten: number };
}

/** A `ws` runner's progress and endpoint, from ws list (reference.md). */
export interface WsRunner {
  readonly modelAlias: string | null;
  readonly endpoint: string | null;
  readonly url: string | null;
  readonly api: string | null;
  readonly contextTokens: number | null;
  readonly step: number | null;
  readonly maxSteps: number | null;
  readonly restarts: number | null;
  readonly usage: WsRunnerUsage | null;
  readonly mcp: readonly WsRunnerMcp[];
  /** The exit reason once the runner has finished, else null. */
  readonly exit: string | null;
  readonly endpointChanges: number | null;
}

/** A headless Claude child's details, from ws list's claude_headless. */
export interface ClaudeHeadless {
  /** The claude release that ran the last turn, null until it has started. */
  readonly claudeVersion: string | null;
  readonly model: string | null;
  readonly configDir: string | null;
  readonly turns: number | null;
  /** The session's first request, in tokens; 0 until known. */
  readonly profileTokens: number | null;
  /** Totals over every turn, across daemon restarts. */
  readonly usage: WsRunnerUsage | null;
  readonly costUsd: number | null;
}

export interface WsRunnerUsage {
  readonly requests: number;
  readonly promptTokens: number;
  readonly completionTokens: number;
}

export interface WsRunnerMcp {
  readonly server: string;
  readonly state: string;
  readonly tools: number;
  readonly loaded: number;
}

/** What a loop run asks of a person (ADR 0057). */
export type LoopAttention = "blocked" | "needs_attention";

/** A workspace that is a run of a loop, from ws list's loop_run. */
export interface EntryLoopRun {
  readonly loop: string;
  readonly attention: LoopAttention | null;
}

export interface ReviewRecord {
  readonly repo: string;
  /** The full commit reviewed. */
  readonly ref: string;
  readonly requester: string;
  readonly profiles: readonly { readonly name: string; readonly model: string; readonly auto: boolean }[];
  readonly pr: { readonly number: number; readonly url: string } | null;
}

export interface Listing {
  readonly entries: readonly Entry[];
  readonly warnings: readonly string[];
}

export interface AppError {
  readonly code: string;
  readonly message: string;
  readonly details?: Readonly<Record<string, unknown>>;
}

export interface NewAgent {
  readonly name: string;
  readonly specs: readonly string[];
  readonly prompt: string;
  readonly model: string;
  readonly permissionMode: string;
  readonly offline: boolean;
  /** "claude", "ws" or "claude-headless" (ADR 0070); left out for claude. */
  readonly runner?: string;
  readonly endpoint?: string;
  /** The environment to create the agent in; left out for this machine. */
  readonly environment?: string;
  /** The environments the agent and its children may start on (ADR 0083). */
  readonly envScope?: readonly string[];
}

export type EnvironmentState = "pending" | "enrolled";
export type EnvironmentStatus = "pending" | "online" | "offline" | "unknown";

/** What an environment reported about itself. */
export interface EnvironmentHello {
  readonly wsVersion: string;
  readonly os: string;
  readonly arch: string;
  readonly claude: "present" | "missing";
  readonly claudeVersion: string | null;
  readonly certNotAfter: string;
}

/** One remote environment, from `ws env list` (ADR 0072). */
export interface RemoteEnvironment {
  readonly id: string;
  readonly name: string;
  readonly state: EnvironmentState;
  readonly status: EnvironmentStatus;
  readonly lastSeen: string | null;
  readonly createdAt: string | null;
  readonly enrolledAt: string | null;
  readonly certNotAfter: string | null;
  readonly certCa: "current" | "old" | null;
  readonly hello: EnvironmentHello | null;
  readonly workspaces: number | null;
}

export interface EnvironmentListing {
  readonly environments: readonly RemoteEnvironment[];
  readonly warnings: readonly string[];
}

/** The one-time enrollment code (ADR 0075). A bearer secret: keep it in component state only, never in Redux or storage. */
export interface EnrollmentCode {
  readonly id: string;
  readonly name: string;
  readonly state: EnvironmentState;
  readonly code: string;
  readonly caCreated: boolean | null;
  readonly revokedSerials: readonly string[];
  readonly warnings: readonly string[];
}

export interface EnvironmentRemoved {
  readonly id: string;
  readonly name: string;
  readonly revokedSerials: readonly string[];
  readonly warnings: readonly string[];
}

export interface CaInfo {
  readonly fingerprint: string;
  readonly notAfter: string;
}

export interface CaStatus {
  readonly current: CaInfo | null;
  readonly old: CaInfo | null;
  readonly environmentsOnCurrent: number;
  readonly environmentsOnOld: number;
  readonly warnings: readonly string[];
}

export interface CaRotated {
  readonly current: CaInfo | null;
  readonly old: CaInfo | null;
  readonly dropped: CaInfo | null;
  readonly stranded: readonly string[];
  readonly warnings: readonly string[];
}

export interface Created {
  readonly id: string;
  readonly session: string;
  readonly path: string;
}

/** A workspace's new display name, from ws rename (ADR 0036). */
export interface Renamed {
  readonly id: string;
  readonly name: string;
}

/** Whether a workspace is hidden, from ws hide or ws unhide (ADR 0043). */
export interface HiddenSet {
  readonly id: string;
  readonly hidden: boolean;
}

/** One end of a mailbox message: the person, or an agent in a workspace. */
export interface MailParty {
  readonly kind: string;
  readonly workspace: string;
  readonly environment: string;
}

/** A mailbox message as `ws message list` prints it (design §8.1). */
export interface MailMessage {
  readonly id: string;
  readonly seq: number;
  readonly thread: string;
  readonly replyTo: string | null;
  readonly kind: string;
  readonly from: MailParty;
  readonly to: MailParty;
  readonly subject: string;
  readonly body: string;
  readonly data: unknown;
  readonly options: string[];
  readonly decision: unknown;
  readonly state: string;
  readonly createdAt: string;
  readonly expiresAt: string | null;
}

/** One answer of `ws message watch`: the messages that changed, and where to continue. */
export interface MailBatch {
  readonly workspace: string;
  readonly environment: string;
  readonly messages: MailMessage[];
  readonly nextSeq: number;
}

/** What `mail_send` and `mail_reply` answer. */
export interface MailSent {
  readonly id: string;
  readonly seq: number;
  readonly thread: string;
  readonly kind: string;
  readonly state: string;
  readonly duplicate: boolean;
  /** What `ws` did not do, such as telling a child that stopped waiting. */
  readonly warnings: readonly string[];
}

/** What kind of thing a feed item is (design section 8). A newer `ws` may send others. */
export type FeedItemType = "question" | "approval" | "message" | "loop_blocked" | "blocked_action" | "untrusted";

/** A question item's answer. The nested objects of an item keep the names `ws` prints. */
export interface FeedAnswer {
  readonly text: string;
  readonly at: string;
  /** "person", or the workspace that answered. */
  readonly by: string;
  readonly delivery: string;
  readonly held_reason: string;
}

/** An action Claude Code blocked. */
export interface FeedBlocked {
  readonly tool: string;
  readonly command: string;
  /** What `feedAllow` takes for this command; absent if `ws` sent none. */
  readonly command_sha256?: string;
  readonly reason: string;
  readonly allow: boolean;
  readonly allow_refused: string;
  readonly delivery: string;
  readonly held_reason: string;
  readonly question: string;
  readonly answer: string;
}

export interface FeedUntrusted {
  readonly directory: string;
  readonly reason: string;
}

/** One thing the person is told or asked. */
export interface FeedItem {
  readonly id: string;
  /** The workspace's id. */
  readonly workspace: string;
  readonly workspaceName: string;
  /** The name of the workspace's parent, for `via` "child"; "" otherwise. */
  readonly parentName: string;
  /** The loop's name, for `loop_blocked`; "" otherwise. */
  readonly loop: string;
  readonly type: FeedItemType;
  /** "person", or "child" for a child's question that reached the person. */
  readonly via: string;
  readonly title: string;
  readonly body: string;
  /** The body or the answer's text is cut, or left out; `feedItem` has the item whole. */
  readonly truncated: boolean;
  readonly options: readonly string[];
  readonly quiet: boolean;
  readonly open: boolean;
  /** How the item closed; null while it is open. */
  readonly closed: string | null;
  readonly createdAt: string;
  readonly closedAt: string | null;
  readonly answer: FeedAnswer | null;
  readonly blocked: FeedBlocked | null;
  readonly untrusted: FeedUntrusted | null;
  /** "claude", "claude-headless" or "ws"; "" from an older `ws`: treat it as "claude". */
  readonly runner: string;
  /** The agent has exited and can't be started again. Always false for "claude". */
  readonly agentEnded: boolean;
}

/** The watcher's last snapshot of the feed. */
export interface FeedState {
  /**
   * "offline" while the watcher waits after a failure; the items are the last known. "unsupported" when
   * this `ws` has no feed: the watcher has stopped, and there are no items.
   */
  readonly status: "loading" | "ready" | "offline" | "unsupported";
  readonly items: readonly FeedItem[];
}

/** What `feed_answer` answers: what `ws message reply --json` prints. */
export interface FeedSent {
  readonly id: string;
  readonly seq: number;
  readonly thread: string;
  readonly kind: string;
  readonly to: MailParty;
  readonly state: string;
  readonly duplicate: boolean;
  readonly answer: unknown;
  readonly warnings: readonly string[];
}

/** What `feed_read` answers: what `ws message read --json` prints. */
export interface FeedMarked {
  readonly marked: number;
  readonly warnings: readonly string[];
}

/** What resume_agent did: restored is false when the agent was already running. */
export interface Resumed {
  readonly id: string;
  readonly restored: boolean;
  readonly state: string | null;
}

/** A program the app runs, as Settings > About shows it. */
export interface ToolVersion {
  readonly version: string | null;
  /** Where it is on the app's PATH, if it is. */
  readonly path: string | null;
  /** Why the version couldn't be read. */
  readonly error: string | null;
}

/** The app's version, and the ws and claude it runs. */
export interface Versions {
  readonly app: {
    readonly version: string;
    /** `git describe` of the commit the app was built from, if known. */
    readonly commit: string | null;
  };
  readonly ws: ToolVersion;
  readonly claude: ToolVersion;
}

export type TermSpec =
  | {
      readonly kind: "attach";
      readonly sessionId: string;
      readonly cwd: string;
      readonly environment?: string;
      readonly workspaceId?: string;
    }
  | { readonly kind: "shell"; readonly name: string; readonly specs: readonly string[]; readonly environment?: string }
  | { readonly kind: "dir"; readonly cwd: string };

export type TermEvent =
  | { readonly event: "data"; readonly data: string }
  | { readonly event: "exit"; readonly code: number | null };

interface ItemBase {
  readonly id: string;
  readonly at: string | null;
}

/** One thing shown in an agent's conversation, read from its transcript. */
export type ConversationItem =
  | (ItemBase & { readonly kind: "user" | "assistant" | "thinking" | "notice" | "warning"; readonly text: string })
  | (ItemBase & {
      readonly kind: "message";
      /** `in` reached the agent, `out` left it. */
      readonly direction: string;
      /** Who is on the other end: a relation (`parent`, `person`) and workspace. */
      readonly from: string;
      readonly messageKind: string;
      readonly messageId: string;
      readonly text: string;
    })
  | (ItemBase & {
      readonly kind: "toolUse";
      readonly toolUseId: string;
      readonly name: string;
      readonly summary: string;
      readonly input: string;
    })
  | (ItemBase & { readonly kind: "toolResult"; readonly toolUseId: string; readonly text: string; readonly isError: boolean })
  /** A turn ended and the session is idle; the conversation shows no row for it. */
  | (ItemBase & { readonly kind: "turnEnd" });

/** What `ws runner stop` printed for a runner (reference.md). */
export interface RunnerStopped {
  readonly id: string;
  readonly session: string;
  /** False when the runner had already exited. */
  readonly stopped: boolean;
  readonly warnings: readonly unknown[];
}

/** The transcript lines written since an offset. */
export interface TranscriptChunk {
  readonly items: readonly ConversationItem[];
  readonly next: number;
  readonly reset: boolean;
  readonly dropped: number;
  readonly found: boolean;
  /** The latest permission mode the transcript recorded, if any. */
  readonly permissionMode: string | null;
}

/** A cached repo, from ws cache list. */
export interface CachedRepo {
  readonly id: string;
  readonly path: string;
  readonly upstream: string;
  readonly defaultBranch: string;
  readonly lastFetchedAt: string | null;
  readonly sizeBytes: number;
  readonly branches: number;
  readonly tags: number;
}

export interface CacheListing {
  readonly repos: readonly CachedRepo[];
  readonly warnings: readonly string[];
}

export type RefKind = "branch" | "tag";

/** A branch or tag and the commit it points at, from ws cache refs (ADR 0033). */
export interface RepoRef {
  readonly name: string;
  readonly kind: RefKind;
  readonly commit: string;
  readonly subject: string;
  readonly author: string;
  readonly date: string | null;
}

export interface RefListing {
  readonly id: string;
  readonly defaultBranch: string;
  readonly refs: readonly RepoRef[];
}

/** How ws cache resolve found a repo (ADR 0007). */
export type ResolveSource = "spec" | "cache" | "default" | "probe";

export interface Resolution {
  readonly id: string;
  readonly ref: string | null;
  readonly upstream: string;
  readonly cached: boolean;
  readonly source: ResolveSource;
}

/** One repo's outcome in ws cache update. */
export interface RepoResult {
  readonly id: string;
  readonly error: AppError | null;
}

export interface AddedRepo {
  readonly id: string;
  readonly path: string;
  readonly upstream: string;
  readonly added: boolean;
}

/** A cached repo that matches a search, from ws cache search. */
export interface SearchMatch {
  readonly id: string;
  readonly ref: string | null;
}

export type ReviewGroup = "toReview" | "reviewing" | "reviewed" | "dismissed";

/** A review workspace of a pull request (ADR 0032). */
export interface ReviewRun {
  readonly workspaceId: string;
  readonly sessionId: string | null;
  /** The commit it checked out. */
  readonly sha: string;
  readonly status: Status;
  readonly createdAt: string | null;
  readonly detail: string | null;
  readonly result: string | null;
  readonly links: readonly Link[];
  readonly auto: boolean;
  /** Made by `ws review start`, so it has a report (ADR 0039). */
  readonly recorded: boolean;
  /** The workspace its record names as having asked for it. */
  readonly requester: string | null;
  /** ws removed its agent and workspace once it finished (ADR 0045). */
  readonly removed: boolean;
  /** "local" or the name of the environment the review runs on. */
  readonly environment: string;
  /** The environment's snapshot is old, or it is offline. */
  readonly stale: boolean;
}

export interface NewCommits {
  readonly count: number;
  readonly subjects: readonly string[];
}

export type ForgeKind = "github" | "forgejo";
export type ForgeChoice = "auto" | ForgeKind;

/** A merge status, in precedence order for the reasons (reference.md). */
export type MergeStatus =
  | "draft"
  | "conflicting"
  | "failing"
  | "behind"
  | "changesRequested"
  | "awaitingApproval"
  | "blocked"
  | "pending"
  | "unknown"
  | "ready";

export interface Checks {
  readonly total: number;
  readonly passed: number;
  readonly failed: number;
  readonly pending: number;
}

export interface MergeInfo {
  readonly status: MergeStatus;
  readonly reasons: readonly MergeStatus[];
  readonly checks: Checks;
}

/** A forge host of a cached repo, with its forge, login and token state. */
export interface HostView {
  readonly host: string;
  readonly forge: ForgeKind | null;
  readonly choice: ForgeChoice;
  readonly detected: boolean;
  /** Listed in config.toml's [[hosts]]. */
  readonly configured: boolean;
  /** The first configured host, which short specs try first. */
  readonly primary: boolean;
  readonly login: string | null;
  readonly token: "env" | "file" | null;
  readonly tokenEnv: string | null;
  readonly error: AppError | null;
}

/** A host as config.toml's [[hosts]] lists it. */
export interface ConfiguredHost {
  readonly name: string;
  readonly kind: ForgeChoice;
}

/** Where a pull request stands on its forge. */
export type PrState = "open" | "merged" | "closed";

/** A pull request in a watched repo, or added by URL, with its reviews. */
export interface PullRequest {
  readonly key: string;
  readonly repo: string;
  readonly forge: ForgeKind;
  readonly number: number;
  readonly title: string;
  readonly author: { readonly login: string };
  readonly url: string;
  readonly body: string;
  readonly isDraft: boolean;
  readonly headRefOid: string;
  readonly headRefName: string;
  readonly baseRefName: string;
  readonly additions: number;
  readonly deletions: number;
  readonly changedFiles: number;
  readonly createdAt: string;
  readonly updatedAt: string;
  readonly group: ReviewGroup;
  readonly outOfDate: boolean;
  readonly requested: boolean;
  readonly mine: boolean;
  /** Newest first. */
  readonly reviews: readonly ReviewRun[];
  readonly newCommits: NewCommits | null;
  readonly merge: MergeInfo;
  /** Listed because it was added by URL, not because its repo is watched. */
  readonly added: boolean;
  readonly state: PrState;
  /** "local", or the environment its reviews run on. */
  readonly environment: string;
  /** Why the last check couldn't read an added pull request again. */
  readonly checkError: string | null;
}

/** A cached repo, and whether its pull requests are watched. */
export interface WatchRepo {
  readonly id: string;
  readonly github: boolean;
  readonly forge: ForgeKind | null;
  readonly watch: boolean;
  readonly autoReview: boolean;
  /** The environment the repo's reviews run on; absent is "local". */
  readonly environment?: string;
  readonly open: number | null;
  readonly checkedAtMs: number | null;
  readonly error: string | null;
}

export interface ReviewsView {
  readonly checking: boolean;
  readonly checkedAtMs: number | null;
  readonly error: AppError | null;
  readonly repos: readonly WatchRepo[];
  readonly hosts: readonly HostView[];
  readonly prs: readonly PullRequest[];
  readonly warnings: readonly string[];
}

/** A profile a review starts with: `--profile NAME[:MODEL]`, or `--auto` when auto. */
export interface ProfileChoice {
  readonly name: string;
  readonly model: string;
  readonly auto: boolean;
}

/**
 * What starting a review runs: `ws review start --pr <number> <repo>
 * [--profile …]… -- [--model=…] [--permission-mode=…] [focus]`.
 */
export interface ReviewPlan {
  readonly name: string;
  readonly repo: string;
  readonly forge: ForgeKind;
  readonly number: number;
  readonly head: string;
  /** Empty leaves the choice to ws and config.toml. */
  readonly profiles: readonly ProfileChoice[];
  readonly model: string;
  readonly permissionMode: string;
  readonly focus: string;
  /** The environment the review starts on; absent is "local". */
  readonly environment?: string;
  /** Don't load the repo's own Claude settings and hooks; the app decides this. */
  readonly isolated?: boolean;
  /** The base branch and URL of an isolated Forgejo review. */
  readonly base?: string;
  readonly url?: string;
}

/** What adding a pull request by URL did, and the view with it. */
export interface AddedUrl {
  readonly key: string;
  readonly state: PrState;
  readonly view: ReviewsView;
}

/** When a reviewer profile joins a review: ws's `when`. */
export type Runs = "always" | "auto" | "off";

/** A profile as `ws review profiles` lists it, with config.toml applied. */
export interface ListedProfile {
  readonly name: string;
  readonly description: string;
  readonly when: Runs;
  /** File patterns an auto profile matches. */
  readonly patterns: readonly string[];
  /** "" for the review agent's. */
  readonly model: string;
  readonly builtin: boolean;
  readonly source: ProfileSource;
}

/** Built into ws, a user's file, or a user's file replacing a built-in (ADR 0042). */
export type ProfileSource = "builtin" | "user" | "override";

/** A profile with its guide, from `ws review profiles show`, `add`, or `edit`. */
export interface ProfileDetail extends ListedProfile {
  /** The reviewer's instructions, in Markdown. */
  readonly guide: string;
  /** The user's file; null for a built-in. */
  readonly path: string | null;
}

/** The fields the editor saves; a field left out isn't changed. */
export interface ProfileDraft {
  readonly description?: string;
  readonly when?: Runs;
  /** `[]` removes every pattern. */
  readonly patterns?: readonly string[];
  readonly guide?: string;
}

/** What `ws review profiles rm` did, and the settings it left. */
export interface ProfileRemoved {
  /** The removed file was an edited built-in, which is back. */
  readonly restored: boolean;
  readonly settings: Settings;
}

/** Where an agent role comes from: built into `ws`, a user's file, or a user's file replacing a built-in (ADR 0050). */
export type RoleSource = "builtin" | "user" | "override";

/** The wiki (design.md Desktop): `ws wiki` JSON as ws prints it, snake_case, with `warnings` on every object. */
export interface WikiPageSummary {
  readonly id: string;
  readonly scope: string;
  readonly path: string;
  readonly ref: string;
  readonly title: string;
  readonly tags: readonly string[];
  readonly updated_at: string;
  readonly etag: string;
  readonly stale: boolean;
}

export interface WikiPage extends WikiPageSummary {
  readonly id_provisional: boolean;
  readonly aliases: readonly string[];
  readonly frontmatter: Readonly<Record<string, unknown>> | null;
  readonly created_at: string;
  readonly size: number;
  /** Null unless the call asked for the body. */
  readonly body: string | null;
}

/** A page as the editor sends it to `wikiPut`; `baseEtag` set means "only if unchanged". */
export interface WikiPutInput {
  readonly scope: string;
  readonly id: string | null;
  readonly path: string;
  readonly title: string;
  readonly tags: readonly string[];
  readonly frontmatter: Readonly<Record<string, unknown>> | null;
  readonly body: string;
  readonly baseEtag: string | null;
  readonly createOnly: boolean;
}

export type WikiScopeKind = "repo" | "project" | "local" | "global";

export interface WikiScopeRef {
  readonly scope: string;
  readonly status: string;
  readonly reason: string | null;
}

export interface WikiScopeStatus extends WikiScopeRef {
  readonly kind: WikiScopeKind;
  readonly writable: boolean;
  readonly pages: number;
  readonly dir: string | null;
  readonly cached_at: string | null;
}

export interface WikiProjectRef {
  readonly name: string;
  readonly source: string;
  readonly from: string | null;
}

export interface WikiScopesResult {
  readonly scopes: readonly WikiScopeStatus[];
  readonly project: WikiProjectRef | null;
  readonly warnings: readonly string[];
}

export interface WikiListResult {
  readonly pages: readonly WikiPageSummary[];
  readonly truncated: boolean;
  readonly scopes: readonly WikiScopeRef[];
  readonly warnings: readonly string[];
}

export interface WikiSearchHit {
  readonly page: WikiPageSummary;
  readonly score: number;
  readonly snippet: string;
  /** Rune offsets into `snippet`, as `[start, end)`. */
  readonly highlights: readonly (readonly [number, number])[];
}

export interface WikiSearchResult {
  readonly query: string;
  readonly results: readonly WikiSearchHit[];
  readonly total: number;
  readonly truncated: boolean;
  readonly scopes: readonly WikiScopeRef[];
  readonly warnings: readonly string[];
}

export interface WikiLinkCounts {
  readonly outgoing: number;
  readonly broken: number;
  readonly backlinks: number;
}

export interface WikiConversation {
  readonly workspace: string;
  readonly name: string;
  readonly environment: string | null;
  readonly actions: readonly string[];
  readonly first_at: string;
  readonly last_at: string;
  readonly removed: boolean;
}

export interface WikiShowResult {
  readonly page: WikiPage;
  readonly links: WikiLinkCounts;
  readonly conversations: readonly WikiConversation[];
  readonly warnings: readonly string[];
}

export interface WikiLinkIssue {
  readonly text: string;
  readonly line: number;
  readonly reason: string;
}

export interface WikiPutResult {
  readonly page: WikiPage;
  readonly created: boolean;
  readonly links: {
    readonly outgoing: number;
    readonly broken: readonly WikiLinkIssue[];
    readonly unresolved: readonly WikiLinkIssue[];
  };
  readonly warnings: readonly string[];
}

export interface WikiMoveResult {
  readonly page: WikiPage;
  readonly old_path: string;
  readonly rewritten: readonly WikiPageSummary[];
  readonly warnings: readonly string[];
}

export interface WikiRemoveResult {
  readonly removed: WikiPageSummary;
  /** Null for global and repo pages, which have no trash. */
  readonly trash: string | null;
  readonly warnings: readonly string[];
}

export interface WikiOutgoingLink {
  readonly kind: string;
  readonly text: string;
  readonly line: number;
  readonly fragment: string | null;
  readonly status: string;
  readonly reason: string | null;
  readonly target: WikiPageSummary | null;
}

export interface WikiBacklink {
  readonly page: WikiPageSummary;
  readonly kind: string;
  readonly text: string;
  readonly line: number;
}

export interface WikiLinksResult {
  readonly page: WikiPageSummary;
  readonly outgoing: readonly WikiOutgoingLink[];
  readonly backlinks: readonly WikiBacklink[];
  readonly warnings: readonly string[];
}

export interface WikiGraphNode {
  readonly id: string;
  readonly scope: string;
  readonly path: string;
  readonly title: string;
  readonly tags: readonly string[];
  readonly degree: number;
  readonly missing: boolean;
}

export interface WikiGraphEdge {
  readonly from: string;
  readonly to: string;
  readonly kind: string;
  readonly count: number;
}

export interface WikiGraphResult {
  readonly nodes: readonly WikiGraphNode[];
  readonly edges: readonly WikiGraphEdge[];
  readonly truncated: boolean;
  readonly warnings: readonly string[];
}

export interface WikiCheckIssue {
  readonly page: WikiPageSummary;
  readonly text: string;
  readonly line: number;
  readonly reason: string;
}

export interface WikiCheckResult {
  readonly broken: readonly WikiCheckIssue[];
  readonly unresolved: readonly WikiCheckIssue[];
  readonly orphans: readonly WikiPageSummary[];
  readonly provisional: readonly WikiPageSummary[];
  readonly fixed_ids: readonly WikiPageSummary[];
  readonly warnings: readonly string[];
}

export interface WikiProjectListResult {
  readonly projects: readonly {
    readonly name: string;
    readonly description: string;
    readonly created_at: string;
    readonly pages: number;
    readonly workspaces: readonly { readonly id: string; readonly name: string; readonly source: string }[];
  }[];
  readonly workspaces: readonly {
    readonly id: string;
    readonly project: string | null;
    readonly source: string;
    readonly from: string | null;
  }[];
  readonly warnings: readonly string[];
}

export interface WikiProjectSetResult {
  readonly workspace: string;
  readonly project: WikiProjectRef | null;
  readonly warnings: readonly string[];
}

export interface WikiConversationPage {
  readonly page: WikiPageSummary;
  readonly actions: readonly string[];
  readonly first_at: string;
  readonly last_at: string;
}

export interface WikiConversationsResult {
  readonly pages: readonly WikiConversationPage[];
  readonly warnings: readonly string[];
}

export interface WikiCiteResult {
  readonly recorded: number;
  readonly skipped: readonly { readonly ref: string; readonly reason: string }[];
  readonly warnings: readonly string[];
}

export interface WikiSyncResult {
  readonly fetched: number;
  readonly removed: number;
  readonly pages: number;
  readonly bytes: number;
  readonly since: string;
  readonly warnings: readonly string[];
}

/** Artifacts (ADR 0078): what `ws artifact` stores, camelCase as the app receives it. */
export type ArtifactKind = "image" | "markdown" | "text";

export interface Actor {
  readonly kind: "person" | "agent";
  readonly workspace: string | null;
  readonly name: string | null;
}

export interface ThreadCounts {
  readonly open: number;
  readonly resolved: number;
  readonly detached: number;
}

export interface ArtifactSummary {
  readonly id: string;
  readonly reference: string;
  readonly name: string;
  readonly title: string | null;
  readonly kind: ArtifactKind;
  readonly contentType: string;
  readonly latest: number;
  readonly size: number;
  readonly createdAt: string;
  readonly updatedAt: string;
  readonly createdBy: Actor;
  readonly threads: ThreadCounts;
  /** How many workspaces' conversations the artifact was part of (ADR 0084); absent from an older ws. */
  readonly conversationCount?: number;
  /** One workspace's row, only from `artifactList(…, conversation)`. */
  readonly conversation?: ConversationRow | null;
}

/** What one workspace did with an artifact (ADR 0084). */
export type ConversationAction = "created" | "revised" | "commented" | "resolved" | "read" | "cited";

export interface ConversationRow {
  readonly actions: ConversationAction[];
  readonly revs: number[];
  readonly firstAt: string;
  readonly lastAt: string;
}

/** A conversation an artifact was part of; `removed` is null for a workspace on another environment. */
export interface ArtifactConversation extends ConversationRow {
  readonly workspace: string;
  readonly name: string | null;
  readonly environment: string | null;
  readonly removed: boolean | null;
}

/** A citation `artifactCite` recorded. */
export interface CitedRef {
  readonly id: string;
  readonly rev: number | null;
}

export interface Revision {
  readonly rev: number;
  readonly contentType: string;
  readonly size: number;
  readonly sha256: string;
  readonly createdAt: string;
  readonly createdBy: Actor;
  readonly note: string | null;
}

export interface Artifact extends ArtifactSummary {
  readonly revisions: readonly Revision[];
  readonly conversations?: readonly ArtifactConversation[];
}

export interface ArtifactContent {
  readonly rev: number;
  readonly contentType: string;
  readonly size: number;
  readonly dataBase64: string;
}

export interface Anchor {
  readonly rev: number;
  readonly start: number;
  readonly end: number;
  readonly lineStart: number;
  readonly lineEnd: number;
  readonly quote: string;
  readonly prefix: string;
  readonly suffix: string;
  readonly state: "anchored" | "detached";
}

export interface ThreadComment {
  readonly id: string;
  readonly author: Actor;
  readonly body: string;
  readonly createdAt: string;
}

export interface Thread {
  readonly id: string;
  readonly anchor: Anchor | null;
  readonly resolved: boolean;
  readonly resolvedAt: string | null;
  readonly resolvedBy: Actor | null;
  readonly comments: readonly ThreadComment[];
}

export interface CommentList {
  readonly artifactId: string;
  readonly latest: number;
  readonly threads: readonly Thread[];
}

export interface NewAnchor {
  readonly quote: string;
  readonly line: number;
  readonly prefix: string;
  readonly suffix: string;
}

export interface CommentAdded {
  readonly thread: Thread;
  readonly comment: ThreadComment;
}

/** A role as `ws machine roles` lists it. */
export interface ListedRole {
  readonly name: string;
  readonly description: string;
  /** "" for claude's default. */
  readonly model: string;
  readonly pass: readonly string[];
  readonly fail: readonly string[];
  readonly vars: readonly string[];
  readonly claudeArgs: readonly string[];
  readonly source: RoleSource;
}

/** A role with its prompt template, from `ws machine roles show`, `add`, or `edit`. */
export interface RoleDetail extends ListedRole {
  readonly prompt: string;
  /** The user's file; null for a built-in. */
  readonly path: string | null;
}

/** What the role editor saves; every field is sent. */
export interface RoleDraft {
  readonly description: string;
  readonly model: string;
  readonly pass: readonly string[];
  readonly fail: readonly string[];
  readonly vars: readonly string[];
  readonly claudeArgs: readonly string[];
  readonly prompt: string;
}

/** What `ws machine roles rm` did. `restored` is true when a built-in is back. */
export interface RoleRemoved {
  readonly name: string;
  readonly path: string;
  readonly restored: boolean;
}

/** A Reviewer profiles row changed from what ws lists. */
export interface ProfileSetting {
  readonly runs: Runs;
  readonly model: string;
}

export interface Started {
  readonly id: string;
  /** The review was already running under this name. */
  readonly already: boolean;
}

export interface ReviewSettings {
  readonly checkIntervalMinutes: number;
  readonly skipDrafts: boolean;
  readonly skipMine: boolean;
  readonly onlyRequested: boolean;
  readonly maxAutoReviews: number;
  /** The review agent's model and permission mode. */
  readonly model: string;
  readonly permissionMode: string;
  /** The Ask Claude agent's model; "" leaves it to Claude Code. */
  readonly askModel: string;
  /** Changed Reviewer profiles rows, by profile name; empty for ws's defaults. */
  readonly profiles: Readonly<Record<string, ProfileSetting>>;
}

/** A finding's decision, from `ws review decide` (ADR 0040). */
export type DecisionKind = "comment" | "fix" | "skip";

/** Who made a decision; an older `ws` doesn't say. */
export type DecisionAuthority = "person" | "agent";

/** What was done about a decided finding, from `ws review acted`. */
export interface DecisionDone {
  readonly commented?: string;
  readonly fix_sent?: string;
  readonly at: string;
}

export interface FindingDecision {
  readonly decision: DecisionKind;
  /** An index into the finding's suggestions, or null for the fixer's choice. */
  readonly suggestion: number | null;
  readonly note: string;
  readonly at: string;
  readonly done: DecisionDone | null;
  /** Both absent from an older `ws`; `by` is the agent's id. */
  readonly authority?: DecisionAuthority | null;
  readonly by?: string | null;
}

/** How a finding relates to an earlier one on the same pull request. */
export type PriorRelation = "repeats" | "unfixed" | "reverses" | "follows";

/** A finding's link to an earlier one. `why_now` is the reviewer's own text, so it is shown as plain text. */
export interface FindingPrior {
  readonly ref: string;
  readonly relation: PriorRelation;
  readonly why_now: string;
  readonly label: string;
  /** A reopening that gave no reason. */
  readonly unjustified: boolean;
  readonly decision: FindingDecision | null;
}

/** A finding in the run's first draft that the final review dropped. */
export interface WithdrawnFinding {
  readonly id: string;
  readonly priority: number;
  readonly title: string;
}

/** A finding the final review gave a lower priority than the run's first draft did. */
export interface LoweredFinding {
  readonly id: string;
  readonly from: number;
  readonly to: number;
}

/** A file and lines at the reviewed commit; line 0 is the whole file. */
export interface ReportAnchor {
  readonly file: string;
  readonly line: number;
  readonly end_line: number | null;
}

export interface ReportSuggestion {
  readonly summary: string;
  readonly effort: string;
  readonly scope: string;
  readonly pros: readonly string[];
  readonly cons: readonly string[];
  readonly code: string | null;
}

/** One finding: `<profile>:<id>`, or `#<n>:<id>` when superseded. */
export interface ReportComment {
  readonly id: string;
  readonly profile: string;
  readonly priority: number;
  readonly category: string;
  readonly body: string;
  readonly code: string | null;
  readonly anchors: readonly ReportAnchor[];
  readonly suggestions: readonly ReportSuggestion[];
  readonly decision: FindingDecision | null;
  /** A remote report cut this finding to fit the page; the full text is on the environment. */
  readonly truncated?: boolean;
  /** Absent from an older `ws`. */
  readonly prior?: FindingPrior | null;
}

export type Verdict = "approve" | "request_changes" | "comment";

export interface ReportProfile {
  readonly name: string;
  readonly model: string;
  readonly verdict: Verdict | null;
  readonly severity: {
    readonly max: number | null;
    readonly must_fix: number;
    readonly should_fix: number;
    readonly worth_fixing: number;
    readonly optional: number;
  } | null;
  /** No current submission. */
  readonly missing: boolean;
  /** Both absent from an older `ws`. */
  readonly withdrawn?: readonly WithdrawnFinding[] | null;
  readonly lowered?: readonly LoweredFinding[] | null;
  /** How many more those lists left out. */
  readonly withdrawn_omitted?: number;
  readonly lowered_omitted?: number;
}

/** `ws review report --json`, as ws prints it (ADR 0039). */
export interface ReviewReport {
  readonly repo: string;
  readonly ref: string;
  readonly review: { readonly requester: string; readonly pr: { readonly number: number; readonly url: string } | null } | null;
  readonly agent: { readonly workspace: string; readonly status: string } | null;
  readonly profiles: readonly ReportProfile[];
  readonly comments: readonly ReportComment[];
  readonly superseded: readonly ReportComment[];
  readonly warnings: readonly string[];
}

/** One click's decision on one or more findings. */
export interface DecideRequest {
  readonly findings: readonly string[];
  readonly decision: DecisionKind | "clear";
  readonly suggestion: number | null;
  readonly note: string;
}

/** Where a posted finding lands: on lines of the diff, or on the whole file. */
export type CommentKind = "line" | "file";

/** One comment of the review to post, as the preview shows and edits it (ADR 0041). */
export interface DraftComment {
  readonly finding: string;
  readonly kind: CommentKind;
  readonly path: string;
  readonly line: number | null;
  readonly startLine: number | null;
  readonly body: string;
}

/** What Comment would post, read before anything is posted. */
export interface CommentPlan {
  readonly number: number;
  /** The reviewed commit, which the comments are pinned to. */
  readonly commitId: string;
  /** The pull request's head as last checked. */
  readonly head: string;
  readonly outdated: boolean;
  /** Who posts, as gh is signed in; null when the app hasn't checked. */
  readonly login: string | null;
  /** Your unsubmitted review on the pull request, which blocks another. */
  readonly pendingReview: string | null;
  readonly prUrl: string;
  readonly body: string;
  readonly comments: readonly DraftComment[];
  /** Every finding posted, wherever it lands. */
  readonly findings: readonly string[];
  /** How many are only in the summary. */
  readonly inBody: number;
}

export type ReviewEvent = "COMMENT" | "REQUEST_CHANGES" | "APPROVE";

/** The review as confirmed in the preview. */
export interface PostRequest {
  readonly number: number;
  readonly commitId: string;
  readonly body: string;
  readonly event: ReviewEvent;
  readonly comments: readonly DraftComment[];
  readonly findings: readonly string[];
}

export interface Posted {
  readonly url: string;
  readonly report: ReviewReport | null;
  /** Set when the review was posted but ws review acted failed. */
  readonly warning: string | null;
}

/** A finding to fix, with the title the report shows. */
export interface FixFinding {
  readonly id: string;
  readonly title: string;
}

export type FixTarget = "requester" | "agent";

/** The agent that asked for the review, and whether it can take the fixes. */
export interface FixRequester {
  readonly workspaceId: string;
  readonly sessionId: string | null;
  readonly path: string;
  readonly status: Status | null;
  readonly available: boolean;
  /** Why it can't: "removed", "stopped: resume it first". */
  readonly reason: string | null;
}

/** The fix agent ws claude would start. */
export interface FixAgentPlan {
  readonly name: string;
  readonly spec: string;
  /** The branch a fork pull request's fix is pushed to instead. */
  readonly branch: string | null;
  /** The command, without the message. */
  readonly command: string;
}

export interface FixPlan {
  readonly findings: readonly string[];
  readonly requester: FixRequester | null;
  /** The requester when it can take the fixes, else a fix agent. */
  readonly target: FixTarget;
  readonly agent: FixAgentPlan;
  readonly requesterMessage: string;
  readonly agentMessage: string;
}

export interface StartFix {
  readonly findings: readonly string[];
  readonly agent: FixAgentPlan;
  readonly message: string;
}

export interface FixStarted {
  readonly agent: string;
  readonly session: string;
  readonly report: ReviewReport | null;
  readonly warning: string | null;
}

/** Which native notifications the app sends (ADR 0050). */
export interface NotificationSettings {
  readonly enabled: boolean;
  readonly needsInput: boolean;
  readonly done: boolean;
}

/** Which program opens a workspace (ADR 0051). */
export type OpenWith = "fileManager" | "editor";

/** The commands that open a workspace; "" uses the platform default. */
export interface OpenSettings {
  readonly fileManager: string;
  readonly editor: string;
}

/** The directory opened and the command run. */
export interface Opened {
  readonly dir: string;
  readonly command: readonly string[];
}

/** A pull request Q&A agent, started or found (ADR 0051). */
export interface AskStarted {
  readonly id: string;
  readonly session: string | null;
  readonly path: string;
  readonly already: boolean;
  /** The agent got a context bundle (`ws review context`). */
  readonly context: boolean;
}

/** Whether the installed Claude Code can run Ask. */
export interface AskPreflight {
  readonly claudeVersion: string | null;
  readonly supported: boolean;
  readonly reason: string | null;
}

/** What `ask_send` did with a follow-up question. */
export interface AskSent {
  readonly workspace: string;
  readonly session: string;
  readonly sent: boolean;
}

/**
 * A timing mark the desktop records for an Ask (S6), Unix milliseconds.
 * ipc_returned: `ws claude` returned. ready_for_input: the session is idle
 * (its first turn ended). first_answer: the first answer text after the
 * person's first question. (first_token is the name before first_answer: the server still accepts it on record for old clients; the UI does not show it.)
 */
export type AskMark = "t0" | "dialog_painted" | "ipc_returned" | "ready_for_input" | "first_answer";

/** $STATE/<id>/timings.json, schema v1 (docs/design/ask-phase0/tasks.md T1). Keys are snake_case on purpose. */
export interface AskTimings {
  readonly v: 1;
  readonly workspace: string;
  readonly ws: { readonly ws_started: number; readonly workspace_ready: number; readonly session_started: number } | null;
  readonly desktop: Readonly<Partial<Record<AskMark, number>>>;
}

export interface Settings {
  readonly reviews: ReviewSettings;
  readonly notifications: NotificationSettings;
  readonly open: OpenSettings;
}

export type ConfigType = "string" | "strings" | "duration" | "bool" | "hosts" | "int";
export type ConfigValue = string | boolean | readonly string[] | readonly ConfiguredHost[];

/** One key of config.toml, with its effective value and default (ws config). */
export interface ConfigSetting {
  readonly key: string;
  readonly type: ConfigType;
  readonly value: ConfigValue;
  readonly default: ConfigValue;
  readonly set: boolean;
}

export interface ConfigListing {
  readonly path: string;
  readonly settings: readonly ConfigSetting[];
}

export interface ConfigChange {
  readonly path: string;
  readonly setting: ConfigSetting;
  readonly changed: boolean;
}

/** `runner_settings_get`: the runner's keys, as config.toml holds them. */
export interface RunnerSettings {
  readonly runner: { readonly model: string };
  readonly endpoints: readonly EndpointSettings[];
  readonly models: readonly ModelSettings[];
  readonly roles: readonly RoleSettings[];
}

export interface EndpointSettings {
  readonly name: string;
  readonly url: string;
  readonly api: string;
  readonly probe: string;
  readonly request_timeout: string;
  readonly idle_timeout: string;
}

export interface ModelSettings {
  readonly alias: string;
  readonly endpoint: string;
  readonly id: string;
  readonly context_tokens: number;
  readonly max_output: number;
  readonly temperature: number;
  readonly reasoning: string;
}

export interface RoleSettings {
  readonly role: string;
  readonly runner: string;
  readonly model: string;
  readonly max_steps: number;
  readonly timeout: string;
  readonly max_tokens: number;
  readonly mcp_servers: readonly string[];
}

/** `daemon_status`: whether the runner service runs, and who started it. */
export interface DaemonStatus {
  readonly running: boolean;
  readonly pid: number | null;
  readonly origin: string | null;
  readonly started_at: string | null;
  readonly ws_version: string | null;
  readonly socket: string | null;
  readonly config_dir: string | null;
  readonly runners: readonly DaemonRunner[];
  readonly warnings: readonly string[];
}

export interface DaemonRunner {
  readonly workspace: string;
  readonly session: string;
  readonly pid: number | null;
  readonly state: string;
  readonly restarts: number;
  readonly adopted: boolean;
}

/** `daemon_restart`: what the service stopped, and what it kept running. */
export interface DaemonStopped {
  readonly stopped: boolean;
  readonly pid: number | null;
  readonly runners_stopped: readonly string[];
  readonly runners_kept: readonly string[];
  readonly warnings: readonly string[];
}

/** `runner_check`: what an endpoint serves, and whether a model is ready. */
export interface RunnerCheck {
  readonly endpoint: string;
  readonly url: string;
  readonly api: string;
  readonly probe: string;
  /** Null for an endpoint-only check: an endpoint with no model to check lists what it serves. */
  readonly model: string | null;
  readonly version: string | null;
  readonly capabilities: readonly string[] | null;
  readonly context_tokens: number | null;
  readonly models: readonly string[];
  readonly token_source: string | null;
  readonly warnings: readonly string[];
}

/** Workspace Online's WS_ONLINE_* settings; never the password itself. */
export interface OnlineSettings {
  readonly username: string;
  readonly addr: string;
  readonly publicUrl: string | null;
  readonly secureCookie: boolean;
  readonly sessionDays: number;
  readonly trustProxy: boolean;
  readonly dataDir: string;
  readonly webDir: string;
  readonly vapidSubject: string;
  readonly password: "plain" | "hash";
}

export interface Environment {
  /** desktop.json's path; null when the app keeps settings in memory only. */
  readonly stateFile: string | null;
  /** WS_CONFIG_DIR, or null when unset or empty. */
  readonly wsConfigDir: string | null;
  /** CLAUDE_CONFIG_DIR, or null when unset or empty. */
  readonly claudeConfigDir: string | null;
  /** The PATH the app runs ws and claude with. */
  readonly path: string;
  /** Set only by ws-online. */
  readonly online: OnlineSettings | null;
}

export interface LoopError {
  readonly code: string;
  readonly message: string;
}

/** A loop's run: the workspace and session it started, or why it couldn't. */
export interface LoopRun {
  readonly startedAt: string;
  readonly workspace: string | null;
  readonly session: string | null;
  readonly error: LoopError | null;
}

/** An agent loop, from `ws loop list --json` (ADR 0048). */
export interface Loop {
  readonly name: string;
  /** The display name; "" when the loop has none. */
  readonly title: string;
  readonly every: string;
  readonly prompt: string;
  readonly specs: readonly string[];
  readonly model: string | null;
  readonly permissionMode: string | null;
  readonly keep: number;
  readonly paused: boolean;
  readonly createdAt: string;
  readonly nextRunAt: string | null;
  readonly lastRun: LoopRun | null;
  readonly script: string | null;
  readonly scriptTimeout: string | null;
  readonly vars: Readonly<Record<string, string>>;
  readonly lastGate: LoopGate | null;
  /** Whether runs start hidden (ADR 0057). */
  readonly hidden: boolean;
  /** What runs each run: "claude", "ws" or "claude-headless" (ADR 0070). */
  readonly runner: string | null;
  /** The endpoint a ws loop's runs use instead of the model's. */
  readonly endpoint: string | null;
  /** "local" or the name of the environment the loop lives on. */
  readonly environment: string;
  /** Read from an old snapshot, or the environment is offline. */
  readonly stale: boolean;
  /** Read from a snapshot: no prompt, script or vars. */
  readonly summary: boolean;
}

/** A loop's last gate check, from `ws loop list --json` (ADR 0049). */
export interface LoopGate {
  readonly at: string;
  readonly outcome: "passed" | "skipped" | "timed_out" | "failed";
  readonly exitCode: number | null;
  readonly message: string | null;
}

export interface LoopVar {
  readonly key: string;
  readonly value: string;
}

export interface LoopListing {
  readonly loops: readonly Loop[];
  readonly warnings: readonly string[];
  /** What the environment's connection was when the list was read; null for local. */
  readonly environmentStatus: EnvironmentStatus | null;
  /** The environment hasn't reported its loops yet. */
  readonly loopsUnknown: boolean;
}

export interface NewLoop {
  readonly name: string;
  readonly title?: string;
  readonly every: string;
  readonly prompt: string;
  readonly specs: readonly string[];
  readonly keep?: number;
  readonly model?: string;
  readonly permissionMode?: string;
  readonly script?: string;
  readonly scriptTimeout?: string;
  readonly vars?: readonly LoopVar[];
  /** Left out to keep ws's default or the loop's setting (ADR 0057). */
  readonly hidden?: boolean;
  /** "claude", "ws" or "claude-headless"; the form sends it on every edit (ADR 0070). */
  readonly runner?: string;
  readonly endpoint?: string;
  /** The environment the loop lives on; left out for this machine. */
  readonly environment?: string;
  /** The person confirmed what a remote loop runs (R3); sends --yes. */
  readonly confirmed?: boolean;
  /** The loop's values before the edit; a remote edit sends only what differs. */
  readonly previous?: NewLoop;
}

/** The workspace a loop run started. */
export interface LoopStarted {
  readonly name: string;
  readonly workspace: string;
  readonly session: string;
  readonly path: string;
}

export type LoopRunStatus = "running" | "done" | "succeeded" | "failed" | "start_failed" | "skipped" | "gone" | "blocked" | "needs_attention";

/** A run's verdict, from its report (ADR 0056). */
export interface LoopRunVerdict {
  readonly verdict: string;
  readonly outcome: "pass" | "fail" | "blocked";
  readonly recordedAt: string;
  readonly report: string | null;
}

/** One run in a loop's history, from `ws loop history --json`. */
export interface LoopHistoryRun {
  readonly seq: number;
  readonly status: LoopRunStatus;
  readonly trigger: string;
  readonly startedAt: string;
  readonly finishedAt: string | null;
  readonly durationSeconds: number | null;
  readonly workspace: string | null;
  readonly workspaceExists: boolean;
  readonly session: string | null;
  readonly error: LoopError | null;
  readonly gate: LoopGate | null;
  readonly repeats: number;
  readonly verdict: LoopRunVerdict | null;
}

export interface LoopHistory {
  readonly loop: string;
  readonly runs: readonly LoopHistoryRun[];
  readonly total: number;
  readonly warnings: readonly string[];
}

export interface LoopRunDetail {
  readonly loop: string;
  readonly run: LoopHistoryRun;
  readonly reportText: string | null;
  readonly warnings: readonly string[];
}

/** One key of a loop's memory (ADR 0056). */
export interface LoopMemoryEntry {
  readonly key: string;
  readonly value: string;
  readonly rev: number;
  readonly updatedAt: string;
  readonly updatedBy: string | null;
}

export interface LoopMemory {
  readonly loop: string;
  readonly entries: readonly LoopMemoryEntry[];
  readonly bytes: number;
  readonly warnings: readonly string[];
}

export interface LoopMemorySet {
  readonly loop: string;
  readonly entry: LoopMemoryEntry;
  readonly warnings: readonly string[];
}

export interface LoopMemoryRemoved {
  readonly loop: string;
  readonly key: string;
  readonly removed: boolean;
  readonly warnings: readonly string[];
}

export interface LoopCleared {
  readonly loop: string;
  readonly removed: number;
  readonly warnings: readonly string[];
}

export interface DiskStats {
  readonly path: string;
  readonly totalBytes: number;
  readonly usedBytes: number;
}

export interface HostStats {
  /** Busy % since the previous stats_get; null on the first call. */
  readonly cpuPercent: number | null;
  readonly cpuCount: number | null;
  readonly loadAverage: readonly [number, number, number] | null;
  readonly memoryTotalBytes: number | null;
  readonly memoryUsedBytes: number | null;
  /** Filesystem of $WS_CONFIG_DIR, else $HOME. */
  readonly disk: DiskStats | null;
}

export interface TokenCounts {
  readonly requests: number;
  /** Uncached input. */
  readonly inputTokens: number;
  readonly outputTokens: number;
  /** Part of outputTokens. */
  readonly thinkingTokens: number;
  /** 5m + 1h. */
  readonly cacheWriteTokens: number;
  readonly cacheReadTokens: number;
  /** input + output + cacheWrite + cacheRead. */
  readonly totalTokens: number;
  /** Estimate at API rates. */
  readonly costUsd: number;
  /** cacheRead / (input + cacheRead + cacheWrite). */
  readonly cacheHitRatio: number | null;
}

export interface ModelUsage extends TokenCounts {
  /** As in the transcript, e.g. "claude-haiku-5-5". */
  readonly model: string;
  /** "Haiku 5.5"; the model id when it can't be parsed. */
  readonly label: string;
  readonly family: "opus" | "sonnet" | "haiku" | "fable" | "mythos" | "other";
  /** False: no rate known, costUsd is 0. */
  readonly priced: boolean;
  readonly sessions: number;
  readonly activeMinutes: number;
  readonly linesAdded: number;
  readonly linesRemoved: number;
}

export interface LanguageLines {
  readonly language: string;
  readonly linesAdded: number;
  readonly linesRemoved: number;
  readonly edits: number;
}

export interface Usage {
  readonly totals: TokenCounts;
  /** Transcript files with a request in the window. */
  readonly sessions: number;
  readonly activeMinutes: number;
  /** totalTokens descending, then model ascending. */
  readonly byModel: readonly ModelUsage[];
  /** linesAdded descending, then language ascending. */
  readonly byLanguage: readonly LanguageLines[];
}

export interface ProductivityRow {
  readonly model: string;
  readonly label: string;
  readonly family: ModelUsage["family"];
  readonly language: string;
  readonly linesAdded: number;
  readonly linesRemoved: number;
  readonly edits: number;
  /** Allocated by lines changed, see ADR 0059. */
  readonly activeMinutes: number;
  /** Allocated totalTokens. */
  readonly tokens: number;
  /** Allocated cost. */
  readonly costUsd: number;
  /** 0..1. */
  readonly shareOfLanguage: number | null;
  readonly locPerMinute: number | null;
  readonly minutesPer100Loc: number | null;
  readonly tokensPerLoc: number | null;
  readonly costPerLoc: number | null;
}

export interface ScanInfo {
  /** Transcript files known after the refresh. */
  readonly files: number;
  /** Files read (wholly or from an offset) by this refresh. */
  readonly filesRead: number;
  readonly bytesRead: number;
  readonly durationMs: number;
  /** True: within MIN_REFRESH of the last refresh, nothing scanned. */
  readonly cached: boolean;
}

export interface Stats {
  readonly generatedAtMs: number;
  readonly sinceMs: number | null;
  readonly system: HostStats;
  readonly usage: Usage;
  /** Language by total linesAdded desc, then linesAdded desc, then model asc. */
  readonly productivity: readonly ProductivityRow[];
  readonly scan: ScanInfo;
  readonly warnings: readonly string[];
}

const isAppError = (value: unknown): value is AppError =>
  typeof value === "object" && value !== null && "code" in value && "message" in value;

/** Normalizes whatever a failed invoke rejected with into an AppError. */
export const toAppError = (value: unknown): AppError => {
  if (isAppError(value)) {
    return value;
  }
  if (value instanceof Error) {
    return { code: "internal", message: value.message };
  }
  return { code: "internal", message: String(value) };
};

const call = async <T>(command: string, args?: Record<string, unknown>): Promise<T> => {
  try {
    return await transport().invoke<T>(command, args);
  } catch (err: unknown) {
    throw toAppError(err);
  }
};

/** A feed item's id as `ws` makes it (internal/mail/id.go); anything else in a link is ignored. */
const feedItemId = /^m-[0-9A-Z]{26}$/;

const asItemId = (value: unknown): string | null => (typeof value === "string" && feedItemId.test(value) ? value : null);

/** Passes a service worker's choice to the handler for it; a message with an item opens the item, not the agent. */
const followSelect = (data: unknown, onKey: (key: string) => void, onItem: (id: string) => void): void => {
  if (typeof data !== "object" || data === null) {
    return;
  }
  const message = data as { readonly type?: unknown; readonly key?: unknown; readonly item?: unknown };
  if (message.type !== "select") {
    return;
  }
  if (message.item !== undefined) {
    const item = asItemId(message.item);
    if (item !== null) {
      onItem(item);
    }
    return;
  }
  if (typeof message.key === "string") {
    onKey(message.key);
  }
};

/** Choices in web mode: an ?agent= or ?item= link on load (once) and notification clicks from the service worker. */
const webTraySelect = (handler: (key: string) => void, onItem: (id: string) => void): (() => void) => {
  const url = new URL(location.href);
  const agent = url.searchParams.get("agent");
  const item = url.searchParams.get("item");
  if (agent !== null || item !== null) {
    url.searchParams.delete("agent");
    url.searchParams.delete("item");
    history.replaceState(null, "", url);
  }
  if (agent !== null) {
    handler(agent);
  }
  const id = asItemId(item);
  if (id !== null) {
    onItem(id);
  }
  if (navigator.serviceWorker === undefined) {
    return () => undefined;
  }
  const onMessage = (event: MessageEvent<unknown>): void => followSelect(event.data, handler, onItem);
  navigator.serviceWorker.addEventListener("message", onMessage);
  return () => navigator.serviceWorker.removeEventListener("message", onMessage);
};

export const api = {
  listEntries: async (): Promise<Listing> => call<Listing>("list_entries"),
  cacheRepos: async (): Promise<readonly string[]> => call<string[]>("cache_repos"),
  cacheList: async (): Promise<CacheListing> => call<CacheListing>("cache_list"),
  cacheRefs: async (id: string): Promise<RefListing> => call<RefListing>("cache_refs", { id }),
  cacheResolve: async (spec: string): Promise<Resolution> => call<Resolution>("cache_resolve", { spec }),
  cacheFetch: async (ids: readonly string[], all: boolean): Promise<readonly RepoResult[]> =>
    call<RepoResult[]>("cache_fetch", { ids, all }),
  cacheAdd: async (spec: string): Promise<AddedRepo> => call<AddedRepo>("cache_add", { spec }),
  cacheRemove: async (id: string): Promise<void> => call<void>("cache_remove", { id }),
  cacheSearch: async (query: string, refs: boolean, limit: number): Promise<readonly SearchMatch[]> =>
    call<SearchMatch[]>("cache_search", { query, refs, limit }),
  configList: async (): Promise<ConfigListing> => call<ConfigListing>("config_list"),
  configSet: async (key: string, values: readonly string[]): Promise<ConfigChange> => call<ConfigChange>("config_set", { key, values }),
  configUnset: async (key: string): Promise<ConfigChange> => call<ConfigChange>("config_unset", { key }),
  runnerSettingsGet: async (): Promise<RunnerSettings> => call<RunnerSettings>("runner_settings_get"),
  daemonStatus: async (): Promise<DaemonStatus> => call<DaemonStatus>("daemon_status"),
  daemonRestart: async (): Promise<DaemonStopped> => call<DaemonStopped>("daemon_restart"),
  runnerCheck: async (endpoint: string, model: string): Promise<RunnerCheck> => call<RunnerCheck>("runner_check", { endpoint, model }),
  endpointTokenSet: async (name: string, token: string): Promise<void> => call<void>("endpoint_token_set", { name, token }),
  settingsEnvironment: async (): Promise<Environment> => call<Environment>("settings_environment"),
  createAgent: async (request: NewAgent): Promise<Created> => call<Created>("create_agent", { request }),
  removeEntry: async (
    workspaceId: string | null,
    sessionId: string | null,
    keepChildren = false,
    environment = "local",
  ): Promise<void> => call<void>("remove_entry", { workspaceId, sessionId, keepChildren, environment }),
  renameWorkspace: async (workspaceId: string, name: string, environment = "local"): Promise<Renamed> =>
    call<Renamed>("rename_workspace", { workspaceId, name, environment }),
  setWorkspaceHidden: async (workspaceId: string, hidden: boolean, environment = "local"): Promise<HiddenSet> =>
    call<HiddenSet>("set_workspace_hidden", { workspaceId, hidden, environment }),
  resetProgress: async (workspaceId: string, environment = "local"): Promise<ProgressReset> =>
    call<ProgressReset>("reset_progress", { workspaceId, environment }),
  stopAgent: async (sessionId: string, workspaceId: string | null = null, environment = "local"): Promise<void> =>
    call<void>("stop_agent", { sessionId, workspaceId, environment }),
  environmentsList: async (): Promise<EnvironmentListing> => call<EnvironmentListing>("environments_list"),
  environmentAdd: async (name: string): Promise<EnrollmentCode> => call<EnrollmentCode>("environment_add", { name }),
  environmentRotate: async (name: string): Promise<EnrollmentCode> => call<EnrollmentCode>("environment_rotate", { name }),
  environmentRemove: async (name: string): Promise<EnvironmentRemoved> =>
    call<EnvironmentRemoved>("environment_remove", { name }),
  environmentsCaStatus: async (): Promise<CaStatus> => call<CaStatus>("environments_ca_status"),
  environmentsCaRotate: async (finish: boolean, force: boolean): Promise<CaRotated> =>
    call<CaRotated>("environments_ca_rotate", { finish, force }),
  runnerStop: async (workspaceId: string): Promise<RunnerStopped> =>
    call<RunnerStopped>("runner_stop", { id: workspaceId }),
  restoreAgents: async (): Promise<readonly string[]> => call<string[]>("restore_agents"),
  resumeAgent: async (workspaceId: string, environment = "local"): Promise<Resumed> =>
    call<Resumed>("resume_agent", { workspaceId, environment }),
  mailSend: async (
    workspaceId: string,
    environment: string | undefined,
    kind: string,
    text: string,
    replyTo: string | null,
  ): Promise<MailSent> =>
    call<MailSent>("mail_send", { workspaceId, environment: environment ?? "local", kind, text, replyTo }),
  mailList: async (workspaceId: string, environment: string | undefined, openOnly: boolean): Promise<MailMessage[]> =>
    call<MailMessage[]>("mail_list", { workspaceId, environment: environment ?? "local", openOnly }),
  /** Watches a workspace's mailbox: batches arrive on `onBatch`; settles when the watch ends, rejects when `ws` fails. */
  mailWatch: async (
    workspaceId: string,
    environment: string | undefined,
    afterSeq: number,
    onBatch: (batch: MailBatch) => void,
  ): Promise<void> => {
    const channel = transport().channel<MailBatch>(onBatch);
    return call<void>("mail_watch", { workspaceId, environment: environment ?? "local", afterSeq, onBatch: channel.arg });
  },
  mailReply: async (id: string, text: string, allow: boolean | undefined): Promise<MailSent> =>
    call<MailSent>("mail_reply", { id, text, allow: allow ?? null }),
  feedGet: async (): Promise<FeedState> => call<FeedState>("feed_get"),
  feedItem: async (id: string): Promise<FeedItem> => call<FeedItem>("feed_item", { id }),
  feedAnswer: async (id: string, text: string): Promise<FeedSent> => call<FeedSent>("feed_answer", { id, text }),
  /** Approves a blocked action. `sha256` is the `command_sha256` that came with the command shown. */
  feedAllow: async (id: string, sha256: string): Promise<FeedSent> => call<FeedSent>("feed_allow", { id, sha256 }),
  feedRead: async (ids: readonly string[]): Promise<FeedMarked> => call<FeedMarked>("feed_read", { ids }),
  /**
   * Calls handler each time the watcher has a new snapshot or status, and in the web app each time the socket
   * connects, since a `feed` event sent while it was down never arrives. Resolves to an unsubscribe.
   */
  onFeed: async (handler: () => void): Promise<() => void> => {
    const stopFeed = await transport().listen<unknown>("feed", () => handler());
    if (!isWeb()) {
      return stopFeed;
    }
    const stopConnected = await transport().listen<unknown>("connected", () => handler());
    return () => {
      stopFeed();
      stopConnected();
    };
  },
  openExternal: async (target: string): Promise<void> => {
    if (!isWeb()) {
      return call<void>("open_external", { target });
    }
    if (/^https?:\/\//.test(target)) {
      window.open(target, "_blank", "noopener");
    }
  },
  readTranscript: async (sessionId: string, offset: number, workspaceId: string | null): Promise<TranscriptChunk> =>
    call<TranscriptChunk>("read_transcript", { sessionId, offset, workspaceId }),
  terminalOpen: async (
    spec: TermSpec,
    cols: number,
    rows: number,
    onEvent: (event: TermEvent) => void,
  ): Promise<number> => {
    const channel = transport().channel<TermEvent>(onEvent);
    return call<number>("terminal_open", { spec, cols, rows, onEvent: channel.arg });
  },
  terminalWrite: async (id: number, data: string): Promise<void> => call<void>("terminal_write", { id, data }),
  terminalResize: async (id: number, cols: number, rows: number): Promise<void> =>
    call<void>("terminal_resize", { id, cols, rows }),
  terminalClose: async (id: number): Promise<void> => call<void>("terminal_close", { id }),
  reviewsView: async (): Promise<ReviewsView> => call<ReviewsView>("reviews_view"),
  reviewsCheckNow: async (): Promise<ReviewsView> => call<ReviewsView>("reviews_check_now"),
  reviewsLoadRepos: async (): Promise<ReviewsView> => call<ReviewsView>("reviews_load_repos"),
  reviewsSetWatch: async (repo: string, watch: boolean, autoReview: boolean, environment = "local"): Promise<ReviewsView> =>
    call<ReviewsView>("reviews_set_watch", { repo, watch, autoReview, environment }),
  reviewsSetHosts: async (hosts: readonly ConfiguredHost[]): Promise<ReviewsView> => call<ReviewsView>("reviews_set_hosts", { hosts }),
  reviewsSetToken: async (host: string, token: string): Promise<ReviewsView> =>
    call<ReviewsView>("reviews_set_token", { host, token }),
  reviewsDismiss: async (repo: string, number: number, head: string): Promise<ReviewsView> =>
    call<ReviewsView>("reviews_dismiss", { repo, number, head }),
  reviewsRestore: async (repo: string, number: number): Promise<ReviewsView> =>
    call<ReviewsView>("reviews_restore", { repo, number }),
  reviewsAddUrl: async (url: string, environment = "local"): Promise<AddedUrl> => call<AddedUrl>("reviews_add_url", { url, environment }),
  reviewsPlan: async (repo: string, number: number, environment?: string): Promise<ReviewPlan> =>
    call<ReviewPlan>("reviews_plan", { repo, number, environment }),
  reviewsProfiles: async (environment = "local"): Promise<readonly ListedProfile[]> =>
    call<ListedProfile[]>("reviews_profiles", { environment }),
  reviewsProfileShow: async (name: string): Promise<ProfileDetail> => call<ProfileDetail>("reviews_profile_show", { name }),
  reviewsProfileAdd: async (name: string, draft: ProfileDraft): Promise<ProfileDetail> =>
    call<ProfileDetail>("reviews_profile_add", { name, draft }),
  reviewsProfileEdit: async (name: string, draft: ProfileDraft): Promise<ProfileDetail> =>
    call<ProfileDetail>("reviews_profile_edit", { name, draft }),
  reviewsProfileRemove: async (name: string): Promise<ProfileRemoved> =>
    call<ProfileRemoved>("reviews_profile_remove", { name }),
  rolesList: async (): Promise<readonly ListedRole[]> => call<ListedRole[]>("roles_list"),
  rolesShow: async (name: string): Promise<RoleDetail> => call<RoleDetail>("roles_show", { name }),
  rolesAdd: async (name: string, draft: RoleDraft): Promise<RoleDetail> => call<RoleDetail>("roles_add", { name, draft }),
  rolesEdit: async (name: string, draft: RoleDraft): Promise<RoleDetail> => call<RoleDetail>("roles_edit", { name, draft }),
  rolesRemove: async (name: string): Promise<RoleRemoved> => call<RoleRemoved>("roles_remove", { name }),
  artifactList: async (
    kind: ArtifactKind | null,
    workspace: string | null,
    conversation: string | null = null,
  ): Promise<readonly ArtifactSummary[]> => call<ArtifactSummary[]>("artifact_list", { kind, workspace, conversation }),
  artifactCite: async (workspace: string, refs: readonly string[]): Promise<readonly CitedRef[]> =>
    call<CitedRef[]>("artifact_cite", { workspace, refs }),
  artifactShow: async (id: string): Promise<Artifact> => call<Artifact>("artifact_show", { id }),
  artifactRead: async (id: string, rev: number | null): Promise<ArtifactContent> =>
    call<ArtifactContent>("artifact_read", { id, rev }),
  artifactAdd: async (name: string, title: string | null, dataBase64: string): Promise<Artifact> =>
    call<Artifact>("artifact_add", { name, title, dataBase64 }),
  artifactRemove: async (id: string): Promise<void> => call<void>("artifact_remove", { id }),
  artifactComments: async (id: string): Promise<CommentList> => call<CommentList>("artifact_comments", { id }),
  artifactCommentAdd: async (id: string, body: string, reply: string | null, anchor: NewAnchor | null): Promise<CommentAdded> =>
    call<CommentAdded>("artifact_comment_add", { id, body, reply, anchor }),
  artifactCommentResolve: async (id: string, thread: string, reopen: boolean): Promise<Thread> =>
    call<Thread>("artifact_comment_resolve", { id, thread, reopen }),
  wikiScopes: async (workspace: string | null): Promise<WikiScopesResult> =>
    call<WikiScopesResult>("wiki_scopes", { workspace }),
  wikiList: async (scope: string, prefix: string | null, tag: string | null, workspace: string | null): Promise<WikiListResult> =>
    call<WikiListResult>("wiki_list", { scope, prefix, tag, workspace }),
  wikiShow: async (reference: string, workspace: string | null): Promise<WikiShowResult> =>
    call<WikiShowResult>("wiki_show", { reference, workspace }),
  wikiPut: async (page: WikiPutInput, workspace: string | null): Promise<WikiPutResult> =>
    call<WikiPutResult>("wiki_put", { page, workspace }),
  wikiMove: async (reference: string, newPath: string, baseEtag: string | null, rewrite: boolean, workspace: string | null): Promise<WikiMoveResult> =>
    call<WikiMoveResult>("wiki_move", { reference, newPath, baseEtag, rewrite, workspace }),
  wikiRemove: async (reference: string, baseEtag: string | null, workspace: string | null): Promise<WikiRemoveResult> =>
    call<WikiRemoveResult>("wiki_remove", { reference, baseEtag, workspace }),
  wikiSearch: async (query: string, scopes: readonly string[] | null, limit: number | null, sort: string | null, workspace: string | null): Promise<WikiSearchResult> =>
    call<WikiSearchResult>("wiki_search", { query, scopes, limit, sort, workspace }),
  wikiLinks: async (reference: string, workspace: string | null): Promise<WikiLinksResult> =>
    call<WikiLinksResult>("wiki_links", { reference, workspace }),
  wikiGraph: async (scopes: readonly string[] | null, root: string | null, depth: number | null, limit: number | null, workspace: string | null): Promise<WikiGraphResult> =>
    call<WikiGraphResult>("wiki_graph", { scopes, root, depth, limit, workspace }),
  wikiCheck: async (scopes: readonly string[] | null, workspace: string | null): Promise<WikiCheckResult> =>
    call<WikiCheckResult>("wiki_check", { scopes, workspace }),
  wikiProjects: async (): Promise<WikiProjectListResult> => call<WikiProjectListResult>("wiki_projects"),
  wikiProjectSet: async (workspace: string, project: string | null, mode: "set" | "clear" | "unset"): Promise<WikiProjectSetResult> =>
    call<WikiProjectSetResult>("wiki_project_set", { workspace, project, mode }),
  wikiConversations: async (workspace: string): Promise<WikiConversationsResult> =>
    call<WikiConversationsResult>("wiki_conversations", { workspace }),
  wikiCite: async (workspace: string, refs: readonly string[]): Promise<WikiCiteResult> =>
    call<WikiCiteResult>("wiki_cite", { workspace, refs }),
  wikiSync: async (): Promise<WikiSyncResult> => call<WikiSyncResult>("wiki_sync"),
  reviewsStart: async (plan: ReviewPlan): Promise<Started> => call<Started>("reviews_start", { plan }),
  reviewReport: async (repo: string, gitRef: string, refresh: boolean, environment = "local", reviewId?: string): Promise<ReviewReport> =>
    call<ReviewReport>("review_report", { repo, gitRef, refresh, environment, reviewId }),
  reviewDecide: async (repo: string, gitRef: string, request: DecideRequest, environment = "local", reviewId?: string): Promise<ReviewReport> =>
    call<ReviewReport>("review_decide", { repo, gitRef, request, environment, reviewId }),
  reviewOpenReport: async (repo: string, gitRef: string, environment = "local", reviewId?: string): Promise<string> => {
    if (!isWeb()) {
      return call<string>("review_open_report", { repo, gitRef, environment, reviewId });
    }
    const tab = window.open("about:blank", "_blank");
    try {
      const path = await call<string>("review_open_report", { repo, gitRef, environment, reviewId });
      if (tab !== null) {
        tab.location.href = path;
      }
      return path;
    } catch (err: unknown) {
      tab?.close();
      throw err;
    }
  },
  reviewCommentPlan: async (repo: string, gitRef: string, number: number, environment = "local", reviewId?: string): Promise<CommentPlan> =>
    call<CommentPlan>("review_comment_plan", { repo, gitRef, number, environment, reviewId }),
  reviewCommentPost: async (repo: string, gitRef: string, request: PostRequest, environment = "local", reviewId?: string): Promise<Posted> =>
    call<Posted>("review_comment_post", { repo, gitRef, request, environment, reviewId }),
  reviewFixPlan: async (
    repo: string,
    gitRef: string,
    review: string,
    findings: readonly FixFinding[],
    environment = "local",
    reviewId?: string,
  ): Promise<FixPlan> => call<FixPlan>("review_fix_plan", { repo, gitRef, review, findings, environment, reviewId }),
  reviewFixStart: async (repo: string, gitRef: string, request: StartFix, environment = "local", reviewId?: string): Promise<FixStarted> =>
    call<FixStarted>("review_fix_start", { repo, gitRef, request, environment, reviewId }),
  reviewFixSent: async (
    repo: string,
    gitRef: string,
    findings: readonly string[],
    agent: string,
    environment = "local",
    reviewId?: string,
  ): Promise<ReviewReport> => call<ReviewReport>("review_fix_sent", { repo, gitRef, findings, agent, environment, reviewId }),
  settingsGet: async (): Promise<Settings> => call<Settings>("settings_get"),
  versions: async (): Promise<Versions> => call<Versions>("versions"),
  settingsSetReviews: async (reviews: ReviewSettings): Promise<Settings> =>
    call<Settings>("settings_set_reviews", { reviews }),
  settingsSetNotifications: async (notifications: NotificationSettings): Promise<Settings> =>
    call<Settings>("settings_set_notifications", { notifications }),
  workspaceOpen: async (openWith: OpenWith, path: string, repos: readonly string[]): Promise<Opened> =>
    call<Opened>("workspace_open", { with: openWith, path, repos }),
  openDefaults: async (): Promise<OpenSettings> => call<OpenSettings>("open_defaults"),
  settingsSetOpen: async (open: OpenSettings): Promise<Settings> => call<Settings>("settings_set_open", { open }),
  reviewsAsk: async (repo: string, number: number): Promise<AskStarted> => call<AskStarted>("reviews_ask", { repo, number }),
  askPreflight: async (): Promise<AskPreflight> => call<AskPreflight>("ask_preflight"),
  askSend: async (workspaceId: string, text: string): Promise<AskSent> => call<AskSent>("ask_send", { workspaceId, text }),
  askTimingsRecord: async (workspaceId: string, marks: Readonly<Partial<Record<AskMark, number>>>): Promise<AskTimings> =>
    call<AskTimings>("ask_timings_record", { workspaceId, marks }),
  /**
   * Calls handler with the agent's key each time the tray menu selects one, and onItem with a feed item's
   * id each time a link or a notification of the web app opens one; resolves to an unsubscribe.
   */
  onTraySelect: async (handler: (key: string) => void, onItem: (id: string) => void): Promise<() => void> => {
    if (isWeb()) {
      return webTraySelect(handler, onItem);
    }
    return transport().listen<{ readonly key: string }>("tray-select", (payload) => handler(payload.key));
  },
  loopsList: async (environment = "local"): Promise<LoopListing> => call<LoopListing>("loops_list", { environment }),
  loopsAdd: async (request: NewLoop): Promise<Loop> => call<Loop>("loops_add", { request }),
  loopsEdit: async (request: NewLoop): Promise<Loop> => call<Loop>("loops_edit", { request }),
  loopsSetPaused: async (name: string, paused: boolean, environment = "local"): Promise<Loop> =>
    call<Loop>("loops_set_paused", { name, paused, environment }),
  loopsRemove: async (name: string, confirmed = false, environment = "local"): Promise<Loop> =>
    call<Loop>("loops_remove", { name, confirmed, environment }),
  loopsRunNow: async (name: string, environment = "local"): Promise<LoopStarted> => call<LoopStarted>("loops_run_now", { name, environment }),
  loopsHistory: async (name: string, limit: number | null, environment = "local"): Promise<LoopHistory> =>
    call<LoopHistory>("loops_history", { name, limit, environment }),
  loopsHistoryRun: async (name: string, seq: number, environment = "local"): Promise<LoopRunDetail> =>
    call<LoopRunDetail>("loops_history_run", { name, seq, environment }),
  loopsHistoryClear: async (name: string, confirmed = false, environment = "local"): Promise<LoopCleared> =>
    call<LoopCleared>("loops_history_clear", { name, confirmed, environment }),
  loopsMemory: async (name: string, environment = "local"): Promise<LoopMemory> => call<LoopMemory>("loops_memory", { name, environment }),
  loopsMemorySet: async (name: string, key: string, value: string, expectRev: number | null, environment = "local"): Promise<LoopMemorySet> =>
    call<LoopMemorySet>("loops_memory_set", { name, key, value, expectRev, environment }),
  loopsMemoryRemove: async (name: string, key: string, environment = "local"): Promise<LoopMemoryRemoved> =>
    call<LoopMemoryRemoved>("loops_memory_remove", { name, key, environment }),
  loopsMemoryClear: async (name: string, confirmed = false, environment = "local"): Promise<LoopCleared> =>
    call<LoopCleared>("loops_memory_clear", { name, confirmed, environment }),
  statsGet: async (sinceMs: number | null): Promise<Stats> => call<Stats>("stats_get", { sinceMs }),
};

export type Api = typeof api;
