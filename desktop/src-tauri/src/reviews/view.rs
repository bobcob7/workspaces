//! What the Reviews section shows: each watched repo's open pull requests,
//! joined with their review workspaces into groups (ADRs 0032, 0039).

use super::forge::{self, ForgeChoice, ForgeKind};
use super::github::{self, NewCommits, PrState, PullRequest};
use super::hosts::{self, ConfiguredHost};
use super::names;
use super::store::StateFile;
use super::tokens::{TokenSource, TokenStore};
use crate::model::{Entry, Kind, Link, Status};
use crate::pty::remote_env;
use crate::runner::AppError;
use serde::Serialize;
use std::collections::{BTreeMap, BTreeSet, HashMap};

/// What the last check found for one repo. A failed check keeps the pull
/// requests from the one before.
#[derive(Debug, Clone, Default)]
pub struct RepoCheck {
    pub prs: Vec<PullRequest>,
    pub checked_at_ms: Option<i64>,
    pub error: Option<String>,
}

/// What the last check read of one pull request added by URL.
#[derive(Debug, Clone, Default)]
pub struct AddedCheck {
    /// The body is kept here only, not in desktop.json.
    pub body: String,
    pub error: Option<String>,
}

/// The new commits between a reviewed commit and a pull request's head.
pub type CompareKey = (String, String, String);

/// What the last check decided about one host (ADR 0060).
#[derive(Debug, Clone, Default)]
pub struct HostState {
    pub kind: Option<ForgeKind>,
    /// Whether the probe, not the setting, chose the forge.
    pub detected: bool,
    pub token: Option<TokenSource>,
    pub error: Option<AppError>,
}

#[derive(Debug, Default)]
pub struct CheckState {
    pub checking: bool,
    pub checked_at_ms: Option<i64>,
    pub error: Option<AppError>,
    /// Cached repo ids, from the last `ws cache list`.
    pub cached: Vec<String>,
    /// The login on each host: `gh`'s, and Forgejo's from its token.
    pub hosts: BTreeMap<String, String>,
    /// Probe answers kept for the app's run: true = Forgejo.
    pub probed: BTreeMap<String, bool>,
    /// What the last check decided per host.
    pub forges: BTreeMap<String, HostState>,
    /// config.toml's effective hosts, in order, as the last check read them.
    pub configured: Vec<ConfiguredHost>,
    pub repos: BTreeMap<String, RepoCheck>,
    /// Pull requests added by URL, keyed like `PrView::key`.
    pub added: BTreeMap<String, AddedCheck>,
    pub compares: HashMap<CompareKey, NewCommits>,
    pub warnings: Vec<String>,
    /// How many checks in a row hit a rate limit.
    pub backoff: u32,
}

#[derive(Debug, Clone, Copy, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub enum Group {
    ToReview,
    Reviewing,
    Reviewed,
    Dismissed,
}

#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ReviewView {
    pub workspace_id: String,
    pub session_id: Option<String>,
    pub sha: String,
    pub status: Status,
    pub created_at: Option<String>,
    pub detail: Option<String>,
    pub result: Option<String>,
    pub links: Vec<Link>,
    pub auto: bool,
    /// Whether `ws review start` made it, so its report can be read.
    pub recorded: bool,
    /// The workspace its record names as having asked for it.
    pub requester: Option<String>,
    /// `ws` removed its agent and workspace once it finished (ADR 0045).
    pub removed: bool,
    /// "local", or the environment the review runs on.
    pub environment: String,
    /// The environment couldn't be read at the last check, so this is what
    /// the check before it found.
    pub stale: bool,
}

#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct PrView {
    pub key: String,
    pub repo: String,
    /// The repo's host's forge; GitHub when the check didn't find one.
    pub forge: ForgeKind,
    #[serde(flatten)]
    pub pr: PullRequest,
    pub group: Group,
    pub out_of_date: bool,
    pub requested: bool,
    pub mine: bool,
    /// Newest first.
    pub reviews: Vec<ReviewView>,
    pub new_commits: Option<NewCommits>,
    /// Listed because it was added by URL, not because its repo is watched.
    pub added: bool,
    pub state: PrState,
    /// "local", or the environment its reviews run on.
    pub environment: String,
    /// Why the last check couldn't read an added pull request again.
    pub check_error: Option<String>,
}

#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RepoView {
    pub id: String,
    /// The environment its reviews run on; null is this machine.
    pub environment: Option<String>,
    pub forge: Option<ForgeKind>,
    pub github: bool,
    pub watch: bool,
    pub auto_review: bool,
    pub open: Option<usize>,
    pub checked_at_ms: Option<i64>,
    pub error: Option<String>,
}

/// A host with a cached repo, for Settings › Forges.
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct HostView {
    pub host: String,
    pub forge: Option<ForgeKind>,
    pub choice: ForgeChoice,
    pub detected: bool,
    /// Listed in config.toml's [[hosts]].
    pub configured: bool,
    /// The first configured host, which short specs try first.
    pub primary: bool,
    pub login: Option<String>,
    pub token: Option<TokenSource>,
    pub token_env: Option<String>,
    pub error: Option<AppError>,
}

#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ReviewsView {
    pub checking: bool,
    pub checked_at_ms: Option<i64>,
    pub error: Option<AppError>,
    pub hosts: Vec<HostView>,
    pub repos: Vec<RepoView>,
    pub prs: Vec<PrView>,
    pub warnings: Vec<String>,
}

/// Review statuses that mean the agent is still on it.
pub fn is_reviewing(status: Status) -> bool {
    matches!(
        status,
        Status::Working | Status::Starting | Status::Pending | Status::NeedsInput
    )
}

/// Whether a workspace reviews the pull request: by its review record's
/// repo and `pr.number` (ADR 0039); for a Forgejo review, which has no
/// `pr`, by its record's repo and the name prefix of the pull request
/// (ADR 0060); or, for a workspace without a record, by ADR 0032's name.
pub fn is_review_of(entry: &Entry, repo: &str, number: u64) -> bool {
    let Some(record) = &entry.review else {
        return entry
            .workspace_id
            .as_deref()
            .is_some_and(|id| names::is_review_of(id, &entry.repos, repo, number));
    };
    if record.repo != repo {
        return false;
    }
    match &record.pr {
        Some(pr) => pr.number == number,
        None => entry
            .workspace_id
            .as_deref()
            .is_some_and(|id| id.starts_with(&names::review_prefix(repo, number))),
    }
}

/// The environment a repo's reviews run on: "local", or the name its watch
/// settings give.
pub fn repo_environment(state: &StateFile, repo: &str) -> String {
    let watch = state.reviews.watch(repo);
    remote_env(watch.environment.as_deref())
        .unwrap_or("local")
        .to_string()
}

/// The environment a pull request's reviews run on: its watched repo's, else
/// the one it was added with, else "local".
pub fn pr_environment(state: &StateFile, repo: &str, number: u64) -> String {
    if state.reviews.watch(repo).watch {
        return repo_environment(state, repo);
    }
    let added = state.reviews.added(repo, number);
    remote_env(added.and_then(|a| a.environment.as_deref()))
        .unwrap_or("local")
        .to_string()
}

/// The key of a pull request in the view.
pub fn pr_key(repo: &str, number: u64) -> String {
    format!("{repo}#{number}")
}

/// Whether a watched repo's last listing has the pull request.
pub fn is_listed(check: &CheckState, state: &StateFile, repo: &str, number: u64) -> bool {
    state.reviews.watch(repo).watch
        && check
            .repos
            .get(repo)
            .is_some_and(|r| r.prs.iter().any(|p| p.number == number))
}

/// The remote environments the watched repos and added pull requests name.
pub fn watched_environments(state: &StateFile) -> BTreeSet<String> {
    let added = state
        .reviews
        .added
        .iter()
        .map(|a| pr_environment(state, &a.repo, a.number));
    state
        .reviews
        .repos
        .values()
        .filter(|w| w.watch)
        .filter_map(|w| remote_env(w.environment.as_deref()))
        .map(str::to_string)
        .chain(added.filter(|env| env != "local"))
        .collect()
}

/// The review workspaces of a pull request on the repo's environment,
/// newest first. A review on another environment is never its review.
pub fn reviews_of<'a>(
    entries: &'a [Entry],
    repo: &str,
    number: u64,
    environment: &str,
) -> Vec<&'a Entry> {
    let mut found: Vec<&Entry> = entries
        .iter()
        .filter(|e| e.environment == environment)
        .filter(|e| e.kind != Kind::Unknown)
        .filter(|e| is_review_of(e, repo, number))
        .collect();
    found.sort_by(|a, b| b.created_at.cmp(&a.created_at).then(b.key.cmp(&a.key)));
    found
}

/// The commit a review looked at: its record's `ref`, else its repo's.
fn reviewed_sha(entry: &Entry) -> String {
    if let Some(record) = &entry.review {
        return record.git_ref.clone();
    }
    entry
        .repos
        .first()
        .and_then(|r| r.git_ref.clone())
        .unwrap_or_default()
}

/// Whether a pull request has a review workspace at its current head.
pub fn has_review_at_head(
    entries: &[Entry],
    repo: &str,
    pr: &PullRequest,
    environment: &str,
) -> bool {
    reviews_of(entries, repo, pr.number, environment)
        .iter()
        .any(|e| names::same_commit(&reviewed_sha(e), &pr.head_ref_oid))
}

/// The commit of the newest review, when it isn't the pull request's head.
pub fn out_of_date_sha(
    entries: &[Entry],
    repo: &str,
    pr: &PullRequest,
    environment: &str,
) -> Option<String> {
    let newest = reviews_of(entries, repo, pr.number, environment)
        .into_iter()
        .next()?;
    let sha = reviewed_sha(newest);
    (!names::same_commit(&sha, &pr.head_ref_oid)).then_some(sha)
}

fn group_of(dismissed: bool, newest: Option<&Entry>) -> Group {
    if dismissed {
        return Group::Dismissed;
    }
    match newest {
        None => Group::ToReview,
        Some(e) if is_reviewing(e.status) => Group::Reviewing,
        Some(_) => Group::Reviewed,
    }
}

fn pr_view(
    repo: &str,
    pr: &PullRequest,
    check: &CheckState,
    entries: &[Entry],
    state: &StateFile,
) -> PrView {
    let host = github::split_repo(repo).map_or("", |(h, _, _)| h);
    let login = check.hosts.get(host).map(String::as_str);
    let environment = pr_environment(state, repo, pr.number);
    let found = reviews_of(entries, repo, pr.number, &environment);
    let dismissed = state
        .reviews
        .is_dismissed(repo, pr.number, &pr.head_ref_oid);
    let out_of_date = out_of_date_sha(entries, repo, pr, &environment);
    let new_commits = out_of_date.as_ref().and_then(|sha| {
        check
            .compares
            .get(&(repo.to_string(), sha.clone(), pr.head_ref_oid.clone()))
            .cloned()
    });
    PrView {
        key: pr_key(repo, pr.number),
        repo: repo.to_string(),
        forge: repo_forge(&check.forges, repo).unwrap_or_default(),
        pr: pr.clone(),
        group: group_of(dismissed, found.first().copied()),
        out_of_date: out_of_date.is_some(),
        requested: pr.review_requested_from(login),
        mine: login.is_some_and(|l| l.eq_ignore_ascii_case(&pr.author.login)),
        reviews: found
            .iter()
            .map(|e| ReviewView {
                workspace_id: e.workspace_id.clone().unwrap_or_default(),
                session_id: e.session_id.clone(),
                sha: reviewed_sha(e),
                status: e.status,
                created_at: e.created_at.clone(),
                detail: e.detail.clone(),
                result: e.result.clone(),
                links: e.links.clone(),
                auto: e
                    .workspace_id
                    .as_deref()
                    .is_some_and(|id| state.reviews.is_auto_workspace(id)),
                recorded: e.review.is_some(),
                requester: e
                    .review
                    .as_ref()
                    .map(|r| r.requester.clone())
                    .filter(|r| !r.is_empty()),
                removed: e.kind == Kind::Removed,
                environment: e.environment.clone(),
                stale: e.snapshot_stale,
            })
            .collect(),
        new_commits,
        added: false,
        state: PrState::Open,
        environment,
        check_error: None,
    }
}

/// The pull requests added by URL that no watched repo lists, as `listed`
/// shows them.
fn added_views(
    check: &CheckState,
    entries: &[Entry],
    state: &StateFile,
    listed: &[PrView],
) -> Vec<PrView> {
    state
        .reviews
        .added
        .iter()
        .filter(|a| {
            !listed
                .iter()
                .any(|p| p.repo == a.repo && p.pr.number == a.number)
        })
        .map(|a| {
            let read = check.added.get(&pr_key(&a.repo, a.number));
            let mut pr = a.pr.clone();
            pr.body = read.map(|r| r.body.clone()).unwrap_or_default();
            let view = pr_view(&a.repo, &pr, check, entries, state);
            PrView {
                forge: repo_forge(&check.forges, &a.repo).unwrap_or(a.forge),
                added: true,
                state: a.state,
                check_error: read.and_then(|r| r.error.clone()),
                ..view
            }
        })
        .collect()
}

/// The forge a repo's host runs, as the last check found it.
pub fn repo_forge(forges: &BTreeMap<String, HostState>, repo: &str) -> Option<ForgeKind> {
    forge::host_of(repo)
        .and_then(|host| forges.get(host))
        .and_then(|known| known.kind)
}

/// The watched repos a check can list: cached, watched, and on a host with a forge.
pub fn watched_repos(check: &CheckState, state: &StateFile) -> Vec<String> {
    check
        .cached
        .iter()
        .filter(|id| repo_forge(&check.forges, id).is_some() && state.reviews.watch(id).watch)
        .cloned()
        .collect()
}

/// One entry per configured host in list order, then each cached host
/// that isn't configured, sorted by host.
fn hosts_view(check: &CheckState) -> Vec<HostView> {
    let configured: Vec<&str> = check.configured.iter().map(|h| h.name.as_str()).collect();
    let cached: BTreeSet<&str> = check
        .cached
        .iter()
        .filter_map(|id| forge::host_of(id))
        .collect();
    let others = cached.into_iter().filter(|host| !configured.contains(host));
    configured
        .iter()
        .copied()
        .chain(others)
        .map(|host| host_view(check, host))
        .collect()
}

fn host_view(check: &CheckState, host: &str) -> HostView {
    let known = check.forges.get(host);
    let forge = known.and_then(|k| k.kind);
    HostView {
        host: host.to_string(),
        forge,
        choice: hosts::choice(&check.configured, host),
        detected: known.is_some_and(|k| k.detected),
        configured: check.configured.iter().any(|h| h.name == host),
        primary: check.configured.first().is_some_and(|h| h.name == host),
        login: check.hosts.get(host).cloned(),
        token: known.and_then(|k| k.token),
        token_env: (forge == Some(ForgeKind::Forgejo)).then(|| TokenStore::env_name(host)),
        error: known.and_then(|k| k.error.clone()),
    }
}

pub fn build(check: &CheckState, entries: &[Entry], state: &StateFile) -> ReviewsView {
    let watched = watched_repos(check, state);
    let repos = check
        .cached
        .iter()
        .map(|id| {
            let watch = state.reviews.watch(id);
            let result = check.repos.get(id);
            let forge = repo_forge(&check.forges, id);
            RepoView {
                id: id.clone(),
                environment: watch.environment.clone(),
                forge,
                github: forge == Some(ForgeKind::Github),
                watch: watch.watch,
                auto_review: watch.auto_review,
                open: result
                    .filter(|r| r.checked_at_ms.is_some())
                    .map(|r| r.prs.len()),
                checked_at_ms: result.and_then(|r| r.checked_at_ms),
                error: result.and_then(|r| r.error.clone()),
            }
        })
        .collect();
    let mut prs: Vec<PrView> = watched
        .iter()
        .flat_map(|repo| {
            check
                .repos
                .get(repo)
                .into_iter()
                .flat_map(|r| r.prs.iter())
                .map(move |pr| (repo, pr))
        })
        .map(|(repo, pr)| pr_view(repo, pr, check, entries, state))
        .collect();
    let added = added_views(check, entries, state, &prs);
    prs.extend(added);
    ReviewsView {
        checking: check.checking,
        checked_at_ms: check.checked_at_ms,
        error: check.error.clone(),
        hosts: hosts_view(check),
        repos,
        prs,
        warnings: check.warnings.clone(),
    }
}

#[cfg(test)]
pub mod tests {
    use super::*;
    use crate::model::{Repo, ReviewPr, ReviewRecord};
    use crate::reviews::github::{Author, ReviewRequest};
    use crate::reviews::store::{AddedPr, PrHead, RepoWatch};

    pub const REPO: &str = "github.com/bobcob7/buff-bear";
    pub const HEAD: &str = "3f2a9c1e0b6d4a2f9e8c7b6a5d4c3b2a1f0e9d8c";
    pub const OLD: &str = "a41c9f2d0b6d4a2f9e8c7b6a5d4c3b2a1f0e9d8c";

    pub fn pr(number: u64) -> PullRequest {
        PullRequest {
            number,
            title: format!("PR {number}"),
            author: Author {
                login: "alice".to_string(),
            },
            url: format!("https://github.com/bobcob7/buff-bear/pull/{number}"),
            body: String::new(),
            is_draft: false,
            head_ref_oid: HEAD.to_string(),
            head_ref_name: "feat/x".to_string(),
            base_ref_name: "main".to_string(),
            additions: 1,
            deletions: 1,
            changed_files: 1,
            review_requests: vec![ReviewRequest {
                login: Some("bobcob7".to_string()),
            }],
            created_at: "2026-10-24T09:00:00Z".to_string(),
            updated_at: "2026-10-24T09:00:00Z".to_string(),
            ..PullRequest::default()
        }
    }

    pub fn review(number: u64, sha: &str, status: Status, created_at: &str) -> Entry {
        let id = names::review_name(REPO, number, sha);
        Entry {
            dialog: None,
            key: id.clone(),
            kind: Kind::Agent,
            name: id.clone(),
            workspace_id: Some(id),
            session_id: Some("s1".to_string()),
            path: "/w".to_string(),
            status,
            stale: Some(false),
            created_at: Some(created_at.to_string()),
            updated_at: None,
            detail: None,
            intent: None,
            result: Some("3 findings".to_string()),
            links: vec![],
            repos: vec![Repo {
                id: REPO.to_string(),
                path: "/w/buff-bear".to_string(),
                git_ref: Some(sha.to_string()),
                ref_kind: Some("commit".to_string()),
            }],
            review: None,
            hidden: false,
            parent_id: None,
            loop_run: None,
            runner: String::new(),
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

    /// A review `ws review start` made, under an id that isn't 0032's name.
    pub fn recorded(number: u64, sha: &str, status: Status, created_at: &str) -> Entry {
        Entry {
            dialog: None,
            key: "careful-look-d8efb24f".to_string(),
            workspace_id: Some("careful-look-d8efb24f".to_string()),
            review: Some(ReviewRecord {
                repo: REPO.to_string(),
                git_ref: sha.to_string(),
                requester: String::new(),
                profiles: vec![],
                pr: Some(ReviewPr {
                    number,
                    url: String::new(),
                }),
            }),
            ..review(number, sha, status, created_at)
        }
    }

    pub fn checked(prs: Vec<PullRequest>) -> CheckState {
        CheckState {
            cached: vec![REPO.to_string(), "gitlab.example.com/team/svc".to_string()],
            hosts: BTreeMap::from([("github.com".to_string(), "bobcob7".to_string())]),
            forges: BTreeMap::from([(
                "github.com".to_string(),
                HostState {
                    kind: Some(ForgeKind::Github),
                    ..HostState::default()
                },
            )]),
            repos: BTreeMap::from([(
                REPO.to_string(),
                RepoCheck {
                    prs,
                    checked_at_ms: Some(1),
                    error: None,
                },
            )]),
            ..CheckState::default()
        }
    }

    pub fn watching() -> StateFile {
        let mut state = StateFile::default();
        state.reviews.set_watch(
            REPO,
            RepoWatch {
                watch: true,
                auto_review: false,
                ..RepoWatch::default()
            },
        );
        state
    }

    fn group(entries: &[Entry], state: &StateFile) -> (Group, bool) {
        let view = build(&checked(vec![pr(42)]), entries, state);
        (view.prs[0].group, view.prs[0].out_of_date)
    }

    fn added(number: u64, environment: Option<&str>) -> AddedPr {
        AddedPr {
            repo: REPO.to_string(),
            number,
            url: pr(number).url,
            environment: environment.map(str::to_string),
            state: PrState::Merged,
            pr: pr(number),
            ..AddedPr::default()
        }
    }

    #[test]
    fn added_pull_request_is_shown_for_a_repo_that_is_not_watched() {
        let mut state = StateFile::default();
        state
            .reviews
            .put_added(added(7, Some("linux-server")))
            .unwrap();
        let mut check = checked(vec![]);
        check.added.insert(
            format!("{REPO}#7"),
            AddedCheck {
                body: "why".to_string(),
                error: Some("gone".to_string()),
            },
        );
        let remote = Entry {
            dialog: None,
            environment: "linux-server".to_string(),
            ..review(7, HEAD, Status::Done, "2026-10-24T10:00:00Z")
        };
        let view = build(&check, &[remote], &state);
        assert_eq!(view.prs.len(), 1);
        let shown = &view.prs[0];
        assert_eq!(shown.key, format!("{REPO}#7"));
        assert_eq!((shown.added, shown.state), (true, PrState::Merged));
        assert_eq!(shown.environment, "linux-server");
        assert_eq!(shown.check_error.as_deref(), Some("gone"));
        assert_eq!(shown.pr.body, "why");
        assert_eq!(shown.group, Group::Reviewed);
        assert!(shown.requested);
        let json = serde_json::to_value(shown).unwrap();
        assert_eq!(json["checkError"], "gone");
        assert_eq!(json["state"], "merged");
        assert_eq!(json["added"], true);
    }

    #[test]
    fn added_pull_request_a_watched_repo_lists_is_shown_once() {
        let mut state = watching();
        state.reviews.put_added(added(42, None)).unwrap();
        state.reviews.put_added(added(7, None)).unwrap();
        let view = build(&checked(vec![pr(42)]), &[], &state);
        let shown: Vec<_> = view
            .prs
            .iter()
            .map(|p| (p.pr.number, p.added, p.state))
            .collect();
        assert_eq!(
            shown,
            [(42, false, PrState::Open), (7, true, PrState::Merged)]
        );
    }

    #[test]
    fn added_pull_request_takes_its_own_forge_when_the_check_found_none() {
        let mut state = StateFile::default();
        let entry = AddedPr {
            repo: "git.example.com/o/r".to_string(),
            forge: ForgeKind::Forgejo,
            ..added(1, None)
        };
        state.reviews.put_added(entry).unwrap();
        let view = build(&CheckState::default(), &[], &state);
        assert_eq!(view.prs[0].forge, ForgeKind::Forgejo);
    }

    #[test]
    fn a_watched_repo_environment_wins_over_the_added_one() {
        let mut state = StateFile::default();
        state.reviews.put_added(added(7, Some("mine"))).unwrap();
        assert_eq!(pr_environment(&state, REPO, 7), "mine");
        assert_eq!(pr_environment(&state, REPO, 8), "local");
        assert_eq!(
            watched_environments(&state),
            BTreeSet::from(["mine".to_string()])
        );
        state.reviews.set_watch(
            REPO,
            RepoWatch {
                watch: true,
                environment: Some("repo-env".to_string()),
                ..RepoWatch::default()
            },
        );
        assert_eq!(pr_environment(&state, REPO, 7), "repo-env");
        assert_eq!(
            watched_environments(&state),
            BTreeSet::from(["repo-env".to_string()])
        );
    }

    #[test]
    fn no_review_is_to_review() {
        assert_eq!(group(&[], &watching()), (Group::ToReview, false));
    }

    #[test]
    fn working_review_is_reviewing() {
        let entries = [review(42, HEAD, Status::Working, "2026-10-24T10:00:00Z")];
        assert_eq!(group(&entries, &watching()), (Group::Reviewing, false));
    }

    #[test]
    fn review_waiting_for_input_is_reviewing() {
        let entries = [review(42, HEAD, Status::NeedsInput, "2026-10-24T10:00:00Z")];
        assert_eq!(group(&entries, &watching()).0, Group::Reviewing);
    }

    #[test]
    fn finished_review_at_head_is_reviewed() {
        let entries = [review(42, HEAD, Status::Done, "2026-10-24T10:00:00Z")];
        assert_eq!(group(&entries, &watching()), (Group::Reviewed, false));
    }

    #[test]
    fn stopped_review_of_old_commit_is_reviewed_out_of_date() {
        let entries = [review(42, OLD, Status::Stopped, "2026-10-24T10:00:00Z")];
        assert_eq!(group(&entries, &watching()), (Group::Reviewed, true));
    }

    #[test]
    fn newest_review_decides() {
        let entries = [
            review(42, OLD, Status::Done, "2026-10-24T10:00:00Z"),
            review(42, HEAD, Status::Working, "2026-10-24T11:00:00Z"),
        ];
        let view = build(&checked(vec![pr(42)]), &entries, &watching());
        assert_eq!(view.prs[0].group, Group::Reviewing);
        assert_eq!(view.prs[0].reviews[0].sha, HEAD);
    }

    #[test]
    fn dismissed_at_head_is_dismissed() {
        let mut state = watching();
        state.reviews.dismiss(PrHead {
            repo: REPO.to_string(),
            number: 42,
            head: HEAD.to_string(),
        });
        assert_eq!(group(&[], &state).0, Group::Dismissed);
    }

    #[test]
    fn push_after_dismissal_un_dismisses() {
        let mut state = watching();
        state.reviews.dismiss(PrHead {
            repo: REPO.to_string(),
            number: 42,
            head: OLD.to_string(),
        });
        assert_eq!(group(&[], &state).0, Group::ToReview);
    }

    #[test]
    fn unwatched_repo_shows_no_pull_requests() {
        let view = build(&checked(vec![pr(42)]), &[], &StateFile::default());
        assert!(view.prs.is_empty());
        assert_eq!(view.repos[0].open, Some(1));
    }

    #[test]
    fn non_github_repo_is_listed_as_not_github() {
        let view = build(&checked(vec![]), &[], &watching());
        assert!(!view.repos[1].github);
    }

    #[test]
    fn requested_and_mine_use_host_login() {
        let mut mine = pr(7);
        mine.author.login = "BobCob7".to_string();
        let view = build(&checked(vec![mine]), &[], &watching());
        assert!(view.prs[0].requested);
        assert!(view.prs[0].mine);
    }

    #[test]
    fn auto_started_review_is_labelled_auto() {
        let mut state = watching();
        state
            .reviews
            .auto_started
            .push(crate::reviews::store::AutoStarted {
                repo: REPO.to_string(),
                number: 42,
                head: HEAD.to_string(),
                workspace: names::review_name(REPO, 42, HEAD),
            });
        let entries = [review(42, HEAD, Status::Done, "2026-10-24T10:00:00Z")];
        let view = build(&checked(vec![pr(42)]), &entries, &state);
        assert!(view.prs[0].reviews[0].auto);
    }

    #[test]
    fn review_record_matches_whatever_the_workspace_is_called() {
        let entries = [recorded(42, HEAD, Status::Working, "2026-10-24T10:00:00Z")];
        assert_eq!(group(&entries, &watching()), (Group::Reviewing, false));
    }

    #[test]
    fn review_record_of_another_pull_request_does_not_match_by_name() {
        let mut other = review(42, HEAD, Status::Working, "2026-10-24T10:00:00Z");
        other.review = recorded(7, HEAD, Status::Working, "").review;
        assert_eq!(group(&[other], &watching()).0, Group::ToReview);
    }

    #[test]
    fn review_record_without_pull_request_matches_by_name_prefix() {
        let mut commit = recorded(42, HEAD, Status::Working, "2026-10-24T10:00:00Z");
        commit.workspace_id = Some(names::review_name(REPO, 42, HEAD));
        if let Some(record) = commit.review.as_mut() {
            record.pr = None;
        }
        assert_eq!(group(&[commit], &watching()).0, Group::Reviewing);
    }

    #[test]
    fn review_record_without_pull_request_with_other_name_is_not_a_review() {
        let mut commit = recorded(42, HEAD, Status::Working, "2026-10-24T10:00:00Z");
        commit.workspace_id = Some("careful-look-d8efb24f".to_string());
        if let Some(record) = commit.review.as_mut() {
            record.pr = None;
        }
        assert_eq!(group(&[commit], &watching()).0, Group::ToReview);
    }

    #[test]
    fn review_record_ref_is_the_reviewed_commit() {
        let mut entry = recorded(42, OLD, Status::Done, "2026-10-24T10:00:00Z");
        entry.repos[0].git_ref = Some(HEAD.to_string());
        assert_eq!(group(&[entry], &watching()), (Group::Reviewed, true));
    }

    #[test]
    fn removed_review_keeps_its_pull_request_reviewed() {
        let listed = recorded(42, HEAD, Status::Idle, "2026-10-24T10:00:00Z");
        let removed = crate::reviews::runs::removed_from(&listed).unwrap();
        let entries = [removed];
        assert_eq!(group(&entries, &watching()), (Group::Reviewed, false));
        assert!(has_review_at_head(&entries, REPO, &pr(42), "local"));
        let view = build(&checked(vec![pr(42)]), &entries, &watching());
        assert!(view.prs[0].reviews[0].removed);
        assert_eq!(view.prs[0].reviews[0].status, Status::Done);
    }

    #[test]
    fn recorded_review_names_its_requester() {
        let mut entry = recorded(42, HEAD, Status::Done, "2026-10-24T10:00:00Z");
        if let Some(record) = entry.review.as_mut() {
            record.requester = "fix-login-d8efb24f".to_string();
        }
        let view = build(&checked(vec![pr(42)]), &[entry], &watching());
        let review = &view.prs[0].reviews[0];
        assert!(review.recorded);
        assert_eq!(review.requester.as_deref(), Some("fix-login-d8efb24f"));
    }

    #[test]
    fn review_without_record_has_no_report_or_requester() {
        let entries = [review(42, HEAD, Status::Done, "2026-10-24T10:00:00Z")];
        let view = build(&checked(vec![pr(42)]), &entries, &watching());
        let review = &view.prs[0].reviews[0];
        assert!(!review.recorded);
        assert_eq!(review.requester, None);
    }

    #[test]
    fn view_serializes_pull_request_fields_flat() {
        let view = build(&checked(vec![pr(42)]), &[], &watching());
        let json = serde_json::to_value(&view.prs[0]).unwrap();
        assert_eq!(json["key"], "github.com/bobcob7/buff-bear#42");
        assert_eq!(json["headRefOid"], HEAD);
        assert_eq!(json["group"], "toReview");
    }

    #[test]
    fn record_without_pr_matches_by_name_prefix() {
        let entry = Entry {
            dialog: None,
            workspace_id: Some("review-buff-bear-42-3f2a9c1-d8efb24f".to_string()),
            review: Some(ReviewRecord {
                repo: REPO.to_string(),
                git_ref: HEAD.to_string(),
                requester: String::new(),
                profiles: vec![],
                pr: None,
            }),
            ..review(42, HEAD, Status::Working, "2026-10-24T10:00:00Z")
        };
        assert!(is_review_of(&entry, REPO, 42));
        assert!(!is_review_of(&entry, REPO, 41));
        assert!(!is_review_of(&entry, "github.com/o/other", 42));
    }

    #[test]
    fn hosts_list_every_cached_host_sorted_with_token_env_for_forgejo() {
        let mut check = checked(vec![]);
        check.cached.push("git.example.com/team/svc".to_string());
        check.forges.insert(
            "git.example.com".to_string(),
            HostState {
                kind: Some(ForgeKind::Forgejo),
                detected: true,
                token: Some(TokenSource::File),
                error: None,
            },
        );
        let view = build(&check, &[], &watching());
        let names: Vec<&str> = view.hosts.iter().map(|h| h.host.as_str()).collect();
        assert_eq!(
            names,
            ["git.example.com", "github.com", "gitlab.example.com"]
        );
        let forgejo = &view.hosts[0];
        assert_eq!(forgejo.forge, Some(ForgeKind::Forgejo));
        assert!(forgejo.detected);
        assert_eq!(forgejo.token, Some(TokenSource::File));
        assert_eq!(
            forgejo.token_env.as_deref(),
            Some("WS_FORGEJO_TOKEN_GIT_EXAMPLE_COM")
        );
        assert_eq!(view.hosts[1].token_env, None);
    }

    #[test]
    fn repo_view_github_flag_follows_forge() {
        let mut check = checked(vec![]);
        check.cached.push("git.example.com/team/svc".to_string());
        check.forges.insert(
            "git.example.com".to_string(),
            HostState {
                kind: Some(ForgeKind::Forgejo),
                ..HostState::default()
            },
        );
        let view = build(&check, &[], &watching());
        let github = view.repos.iter().find(|r| r.id == REPO).unwrap();
        assert!(github.github);
        assert_eq!(github.forge, Some(ForgeKind::Github));
        let forgejo = view
            .repos
            .iter()
            .find(|r| r.id == "git.example.com/team/svc")
            .unwrap();
        assert!(!forgejo.github);
        assert_eq!(forgejo.forge, Some(ForgeKind::Forgejo));
    }

    #[test]
    fn host_view_serializes_configured_and_primary() {
        let host = HostView {
            host: "github.com".to_string(),
            forge: Some(ForgeKind::Github),
            choice: ForgeChoice::Github,
            detected: false,
            configured: true,
            primary: true,
            login: Some("bobcob7".to_string()),
            token: None,
            token_env: None,
            error: None,
        };
        assert_eq!(
            serde_json::to_value(&host).unwrap(),
            serde_json::json!({
                "host": "github.com",
                "forge": "github",
                "choice": "github",
                "detected": false,
                "configured": true,
                "primary": true,
                "login": "bobcob7",
                "token": null,
                "tokenEnv": null,
                "error": null
            })
        );
    }
}
