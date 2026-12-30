//! The list the app shows: `ws list --json` workspaces, plus Claude Code
//! background sessions that aren't in a workspace, with detail from each
//! session's job state.

use crate::jobs::JobState;
use serde::{Deserialize, Serialize};
use serde_json::Value;

/// How long a session without a process counts as starting, as in
/// `ws list` (ADR 0024).
const STARTING_WINDOW_MS: i64 = 10_000;
/// Most scope environments kept per entry (envscope.MaxEntries).
const MAX_SCOPE_ENVS: usize = 64;
/// Longest environment name, id or workspace id kept.
const MAX_SCOPE_FIELD: usize = 128;

#[derive(Debug, Deserialize)]
pub struct WsList {
    pub workspaces: Vec<WsWorkspace>,
    #[serde(default)]
    pub warnings: Vec<Value>,
}

#[derive(Debug, Deserialize)]
pub struct WsWorkspace {
    pub id: Option<String>,
    /// The display name, from `--name` or `ws rename` (ADR 0036).
    #[serde(default)]
    pub name: Option<String>,
    pub path: String,
    pub created_at: Option<String>,
    pub session: Option<WsSession>,
    #[serde(default)]
    pub repos: Vec<Repo>,
    /// The review record of a workspace `ws review start` made (ADR 0039).
    #[serde(default)]
    pub review: Option<ReviewRecord>,
    /// Left out of the default views (ADR 0043).
    #[serde(default)]
    pub hidden: bool,
    /// The workspace this one was started from (ADR 0044).
    #[serde(default)]
    pub parent: Option<String>,
    /// The loop run this workspace is, with what it asks of a person (ADR 0057).
    #[serde(default)]
    pub loop_run: Option<WsLoopRun>,
    /// The workspace's own step record, null without one (ADR 0077).
    #[serde(default)]
    pub progress: Option<WsProgress>,
    /// Its steps plus its descendants', null when there are none (ADR 0077).
    #[serde(default)]
    pub rollup: Option<WsRollup>,
    /// The environment the workspace runs in: "local" or a name.
    #[serde(default)]
    pub environment: Option<String>,
    /// "online" or "offline" for the environment.
    #[serde(default)]
    pub environment_status: Option<String>,
    /// The environment's snapshot is old (top level, not the session's).
    #[serde(default)]
    pub stale: Option<bool>,
    /// The state of the remote agent that runs the session.
    #[serde(default)]
    pub agent_state: Option<String>,
    /// The parent of a cross-environment child, null otherwise (ADR 0082).
    #[serde(default)]
    pub scope_parent: Option<WsScopeParent>,
    /// The environments the workspace may start children on, null otherwise (ADR 0082).
    #[serde(default)]
    pub scope: Option<Vec<WsScopeEnv>>,
}

/// A cross-environment child's parent, from `ws list`'s `scope_parent` (ADR 0082).
#[derive(Debug, Deserialize)]
pub struct WsScopeParent {
    pub environment: String,
    pub workspace: String,
}

/// One environment of a workspace's scope, from `ws list`'s `scope`.
#[derive(Debug, Deserialize)]
pub struct WsScopeEnv {
    pub id: String,
    pub name: String,
    pub state: String,
    #[serde(default)]
    pub current: bool,
}

/// A workspace's `progress` from `ws list` (ADR 0077).
#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct WsProgress {
    #[serde(default)]
    pub name: Option<String>,
    pub total: u64,
    pub done: u64,
    #[serde(default)]
    pub note: Option<String>,
    #[serde(default)]
    pub updated_at: Option<String>,
}

/// A workspace's `rollup` from `ws list`: its steps and its descendants' (ADR 0077).
#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct WsRollup {
    pub total: u64,
    pub done: u64,
    pub fraction: f64,
    /// The done steps that removed agents keep in this rollup (ADR 0092).
    #[serde(default)]
    pub retained: u64,
}

/// A session's `blocked` from `ws list`: why it waits, and the text of its dialog.
#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
pub struct WsBlocked {
    /// "approval", "input", "signed_out", "failed" and others.
    pub reason: String,
    #[serde(default)]
    pub detail: Option<String>,
}

/// The dialog text of a block that waits for the person: `approval` or `input`.
/// Any other block has none.
fn dialog_of(blocked: Option<&WsBlocked>) -> Option<String> {
    let blocked = blocked?;
    match blocked.reason.as_str() {
        "approval" | "input" => blocked.detail.clone(),
        _ => None,
    }
}

/// A loop run's `loop_run` from `ws list` (ADR 0057).
#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
pub struct WsLoopRun {
    #[serde(rename = "loop")]
    pub loop_name: String,
    /// "blocked" or "needs_attention"; null when nothing is asked.
    #[serde(default)]
    pub attention: Option<String>,
    /// When a blocked run recorded it; null otherwise, and from an older `ws`.
    /// Only the attention step reads it, so the frontend isn't sent it.
    #[serde(default, skip_serializing)]
    pub blocked_at: Option<String>,
}

/// What a review workspace reviews, from its `review.toml`.
#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct ReviewRecord {
    pub repo: String,
    /// The full commit reviewed.
    #[serde(rename = "ref")]
    pub git_ref: String,
    #[serde(default)]
    pub requester: String,
    #[serde(default)]
    pub profiles: Vec<ReviewProfile>,
    #[serde(default)]
    pub pr: Option<ReviewPr>,
}

#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
pub struct ReviewProfile {
    pub name: String,
    #[serde(default)]
    pub model: String,
    #[serde(default)]
    pub auto: bool,
}

#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct ReviewPr {
    pub number: u64,
    #[serde(default)]
    pub url: String,
}

#[derive(Debug, Deserialize)]
pub struct WsSession {
    pub kind: String,
    pub id: Option<String>,
    pub state: String,
    pub stale: Option<bool>,
    /// What runs the session: "claude", "ws", "claude-headless", or null for a shell.
    #[serde(default)]
    pub runner: Option<String>,
    /// The session's model id, as `ws list` reports it.
    #[serde(default)]
    pub model: Option<String>,
    /// Why the agent can't go on by itself, from its `waitingFor`; null when
    /// it can.
    #[serde(default)]
    pub blocked: Option<WsBlocked>,
    /// A `ws` runner's progress and endpoint, null for a Claude agent.
    #[serde(default)]
    pub ws_runner: Option<WsRunner>,
    /// A claude-headless child's own details, absent for any other session.
    #[serde(default)]
    pub claude_headless: Option<ClaudeHeadless>,
}

/// A claude-headless child's `claude_headless` from `ws list` (ADR 0093).
#[derive(Debug, Clone, Default, Deserialize, Serialize, PartialEq)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct ClaudeHeadless {
    #[serde(default)]
    pub claude_version: Option<String>,
    #[serde(default)]
    pub model: Option<String>,
    #[serde(default)]
    pub config_dir: Option<String>,
    #[serde(default)]
    pub turns: Option<u64>,
    #[serde(default)]
    pub profile_tokens: Option<u64>,
    #[serde(default)]
    pub usage: Option<WsRunnerUsage>,
    #[serde(default)]
    pub cost_usd: Option<f64>,
}

/// A `ws` runner's `ws_runner` from `ws list` (reference.md).
#[derive(Debug, Clone, Default, Deserialize, Serialize, PartialEq)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct WsRunner {
    #[serde(default)]
    pub model_alias: Option<String>,
    #[serde(default)]
    pub endpoint: Option<String>,
    #[serde(default)]
    pub url: Option<String>,
    #[serde(default)]
    pub api: Option<String>,
    #[serde(default)]
    pub context_tokens: Option<u64>,
    #[serde(default)]
    pub step: Option<u64>,
    #[serde(default)]
    pub max_steps: Option<u64>,
    #[serde(default)]
    pub restarts: Option<u64>,
    #[serde(default)]
    pub usage: Option<WsRunnerUsage>,
    #[serde(default)]
    pub mcp: Vec<WsRunnerMcp>,
    #[serde(default)]
    pub exit: Option<String>,
    #[serde(default)]
    pub endpoint_changes: Option<u64>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, PartialEq)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct WsRunnerUsage {
    pub requests: u64,
    pub prompt_tokens: u64,
    pub completion_tokens: u64,
}

#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct WsRunnerMcp {
    pub server: String,
    pub state: String,
    #[serde(default)]
    pub tools: u64,
    #[serde(default)]
    pub loaded: u64,
}

#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Repo {
    pub id: String,
    pub path: String,
    #[serde(rename = "ref")]
    pub git_ref: Option<String>,
    pub ref_kind: Option<String>,
}

/// One entry of `claude agents --json --all`.
#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ClaudeAgent {
    pub id: Option<String>,
    pub name: Option<String>,
    pub cwd: String,
    pub kind: String,
    pub status: Option<String>,
    pub pid: Option<i64>,
    pub started_at: Option<i64>,
}

#[derive(Debug, Clone, Copy, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub enum Status {
    Working,
    NeedsInput,
    Idle,
    Done,
    Starting,
    Stopped,
    Running,
    Pending,
    Unknown,
}

#[derive(Debug, Clone, Copy, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub enum Kind {
    Agent,
    Shell,
    Pending,
    Unknown,
    /// A finished review whose agent and workspace `ws` removed (ADR
    /// 0045); only in the Reviews view, never the Agents list.
    Removed,
}

#[derive(Debug, Clone, Serialize, PartialEq)]
pub struct Link {
    pub href: String,
    pub kind: String,
}

#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Entry {
    pub key: String,
    pub kind: Kind,
    pub name: String,
    pub workspace_id: Option<String>,
    pub session_id: Option<String>,
    pub path: String,
    pub status: Status,
    pub stale: Option<bool>,
    pub created_at: Option<String>,
    pub updated_at: Option<String>,
    pub detail: Option<String>,
    /// The dialog Claude Code shows, when the agent waits for an approval or an
    /// input; null for any other state. A dialog blocks typing (design section 10).
    pub dialog: Option<String>,
    pub intent: Option<String>,
    pub result: Option<String>,
    pub links: Vec<Link>,
    pub repos: Vec<Repo>,
    pub review: Option<ReviewRecord>,
    /// The workspace is hidden: shown only in the Agents list's Hidden
    /// group, and not counted as waiting (ADR 0043). A raised loop run is
    /// never hidden (ADR 0057).
    pub hidden: bool,
    /// The workspace this one was started from, removed with it (ADR 0044).
    pub parent_id: Option<String>,
    /// Set for a loop run's workspace (ADR 0057).
    pub loop_run: Option<WsLoopRun>,
    /// "claude", "ws" or "claude-headless" for an agent, "" for anything else.
    pub runner: String,
    /// The model for display: a `claude-` prefix dropped, any other id whole.
    pub model: Option<String>,
    /// A `ws` runner's progress and endpoint.
    pub ws_runner: Option<WsRunner>,
    /// A claude-headless child's details.
    pub claude_headless: Option<ClaudeHeadless>,
    /// The workspace's own step record (ADR 0077).
    pub progress: Option<WsProgress>,
    /// The steps of the workspace and its descendants (ADR 0077).
    pub rollup: Option<WsRollup>,
    /// "local" or the name of the environment the entry runs in.
    pub environment: String,
    /// The entry's environment is connected (always true for local).
    pub environment_online: bool,
    /// The entry's snapshot of a remote environment is old.
    pub snapshot_stale: bool,
    /// The parent of a cross-environment child (ADR 0082).
    pub scope_parent: Option<ScopeParent>,
    /// The environments the entry may start children on, when wider (ADR 0082).
    pub scope: Option<Vec<ScopeEnv>>,
    /// A Claude agent is at a permission prompt or another dialog, or is
    /// signed out: something to act on apart from its questions.
    #[serde(skip)]
    pub prompting: bool,
}

/// A cross-environment child's parent: where it was started from (ADR 0082).
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ScopeParent {
    pub environment: String,
    pub workspace_id: String,
}

/// One environment a workspace may start children on, with its state (ADR 0082).
#[derive(Debug, Clone, Serialize, PartialEq)]
pub struct ScopeEnv {
    pub id: String,
    pub name: String,
    pub state: String,
    pub current: bool,
}

/// The model id shown for an agent: `claude-sonnet-5-5` reads `sonnet-5-5`.
fn display_model(id: &str) -> String {
    id.strip_prefix("claude-").unwrap_or(id).to_string()
}

#[derive(Debug, Serialize)]
pub struct Listing {
    pub entries: Vec<Entry>,
    pub warnings: Vec<String>,
}

/// Turns `ws list`'s reading of a session into a status. `ws` can't tell an
/// idle session that is waiting for an answer from one that has finished;
/// Claude Code's own job state can, so it decides among those.
fn agent_status(ws_state: &str, job: Option<&JobState>) -> Status {
    match ws_state {
        "working" => Status::Working,
        "idle" => match job.and_then(|j| j.state.as_deref()) {
            Some("blocked") => Status::NeedsInput,
            Some("done") => Status::Done,
            _ => Status::Idle,
        },
        "starting" => Status::Starting,
        "stopped" => Status::Stopped,
        "running" => Status::Running,
        _ => Status::Unknown,
    }
}

/// The status of a remote agent, from the snapshot: the controller can't
/// read the remote's job files, so `agent_state` stands in for them.
fn remote_agent_status(ws_state: &str, agent_state: Option<&str>) -> Status {
    match (ws_state, agent_state) {
        ("working", _) => Status::Working,
        ("idle", Some("blocked")) => Status::NeedsInput,
        ("idle", Some("done")) => Status::Done,
        _ => agent_status(ws_state, None),
    }
}

/// The key of a remote entry, so a remote and a local id never collide.
fn remote_key(environment: &str, id: &str) -> String {
    format!("env:{environment}:{id}")
}

/// Reads a session `ws` doesn't know the way `ws list` reads its own
/// (ADR 0024): by pid and status, not Claude Code's `state`.
fn session_state(agent: &ClaudeAgent, now_ms: i64) -> &'static str {
    if agent.pid.is_none() {
        let recent = agent
            .started_at
            .is_some_and(|t| now_ms - t < STARTING_WINDOW_MS);
        return if recent { "starting" } else { "stopped" };
    }
    if agent.status.as_deref() == Some("busy") {
        return "working";
    }
    "idle"
}

fn links(job: Option<&JobState>) -> Vec<Link> {
    job.and_then(|j| j.children.as_ref())
        .into_iter()
        .flatten()
        .filter_map(|c| {
            Some(Link {
                href: c.href.clone()?,
                kind: c.kind.clone().unwrap_or_default(),
            })
        })
        .collect()
}

fn workspace_entry(ws: WsWorkspace, job_for: &dyn Fn(&str) -> Option<JobState>) -> Entry {
    let name = ws
        .name
        .clone()
        .or_else(|| ws.id.clone())
        .unwrap_or_else(|| ws.path.rsplit('/').next().unwrap_or(&ws.path).to_string());
    let environment = ws
        .environment
        .clone()
        .unwrap_or_else(|| "local".to_string());
    let remote = environment != "local";
    let key = match (&ws.id, remote) {
        (Some(id), true) => remote_key(&environment, id),
        (Some(id), false) => id.clone(),
        (None, _) => format!("path:{}", ws.path),
    };
    let environment_online = !remote || ws.environment_status.as_deref() == Some("online");
    let snapshot_stale = remote && ws.stale.unwrap_or(false);
    let (kind, status, session_id, stale) = match &ws.session {
        None if ws.id.is_none() => (Kind::Unknown, Status::Unknown, None, None),
        None => (Kind::Pending, Status::Pending, None, None),
        Some(s) if s.kind == "shell" => (Kind::Shell, agent_status(&s.state, None), None, None),
        Some(s) => (Kind::Agent, Status::Unknown, s.id.clone(), s.stale),
    };
    let runner = agent_runner(kind, ws.session.as_ref());
    let job = session_id
        .as_deref()
        .filter(|_| !daemon_held(&runner) && !remote)
        .and_then(job_for);
    let status = match (&ws.session, kind) {
        (Some(s), Kind::Agent) if remote => {
            remote_agent_status(&s.state, ws.agent_state.as_deref())
        }
        (Some(s), Kind::Agent) => agent_status(&s.state, job.as_ref()),
        _ => status,
    };
    let raised = ws.loop_run.as_ref().is_some_and(|r| r.attention.is_some());
    let status = match status {
        Status::Idle | Status::Done if raised => Status::NeedsInput,
        other => other,
    };
    let model = ws
        .session
        .as_ref()
        .and_then(|s| s.model.as_deref())
        .map(display_model);
    let ws_runner = ws
        .session
        .as_ref()
        .and_then(|s| s.ws_runner.clone())
        .filter(|_| runner == "ws");
    let prompting = runner == "claude"
        && ws
            .session
            .as_ref()
            .and_then(|s| s.blocked.as_ref())
            .is_some_and(|b| matches!(b.reason.as_str(), "approval" | "input" | "signed_out"));
    let claude_headless = ws
        .session
        .as_ref()
        .and_then(|s| s.claude_headless.clone())
        .filter(|_| runner == "claude-headless");
    Entry {
        dialog: ws
            .session
            .as_ref()
            .and_then(|s| dialog_of(s.blocked.as_ref())),
        key,
        kind,
        name,
        workspace_id: ws.id,
        session_id,
        path: ws.path,
        status,
        stale,
        created_at: ws.created_at,
        updated_at: job.as_ref().and_then(|j| j.updated_at.clone()),
        detail: job.as_ref().and_then(|j| j.detail.clone()),
        intent: job.as_ref().and_then(|j| j.intent.clone()),
        result: job.as_ref().and_then(|j| j.output.as_ref()?.result.clone()),
        links: links(job.as_ref()),
        repos: ws.repos,
        review: ws.review,
        hidden: ws.hidden && !raised,
        parent_id: ws.parent,
        loop_run: ws.loop_run,
        runner,
        model,
        ws_runner,
        claude_headless,
        progress: ws.progress,
        rollup: ws.rollup,
        environment,
        environment_online,
        snapshot_stale,
        scope_parent: scope_parent_of(ws.scope_parent),
        scope: scope_of(ws.scope),
        prompting,
    }
}

/// Whether s is non-empty, at most MAX_SCOPE_FIELD bytes, with no control character.
fn plain_field(s: &str) -> bool {
    !s.is_empty() && s.len() <= MAX_SCOPE_FIELD && !s.chars().any(char::is_control)
}

/// The parent, or None when a field isn't plain.
fn scope_parent_of(parent: Option<WsScopeParent>) -> Option<ScopeParent> {
    let parent = parent?;
    (plain_field(&parent.environment) && plain_field(&parent.workspace)).then_some(ScopeParent {
        environment: parent.environment,
        workspace_id: parent.workspace,
    })
}

/// A state `ws` reports as one of the three known ones, else "unknown".
fn scope_state(state: &str) -> &'static str {
    match state {
        "online" => "online",
        "offline" => "offline",
        "removed" => "removed",
        _ => "unknown",
    }
}

fn scope_env_of(env: WsScopeEnv) -> Option<ScopeEnv> {
    (plain_field(&env.id) && plain_field(&env.name)).then(|| ScopeEnv {
        state: scope_state(&env.state).to_string(),
        id: env.id,
        name: env.name,
        current: env.current,
    })
}

/// At most MAX_SCOPE_ENVS items whose id and name are plain; a state other
/// than online, offline or removed reads "unknown"; None when nothing is left.
fn scope_of(scope: Option<Vec<WsScopeEnv>>) -> Option<Vec<ScopeEnv>> {
    let envs: Vec<ScopeEnv> = scope?
        .into_iter()
        .take(MAX_SCOPE_ENVS)
        .filter_map(scope_env_of)
        .collect();
    (!envs.is_empty()).then_some(envs)
}

/// Whether the ws daemon holds an agent of this runner, so it has no Claude
/// Code job: a `ws` runner or a `claude-headless` child.
pub(crate) fn daemon_held(runner: &str) -> bool {
    matches!(runner, "ws" | "claude-headless")
}

/// What runs an agent. `ws` says so; a Claude agent that doesn't say is
/// `claude`. Shells and workspaces without a session have none.
fn agent_runner(kind: Kind, session: Option<&WsSession>) -> String {
    match (kind, session.and_then(|s| s.runner.as_deref())) {
        (Kind::Agent, Some(runner)) => runner.to_string(),
        (Kind::Agent, None) => "claude".to_string(),
        _ => String::new(),
    }
}

fn session_entry(agent: &ClaudeAgent, id: &str, job: Option<JobState>, now_ms: i64) -> Entry {
    Entry {
        dialog: None,
        key: format!("session:{id}"),
        kind: Kind::Agent,
        name: agent.name.clone().unwrap_or_else(|| id.to_string()),
        workspace_id: None,
        session_id: Some(id.to_string()),
        path: agent.cwd.clone(),
        status: agent_status(session_state(agent, now_ms), job.as_ref()),
        stale: None,
        created_at: None,
        updated_at: job.as_ref().and_then(|j| j.updated_at.clone()),
        detail: job.as_ref().and_then(|j| j.detail.clone()),
        intent: job.as_ref().and_then(|j| j.intent.clone()),
        result: job.as_ref().and_then(|j| j.output.as_ref()?.result.clone()),
        links: links(job.as_ref()),
        repos: Vec::new(),
        review: None,
        hidden: false,
        parent_id: None,
        loop_run: None,
        runner: "claude".to_string(),
        model: None,
        ws_runner: None,
        claude_headless: None,
        progress: None,
        rollup: None,
        environment: "local".to_string(),
        environment_online: true,
        snapshot_stale: false,
        scope_parent: None,
        scope: None,
        prompting: false,
    }
}

/// Builds the listing: every workspace `ws` lists, then each background
/// session no workspace records, such as one started with `claude --bg`.
pub fn merge(
    ws: Option<WsList>,
    agents: &[ClaudeAgent],
    job_for: &dyn Fn(&str) -> Option<JobState>,
    now_ms: i64,
) -> Vec<Entry> {
    let mut entries: Vec<Entry> = ws
        .map(|l| l.workspaces)
        .unwrap_or_default()
        .into_iter()
        .map(|w| workspace_entry(w, job_for))
        .collect();
    for agent in agents.iter().filter(|a| a.kind == "background") {
        let Some(id) = agent.id.as_deref() else {
            continue;
        };
        if entries.iter().any(|e| e.session_id.as_deref() == Some(id)) {
            continue;
        }
        entries.push(session_entry(agent, id, job_for(id), now_ms));
    }
    entries
}

/// Renders a `ws` warning, which is a string or `{"code", "message"}`.
pub fn warning_text(warning: &Value) -> String {
    match warning {
        Value::String(s) => s.clone(),
        other => other
            .get("message")
            .and_then(Value::as_str)
            .map_or_else(|| other.to_string(), str::to_string),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::jobs::{JobChild, JobOutput};
    use serde_json::json;

    const NOW: i64 = 1_800_000_000_000;

    fn job(state: &str) -> JobState {
        JobState {
            state: Some(state.to_string()),
            ..JobState::default()
        }
    }

    fn ws_list(json: &str) -> WsList {
        serde_json::from_str(json).unwrap()
    }

    fn agent(id: &str, pid: Option<i64>, status: Option<&str>, started_at: i64) -> ClaudeAgent {
        ClaudeAgent {
            id: Some(id.to_string()),
            name: Some(format!("name-{id}")),
            cwd: format!("/elsewhere/{id}"),
            kind: "background".to_string(),
            status: status.map(str::to_string),
            pid,
            started_at: Some(started_at),
        }
    }

    const ONE_AGENT: &str = r#"{"workspaces":[{"id":"fix-login","path":"/w/fix-login",
        "created_at":"2026-10-18T08:12:00Z",
        "session":{"kind":"agent","id":"e8cdf5d8","state":"idle","pid":1,"stale":false},
        "repos":[{"id":"github.com/o/r","path":"r","ref":"main","ref_kind":"branch"}]}],"warnings":[]}"#;

    #[test]
    fn idle_agent_with_blocked_job_needs_input() {
        assert_eq!(
            agent_status("idle", Some(&job("blocked"))),
            Status::NeedsInput
        );
    }

    #[test]
    fn idle_agent_with_done_job_is_done() {
        assert_eq!(agent_status("idle", Some(&job("done"))), Status::Done);
    }

    #[test]
    fn idle_agent_with_stale_working_job_is_idle() {
        assert_eq!(agent_status("idle", Some(&job("working"))), Status::Idle);
    }

    #[test]
    fn working_agent_ignores_job_state() {
        assert_eq!(agent_status("working", Some(&job("done"))), Status::Working);
    }

    #[test]
    fn unknown_ws_state_is_unknown() {
        assert_eq!(agent_status("frobbing", None), Status::Unknown);
    }

    #[test]
    fn merge_adds_job_detail_to_workspace_agent() {
        let job_for = |id: &str| {
            (id == "e8cdf5d8").then(|| JobState {
                state: Some("done".into()),
                detail: Some("PR #4".into()),
                output: Some(JobOutput {
                    result: Some("shipped".into()),
                }),
                children: Some(vec![JobChild {
                    href: Some("https://example.com/pull/4".into()),
                    kind: Some("pr".into()),
                }]),
                ..JobState::default()
            })
        };
        let entries = merge(Some(ws_list(ONE_AGENT)), &[], &job_for, NOW);
        let e = &entries[0];
        assert_eq!(
            (e.key.as_str(), e.kind, e.status),
            ("fix-login", Kind::Agent, Status::Done)
        );
        assert_eq!(e.session_id.as_deref(), Some("e8cdf5d8"));
        assert_eq!(e.result.as_deref(), Some("shipped"));
        assert_eq!(e.links[0].kind, "pr");
        assert_eq!(e.repos[0].git_ref.as_deref(), Some("main"));
    }

    #[test]
    fn a_dialog_is_the_text_of_an_approval_or_an_input_only() {
        let session =
            r#""session":{"kind":"agent","id":"e8cdf5d8","state":"idle","pid":1,"stale":false}"#;
        let blocked = |reason: &str| {
            let with = format!(
                r#""session":{{"kind":"agent","id":"e8cdf5d8","state":"idle","pid":1,"stale":false,"blocked":{{"reason":"{reason}","detail":"Run rm?"}}}}"#
            );
            ONE_AGENT.replace(session, &with)
        };
        let dialog = |json: &str| {
            merge(Some(ws_list(json)), &[], &|_| None, NOW)[0]
                .dialog
                .clone()
        };
        assert_eq!(dialog(&blocked("approval")).as_deref(), Some("Run rm?"));
        assert_eq!(dialog(&blocked("input")).as_deref(), Some("Run rm?"));
        assert_eq!(dialog(&blocked("other")), None);
        assert_eq!(dialog(ONE_AGENT), None);
    }

    #[test]
    fn merge_keeps_whether_a_workspace_is_hidden() {
        let entries = merge(Some(ws_list(ONE_AGENT)), &[], &|_| None, NOW);
        assert!(!entries[0].hidden, "hidden defaults to false");
        let hidden = ONE_AGENT.replace(
            r#""path":"/w/fix-login","#,
            r#""path":"/w/fix-login","hidden":true,"#,
        );
        let entries = merge(Some(ws_list(&hidden)), &[], &|_| None, NOW);
        assert!(entries[0].hidden);
    }

    fn with_loop_run(json: &str, loop_run: &str) -> String {
        json.replace(
            r#""path":"/w/fix-login","#,
            &format!(r#""path":"/w/fix-login","hidden":true,"loop_run":{loop_run},"#),
        )
    }

    #[test]
    fn merge_reads_loop_run() {
        let raised = with_loop_run(ONE_AGENT, r#"{"loop":"deps-bump","attention":"blocked"}"#);
        let entries = merge(Some(ws_list(&raised)), &[], &|_| None, NOW);
        let e = &entries[0];
        assert!(!e.hidden, "a raised loop run is not hidden");
        assert_eq!(e.status, Status::NeedsInput);
        assert_eq!(
            e.loop_run,
            Some(WsLoopRun {
                loop_name: "deps-bump".into(),
                attention: Some("blocked".into()),
                blocked_at: None,
            })
        );
    }

    #[test]
    fn merge_keeps_a_loop_run_without_attention_hidden() {
        let resolved = with_loop_run(ONE_AGENT, r#"{"loop":"deps-bump","attention":null}"#);
        let entries = merge(Some(ws_list(&resolved)), &[], &|_| None, NOW);
        let e = &entries[0];
        assert!(e.hidden);
        assert_eq!(e.status, Status::Idle);
        assert_eq!(
            e.loop_run.as_ref().map(|r| r.loop_name.as_str()),
            Some("deps-bump")
        );
    }

    #[test]
    fn merge_has_no_loop_run_when_ws_sends_none() {
        let entries = merge(Some(ws_list(ONE_AGENT)), &[], &|_| None, NOW);
        assert!(entries[0].loop_run.is_none());
    }

    #[test]
    fn entry_serializes_loop_run_as_camel_case() {
        let raised = with_loop_run(ONE_AGENT, r#"{"loop":"deps-bump","attention":"blocked"}"#);
        let entries = merge(Some(ws_list(&raised)), &[], &|_| None, NOW);
        let json = serde_json::to_value(&entries[0]).unwrap();
        assert_eq!(
            json["loopRun"],
            serde_json::json!({"loop": "deps-bump", "attention": "blocked"})
        );
    }

    #[test]
    fn merge_skips_sessions_already_in_a_workspace() {
        let agents = [agent("e8cdf5d8", Some(1), Some("idle"), NOW)];
        let entries = merge(Some(ws_list(ONE_AGENT)), &agents, &|_| None, NOW);
        assert_eq!(entries.len(), 1);
    }

    #[test]
    fn merge_lists_background_sessions_outside_workspaces() {
        let agents = [
            agent("aaaa1111", Some(1), Some("busy"), NOW - 60_000),
            agent("bbbb2222", None, None, NOW - 60_000),
            agent("cccc3333", None, None, NOW - 1_000),
        ];
        let entries = merge(None, &agents, &|_| None, NOW);
        let statuses: Vec<_> = entries.iter().map(|e| (e.key.as_str(), e.status)).collect();
        assert_eq!(
            statuses,
            [
                ("session:aaaa1111", Status::Working),
                ("session:bbbb2222", Status::Stopped),
                ("session:cccc3333", Status::Starting),
            ]
        );
    }

    #[test]
    fn merge_ignores_interactive_sessions() {
        let mut interactive = agent("x", Some(1), Some("idle"), NOW);
        interactive.kind = "interactive".to_string();
        assert!(merge(None, &[interactive], &|_| None, NOW).is_empty());
    }

    #[test]
    fn merge_reads_shell_pending_and_unknown_workspaces() {
        let list = ws_list(
            r#"{"workspaces":[
            {"id":"sh","path":"/w/sh","created_at":null,"session":{"kind":"shell","id":null,"state":"running","pid":null,"stale":null},"repos":[]},
            {"id":"this-is-a-test-d8efb24f","name":"This is a Test","path":"/w/this-is-a-test-d8efb24f","created_at":null,"session":{"kind":"shell","id":null,"state":"running","pid":null,"stale":null},"repos":[]},
            {"id":"new","path":"/w/new","created_at":null,"session":null,"repos":[]},
            {"id":null,"path":"/w/stray","created_at":null,"session":null,"repos":[]}]}"#,
        );
        let entries = merge(Some(list), &[], &|_| None, NOW);
        let got: Vec<_> = entries
            .iter()
            .map(|e| (e.key.as_str(), e.name.as_str(), e.kind, e.status))
            .collect();
        assert_eq!(
            got,
            [
                ("sh", "sh", Kind::Shell, Status::Running),
                (
                    "this-is-a-test-d8efb24f",
                    "This is a Test",
                    Kind::Shell,
                    Status::Running
                ),
                ("new", "new", Kind::Pending, Status::Pending),
                ("path:/w/stray", "stray", Kind::Unknown, Status::Unknown),
            ]
        );
    }

    #[test]
    fn merge_reads_review_record() {
        let list = ws_list(
            r#"{"workspaces":[{"id":"review-buff-bear-42-3f2a9c1-d8efb24f","path":"/w/r","created_at":null,
            "session":{"kind":"agent","id":"7be1d0c2","state":"working","pid":1,"stale":false},
            "repos":[{"id":"github.com/bobcob7/buff-bear","path":"buff-bear","ref":"3f2a9c1e","ref_kind":"commit"}],
            "review":{"version":1,"repo":"github.com/bobcob7/buff-bear","ref":"3f2a9c1e","requester":"",
              "started_at":"2026-10-26T18:00:00Z","profiles":[{"name":"go","model":"","auto":true}],
              "pr":{"number":42,"url":"https://github.com/bobcob7/buff-bear/pull/42","base":"main","head_branch":"feat","cross_repository":false}}}]}"#,
        );
        let entries = merge(Some(list), &[], &|_| None, NOW);
        let review = entries[0].review.as_ref().unwrap();
        assert_eq!(review.pr.as_ref().map(|p| p.number), Some(42));
        assert_eq!(review.git_ref, "3f2a9c1e");
        assert!(review.profiles[0].auto);
        assert!(merge(Some(ws_list(ONE_AGENT)), &[], &|_| None, NOW)[0]
            .review
            .is_none());
    }

    const WS_RUNNER: &str = r#"{"workspaces":[{"id":"t1-impl-d8efb24f","path":"/w/t1",
        "session":{"kind":"agent","id":"rn-3f2a9c1e","state":"idle","runner":"ws",
        "model":"qwen/qwen3.5-9b",
        "ws_runner":{"model_alias":"qwen9b","endpoint":"gpu","step":12,"max_steps":80,
        "restarts":0,"usage":{"requests":12,"prompt_tokens":210344,"completion_tokens":9120},
        "mcp":[{"server":"metrics","state":"connected","tools":6,"loaded":3}],
        "exit":null,"endpoint_changes":0}}}],"warnings":[]}"#;

    #[test]
    fn merge_reads_ws_runner_without_a_claude_job() {
        let job_for = |id: &str| -> Option<JobState> { panic!("no Claude job lookup for {id}") };
        let entries = merge(Some(ws_list(WS_RUNNER)), &[], &job_for, NOW);
        let e = &entries[0];
        assert_eq!(e.runner, "ws");
        assert_eq!(e.status, Status::Idle);
        assert_eq!(e.model.as_deref(), Some("qwen/qwen3.5-9b"));
        let runner = e.ws_runner.as_ref().expect("a ws runner");
        assert_eq!(runner.model_alias.as_deref(), Some("qwen9b"));
        assert_eq!((runner.step, runner.max_steps), (Some(12), Some(80)));
        assert_eq!(runner.mcp[0].loaded, 3);
    }

    const HEADLESS_CHILD: &str = r#"{"workspaces":[{"id":"h1-impl-aa11bb22","path":"/w/h1",
        "session":{"kind":"agent","id":"5d0c7a1e-0000-4000-8000-000000000001","state":"working",
        "runner":"claude-headless","model":"claude-sonnet-5-5","ws_runner":null,
        "claude_headless":{"claude_version":"2.1.337","model":"sonnet","config_dir":null,"turns":3,
        "usage":{"requests":3,"prompt_tokens":90,"completion_tokens":12},"cost_usd":0.25}}}],"warnings":[]}"#;

    #[test]
    fn merge_reads_a_claude_headless_child_without_a_claude_job() {
        let job_for = |id: &str| -> Option<JobState> { panic!("no Claude job lookup for {id}") };
        let entries = merge(Some(ws_list(HEADLESS_CHILD)), &[], &job_for, NOW);
        let e = &entries[0];
        assert_eq!(e.runner, "claude-headless");
        assert_eq!(e.status, Status::Working);
        assert_eq!(e.model.as_deref(), Some("sonnet-5-5"));
        assert!(e.ws_runner.is_none());
        let h = e.claude_headless.as_ref().expect("claude_headless details");
        assert_eq!(h.claude_version.as_deref(), Some("2.1.337"));
        assert_eq!(h.config_dir, None);
        assert_eq!(h.turns, Some(3));
        assert_eq!(h.usage.as_ref().map(|u| u.prompt_tokens), Some(90));
        assert_eq!(h.cost_usd, Some(0.25));
    }

    #[test]
    fn merge_reads_progress_and_rollup() {
        let list = ws_list(
            r#"{"workspaces":[{"id":"orch-d8efb24f","path":"/w/orch",
            "progress":{"name":"build auth","total":4,"done":1,"note":"tests","updated_at":"2026-11-22T20:00:00Z"},
            "rollup":{"total":7,"done":3,"fraction":0.4286}}],"warnings":[]}"#,
        );
        let entries = merge(Some(list), &[], &|_| None, NOW);
        let e = &entries[0];
        let progress = e.progress.as_ref().expect("a progress record");
        assert_eq!(progress.name.as_deref(), Some("build auth"));
        assert_eq!((progress.total, progress.done), (4, 1));
        assert_eq!(progress.note.as_deref(), Some("tests"));
        assert_eq!(progress.updated_at.as_deref(), Some("2026-11-22T20:00:00Z"));
        let rollup = e.rollup.as_ref().expect("a rollup");
        assert_eq!((rollup.total, rollup.done), (7, 3));
        assert!((rollup.fraction - 0.4286).abs() < 1e-9);
    }

    #[test]
    fn merge_reads_missing_progress_and_rollup_as_none() {
        let entries = merge(Some(ws_list(ONE_AGENT)), &[], &|_| None, NOW);
        assert_eq!(entries[0].progress, None);
        assert_eq!(entries[0].rollup, None);
    }

    #[test]
    fn merge_reads_a_null_progress_name_and_note() {
        let list = ws_list(
            r#"{"workspaces":[{"id":"t1-d8efb24f","path":"/w/t1",
            "progress":{"name":null,"total":2,"done":0,"note":null,"updated_at":null},
            "rollup":null}],"warnings":[]}"#,
        );
        let entries = merge(Some(list), &[], &|_| None, NOW);
        let progress = entries[0].progress.as_ref().expect("a progress record");
        assert_eq!(
            (progress.name.as_deref(), progress.note.as_deref()),
            (None, None)
        );
        assert_eq!(entries[0].rollup, None);
    }

    #[test]
    fn merge_drops_the_claude_prefix_from_a_claude_model() {
        let claude = ONE_AGENT.replace(
            r#""state":"idle","pid":1,"stale":false}"#,
            r#""state":"idle","pid":1,"stale":false,"runner":"claude","model":"claude-sonnet-5-5"}"#,
        );
        let entries = merge(Some(ws_list(&claude)), &[], &|_| None, NOW);
        let e = &entries[0];
        assert_eq!(e.runner, "claude");
        assert_eq!(e.model.as_deref(), Some("sonnet-5-5"));
        assert_eq!(e.ws_runner, None);
    }

    #[test]
    fn merge_treats_a_session_without_a_runner_as_claude() {
        let entries = merge(Some(ws_list(ONE_AGENT)), &[], &|_| None, NOW);
        assert_eq!(entries[0].runner, "claude");
        assert_eq!(entries[0].model, None);
    }

    fn remote_list(state: &str, agent_state: &str) -> WsList {
        ws_list(&format!(
            r#"{{"workspaces":[{{"id":"fix","path":"/r/fix","environment":"linux-server",
            "environment_status":"online","stale":false,"agent_state":"{agent_state}",
            "session":{{"kind":"agent","id":"s1","state":"{state}"}}}}]}}"#
        ))
    }

    #[test]
    fn remote_entry_key_has_environment() {
        let entries = merge(Some(remote_list("idle", "")), &[], &|_| None, NOW);
        assert_eq!(entries[0].key, "env:linux-server:fix");
        assert_eq!(entries[0].environment, "linux-server");
        assert!(entries[0].environment_online);
        assert!(!entries[0].snapshot_stale);
    }

    #[test]
    fn local_entry_key_is_unchanged() {
        let entries = merge(Some(ws_list(ONE_AGENT)), &[], &|_| None, NOW);
        assert_eq!(entries[0].key, "fix-login");
        assert_eq!(entries[0].environment, "local");
        assert!(entries[0].environment_online);
    }

    #[test]
    fn remote_blocked_agent_needs_input() {
        assert_eq!(
            remote_agent_status("idle", Some("blocked")),
            Status::NeedsInput
        );
        assert_eq!(remote_agent_status("idle", Some("done")), Status::Done);
        assert_eq!(remote_agent_status("working", None), Status::Working);
        assert_eq!(remote_agent_status("idle", None), Status::Idle);
        let entries = merge(Some(remote_list("idle", "blocked")), &[], &|_| None, NOW);
        assert_eq!(entries[0].status, Status::NeedsInput);
    }

    #[test]
    fn remote_entry_reads_no_job() {
        let entries = merge(
            Some(remote_list("idle", "")),
            &[],
            &|_| panic!("a remote entry must not read a job file"),
            NOW,
        );
        assert_eq!(entries[0].status, Status::Idle);
    }

    fn remote_list_with(environment: &str, status_field: &str, stale: &str) -> WsList {
        ws_list(&format!(
            r#"{{"workspaces":[{{"id":"fix","path":"/r/fix","environment":"{environment}"{status_field}{stale},
            "session":{{"kind":"agent","id":"s1","state":"idle"}}}}]}}"#
        ))
    }

    #[test]
    fn remote_entry_is_offline_unless_the_status_is_online() {
        for status_field in [
            r#","environment_status":"offline""#,
            r#","environment_status":"unknown""#,
            "",
        ] {
            let list = remote_list_with("linux-server", status_field, "");
            let entries = merge(Some(list), &[], &|_| None, NOW);
            assert!(!entries[0].environment_online, "{status_field}");
        }
    }

    #[test]
    fn remote_entry_reads_a_stale_snapshot() {
        let list = remote_list_with("linux-server", "", r#","stale":true"#);
        let entries = merge(Some(list), &[], &|_| None, NOW);
        assert!(entries[0].snapshot_stale);
    }

    #[test]
    fn local_entry_ignores_a_stray_stale_flag() {
        let list = remote_list_with("local", "", r#","stale":true"#);
        let entries = merge(Some(list), &[], &|_| None, NOW);
        assert_eq!(entries[0].environment, "local");
        assert!(!entries[0].snapshot_stale);
        assert!(entries[0].environment_online);
    }

    #[test]
    fn missing_environment_is_local() {
        let entries = merge(Some(ws_list(ONE_AGENT)), &[], &|_| None, NOW);
        assert_eq!(entries[0].environment, "local");
        assert!(!entries[0].snapshot_stale);
    }

    #[test]
    fn warning_text_reads_strings_and_objects() {
        let warnings: Vec<Value> =
            serde_json::from_str(r#"["plain", {"code":"x","message":"from object"}, 3]"#).unwrap();
        let texts: Vec<_> = warnings.iter().map(warning_text).collect();
        assert_eq!(texts, ["plain", "from object", "3"]);
    }

    fn env_json(id: &str, name: &str, state: &str, current: bool) -> Value {
        json!({"id": id, "name": name, "state": state, "current": current})
    }

    fn merged_scope(scope_parent: Value, scope: Value) -> Entry {
        let list = serde_json::from_value(json!({"workspaces": [{
            "id": "ip-win", "path": "/r/ip-win", "environment": "win-rig",
            "environment_status": "online", "stale": false,
            "session": {"kind": "agent", "id": "s1", "state": "idle"},
            "scope_parent": scope_parent, "scope": scope,
        }]}))
        .unwrap();
        merge(Some(list), &[], &|_| None, NOW).remove(0)
    }

    #[test]
    fn scope_parent_and_scope_are_read_and_serialized() {
        let entry = merged_scope(
            json!({"environment": "local", "workspace": "plan"}),
            json!([
                env_json("local", "local", "online", true),
                env_json("env_b", "win-rig", "offline", false),
            ]),
        );
        assert_eq!(
            entry.scope_parent,
            Some(ScopeParent {
                environment: "local".to_string(),
                workspace_id: "plan".to_string(),
            })
        );
        assert_eq!(entry.scope.as_ref().map(Vec::len), Some(2));
        let json = serde_json::to_value(&entry).unwrap();
        assert_eq!(
            json["scopeParent"],
            json!({"environment": "local", "workspaceId": "plan"})
        );
        assert_eq!(
            json["scope"][1],
            json!({"id": "env_b", "name": "win-rig", "state": "offline", "current": false})
        );
    }

    #[test]
    fn missing_scope_fields_are_none_and_null() {
        let entries = merge(Some(remote_list("idle", "")), &[], &|_| None, NOW);
        let json = serde_json::to_value(&entries[0]).unwrap();
        assert_eq!(entries[0].scope_parent, None);
        assert_eq!(entries[0].scope, None);
        assert!(json["scopeParent"].is_null());
        assert!(json["scope"].is_null());
    }

    #[test]
    fn scope_keeps_at_most_64_items() {
        let items: Vec<Value> = (0..70)
            .map(|i| env_json(&format!("env_{i}"), &format!("e{i}"), "online", false))
            .collect();
        let scope = merged_scope(Value::Null, Value::Array(items))
            .scope
            .unwrap();
        assert_eq!(scope.len(), 64);
        assert_eq!(scope[63].id, "env_63");
    }

    #[test]
    fn scope_drops_items_with_a_bad_id_or_name() {
        let entry = merged_scope(
            Value::Null,
            json!([
                env_json("env_a", "ok", "online", false),
                env_json("env_b", &"n".repeat(129), "online", false),
                env_json("", "empty id", "online", false),
                env_json("env_c", "new\nline", "online", false),
            ]),
        );
        let scope = entry.scope.unwrap();
        assert_eq!(scope.len(), 1);
        assert_eq!(scope[0].id, "env_a");
    }

    #[test]
    fn scope_reads_an_unknown_state_as_unknown() {
        let entry = merged_scope(Value::Null, json!([env_json("env_a", "a", "weird", false)]));
        assert_eq!(entry.scope.unwrap()[0].state, "unknown");
    }

    #[test]
    fn scope_with_no_plain_items_is_none() {
        let entry = merged_scope(Value::Null, json!([env_json("", "a", "online", false)]));
        assert_eq!(entry.scope, None);
    }

    #[test]
    fn scope_parent_with_an_empty_or_control_field_is_none() {
        let empty_workspace = merged_scope(
            json!({"environment": "local", "workspace": ""}),
            Value::Null,
        );
        assert_eq!(empty_workspace.scope_parent, None);
        let control = merged_scope(
            json!({"environment": "lo\tcal", "workspace": "plan"}),
            Value::Null,
        );
        assert_eq!(control.scope_parent, None);
    }

    #[test]
    fn ws_rollup_reads_retained_with_or_without_it() {
        let with: WsRollup = serde_json::from_value(
            json!({"total": 16, "done": 7, "fraction": 0.4375, "retained": 4}),
        )
        .unwrap();
        assert_eq!(with.retained, 4);
        let without: WsRollup =
            serde_json::from_value(json!({"total": 4, "done": 1, "fraction": 0.25})).unwrap();
        assert_eq!(without.retained, 0);
    }
}
