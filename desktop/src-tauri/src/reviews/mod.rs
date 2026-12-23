//! The Reviews section: open pull requests in watched repos, and review
//! agents for them (ADRs 0032, 0034, 0035, 0038, 0039).

pub mod added;
pub mod ask;
pub mod auto;
pub mod checker;
pub mod comment;
pub mod fix;
pub mod forge;
pub mod forgejo;
pub mod github;
pub mod hosts;
pub mod http;
pub mod merge;
pub mod names;
pub mod plan;
pub mod profiles;
pub mod report;
pub mod runs;
pub mod store;
pub mod timings;
pub mod tokens;
pub mod view;

use crate::commands::AppState;
use crate::ipc::State;
use crate::pty::remote_env;
use crate::runner::AppError;
use checker::{AddedUrl, Started};
use comment::{CommentPlan, PostRequest, Posted};
use fix::{FixFinding, FixPlan, FixStarted, StartFix};
use forge::ForgeKind;
use http::ReqwestHttp;
use plan::ReviewPlan;
use profiles::{ListedProfile, ProfileDetail, ProfileDraft};
use report::{DecideRequest, Origin};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::{BTreeMap, BTreeSet};
use std::sync::Arc;
use store::{NotificationSettings, PrHead, RepoWatch, ReviewSettings, ReviewsState, Settings};
#[cfg(feature = "desktop")]
use tauri::Manager;
#[cfg(feature = "desktop")]
use tauri_plugin_opener::OpenerExt;
use tokens::TokenStore;
use view::ReviewsView;

type CmdResult<T> = Result<T, AppError>;

fn view(state: &AppState) -> ReviewsView {
    state.reviews.view(&state.store)
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub fn reviews_view(state: State<'_, AppState>) -> ReviewsView {
    view(&state)
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub fn reviews_check_now(state: State<'_, AppState>) -> ReviewsView {
    state.reviews.check_now();
    view(&state)
}

/// Re-reads the cached repos for the Watched repos dialog.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_load_repos(state: State<'_, AppState>) -> CmdResult<ReviewsView> {
    state.reviews.load_cached(&state.runner).await?;
    Ok(view(&state))
}

/// Sets a repo's Watch and Auto-review switches. Newly watching a repo
/// checks it at once.
#[cfg_attr(feature = "desktop", tauri::command)]
pub fn reviews_set_watch(
    state: State<'_, AppState>,
    repo: String,
    watch: bool,
    auto_review: bool,
    environment: Option<String>,
) -> CmdResult<ReviewsView> {
    let was = state.store.get().reviews.watch(&repo);
    let environment = remote_env(environment.as_deref()).map(str::to_string);
    if let Some(name) = &environment {
        crate::pty::check_env_name(name)?;
    }
    let moved = was.environment != environment;
    state.store.update(|d| {
        d.reviews.set_watch(
            &repo,
            RepoWatch {
                watch,
                auto_review,
                environment,
            },
        );
    })?;
    if watch && (!was.watch || (auto_review && !was.auto_review) || moved) {
        state.reviews.check_now();
    }
    Ok(view(&state))
}

/// Replaces config.toml's [[hosts]] (Settings › Forges, ADR 0061).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_set_hosts(
    state: State<'_, AppState>,
    hosts: Vec<hosts::ConfiguredHost>,
) -> CmdResult<ReviewsView> {
    check_hosts(&hosts)?;
    let previous = state.reviews.configured();
    let saved = hosts::write(&state.runner, &hosts).await?;
    for host in previous.iter().chain(&saved.hosts) {
        state.reviews.forget_host(&host.name);
    }
    state.reviews.set_configured(saved.hosts);
    state.reviews.check_now();
    Ok(view(&state))
}

fn check_hosts(hosts: &[hosts::ConfiguredHost]) -> CmdResult<()> {
    let mut seen = BTreeSet::new();
    for host in hosts {
        check_host(&host.name)?;
        if !seen.insert(host.name.as_str()) {
            return Err(AppError::new(
                "setting_invalid",
                format!("\"{}\" is listed twice", host.name),
            ));
        }
    }
    Ok(())
}

/// Saves a host's token in forge-tokens.json; an empty token removes it.
#[cfg_attr(feature = "desktop", tauri::command)]
pub fn reviews_set_token(
    state: State<'_, AppState>,
    host: String,
    token: String,
) -> CmdResult<ReviewsView> {
    check_host(&host)?;
    TokenStore::beside(state.store.path()).set(&host, &token)?;
    state.reviews.forget_host(&host);
    state.reviews.check_now();
    Ok(view(&state))
}

fn check_host(host: &str) -> CmdResult<()> {
    if forge::is_host(host) {
        return Ok(());
    }
    Err(AppError::new(
        "setting_invalid",
        format!("\"{host}\" isn't a host name"),
    ))
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub fn reviews_dismiss(
    state: State<'_, AppState>,
    repo: String,
    number: u64,
    head: String,
) -> CmdResult<ReviewsView> {
    state
        .store
        .update(|d| d.reviews.dismiss(PrHead { repo, number, head }))?;
    Ok(view(&state))
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub fn reviews_restore(
    state: State<'_, AppState>,
    repo: String,
    number: u64,
) -> CmdResult<ReviewsView> {
    state.store.update(|d| d.reviews.restore(&repo, number))?;
    Ok(view(&state))
}

/// Adds the pull request a URL names to the Reviews list (ADR 0098).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_add_url(
    state: State<'_, AppState>,
    url: String,
    environment: Option<String>,
) -> CmdResult<AddedUrl> {
    state
        .reviews
        .add_url(
            &state.runner,
            &state.store,
            Arc::new(ReqwestHttp::new()),
            &url,
            environment.as_deref(),
        )
        .await
}

/// A repo that isn't watched isn't trusted (ADR 0098): its review is
/// isolated, with the base branch and URL of the pull request added by URL.
/// Whatever the client sent for these is replaced.
fn isolate_unwatched(saved: &ReviewsState, plan: &mut ReviewPlan) {
    if saved.watch(&plan.repo).watch {
        return;
    }
    let added = saved.added(&plan.repo, plan.number);
    plan.isolated = true;
    plan.base = added.map_or_else(String::new, |a| a.pr.base_ref_name.clone());
    plan.url = added.map_or_else(String::new, |a| a.url.clone());
}

/// What reviewing the pull request would run, with the Settings defaults.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_plan(
    state: State<'_, AppState>,
    repo: String,
    number: u64,
    environment: Option<String>,
) -> CmdResult<ReviewPlan> {
    let environment = environment
        .filter(|e| !e.is_empty())
        .or_else(|| Some(view::pr_environment(&state.store.get(), &repo, number)));
    if let Some(name) = remote_env(environment.as_deref()) {
        crate::pty::check_env_name(name)?;
    }
    let pr = state
        .reviews
        .pull_request(&state.store, &repo, number)
        .ok_or_else(|| {
            AppError::new(
                "pr_not_found",
                format!("{repo}#{number} isn't among the open pull requests"),
            )
        })?;
    let settings = state.store.get().settings.reviews;
    let mut plan =
        plan::build(&state.runner, &repo, &pr, &settings, environment.as_deref()).await?;
    plan.forge = state
        .reviews
        .forge_of(&state.store, &repo)
        .unwrap_or_default();
    isolate_unwatched(&state.store.get().reviews, &mut plan);
    Ok(plan)
}

/// Starts, or finds, a read-only agent that answers questions about the
/// pull request (ADR 0051).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_ask(
    state: State<'_, AppState>,
    repo: String,
    number: u64,
) -> CmdResult<ask::AskStarted> {
    let pr = state
        .reviews
        .pull_request(&state.store, &repo, number)
        .ok_or_else(|| {
            AppError::new(
                "pr_not_found",
                format!("{repo}#{number} isn't among the open pull requests"),
            )
        })?;
    let about = ask::About {
        repo: &repo,
        number,
        title: &pr.title,
        url: &pr.url,
        head: &pr.head_ref_oid,
        head_branch: &pr.head_ref_name,
        base_branch: &pr.base_ref_name,
    };
    let model = state.store.get().settings.reviews.ask_model;
    ask::start(&state.runner, &about, &model, &state.reviews.entries()).await
}

/// Records the desktop's marks for starting an Ask agent (S6) in the
/// workspace's timings file, keeping the marks `ws` wrote.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn ask_timings_record(
    workspace_id: String,
    marks: BTreeMap<String, u64>,
) -> CmdResult<timings::Timings> {
    let state_dir = crate::commands::ws_state_dir(|name| std::env::var(name).ok());
    ask_timings_record_in(state_dir, workspace_id, marks).await
}

/// `ask_timings_record` with the state directory given (None: the ws
/// config directory couldn't be found).
pub async fn ask_timings_record_in(
    state_dir: Option<std::path::PathBuf>,
    workspace_id: String,
    marks: BTreeMap<String, u64>,
) -> CmdResult<timings::Timings> {
    let state_dir =
        state_dir.ok_or_else(|| AppError::new("workspace_not_found", "no ws config directory"))?;
    tokio::task::spawn_blocking(move || timings::record(&state_dir, &workspace_id, &marks))
        .await
        .map_err(|err| AppError::new("internal", err.to_string()))?
}

/// Whether this machine's Claude Code can run Ask.
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct AskPreflight {
    pub claude_version: Option<String>,
    pub supported: bool,
    pub reason: Option<String>,
}

/// The oldest Claude Code Ask works with (inline `--settings`, queued prompts).
pub const ASK_MIN_CLAUDE: (u64, u64, u64) = (2, 1, 302);

/// The first `major.minor.patch` in `text`.
fn first_semver(text: &str) -> Option<(u64, u64, u64)> {
    let bytes = text.as_bytes();
    (0..bytes.len()).find_map(|start| {
        if start > 0 && (bytes[start - 1].is_ascii_digit() || bytes[start - 1] == b'.') {
            return None;
        }
        let mut parts = [0u64; 3];
        let mut at = start;
        for (n, part) in parts.iter_mut().enumerate() {
            let digits = text[at..].bytes().take_while(u8::is_ascii_digit).count();
            if digits == 0 {
                return None;
            }
            *part = text[at..at + digits].parse().ok()?;
            at += digits;
            if n < 2 {
                if bytes.get(at) != Some(&b'.') {
                    return None;
                }
                at += 1;
            }
        }
        Some((parts[0], parts[1], parts[2]))
    })
}

/// Judges a Claude Code version against `ASK_MIN_CLAUDE`.
pub fn preflight_of(tool: &crate::about::ToolVersion) -> AskPreflight {
    let Some(version) = tool.version.clone() else {
        let why = tool
            .error
            .clone()
            .unwrap_or_else(|| "no version".to_string());
        return AskPreflight {
            claude_version: None,
            supported: false,
            reason: Some(format!("Claude Code wasn't found: {why}")),
        };
    };
    let (supported, reason) = match first_semver(&version) {
        Some(found) if found < ASK_MIN_CLAUDE => (
            false,
            Some(format!(
                "Claude Code {version} is older than {}.{}.{}; update it to use Ask",
                ASK_MIN_CLAUDE.0, ASK_MIN_CLAUDE.1, ASK_MIN_CLAUDE.2
            )),
        ),
        _ => (true, None),
    };
    AskPreflight {
        claude_version: Some(version),
        supported,
        reason,
    }
}

/// Reads Claude Code's version and says whether Ask can run on it.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn ask_preflight(state: State<'_, AppState>) -> CmdResult<AskPreflight> {
    Ok(preflight_of(
        &crate::about::tool(&state.runner, "claude").await,
    ))
}

/// What `ws send` answers.
#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct AskSent {
    pub workspace: String,
    pub session: String,
    pub sent: bool,
}

/// Types a follow-up into the Ask agent's session (`ws send`).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn ask_send(
    state: State<'_, AppState>,
    workspace_id: String,
    text: String,
) -> CmdResult<AskSent> {
    if text.trim().is_empty() {
        return Err(AppError::new("usage", "a message can't be empty"));
    }
    let args: Vec<String> = ["send", "--json", "--file", "-", &workspace_id]
        .map(str::to_string)
        .to_vec();
    state
        .runner
        .ws_json_with_input(&args, Some(text.as_bytes()))
        .await
}

/// Every reviewer profile `ws review profiles` lists, for Settings.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_profiles(
    state: State<'_, AppState>,
    environment: Option<String>,
) -> CmdResult<Vec<ListedProfile>> {
    if let Some(name) = remote_env(environment.as_deref()) {
        crate::pty::check_env_name(name)?;
    }
    profiles::list(&state.runner, environment.as_deref()).await
}

/// One profile with its guide (`ws review profiles show`), for the editor.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_profile_show(
    state: State<'_, AppState>,
    name: String,
) -> CmdResult<ProfileDetail> {
    profiles::show(&state.runner, &name).await
}

/// Adds a profile (`ws review profiles add`); the draft's Runs is its
/// `--when` (ADR 0042).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_profile_add(
    state: State<'_, AppState>,
    name: String,
    draft: ProfileDraft,
) -> CmdResult<ProfileDetail> {
    profiles::add(&state.runner, &name, &draft).await
}

/// Changes the draft's fields of a profile (`ws review profiles edit`). A
/// built-in becomes an override.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_profile_edit(
    state: State<'_, AppState>,
    name: String,
    draft: ProfileDraft,
) -> CmdResult<ProfileDetail> {
    profiles::edit(&state.runner, &name, &draft).await
}

/// What removing a profile did, with the settings it left.
#[derive(Debug, Serialize)]
pub struct ProfileRemoved {
    pub restored: bool,
    pub settings: Settings,
}

/// Removes a profile's file (`ws review profiles rm`). A profile that's
/// gone for good loses its Settings row; a restored built-in keeps it.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_profile_remove(
    state: State<'_, AppState>,
    name: String,
) -> CmdResult<ProfileRemoved> {
    let removed = profiles::remove(&state.runner, &name).await?;
    let mut settings = state.store.get().settings;
    if profiles::forget_removed(&mut settings.reviews.profiles, &removed) {
        settings = state.store.update(|d| {
            profiles::forget_removed(&mut d.settings.reviews.profiles, &removed);
            d.settings.clone()
        })?;
    }
    Ok(ProfileRemoved {
        restored: removed.restored,
        settings,
    })
}

/// Starts a review by hand (`ws review start`). Starting one that already
/// exists isn't an error.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reviews_start(state: State<'_, AppState>, mut plan: ReviewPlan) -> CmdResult<Started> {
    if let Some(name) = remote_env(plan.environment.as_deref()) {
        crate::pty::check_env_name(name)?;
    }
    isolate_unwatched(&state.store.get().reviews, &mut plan);
    state.reviews.start_review(&state.runner, &plan).await
}

/// A review's report (`ws review report --json`), from the session's cache
/// unless `refresh` asks to read it again (ADR 0040).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn review_report(
    state: State<'_, AppState>,
    repo: String,
    git_ref: String,
    refresh: bool,
    environment: Option<String>,
    review_id: Option<String>,
) -> CmdResult<Value> {
    let origin = Origin::new(environment.as_deref(), review_id.as_deref())?;
    report::read(
        &state.runner,
        &state.reports,
        &repo,
        &git_ref,
        origin,
        refresh,
    )
    .await
}

/// Decides one or more findings in one `ws review decide`, and returns the
/// report with the new decisions.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn review_decide(
    state: State<'_, AppState>,
    repo: String,
    git_ref: String,
    request: DecideRequest,
    environment: Option<String>,
    review_id: Option<String>,
) -> CmdResult<Value> {
    let origin = Origin::new(environment.as_deref(), review_id.as_deref())?;
    report::decide(
        &state.runner,
        &state.reports,
        &repo,
        &git_ref,
        origin,
        &request,
    )
    .await
}

/// Writes `ws review report --format html` to the app's cache directory and
/// opens it in the browser.
#[cfg(feature = "desktop")]
#[tauri::command]
pub async fn review_open_report(
    app: tauri::AppHandle,
    state: State<'_, AppState>,
    repo: String,
    git_ref: String,
    environment: Option<String>,
    review_id: Option<String>,
) -> CmdResult<String> {
    let origin = Origin::new(environment.as_deref(), review_id.as_deref())?;
    let dir = app
        .path()
        .app_cache_dir()
        .map_err(|e| AppError::new("internal", format!("no cache directory: {e}")))?;
    let path = report::write_html(&state.runner, &dir, &repo, &git_ref, origin).await?;
    app.opener()
        .open_path(path.display().to_string(), None::<&str>)
        .map_err(|e| AppError::new("open_failed", e.to_string()))?;
    Ok(path.display().to_string())
}

/// What posting the findings decided `comment` would post, for the preview
/// (ADR 0041). Nothing is posted.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn review_comment_plan(
    state: State<'_, AppState>,
    repo: String,
    git_ref: String,
    number: u64,
    environment: Option<String>,
    review_id: Option<String>,
) -> CmdResult<CommentPlan> {
    let origin = Origin::new(environment.as_deref(), review_id.as_deref())?;
    if state.reviews.forge_of(&state.store, &repo) != Some(ForgeKind::Github) {
        return Err(AppError::new(
            "forge_unsupported",
            "Posting findings is GitHub-only for now.",
        ));
    }
    let pr = state.reviews.pull_request(&state.store, &repo, number);
    let host = github::split_repo(&repo).map_or("", |(h, _, _)| h);
    let url = pr.as_ref().map_or_else(
        || format!("https://{repo}/pull/{number}"),
        |p| p.url.clone(),
    );
    let subject = comment::Subject {
        repo: &repo,
        git_ref: &git_ref,
        number,
        head: pr
            .as_ref()
            .map_or(git_ref.as_str(), |p| p.head_ref_oid.as_str()),
        pr_url: &url,
        login: state.reviews.login(host),
        origin,
    };
    comment::plan(&state.runner, &state.reports, subject).await
}

/// Posts the review the person confirmed in the preview, as one GitHub
/// review, and records the findings as commented.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn review_comment_post(
    state: State<'_, AppState>,
    repo: String,
    git_ref: String,
    request: PostRequest,
    environment: Option<String>,
    review_id: Option<String>,
) -> CmdResult<Posted> {
    let origin = Origin::new(environment.as_deref(), review_id.as_deref())?;
    comment::post(
        &state.runner,
        &state.reports,
        &repo,
        &git_ref,
        origin,
        &request,
    )
    .await
}

/// Whom the findings decided `fix` would go to, and the message.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn review_fix_plan(
    state: State<'_, AppState>,
    repo: String,
    git_ref: String,
    review: String,
    findings: Vec<FixFinding>,
    environment: Option<String>,
    review_id: Option<String>,
) -> CmdResult<FixPlan> {
    let origin = Origin::new(environment.as_deref(), review_id.as_deref())?;
    let report = report::read(
        &state.runner,
        &state.reports,
        &repo,
        &git_ref,
        origin,
        false,
    )
    .await?;
    let settings = state.store.get().settings.reviews;
    let agent = fix::AgentSettings {
        model: &settings.model,
        permission_mode: &settings.permission_mode,
    };
    fix::plan(
        &report,
        &review,
        &findings,
        &state.reviews.entries(),
        &agent,
    )
}

/// Starts a fix agent with the message, and records the findings as sent
/// to it.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn review_fix_start(
    state: State<'_, AppState>,
    repo: String,
    git_ref: String,
    request: StartFix,
    environment: Option<String>,
    review_id: Option<String>,
) -> CmdResult<FixStarted> {
    let origin = Origin::new(environment.as_deref(), review_id.as_deref())?;
    let saved = state.store.get();
    fix::check_trusted(&saved.reviews, &repo, &request.agent)?;
    let settings = saved.settings.reviews;
    let agent = fix::AgentSettings {
        model: &settings.model,
        permission_mode: &settings.permission_mode,
    };
    fix::start_agent(
        &state.runner,
        &state.reports,
        &repo,
        &git_ref,
        origin,
        &request,
        &agent,
    )
    .await
}

/// Records findings as sent to an agent to fix, once the app has typed the
/// message into its terminal.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn review_fix_sent(
    state: State<'_, AppState>,
    repo: String,
    git_ref: String,
    findings: Vec<String>,
    agent: String,
    environment: Option<String>,
    review_id: Option<String>,
) -> CmdResult<Value> {
    let origin = Origin::new(environment.as_deref(), review_id.as_deref())?;
    report::acted(
        &state.runner,
        &state.reports,
        &repo,
        &git_ref,
        origin,
        &findings,
        report::Acted::FixSent(&agent),
    )
    .await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub fn settings_get(state: State<'_, AppState>) -> Settings {
    state.store.get().settings
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub fn settings_set_reviews(
    state: State<'_, AppState>,
    reviews: ReviewSettings,
) -> CmdResult<Settings> {
    reviews.validate()?;
    let settings = state.store.update(|d| {
        d.settings.reviews = reviews;
        d.settings.clone()
    })?;
    Ok(settings)
}

/// Saves the Notifications settings group (ADR 0050).
#[cfg_attr(feature = "desktop", tauri::command)]
pub fn settings_set_notifications(
    state: State<'_, AppState>,
    notifications: NotificationSettings,
) -> CmdResult<Settings> {
    state.store.update(|d| {
        d.settings.notifications = notifications;
        d.settings.clone()
    })
}

#[cfg(test)]
mod preflight_tests {
    use super::*;
    use crate::about::ToolVersion;

    fn tool(version: Option<&str>, error: Option<&str>) -> ToolVersion {
        ToolVersion {
            version: version.map(str::to_string),
            path: None,
            error: error.map(str::to_string),
        }
    }

    #[test]
    fn a_version_at_or_above_the_minimum_is_supported() {
        for v in ["2.1.302", "2.1.347", "2.2.0", "3.0.0", "10.0.0"] {
            let got = preflight_of(&tool(Some(v), None));
            assert!(got.supported, "{v}");
            assert_eq!(got.reason, None);
            assert_eq!(got.claude_version.as_deref(), Some(v));
        }
    }

    #[test]
    fn an_older_version_is_refused_with_the_update_message() {
        for v in ["2.1.301", "2.0.999", "1.9.9"] {
            let got = preflight_of(&tool(Some(v), None));
            assert!(!got.supported, "{v}");
            assert_eq!(
                got.reason.as_deref(),
                Some(
                    format!("Claude Code {v} is older than 2.1.302; update it to use Ask").as_str()
                )
            );
        }
    }

    #[test]
    fn the_first_version_in_the_text_counts() {
        assert!(!preflight_of(&tool(Some("v2.1.100 (build 9.9.9)"), None)).supported);
        assert!(preflight_of(&tool(Some("Claude Code 2.1.302"), None)).supported);
    }

    #[test]
    fn no_version_says_claude_wasnt_found() {
        let got = preflight_of(&tool(None, Some("spawn failed")));
        assert!(!got.supported);
        assert_eq!(got.claude_version, None);
        assert_eq!(
            got.reason.as_deref(),
            Some("Claude Code wasn't found: spawn failed")
        );
        let got = preflight_of(&tool(None, None));
        assert_eq!(
            got.reason.as_deref(),
            Some("Claude Code wasn't found: no version")
        );
    }
}
