//! The background check of watched repos and added pull requests, and
//! auto-review (ADRs 0035, 0098).

use super::added;
use super::auto;
use super::forge::{self, ForgeChoice, ForgeKind};
use super::forgejo::{self, Probe};
use super::github::{self, PrState, PullRequest};
use super::hosts::{self, ConfiguredHost};
use super::http::Http;
use super::plan::{self, ReviewPlan};
use super::profiles;
use super::runs;
use super::store::{AddedPr, AutoStarted, StateFile, Store};
use super::tokens::{TokenSource, TokenStore};
use super::view::{self, AddedCheck, CheckState, CompareKey, HostState, RepoCheck};
use crate::commands;
use crate::environments::{env_list_args, EnvironmentListing};
use crate::model::Entry;
use crate::pty::{check_env_name, remote_env};
use crate::runner::{AppError, Runner};
use serde::Deserialize;
use std::collections::{BTreeMap, BTreeSet};
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tokio::sync::{Notify, Semaphore};
use tokio::task::JoinSet;

/// How often the task wakes to see whether a check is due.
const WAKE: Duration = Duration::from_secs(30);
/// How many repos are checked at once.
const CONCURRENCY: usize = 4;
/// The longest a rate limit stretches the wait between checks.
const MAX_BACKOFF: Duration = Duration::from_secs(60 * 60);

/// The wait after a check: the interval, doubled for each check in a row
/// that hit a rate limit, but never stretched past an hour.
pub fn next_delay(interval_minutes: u32, backoff: u32) -> Duration {
    let interval = Duration::from_secs(u64::from(interval_minutes) * 60);
    if backoff == 0 {
        return interval;
    }
    let stretched = interval.saturating_mul(1 << backoff.min(16));
    stretched.min(MAX_BACKOFF.max(interval))
}

#[derive(Deserialize)]
struct CacheList {
    repos: Vec<CacheRepo>,
}

#[derive(Deserialize)]
struct CacheRepo {
    id: String,
}

/// What `ws review start` prints that the checker reads.
#[derive(Deserialize)]
struct StartedWs {
    id: String,
}

/// What adding a pull request by its URL did.
#[derive(Debug, Clone, PartialEq, serde::Serialize)]
#[serde(rename_all = "camelCase")]
pub struct AddedUrl {
    /// The row's `PrView::key`.
    pub key: String,
    pub state: PrState,
    pub view: view::ReviewsView,
}

/// What the checker needs to run commands and keep state.
pub struct Deps {
    pub runner: Runner,
    pub store: Arc<Store>,
    pub jobs_dir: Option<PathBuf>,
    /// PR links kept per session, shared with the app's listing.
    pub pr_links: Arc<crate::pr_links::PrLinks>,
    /// Forgejo's REST API; tests replace it.
    pub http: Arc<dyn Http>,
}

#[derive(Default)]
pub struct Checker {
    state: Mutex<CheckState>,
    entries: Mutex<Vec<Entry>>,
    /// Reviews `ws` removed once finished, from `ws review list`, and any
    /// that left the listing since (ADR 0045).
    removed: Mutex<Vec<Entry>>,
    /// The runs `ws review list --env` found on each environment named by a
    /// watched repo. An environment that couldn't be read keeps its
    /// previous runs, marked stale.
    remote: Mutex<BTreeMap<String, Vec<Entry>>>,
    /// Names of reviews whose `ws review start` is running, so starting one twice
    /// at once starts it once: `ws` no longer refuses a name used twice
    /// (ADR 0036).
    starting: Mutex<BTreeSet<String>>,
    forced: AtomicBool,
    wake: Notify,
    running: tokio::sync::Mutex<()>,
}

fn now_ms() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map_or(0, |d| i64::try_from(d.as_millis()).unwrap_or(i64::MAX))
}

impl Checker {
    /// Asks for a check as soon as the current one, if any, is done.
    pub fn check_now(&self) {
        self.forced.store(true, Ordering::SeqCst);
        self.wake.notify_one();
    }

    /// Gives `repo` the pull requests as if a check had listed them.
    #[cfg(all(test, feature = "online"))]
    pub fn set_pull_requests(&self, repo: &str, prs: Vec<PullRequest>) {
        self.with_state(|s| {
            s.repos.insert(
                repo.to_string(),
                RepoCheck {
                    prs,
                    checked_at_ms: Some(1),
                    error: None,
                },
            );
        });
    }

    /// Whether a check was asked for since the last call.
    #[cfg(all(test, feature = "online"))]
    pub fn take_check_request(&self) -> bool {
        self.forced.swap(false, Ordering::SeqCst)
    }

    /// Keeps the latest agent listing, so the view shows review status as
    /// fresh as the Agents poll.
    /// A review workspace that leaves the listing is kept as removed until
    /// the next check reads `ws review list`, so its pull request stays
    /// Reviewed meanwhile (ADR 0045).
    pub fn set_entries(&self, entries: Vec<Entry>) {
        let entries: Vec<Entry> = entries
            .into_iter()
            .filter(|e| e.environment == "local")
            .collect();
        let Ok(mut current) = self.entries.lock() else {
            return;
        };
        let gone: Vec<Entry> = current
            .iter()
            .filter(|old| !runs::has_workspace(&entries, "local", &old.workspace_id))
            .filter_map(runs::removed_from)
            .collect();
        *current = entries;
        drop(current);
        if let Ok(mut removed) = self.removed.lock() {
            for e in gone {
                if !removed.iter().any(|r| r.workspace_id == e.workspace_id) {
                    removed.push(e);
                }
            }
        }
    }

    fn set_removed(&self, removed: Vec<Entry>) {
        if let Ok(mut current) = self.removed.lock() {
            *current = removed;
        }
    }

    /// The listing with the removed reviews it doesn't have, for the
    /// Reviews view and auto-review.
    pub fn review_entries(&self) -> Vec<Entry> {
        let entries = self.entries();
        let mut runs = self.removed.lock().map(|r| r.clone()).unwrap_or_default();
        if let Ok(remote) = self.remote.lock() {
            runs.extend(remote.values().flatten().cloned());
        }
        runs::merge(&entries, &runs)
    }

    /// Starts a review with `ws review start`, unless the latest listing
    /// has a workspace made from its name or recorded as reviewing its pull
    /// request at its head, or one is being started.
    pub async fn start_review(
        &self,
        runner: &Runner,
        plan: &ReviewPlan,
    ) -> Result<Started, AppError> {
        let args = plan::start_args(plan)?;
        if let Some(id) = self.existing(plan) {
            return Ok(Started { id, already: true });
        }
        let claim_name = match remote_env(plan.environment.as_deref()) {
            Some(env) => format!("{env}:{}", plan.name),
            None => plan.name.clone(),
        };
        let Some(_claim) = Claim::take(&self.starting, &claim_name) else {
            return Ok(Started {
                id: plan.name.clone(),
                already: true,
            });
        };
        let created = runner.ws_json_as_given::<StartedWs>(&args).await?;
        Ok(Started {
            id: created.id,
            already: false,
        })
    }

    /// The listed workspace `ws` made from the plan's `--name`, or whose
    /// review record has the plan's pull request and head, if any.
    fn existing(&self, plan: &ReviewPlan) -> Option<String> {
        let entries = self.review_entries();
        let environment = remote_env(plan.environment.as_deref()).unwrap_or("local");
        entries
            .iter()
            .filter(|e| e.environment == environment)
            .find(|e| {
                let named = e
                    .workspace_id
                    .as_deref()
                    .is_some_and(|id| super::names::is_named(id, &plan.name));
                let recorded = e.review.as_ref().is_some_and(|r| {
                    r.repo == plan.repo
                        && r.pr.as_ref().is_some_and(|p| p.number == plan.number)
                        && super::names::same_commit(&r.git_ref, &plan.head)
                });
                named || recorded
            })
            .and_then(|e| e.workspace_id.clone())
    }

    pub fn view(&self, store: &Store) -> view::ReviewsView {
        let entries = self.review_entries();
        let state = self.state.lock();
        match state {
            Ok(check) => view::build(&check, &entries, &store.get()),
            Err(_) => view::build(&CheckState::default(), &entries, &store.get()),
        }
    }

    fn with_state<T>(&self, f: impl FnOnce(&mut CheckState) -> T) -> Option<T> {
        self.state.lock().ok().map(|mut s| f(&mut s))
    }

    /// The latest agent listing.
    pub fn entries(&self) -> Vec<Entry> {
        self.entries.lock().map(|e| e.clone()).unwrap_or_default()
    }

    /// The login `gh` is signed in as on a host, as last checked.
    pub fn login(&self, host: &str) -> Option<String> {
        self.with_state(|s| s.hosts.get(host).cloned()).flatten()
    }

    /// The forge the last check found for a repo's host, else the one an
    /// added pull request of the repo was read with.
    pub fn forge_of(&self, store: &Store, repo: &str) -> Option<ForgeKind> {
        self.with_state(|s| view::repo_forge(&s.forges, repo))
            .flatten()
            .or_else(|| {
                let state = store.get();
                state
                    .reviews
                    .added
                    .iter()
                    .find(|a| a.repo == repo)
                    .map(|a| a.forge)
            })
    }

    /// Forgets a host's probe answer and error, after its setting or token changed.
    pub fn forget_host(&self, host: &str) {
        self.with_state(|s| {
            s.probed.remove(host);
            if let Some(known) = s.forges.get_mut(host) {
                known.error = None;
            }
        });
    }

    /// The pull request as last checked: a watched repo's, else the added
    /// one with its body.
    pub fn pull_request(&self, store: &Store, repo: &str, number: u64) -> Option<PullRequest> {
        let state = store.get();
        let added = state.reviews.added(repo, number);
        let listed = self.listed(repo, number);
        match added {
            Some(added) if listed.is_none() || !state.reviews.watch(repo).watch => {
                let mut pr = added.pr.clone();
                let key = format!("{repo}#{number}");
                pr.body = self
                    .with_state(|s| s.added.get(&key).map(|c| c.body.clone()))
                    .flatten()
                    .unwrap_or_default();
                Some(pr)
            }
            _ => listed,
        }
    }

    /// The pull request in the last list of its repo's open ones.
    fn listed(&self, repo: &str, number: u64) -> Option<PullRequest> {
        self.with_state(|s| {
            s.repos
                .get(repo)?
                .prs
                .iter()
                .find(|p| p.number == number)
                .cloned()
        })
        .flatten()
    }

    /// Whether the pull request's repo is watched and lists it.
    fn is_watched_listing(&self, state: &StateFile, repo: &str, number: u64) -> bool {
        state.reviews.watch(repo).watch && self.listed(repo, number).is_some()
    }

    /// Adds the pull request at `url` to Reviews, or finds it in its watched
    /// repo's list, and takes back its dismissal (ADR 0098). `ws` reads the
    /// URL first: no request goes to a host it refuses.
    pub async fn add_url(
        &self,
        runner: &Runner,
        store: &Store,
        http: Arc<dyn Http>,
        url: &str,
        environment: Option<&str>,
    ) -> Result<AddedUrl, AppError> {
        let environment = remote_env(environment);
        if let Some(name) = environment {
            check_env_name(name)?;
        }
        let found = added::resolve(runner, url).await?;
        let token = forge_token(&TokenStore::beside(store.path()), found.forge, &found.host);
        let (pr, state) =
            added::read(runner, http, found.forge, &found.repo, found.number, token).await?;
        let mut pr = added::clamp(pr);
        pr.url.clone_from(&found.url);
        let body = std::mem::take(&mut pr.body);
        let (repo, number) = (found.repo.clone(), found.number);
        let listed = self.is_watched_listing(&store.get(), &repo, number);
        let entry = (!listed).then(|| AddedPr {
            repo: found.repo,
            number,
            forge: found.forge,
            url: found.url,
            environment: environment.map(str::to_string),
            added_at_ms: now_ms(),
            state,
            pr,
        });
        store.update(|d| {
            if let Some(entry) = entry {
                d.reviews.put_added(entry)?;
            }
            d.reviews.restore(&repo, number);
            Ok::<(), AppError>(())
        })??;
        let key = format!("{repo}#{number}");
        if !listed {
            let read = AddedCheck { body, error: None };
            self.with_state(|s| s.added.insert(key.clone(), read));
        }
        self.check_now();
        Ok(AddedUrl {
            key,
            state,
            view: self.view(store),
        })
    }

    /// Runs checks until the app exits.
    pub async fn run(self: Arc<Self>, deps: Deps) {
        let mut last: Option<Instant> = None;
        loop {
            let (interval, backoff) = (
                deps.store.get().settings.reviews.check_interval_minutes,
                self.with_state(|s| s.backoff).unwrap_or(0),
            );
            let due = last.is_none_or(|t| t.elapsed() >= next_delay(interval, backoff));
            if self.forced.swap(false, Ordering::SeqCst) || due {
                last = Some(Instant::now());
                self.check(&deps).await;
                continue;
            }
            tokio::select! {
                () = tokio::time::sleep(WAKE) => {}
                () = self.wake.notified() => {}
            }
        }
    }

    /// Re-reads the cached repos, for the Watched repos dialog.
    pub async fn load_cached(&self, runner: &Runner) -> Result<(), AppError> {
        let list: CacheList = runner
            .ws_json(&["cache".to_string(), "list".to_string()])
            .await?;
        self.with_state(|s| s.cached = list.repos.into_iter().map(|r| r.id).collect());
        Ok(())
    }

    /// One check: cached repos, `gh` sign-in, each watched repo's pull
    /// requests, the review workspaces, then auto-review.
    pub async fn check(&self, deps: &Deps) {
        let Ok(_guard) = self.running.try_lock() else {
            return;
        };
        self.with_state(|s| s.checking = true);
        let result = self.check_steps(deps).await;
        self.with_state(|s| {
            s.checking = false;
            s.checked_at_ms = Some(now_ms());
            s.error = match result {
                Ok(top_error) => top_error,
                Err(err) => Some(err),
            };
        });
    }

    async fn check_steps(&self, deps: &Deps) -> Result<Option<AppError>, AppError> {
        let mut warnings = Vec::new();
        self.load_cached(&deps.runner).await?;
        let hosts_read = self.read_hosts(deps, &mut warnings).await;
        let (gh_hosts, gh_error) = match github::signed_in_hosts(&deps.runner).await {
            Ok(hosts) => (hosts, None),
            Err(err) => (BTreeMap::new(), Some(err)),
        };
        let unreachable = self.probe_hosts(deps, &gh_hosts).await;
        let decisions = self
            .decide_hosts(deps, &gh_hosts, gh_error.as_ref(), &unreachable)
            .await;
        let state = deps.store.get();
        let watched = self
            .with_state(|s| {
                s.hosts = decisions.logins.clone();
                s.forges = decisions.forges.clone();
                view::watched_repos(s, &state)
            })
            .unwrap_or_default();
        let results = list_all(deps, list_jobs(&watched, &decisions)).await;
        let mut rate_limited = false;
        for (repo, result) in &results {
            match result {
                Ok(prs) => {
                    let open: Vec<(u64, &str)> = prs
                        .iter()
                        .map(|p| (p.number, p.head_ref_oid.as_str()))
                        .collect();
                    deps.store.update(|d| d.reviews.prune(repo, &open)).ok();
                }
                Err(err) => {
                    rate_limited |=
                        err.code == "gh_rate_limited" || err.code == "forge_rate_limited";
                    warnings.push(format!(
                        "{}: {}",
                        super::names::repo_name(repo),
                        err.message
                    ));
                }
            }
        }
        let checked_at = now_ms();
        self.with_state(|s| {
            s.repos.retain(|id, _| watched.contains(id));
            for (repo, result) in results {
                let entry = s.repos.entry(repo).or_default();
                match result {
                    Ok(prs) => {
                        *entry = RepoCheck {
                            prs,
                            checked_at_ms: Some(checked_at),
                            error: None,
                        };
                    }
                    Err(err) => entry.error = Some(err.message),
                }
            }
        });
        rate_limited |= self.read_added(deps, hosts_read).await;
        self.with_state(|s| s.backoff = if rate_limited { s.backoff + 1 } else { 0 });
        let listing =
            commands::list(&deps.runner, deps.jobs_dir.as_deref(), &deps.pr_links).await?;
        self.set_entries(listing.entries.clone());
        match runs::removed(&deps.runner, None).await {
            Ok(removed) => self.set_removed(removed),
            Err(err) => warnings.push(format!("ws review list: {}", err.message)),
        }
        let skipped = self
            .read_remote_runs(deps, &listing.entries, &mut warnings)
            .await;
        let entries = self.review_entries();
        self.compare_out_of_date(&deps.runner, &entries, &state)
            .await;
        warnings.extend(self.auto_review(deps, &entries, &skipped).await);
        self.with_state(|s| s.warnings = warnings);
        let all_github = !watched.is_empty()
            && watched
                .iter()
                .all(|repo| self.forge_of(&deps.store, repo) == Some(ForgeKind::Github));
        Ok(gh_error.filter(|_| all_github))
    }

    /// Moves the legacy forge settings into config.toml, then reads the
    /// configured hosts (ADR 0061). A failure is a warning; returns whether
    /// the hosts were read.
    async fn read_hosts(&self, deps: &Deps, warnings: &mut Vec<String>) -> bool {
        if let Err(err) = hosts::migrate(&deps.runner, &deps.store).await {
            warnings.push(format!(
                "moving forge settings to config.toml: {}",
                err.message
            ));
        }
        let (configured, read) = match hosts::read(&deps.runner).await {
            Ok(list) => (list.hosts, true),
            Err(err) => {
                warnings.push(format!("ws config get hosts: {}", err.message));
                (Vec::new(), false)
            }
        };
        self.with_state(|s| s.configured = configured);
        read
    }

    /// Reads again each added pull request that can still change and that no
    /// watched repo lists, on hosts still configured (ADR 0098). Returns
    /// whether a rate limit was hit.
    async fn read_added(&self, deps: &Deps, hosts_read: bool) -> bool {
        let state = deps.store.get();
        let tokens = TokenStore::beside(deps.store.path());
        let permits = Arc::new(Semaphore::new(CONCURRENCY));
        let mut tasks = JoinSet::new();
        for pr in &state.reviews.added {
            let done = pr.state == PrState::Merged
                || state
                    .reviews
                    .is_dismissed(&pr.repo, pr.number, &pr.pr.head_ref_oid);
            if done || self.is_watched_listing(&state, &pr.repo, pr.number) {
                continue;
            }
            let blocked = if hosts_read {
                self.with_state(|s| host_block(&s.configured, &s.forges, &pr.repo))
                    .flatten()
            } else {
                Some("the configured hosts couldn't be read".to_string())
            };
            if let Some(why) = blocked {
                self.set_added_error(&pr.repo, pr.number, why);
                continue;
            }
            let host = forge::host_of(&pr.repo).unwrap_or_default();
            let token = forge_token(&tokens, pr.forge, host);
            let (runner, http, permits) = (deps.runner.clone(), deps.http.clone(), permits.clone());
            let (kind, repo, number) = (pr.forge, pr.repo.clone(), pr.number);
            tasks.spawn(async move {
                let _permit = permits.acquire_owned().await;
                let result = added::read(&runner, http, kind, &repo, number, token).await;
                (repo, number, result)
            });
        }
        let mut rate_limited = false;
        while let Some(done) = tasks.join_next().await {
            match done {
                Ok((repo, number, Ok((pr, state)))) => {
                    self.keep_added(&deps.store, &repo, number, pr, state);
                }
                Ok((repo, number, Err(err))) => {
                    rate_limited |=
                        err.code == "gh_rate_limited" || err.code == "forge_rate_limited";
                    self.set_added_error(&repo, number, err.message);
                }
                Err(_) => {}
            }
        }
        let kept: BTreeSet<String> = deps
            .store
            .get()
            .reviews
            .added
            .iter()
            .map(|a| format!("{}#{}", a.repo, a.number))
            .collect();
        self.with_state(|s| s.added.retain(|key, _| kept.contains(key)));
        rate_limited
    }

    /// Saves what a read of an added pull request found, if it's still added.
    fn keep_added(&self, store: &Store, repo: &str, number: u64, pr: PullRequest, state: PrState) {
        let mut pr = added::clamp(pr);
        let body = std::mem::take(&mut pr.body);
        let saved = store.update(|d| {
            let found = d
                .reviews
                .added
                .iter_mut()
                .find(|a| a.repo == repo && a.number == number);
            if let Some(found) = found {
                pr.url.clone_from(&found.url);
                found.pr = pr;
                found.state = state;
            }
        });
        match saved {
            Ok(()) => {
                let read = AddedCheck { body, error: None };
                self.with_state(|s| s.added.insert(format!("{repo}#{number}"), read));
            }
            Err(err) => self.set_added_error(repo, number, err.message),
        }
    }

    /// Records why an added pull request wasn't read, keeping its last body.
    fn set_added_error(&self, repo: &str, number: u64, why: String) {
        self.with_state(|s| {
            s.added.entry(format!("{repo}#{number}")).or_default().error = Some(why);
        });
    }

    /// config.toml's effective hosts, as the last check read them.
    pub fn configured(&self) -> Vec<ConfiguredHost> {
        self.with_state(|s| s.configured.clone())
            .unwrap_or_default()
    }

    /// Records the hosts just saved in Settings › Forges.
    pub fn set_configured(&self, hosts: Vec<ConfiguredHost>) {
        self.with_state(|s| s.configured = hosts);
    }

    /// Asks each host that needs it whether it runs Forgejo, once per run
    /// (ADR 0060, rule 3). Returns the hosts that gave no answer.
    async fn probe_hosts(
        &self,
        deps: &Deps,
        gh_hosts: &BTreeMap<String, String>,
    ) -> BTreeSet<String> {
        let configured = self.configured();
        let gh_host_set = host_set(gh_hosts);
        let mut unreachable = BTreeSet::new();
        for host in self.known_hosts(&configured) {
            let choice = hosts::choice(&configured, &host);
            if self.is_probed(&host) || !forge::needs_probe(&host, choice, &gh_host_set) {
                continue;
            }
            match forgejo::probe(&*deps.http, &host).await {
                Probe::Forgejo => self.record_probe(&host, true),
                Probe::NotForgejo => self.record_probe(&host, false),
                Probe::Unreachable => {
                    unreachable.insert(host);
                }
            }
        }
        unreachable
    }

    fn is_probed(&self, host: &str) -> bool {
        self.with_state(|s| s.probed.contains_key(host))
            .unwrap_or(true)
    }

    fn record_probe(&self, host: &str, forgejo: bool) {
        self.with_state(|s| s.probed.insert(host.to_string(), forgejo));
    }

    /// The configured hosts in list order, then the cached hosts that
    /// aren't configured, sorted.
    fn known_hosts(&self, configured: &[ConfiguredHost]) -> Vec<String> {
        let cached: BTreeSet<String> = self
            .with_state(|s| {
                s.cached
                    .iter()
                    .filter_map(|id| forge::host_of(id))
                    .map(str::to_string)
                    .collect()
            })
            .unwrap_or_default();
        let mut known: Vec<String> = configured.iter().map(|h| h.name.clone()).collect();
        known.extend(
            cached
                .into_iter()
                .filter(|host| !configured.iter().any(|h| h.name == *host)),
        );
        known
    }

    /// Decides each cached host's forge, login, token and error (ADR 0060).
    async fn decide_hosts(
        &self,
        deps: &Deps,
        gh_hosts: &BTreeMap<String, String>,
        gh_error: Option<&AppError>,
        unreachable: &BTreeSet<String>,
    ) -> Decisions {
        let state = deps.store.get();
        let configured = self.configured();
        let (probes, cached) = self
            .with_state(|s| (s.probed.clone(), s.cached.clone()))
            .unwrap_or_default();
        let gh_host_set = host_set(gh_hosts);
        let watched_hosts: BTreeSet<&str> = cached
            .iter()
            .filter(|id| state.reviews.watch(id).watch)
            .filter_map(|id| forge::host_of(id))
            .collect();
        let tokens = TokenStore::beside(deps.store.path());
        let mut decisions = Decisions {
            logins: gh_hosts.clone(),
            ..Decisions::default()
        };
        for host in self.known_hosts(&configured) {
            let choice = hosts::choice(&configured, &host);
            let probed = probes.get(&host).copied();
            let kind = forge::resolve_kind(&host, choice, &gh_host_set, probed);
            let mut known = HostState {
                kind,
                detected: kind == Some(ForgeKind::Forgejo) && choice == ForgeChoice::Auto,
                ..HostState::default()
            };
            let account = match kind {
                Some(ForgeKind::Github) => {
                    github_login(&host, gh_hosts, gh_error, &mut known).map(|login| (login, None))
                }
                Some(ForgeKind::Forgejo) => {
                    forgejo_login(&*deps.http, &host, tokens.token(&host), &mut known)
                        .await
                        .map(|(login, token)| (login, Some(token)))
                }
                None => {
                    if watched_hosts.contains(host.as_str()) {
                        known.error = unresolved_error(&host, unreachable.contains(&host), probed);
                    }
                    None
                }
            };
            match account {
                Some((login, token)) => {
                    decisions.logins.insert(host.clone(), login);
                    if let Some(token) = token {
                        decisions.tokens.insert(host.clone(), token);
                    }
                }
                None => {
                    decisions.logins.remove(&host);
                }
            }
            decisions.forges.insert(host, known);
        }
        decisions
    }

    /// Counts the commits pushed since each out-of-date review, once per
    /// pair of commits.
    async fn compare_out_of_date(
        &self,
        runner: &Runner,
        entries: &[Entry],
        state: &super::store::StateFile,
    ) {
        let wanted: Vec<CompareKey> = self
            .with_state(|s| {
                let added = state.reviews.added.iter().filter(|a| {
                    a.forge == ForgeKind::Github
                        && host_block(&s.configured, &s.forges, &a.repo).is_none()
                });
                s.repos
                    .iter()
                    .filter(|(repo, _)| {
                        view::repo_forge(&s.forges, repo) == Some(ForgeKind::Github)
                    })
                    .flat_map(|(repo, r)| r.prs.iter().map(move |p| (repo, p)))
                    .chain(added.map(|a| (&a.repo, &a.pr)))
                    .filter_map(|(repo, pr)| {
                        let environment = view::pr_environment(state, repo, pr.number);
                        let sha = view::out_of_date_sha(entries, repo, pr, &environment)?;
                        let key = (repo.clone(), sha, pr.head_ref_oid.clone());
                        (!s.compares.contains_key(&key)).then_some(key)
                    })
                    .collect()
            })
            .unwrap_or_default();
        for key in wanted {
            if let Ok(commits) = github::new_commits(runner, &key.0, &key.1, &key.2).await {
                self.with_state(|s| s.compares.insert(key, commits));
            }
        }
    }

    /// Reads the runs of each environment a watched repo names, and returns
    /// those auto-review must skip: offline, or without Claude Code. An
    /// environment that can't be read keeps its last runs, marked stale.
    /// `ws env list` runs only when some repo names an environment.
    async fn read_remote_runs(
        &self,
        deps: &Deps,
        listing: &[Entry],
        warnings: &mut Vec<String>,
    ) -> BTreeSet<String> {
        let envs = view::watched_environments(&deps.store.get());
        if let Ok(mut remote) = self.remote.lock() {
            remote.retain(|env, _| envs.contains(env));
        }
        let mut skipped = BTreeSet::new();
        if envs.is_empty() {
            return skipped;
        }
        let known = match deps
            .runner
            .ws_json_as_given::<EnvironmentListing>(&env_list_args())
            .await
        {
            Ok(known) => known.environments,
            Err(err) => {
                warnings.push(format!("ws env list: {}", err.message));
                Vec::new()
            }
        };
        for env in &envs {
            let info = known.iter().find(|k| &k.name == env);
            let online = listing
                .iter()
                .find(|e| &e.environment == env)
                .map(|e| e.environment_online)
                .or_else(|| info.map(|k| k.status == "online"))
                .unwrap_or(true);
            if info.is_some_and(|k| k.hello.as_ref().is_some_and(|h| h.claude == "missing"))
                || !online
            {
                skipped.insert(env.clone());
            }
            if !online {
                self.mark_stale(env, false);
                continue;
            }
            match runs::removed(&deps.runner, Some(env)).await {
                Ok(found) => {
                    if let Ok(mut remote) = self.remote.lock() {
                        remote.insert(env.clone(), found);
                    }
                }
                Err(err) => {
                    warnings.push(format!("ws review list --env {env}: {}", err.message));
                    self.mark_stale(env, true);
                }
            }
        }
        skipped
    }

    /// Keeps an environment's previous runs, marked stale, and whether it
    /// is connected.
    fn mark_stale(&self, env: &str, online: bool) {
        let Ok(mut remote) = self.remote.lock() else {
            return;
        };
        for run in remote.entry(env.to_string()).or_default() {
            run.snapshot_stale = true;
            run.environment_online = online;
        }
    }

    /// Starts the reviews auto-review selects, and records each. Returns a
    /// warning for each that failed to start. A repo on an environment in
    /// `skipped` is left for the next check.
    async fn auto_review(
        &self,
        deps: &Deps,
        entries: &[Entry],
        skipped: &BTreeSet<String>,
    ) -> Vec<String> {
        let state = deps.store.get();
        let (prs, logins) = self
            .with_state(|s| {
                let watched = view::watched_repos(s, &state);
                let prs: Vec<(String, PullRequest)> = watched
                    .iter()
                    .filter(|repo| !skipped.contains(&view::repo_environment(&state, repo)))
                    .filter_map(|repo| Some((repo, s.repos.get(repo)?)))
                    .flat_map(|(repo, r)| r.prs.iter().map(move |p| (repo.clone(), p.clone())))
                    .collect();
                (prs, s.hosts.clone())
            })
            .unwrap_or_default();
        let pairs: Vec<(&str, &PullRequest)> = prs.iter().map(|(r, p)| (r.as_str(), p)).collect();
        let mut selected = auto::select(&pairs, entries, &state, &logins);
        let settings = &state.settings.reviews;
        let mut warnings = Vec::new();
        selected.retain(|(repo, pr)| {
            let environment = view::repo_environment(&state, repo);
            let mode = settings.permission_mode.trim();
            let refused = (!mode.is_empty())
                .then(|| plan::permission_mode_for(remote_env(Some(&environment)), mode).err())
                .flatten();
            if let Some(err) = &refused {
                warnings.push(format!(
                    "auto-review of {}#{}: {}",
                    super::names::repo_name(repo),
                    pr.number,
                    err.message
                ));
            }
            refused.is_none()
        });
        if selected.is_empty() {
            return warnings;
        }
        let mut choices: BTreeMap<String, Vec<profiles::ProfileChoice>> = BTreeMap::new();
        for (repo, _) in &selected {
            let environment = view::repo_environment(&state, repo);
            if choices.contains_key(&environment) || settings.profiles.is_empty() {
                continue;
            }
            let found = profiles::list(&deps.runner, remote_env(Some(&environment)))
                .await
                .and_then(|listed| profiles::choices(&listed, &settings.profiles));
            match found {
                Ok(found) => choices.insert(environment, found),
                Err(err) => return vec![format!("auto-review: {}", err.message)],
            };
        }
        for (repo, pr) in selected {
            let environment = view::repo_environment(&state, repo);
            let chosen = choices.get(&environment).cloned().unwrap_or_default();
            let mut plan = plan::plan(repo, pr, settings, chosen);
            plan.environment = remote_env(Some(&environment)).map(str::to_string);
            plan.forge = self.forge_of(&deps.store, repo).unwrap_or_default();
            match self.start_review(&deps.runner, &plan).await {
                Ok(started) if started.already => {}
                Ok(started) => {
                    let record = AutoStarted {
                        repo: repo.to_string(),
                        number: pr.number,
                        head: pr.head_ref_oid.clone(),
                        workspace: started.id,
                    };
                    if let Err(err) = deps.store.update(|d| d.reviews.auto_started.push(record)) {
                        warnings.push(err.message);
                    }
                }
                Err(err) => warnings.push(format!(
                    "auto-review of {}#{}: {}",
                    super::names::repo_name(repo),
                    pr.number,
                    err.message
                )),
            }
        }
        warnings
    }
}

/// Why nothing may be asked of a repo's host: it isn't configured, or the
/// last check found it failing.
fn host_block(
    configured: &[ConfiguredHost],
    forges: &BTreeMap<String, HostState>,
    repo: &str,
) -> Option<String> {
    let host = forge::host_of(repo).unwrap_or_default();
    if !configured.iter().any(|h| h.name == host) {
        return Some(format!("{host} isn't configured any more"));
    }
    let known = forges.get(host)?;
    known.error.as_ref().map(|err| err.message.clone())
}

/// The token for a host's Forgejo API; `gh` keeps GitHub's own.
fn forge_token(tokens: &TokenStore, forge: ForgeKind, host: &str) -> Option<String> {
    match forge {
        ForgeKind::Github => None,
        ForgeKind::Forgejo => tokens.token(host).map(|(token, _)| token),
    }
}

/// What a check decided per cached host.
#[derive(Default)]
struct Decisions {
    /// The login on each host: `gh`'s, and Forgejo's from its token.
    logins: BTreeMap<String, String>,
    /// The token that reached each Forgejo host.
    tokens: BTreeMap<String, String>,
    forges: BTreeMap<String, HostState>,
}

/// A repo to list, with the forge it runs and the token for its host.
struct ListJob {
    repo: String,
    forge: ForgeKind,
    token: Option<String>,
}

fn host_set(gh_hosts: &BTreeMap<String, String>) -> BTreeSet<String> {
    gh_hosts.keys().cloned().collect()
}

/// The repos to list: those whose host has a forge and no error.
fn list_jobs(watched: &[String], decisions: &Decisions) -> Vec<ListJob> {
    watched
        .iter()
        .filter_map(|repo| {
            let host = forge::host_of(repo)?;
            let known = decisions.forges.get(host)?;
            if known.error.is_some() {
                return None;
            }
            Some(ListJob {
                repo: repo.clone(),
                forge: known.kind?,
                token: decisions.tokens.get(host).cloned(),
            })
        })
        .collect()
}

/// A GitHub host's login from `gh`, or its error: `gh` is missing, or it
/// isn't signed in to the host.
fn github_login(
    host: &str,
    gh_hosts: &BTreeMap<String, String>,
    gh_error: Option<&AppError>,
    known: &mut HostState,
) -> Option<String> {
    if let Some(login) = gh_hosts.get(host) {
        return Some(login.clone());
    }
    known.error = Some(match gh_error {
        Some(err) if err.code == "gh_missing" => err.clone(),
        _ => AppError::new(
            "gh_auth",
            format!(
                "gh isn't signed in to {host}. Run gh auth login --hostname {host} in a terminal, then Check now."
            ),
        ),
    });
    None
}

/// A Forgejo host's login with the token that reaches it. A token the host
/// rejects, or a call that fails, is the host's error.
async fn forgejo_login(
    http: &dyn Http,
    host: &str,
    found: Option<(String, TokenSource)>,
    known: &mut HostState,
) -> Option<(String, String)> {
    let (token, source) = found?;
    known.token = Some(source);
    match forgejo::login(http, host, &token).await {
        Ok(login) => Some((login, token)),
        Err(err) => {
            known.error = Some(err);
            None
        }
    }
}

/// Why a watched host has no forge: the probe gave no answer, or it said
/// the host isn't Forgejo.
fn unresolved_error(host: &str, unreachable: bool, probed: Option<bool>) -> Option<AppError> {
    if unreachable {
        return Some(AppError::new(
            "forge_failed",
            format!("{host}: no answer from https://{host}/api/v1/version"),
        ));
    }
    (probed == Some(false)).then(|| {
        AppError::new(
            "forge_unknown",
            format!(
                "{host} isn't a GitHub or Forgejo host. Choose its forge in Settings › Forges."
            ),
        )
    })
}

/// Lists each repo's open pull requests with its forge, a few at a time.
async fn list_all(
    deps: &Deps,
    jobs: Vec<ListJob>,
) -> Vec<(String, Result<Vec<PullRequest>, AppError>)> {
    let permits = Arc::new(Semaphore::new(CONCURRENCY));
    let mut tasks = JoinSet::new();
    for job in jobs {
        let (runner, http, permits) = (deps.runner.clone(), deps.http.clone(), permits.clone());
        tasks.spawn(async move {
            let _permit = permits.acquire_owned().await;
            let result = match job.forge {
                ForgeKind::Github => github::list_prs(&runner, &job.repo).await,
                ForgeKind::Forgejo => {
                    forgejo::list_prs(http, &job.repo, job.token.as_deref()).await
                }
            };
            (job.repo, result)
        });
    }
    let mut results = Vec::new();
    while let Some(done) = tasks.join_next().await {
        if let Ok(result) = done {
            results.push(result);
        }
    }
    results.sort_by(|a, b| a.0.cmp(&b.0));
    results
}

/// Whether a review was started: `true` when it already was, since the same
/// pull request at the same commit always has the same name (ADR 0032),
/// which its workspace's id starts with (ADR 0036).
#[derive(Debug, Clone, PartialEq, serde::Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Started {
    pub id: String,
    pub already: bool,
}

/// A review name held in `Checker::starting` until dropped.
struct Claim<'a> {
    set: &'a Mutex<BTreeSet<String>>,
    name: String,
}

impl<'a> Claim<'a> {
    /// Holds name, or `None` when it's already held.
    fn take(set: &'a Mutex<BTreeSet<String>>, name: &str) -> Option<Self> {
        let mut held = set.lock().ok()?;
        held.insert(name.to_string()).then(|| Claim {
            set,
            name: name.to_string(),
        })
    }
}

impl Drop for Claim<'_> {
    fn drop(&mut self) {
        if let Ok(mut held) = self.set.lock() {
            held.remove(&self.name);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::model::{Kind, ReviewRecord, Status};
    use crate::reviews::http::FakeHttp;
    use crate::reviews::merge::MergeStatus;
    use crate::reviews::store::{ProfileSetting, RepoWatch, Runs};
    use crate::reviews::tokens::TOKENS_FILE;
    use std::os::unix::fs::PermissionsExt;

    fn review_workspace(id: &str, environment: &str) -> Entry {
        let record = ReviewRecord {
            repo: "github.com/o/r".into(),
            git_ref: "abc".into(),
            requester: String::new(),
            profiles: vec![],
            pr: None,
        };
        Entry {
            review: Some(record),
            environment: environment.to_string(),
            ..crate::tray::attention::testing::entry(id, Status::Working)
        }
    }

    #[test]
    fn set_entries_drops_remote_entries_and_keeps_a_removed_local_review() {
        let checker = Checker::default();
        checker.set_entries(vec![review_workspace("a", "local")]);
        checker.set_entries(vec![review_workspace("a", "linux-server")]);
        let listed = checker.review_entries();
        assert_eq!(listed.len(), 1);
        assert_eq!(listed[0].kind, Kind::Removed);
        assert_eq!(listed[0].environment, "local");
        assert!(checker.entries().is_empty());
    }

    #[test]
    fn next_delay_is_interval_without_backoff() {
        assert_eq!(next_delay(5, 0), Duration::from_secs(300));
    }

    #[test]
    fn next_delay_doubles_per_rate_limited_check() {
        assert_eq!(next_delay(5, 2), Duration::from_secs(1200));
    }

    #[test]
    fn next_delay_backoff_stops_at_an_hour() {
        assert_eq!(next_delay(5, 10), Duration::from_secs(3600));
    }

    #[test]
    fn next_delay_keeps_intervals_over_an_hour() {
        assert_eq!(next_delay(120, 3), Duration::from_secs(7200));
    }

    const PRS: &str = r#"[{"number":42,"title":"Add rate limiting","author":{"login":"alice"},"url":"u","body":"b","isDraft":false,"headRefOid":"3f2a9c1e0b6d4a2f9e8c7b6a5d4c3b2a1f0e9d8c","headRefName":"feat","baseRefName":"main","additions":1,"deletions":1,"changedFiles":1,"reviewRequests":[],"createdAt":"2026-10-24T09:00:00Z","updatedAt":"2026-10-24T09:00:00Z"}]"#;

    const PROFILES: &str = r#"{"profiles":[{"name":"security","description":"s","when":"always","match":[],"model":"","builtin":true},{"name":"go","description":"g","when":"auto","match":["*.go"],"model":"","builtin":true}],"warnings":[]}"#;

    /// A PATH directory with fake `ws`, `claude`, and `gh` scripts. `ws`
    /// logs its arguments to `ws.log`; `ws_review` is `ws review start`.
    /// What the fake `ws review list` lists: one removed review of
    /// buff-bear#38.
    /// `ws config get -- hosts` for a config.toml with no [[hosts]].
    const CONFIG_DEFAULT: &str = r#"{"path":"/c/config.toml","setting":{"key":"hosts","type":"hosts","value":[{"name":"github.com","kind":"auto"}],"default":[{"name":"github.com","kind":"auto"}],"set":false}}"#;

    /// `ws config get -- hosts` with git.example.com as a Forgejo host.
    const CONFIG_FORGEJO: &str = r#"{"path":"/c/config.toml","setting":{"key":"hosts","type":"hosts","value":[{"name":"git.example.com","kind":"forgejo"}],"default":[{"name":"github.com","kind":"auto"}],"set":true}}"#;

    /// `ws config get -- hosts` listing github.com before git.example.com.
    const CONFIG_TWO_HOSTS: &str = r#"{"path":"/c/config.toml","setting":{"key":"hosts","type":"hosts","value":[{"name":"github.com","kind":"github"},{"name":"git.example.com","kind":"forgejo"}],"default":[{"name":"github.com","kind":"auto"}],"set":true}}"#;

    /// `ws config set` or `unset`'s answer.
    const CONFIG_CHANGE: &str = r#"{"path":"/c/config.toml","setting":{"key":"hosts","type":"hosts","value":[],"default":[{"name":"github.com","kind":"auto"}],"set":true},"changed":true,"warnings":[]}"#;

    fn config_answer(json: &str) -> String {
        format!("echo '{json}'")
    }

    const REMOVED: &str = r#"{"reviews":[{"id":"review-buff-bear-38-a41c9f2-d8efb24f","review":{"repo":"github.com/bobcob7/buff-bear","ref":"a41c9f2d0b6d4a2f9e8c7b6a5d4c3b2a1f0e9d8c","requester":"","started_at":"2026-10-28T09:00:00Z","profiles":[],"pr":{"number":38,"url":"u"}},"agent":null}],"warnings":[]}"#;

    fn fake_programs(gh: &str, ws_review: &str) -> tempfile::TempDir {
        fake_programs_cached(gh, ws_review, WATCHED_CACHE)
    }

    /// The cache of the two GitHub repos most tests watch.
    const WATCHED_CACHE: &str =
        r#"{"repos":[{"id":"github.com/bobcob7/buff-bear"},{"id":"github.com/bobcob7/api"}]}"#;

    /// `fake_programs`, with `cache` as `ws cache list`'s answer.
    fn fake_programs_cached(gh: &str, ws_review: &str, cache: &str) -> tempfile::TempDir {
        fake_programs_configured(gh, ws_review, cache, &config_answer(CONFIG_DEFAULT))
    }

    /// `fake_programs_cached`, with `config_get` as the shell body that
    /// answers `ws config get`; other config calls succeed with a change.
    fn fake_programs_configured(
        gh: &str,
        ws_review: &str,
        cache: &str,
        config_get: &str,
    ) -> tempfile::TempDir {
        let dir = tempfile::tempdir().unwrap();
        let log = dir.path().join("ws.log");
        let ws = format!(
            r#"echo "$@" >> '{}'
case "$1" in
  cache) echo '{cache}' ;;
  list) echo '{{"workspaces":[],"warnings":[]}}' ;;
  config) case "$3" in get) {config_get} ;; *) echo '{CONFIG_CHANGE}' ;; esac ;;
  review) case "$2 $3" in profiles*) echo '{PROFILES}' ;; "--json list") echo '{REMOVED}' ;; *) {ws_review} ;; esac ;;
esac"#,
            log.display()
        );
        let scripts = [("ws", ws.as_str()), ("claude", "echo '[]'"), ("gh", gh)];
        for (name, body) in scripts {
            let path = dir.path().join(name);
            std::fs::write(&path, format!("#!/bin/sh\n{body}\n")).unwrap();
            std::fs::set_permissions(&path, std::fs::Permissions::from_mode(0o755)).unwrap();
        }
        dir
    }

    fn gh_script(pr_list: &str) -> String {
        format!(
            r#"case "$1" in
  auth) echo '{{"hosts":{{"github.com":[{{"state":"success","active":true,"login":"bobcob7"}}]}}}}' ;;
  pr) case "$*" in *buff-bear*) {pr_list} ;; *) echo 'GraphQL: API rate limit exceeded for user ID 1.' >&2; exit 1 ;; esac ;;
esac"#
        )
    }

    fn deps(dir: &tempfile::TempDir, auto_review: bool) -> Deps {
        deps_with(dir, auto_review, Arc::new(FakeHttp::new()), None)
    }

    /// Deps whose Forgejo calls go to `http`, and whose desktop.json is
    /// `desktop_json`, so its forge-tokens.json sits beside it.
    fn deps_with(
        dir: &tempfile::TempDir,
        auto_review: bool,
        http: Arc<FakeHttp>,
        desktop_json: Option<PathBuf>,
    ) -> Deps {
        let store = Store::open(desktop_json);
        store
            .update(|d| {
                for repo in [
                    "github.com/bobcob7/buff-bear",
                    "github.com/bobcob7/api",
                    SVC,
                ] {
                    d.reviews.set_watch(
                        repo,
                        RepoWatch {
                            watch: true,
                            auto_review,
                            ..RepoWatch::default()
                        },
                    );
                }
            })
            .unwrap();
        Deps {
            runner: Runner::new(dir.path().display().to_string()),
            store: Arc::new(store),
            jobs_dir: None,
            pr_links: Arc::new(crate::pr_links::PrLinks::default()),
            http,
        }
    }

    fn ws_log(dir: &tempfile::TempDir) -> String {
        std::fs::read_to_string(dir.path().join("ws.log")).unwrap_or_default()
    }

    #[tokio::test]
    async fn check_reads_removed_reviews() {
        let dir = fake_programs(&gh_script(&format!("echo '{PRS}'")), "exit 1");
        let deps = deps(&dir, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        let removed: Vec<Entry> = checker
            .review_entries()
            .into_iter()
            .filter(|e| e.kind == crate::model::Kind::Removed)
            .collect();
        assert_eq!(removed.len(), 1);
        assert_eq!(
            removed[0].workspace_id.as_deref(),
            Some("review-buff-bear-38-a41c9f2-d8efb24f")
        );
        assert!(checker.entries().is_empty(), "never in the agent listing");
    }

    #[test]
    fn a_review_that_leaves_the_listing_is_kept_as_removed() {
        let checker = Checker::default();
        let review = crate::reviews::view::tests::recorded(
            41,
            crate::reviews::view::tests::HEAD,
            crate::model::Status::Idle,
            "2026-10-24T10:00:00Z",
        );
        checker.set_entries(vec![review.clone()]);
        checker.set_entries(vec![]);
        let entries = checker.review_entries();
        assert_eq!(entries.len(), 1);
        assert_eq!(entries[0].kind, crate::model::Kind::Removed);
        assert_eq!(entries[0].workspace_id, review.workspace_id);
        checker.set_entries(vec![review]);
        assert_eq!(checker.review_entries().len(), 1, "a listed workspace wins");
    }

    #[tokio::test]
    async fn check_lists_watched_pull_requests_and_warns_per_repo() {
        let dir = fake_programs(&gh_script(&format!("echo '{PRS}'")), "exit 1");
        let deps = deps(&dir, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        assert_eq!(view.error, None);
        assert_eq!(view.prs.len(), 1);
        assert_eq!(
            view.warnings,
            ["api: GraphQL: API rate limit exceeded for user ID 1."]
        );
        assert_eq!(checker.with_state(|s| s.backoff), Some(1));
    }

    #[tokio::test]
    async fn failed_repo_keeps_last_result() {
        let dir = fake_programs(&gh_script(&format!("echo '{PRS}'")), "exit 1");
        let deps = deps(&dir, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        std::fs::write(
            dir.path().join("gh"),
            format!("#!/bin/sh\n{}\n", gh_script("echo 'HTTP 502' >&2; exit 1")),
        )
        .unwrap();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        assert_eq!(view.prs.len(), 1);
        let repo = view
            .repos
            .iter()
            .find(|r| r.id.ends_with("buff-bear"))
            .unwrap();
        assert_eq!(repo.error.as_deref(), Some("HTTP 502"));
    }

    #[tokio::test]
    async fn check_reports_gh_missing() {
        let dir = fake_programs("exit 0", "exit 1");
        std::fs::remove_file(dir.path().join("gh")).unwrap();
        let deps = deps(&dir, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        assert_eq!(checker.view(&deps.store).error.unwrap().code, "gh_missing");
    }

    #[tokio::test]
    async fn check_reports_gh_signed_out() {
        let dir = fake_programs(r#"echo '{"hosts":{}}'; exit 1"#, "exit 1");
        let deps = deps(&dir, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        assert_eq!(checker.view(&deps.store).error.unwrap().code, "gh_auth");
    }

    #[tokio::test]
    async fn auto_review_starts_review_and_records_it() {
        let dir = fake_programs(
            &gh_script(&format!("echo '{PRS}'")),
            r#"echo '{"id":"review-buff-bear-42-3f2a9c1-d8efb24f","session":"s","path":"/w"}'"#,
        );
        let deps = deps(&dir, true);
        Checker::default().check(&deps).await;
        assert!(ws_log(&dir).contains("review start --json --pr 42 github.com/bobcob7/buff-bear\n"));
        assert!(!ws_log(&dir).contains("review profiles"));
        let state = deps.store.get();
        assert_eq!(
            state.reviews.auto_started[0].workspace,
            "review-buff-bear-42-3f2a9c1-d8efb24f"
        );
    }

    #[tokio::test]
    async fn auto_review_passes_changed_profiles() {
        let dir = fake_programs(
            &gh_script(&format!("echo '{PRS}'")),
            r#"echo '{"id":"review-buff-bear-42-3f2a9c1-d8efb24f","session":"s","path":"/w"}'"#,
        );
        let deps = deps(&dir, true);
        deps.store
            .update(|d| {
                d.settings.reviews.profiles.insert(
                    "security".to_string(),
                    ProfileSetting {
                        runs: Runs::Always,
                        model: "opus".to_string(),
                    },
                );
                d.settings.reviews.model = "sonnet".to_string();
            })
            .unwrap();
        Checker::default().check(&deps).await;
        assert!(ws_log(&dir).contains(
            "review start --json --pr 42 github.com/bobcob7/buff-bear --profile security:opus --auto go -- --model=sonnet\n"
        ));
    }

    fn review_plan() -> ReviewPlan {
        plan::plan(
            "github.com/bobcob7/buff-bear",
            &crate::reviews::view::tests::pr(42),
            &crate::reviews::store::ReviewSettings::default(),
            Vec::new(),
        )
    }

    #[tokio::test]
    async fn start_review_finds_review_recorded_at_head() {
        let dir = fake_programs("exit 1", "exit 1");
        let runner = Runner::new(dir.path().display().to_string());
        let checker = Checker::default();
        checker.set_entries(vec![crate::reviews::view::tests::recorded(
            42,
            crate::reviews::view::tests::HEAD,
            crate::model::Status::Working,
            "2026-10-24T10:00:00Z",
        )]);
        let started = checker.start_review(&runner, &review_plan()).await.unwrap();
        assert_eq!(started.id, "careful-look-d8efb24f");
        assert!(started.already);
        assert!(!ws_log(&dir).contains("review start"));
    }

    #[tokio::test]
    async fn start_review_finds_listed_review() {
        let dir = fake_programs("exit 1", "exit 1");
        let runner = Runner::new(dir.path().display().to_string());
        let checker = Checker::default();
        let listed = crate::reviews::view::tests::review(
            42,
            crate::reviews::view::tests::HEAD,
            crate::model::Status::Done,
            "2026-10-24T10:00:00Z",
        );
        checker.set_entries(vec![Entry {
            workspace_id: Some("review-buff-bear-42-3f2a9c1-d8efb24f".to_string()),
            ..listed
        }]);
        let started = checker.start_review(&runner, &review_plan()).await.unwrap();
        assert_eq!(
            started,
            Started {
                id: "review-buff-bear-42-3f2a9c1-d8efb24f".to_string(),
                already: true
            }
        );
        assert!(!ws_log(&dir).contains("review start"));
    }

    #[tokio::test]
    async fn start_review_twice_at_once_starts_it_once() {
        let dir = fake_programs(
            "exit 1",
            r#"sleep 1; echo '{"id":"review-buff-bear-42-3f2a9c1-d8efb24f","session":"s","path":"/w"}'"#,
        );
        let runner = Runner::new(dir.path().display().to_string());
        let checker = Checker::default();
        let plan = review_plan();
        let (a, b) = tokio::join!(
            checker.start_review(&runner, &plan),
            checker.start_review(&runner, &plan)
        );
        let mut already = [a.unwrap().already, b.unwrap().already];
        already.sort_unstable();
        assert_eq!(already, [false, true]);
        assert_eq!(ws_log(&dir).matches("review start").count(), 1);
    }

    #[tokio::test]
    async fn start_review_can_start_again_after_a_failure() {
        let dir = fake_programs("exit 1", "echo boom >&2; exit 1");
        let runner = Runner::new(dir.path().display().to_string());
        let checker = Checker::default();
        assert!(checker.start_review(&runner, &review_plan()).await.is_err());
        assert!(checker.start_review(&runner, &review_plan()).await.is_err());
        assert_eq!(ws_log(&dir).matches("review start").count(), 2);
    }

    #[tokio::test]
    async fn auto_review_failure_is_a_warning_and_not_recorded() {
        let dir = fake_programs(
            &gh_script(&format!("echo '{PRS}'")),
            r#"echo '{"error":{"code":"claude_untrusted","message":"not trusted"}}' >&2; exit 1"#,
        );
        let deps = deps(&dir, true);
        let checker = Checker::default();
        checker.check(&deps).await;
        assert!(deps.store.get().reviews.auto_started.is_empty());
        assert!(checker
            .view(&deps.store)
            .warnings
            .contains(&"auto-review of buff-bear#42: not trusted".to_string()));
    }

    /// Checks the repo in `WS_DESKTOP_WATCH` (a cached repo id) with the
    /// installed `gh` and `ws`, without auto-review: `cargo test -- --ignored`.
    #[tokio::test]
    #[ignore = "runs the installed gh and ws"]
    async fn check_live() {
        let repo = std::env::var("WS_DESKTOP_WATCH").expect("WS_DESKTOP_WATCH");
        let store = Store::open(None);
        store
            .update(|d| {
                d.reviews.set_watch(
                    &repo,
                    RepoWatch {
                        watch: true,
                        auto_review: false,
                        ..RepoWatch::default()
                    },
                )
            })
            .unwrap();
        let deps = Deps {
            runner: Runner::new(crate::env::resolve_path()),
            store: Arc::new(store),
            jobs_dir: crate::jobs::jobs_dir(),
            pr_links: Arc::new(crate::pr_links::PrLinks::default()),
            http: Arc::new(crate::reviews::http::ReqwestHttp::new()),
        };
        let checker = Checker::default();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        println!("error: {:?}; warnings: {:?}", view.error, view.warnings);
        for pr in &view.prs {
            println!(
                "{:<44} {:?} out of date: {} reviews: {}",
                pr.key,
                pr.group,
                pr.out_of_date,
                pr.reviews.len()
            );
        }
    }

    #[tokio::test]
    async fn successful_check_prunes_closed_dismissals() {
        let dir = fake_programs(&gh_script("echo '[]'"), "exit 1");
        let deps = deps(&dir, false);
        deps.store
            .update(|d| {
                d.reviews.dismiss(crate::reviews::store::PrHead {
                    repo: "github.com/bobcob7/buff-bear".to_string(),
                    number: 40,
                    head: "abc".to_string(),
                })
            })
            .unwrap();
        Checker::default().check(&deps).await;
        assert!(deps.store.get().reviews.dismissed.is_empty());
    }

    const SVC_HOST: &str = "git.example.com";
    const SVC: &str = "git.example.com/team/svc";
    const SVC_HEAD: &str = "8db6637666e157ddd3af5d5033ac7edc347f2c10";
    const FORGEJO_CACHE: &str =
        r#"{"repos":[{"id":"github.com/bobcob7/buff-bear"},{"id":"git.example.com/team/svc"}]}"#;

    const FJ_PULLS: &str = r#"[{"number":15262,"title":"refactor: move RemoveTeamMember","body":"Moves it.","html_url":"https://git.example.com/team/svc/pulls/15262","draft":false,"mergeable":true,"merge_base":"7aa74e4f83288716cbe38f58f06a12f77995d38c","user":{"login":"wetneb","id":94198},"head":{"ref":"remove_member","sha":"8db6637666e157ddd3af5d5033ac7edc347f2c10","label":"remove_member"},"base":{"ref":"forgejo","sha":"7aa74e4f83288716cbe38f58f06a12f77995d38c"},"additions":428,"deletions":461,"changed_files":16,"requested_reviewers":[{"login":"Gusted","id":26734}],"requested_reviewers_teams":[],"created_at":"2026-11-13T22:14:22+01:00","updated_at":"2026-11-13T22:14:30+01:00","state":"open"}]"#;
    const FJ_STATUS: &str = r#"{"state":"failure","sha":"8db6637666e157ddd3af5d5033ac7edc347f2c10","total_count":3,"statuses":[{"context":"testing / unit","status":"success"},{"context":"testing / lint","status":"failure"},{"context":"issue-labels / cascade","status":"skipped"}]}"#;
    const FJ_REVIEWS: &str = r#"[{"id":1,"user":{"login":"Gusted"},"state":"REQUEST_REVIEW","stale":false,"official":true,"dismissed":false,"commit_id":""},{"id":2,"user":{"login":"Cyborus"},"state":"APPROVED","stale":false,"official":true,"dismissed":false,"commit_id":"8db6637666e157ddd3af5d5033ac7edc347f2c10"}]"#;
    const FJ_PROTECTIONS: &str = r#"[{"rule_name":"forgejo","branch_name":"forgejo","required_approvals":2,"block_on_outdated_branch":true}]"#;

    /// Forgejo's answers for git.example.com/team/svc, with `pulls` as the
    /// open pull requests call's status and body.
    fn forgejo_http(pulls: (u16, &str)) -> FakeHttp {
        let api = "https://git.example.com/api/v1";
        FakeHttp::new()
            .route(&format!("{api}/version"), 200, r#"{"version":"17.0.0"}"#)
            .route(
                &format!("{api}/repos/team/svc/pulls?state=open&sort=recentupdate&limit=50&page=1"),
                pulls.0,
                pulls.1,
            )
            .route(
                &format!("{api}/repos/team/svc/branch_protections"),
                200,
                FJ_PROTECTIONS,
            )
            .route(
                &format!("{api}/repos/team/svc/commits/{SVC_HEAD}/status"),
                200,
                FJ_STATUS,
            )
            .route(
                &format!("{api}/repos/team/svc/pulls/15262/reviews"),
                200,
                FJ_REVIEWS,
            )
    }

    fn version_calls(http: &FakeHttp) -> usize {
        http.calls()
            .iter()
            .filter(|(url, _)| url.ends_with("/version"))
            .count()
    }

    /// Writes forge-tokens.json beside the desktop.json it returns, with
    /// `token` for the Forgejo host.
    fn write_token(dir: &tempfile::TempDir, token: &str) -> PathBuf {
        std::fs::write(
            dir.path().join(TOKENS_FILE),
            format!(r#"{{"version":1,"tokens":{{"{SVC_HOST}":"{token}"}}}}"#),
        )
        .unwrap();
        dir.path().join("desktop.json")
    }

    #[tokio::test]
    async fn forgejo_repo_is_listed_with_merge_status() {
        let dir = fake_programs_cached(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
        );
        let deps = deps_with(&dir, false, Arc::new(forgejo_http((200, FJ_PULLS))), None);
        let checker = Checker::default();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        assert_eq!(view.error, None);
        assert_eq!(view.hosts.len(), 2);
        let forgejo = view
            .prs
            .iter()
            .find(|p| p.repo == SVC)
            .expect("the Forgejo pull request is listed");
        assert_eq!(forgejo.forge, ForgeKind::Forgejo);
        assert_eq!(forgejo.pr.merge.status, MergeStatus::Failing);
    }

    #[tokio::test]
    async fn signed_out_gh_does_not_hide_forgejo() {
        let dir = fake_programs_cached(r#"echo '{"hosts":{}}'; exit 1"#, "exit 1", FORGEJO_CACHE);
        let deps = deps_with(&dir, false, Arc::new(forgejo_http((200, FJ_PULLS))), None);
        let checker = Checker::default();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        assert_eq!(view.error, None);
        let github = view.hosts.iter().find(|h| h.host == "github.com").unwrap();
        let error = github
            .error
            .as_ref()
            .expect("github.com reports the sign-in");
        assert_eq!(error.code, "gh_auth");
        assert!(error.message.contains("--hostname github.com"));
        assert!(view.prs.iter().any(|p| p.repo == SVC));
    }

    #[tokio::test]
    async fn all_github_signed_out_keeps_the_top_level_error() {
        let dir = fake_programs(r#"echo '{"hosts":{}}'; exit 1"#, "exit 1");
        let deps = deps(&dir, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        assert_eq!(view.error.map(|e| e.code), Some("gh_auth".to_string()));
        assert!(view.warnings.is_empty());
    }

    #[tokio::test]
    async fn forgejo_token_gives_login_and_mine() {
        let dir = fake_programs_cached(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
        );
        let desktop = write_token(&dir, "secret");
        let http = Arc::new(forgejo_http((200, FJ_PULLS)).route(
            "https://git.example.com/api/v1/user",
            200,
            r#"{"login":"wetneb"}"#,
        ));
        let deps = deps_with(&dir, false, http.clone(), Some(desktop));
        let checker = Checker::default();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        let host = view.hosts.iter().find(|h| h.host == SVC_HOST).unwrap();
        assert_eq!(host.login.as_deref(), Some("wetneb"));
        assert_eq!(host.token, Some(TokenSource::File));
        let forgejo = view.prs.iter().find(|p| p.repo == SVC).unwrap();
        assert!(forgejo.mine);
        assert!(http.calls().contains(&(
            "https://git.example.com/api/v1/user".to_string(),
            Some("secret".to_string())
        )));
    }

    #[tokio::test]
    async fn rejected_token_is_a_host_error_and_skips_its_repos() {
        let dir = fake_programs_cached(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
        );
        let desktop = write_token(&dir, "stale");
        let http = Arc::new(forgejo_http((200, FJ_PULLS)).route(
            "https://git.example.com/api/v1/user",
            401,
            "{}",
        ));
        let deps = deps_with(&dir, false, http.clone(), Some(desktop));
        let checker = Checker::default();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        let host = view.hosts.iter().find(|h| h.host == SVC_HOST).unwrap();
        assert_eq!(
            host.error.as_ref().map(|e| e.code.as_str()),
            Some("forge_auth")
        );
        assert!(!view.prs.iter().any(|p| p.repo == SVC));
        assert!(view.prs.iter().any(|p| p.repo.contains("buff-bear")));
        assert!(!http.calls().iter().any(|(url, _)| url.contains("/pulls?")));
    }

    #[tokio::test]
    async fn unknown_host_cannot_be_watched() {
        let dir = fake_programs_cached(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
        );
        let deps = deps_with(&dir, false, Arc::new(FakeHttp::new()), None);
        let checker = Checker::default();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        let host = view.hosts.iter().find(|h| h.host == SVC_HOST).unwrap();
        assert_eq!(host.forge, None);
        assert_eq!(
            host.error.as_ref().map(|e| e.code.as_str()),
            Some("forge_unknown")
        );
        let repo = view.repos.iter().find(|r| r.id == SVC).unwrap();
        assert_eq!(repo.forge, None);
        assert!(!view.prs.iter().any(|p| p.repo == SVC));
        let state = deps.store.get();
        let watched = checker
            .with_state(|s| view::watched_repos(s, &state))
            .unwrap();
        assert!(!watched.contains(&SVC.to_string()));
    }

    #[tokio::test]
    async fn hosts_come_from_config_toml() {
        let dir = fake_programs_configured(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
            &config_answer(CONFIG_FORGEJO),
        );
        let http = Arc::new(forgejo_http((200, FJ_PULLS)));
        let deps = deps_with(&dir, false, http.clone(), None);
        let checker = Checker::default();
        checker.check(&deps).await;
        assert_eq!(version_calls(&http), 0);
        assert!(checker.view(&deps.store).prs.iter().any(|p| p.repo == SVC));
    }

    #[tokio::test]
    async fn configured_hosts_come_first_in_the_view() {
        let cache = r#"{"repos":[{"id":"git.example.com/team/svc"},{"id":"github.com/bobcob7/buff-bear"},{"id":"a.example.org/x/y"}]}"#;
        let dir = fake_programs_configured(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            cache,
            &config_answer(CONFIG_TWO_HOSTS),
        );
        let deps = deps_with(&dir, false, Arc::new(forgejo_http((200, FJ_PULLS))), None);
        let checker = Checker::default();
        checker.check(&deps).await;
        let rows: Vec<(String, bool, bool)> = checker
            .view(&deps.store)
            .hosts
            .iter()
            .map(|h| (h.host.clone(), h.configured, h.primary))
            .collect();
        assert_eq!(
            rows,
            [
                ("github.com".to_string(), true, true),
                ("git.example.com".to_string(), true, false),
                ("a.example.org".to_string(), false, false),
            ]
        );
    }

    #[tokio::test]
    async fn config_failure_is_a_warning() {
        let failing =
            r#"echo '{"error":{"code":"config_invalid","message":"bad file"}}' >&2; exit 1"#;
        let dir = fake_programs_configured(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
            failing,
        );
        let deps = deps_with(&dir, false, Arc::new(FakeHttp::new()), None);
        let checker = Checker::default();
        checker.check(&deps).await;
        let view = checker.view(&deps.store);
        assert!(view
            .warnings
            .iter()
            .any(|w| w.starts_with("ws config get hosts: ")));
        assert!(view.hosts.iter().all(|h| h.choice == ForgeChoice::Auto));
    }

    #[tokio::test]
    async fn migration_runs_in_the_check() {
        let dir = fake_programs_cached(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
        );
        let deps = deps_with(&dir, false, Arc::new(forgejo_http((200, FJ_PULLS))), None);
        deps.store
            .update(|d| {
                d.settings.forges.hosts.insert(
                    SVC_HOST.to_string(),
                    crate::reviews::store::ForgeHost {
                        kind: ForgeChoice::Forgejo,
                    },
                );
            })
            .unwrap();
        let checker = Checker::default();
        checker.check(&deps).await;
        assert!(deps.store.get().settings.forges.hosts.is_empty());
        let log = std::fs::read_to_string(dir.path().join("ws.log")).unwrap();
        assert!(
            log.contains("config --json set -- hosts github.com=auto git.example.com=forgejo"),
            "{log}"
        );
    }

    #[tokio::test]
    async fn probe_answer_is_kept_until_forgotten() {
        let dir = fake_programs_cached(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
        );
        let http = Arc::new(forgejo_http((200, FJ_PULLS)));
        let deps = deps_with(&dir, false, http.clone(), None);
        let checker = Checker::default();
        checker.check(&deps).await;
        checker.check(&deps).await;
        assert_eq!(version_calls(&http), 1);
        checker.forget_host(SVC_HOST);
        checker.check(&deps).await;
        assert_eq!(version_calls(&http), 2);
    }

    #[tokio::test]
    async fn forge_rate_limit_backs_off() {
        let dir = fake_programs_cached(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
        );
        let deps = deps_with(&dir, false, Arc::new(forgejo_http((429, "{}"))), None);
        let checker = Checker::default();
        checker.check(&deps).await;
        assert_eq!(checker.with_state(|s| s.backoff), Some(1));
    }

    #[tokio::test]
    async fn auto_review_starts_forgejo_review_at_head() {
        let dir = fake_programs_cached(
            &gh_script(&format!("echo '{PRS}'")),
            r#"echo '{"id":"review-svc-15262-8db6637","session":"s","path":"/w"}'"#,
            FORGEJO_CACHE,
        );
        let deps = deps_with(&dir, true, Arc::new(forgejo_http((200, FJ_PULLS))), None);
        Checker::default().check(&deps).await;
        assert!(ws_log(&dir).contains(&format!(
            "review start --json --name review-svc-15262-8db6637 {SVC}@{SVC_HEAD}\n"
        )));
    }

    #[tokio::test]
    async fn forge_of_names_the_hosts_forge() {
        let dir = fake_programs_cached(
            &gh_script(&format!("echo '{PRS}'")),
            "exit 1",
            FORGEJO_CACHE,
        );
        let deps = deps_with(&dir, false, Arc::new(forgejo_http((200, FJ_PULLS))), None);
        let checker = Checker::default();
        checker.check(&deps).await;
        assert_eq!(checker.forge_of(&deps.store, SVC), Some(ForgeKind::Forgejo));
        assert_eq!(
            checker.forge_of(&deps.store, "github.com/bobcob7/buff-bear"),
            Some(ForgeKind::Github)
        );
        assert_eq!(
            checker.forge_of(&deps.store, "gitlab.example.com/team/svc"),
            None
        );
    }

    fn run_on(environment: &str, id: &str, number: u64) -> Entry {
        let record = ReviewRecord {
            repo: crate::reviews::view::tests::REPO.to_string(),
            git_ref: crate::reviews::view::tests::HEAD.to_string(),
            requester: String::new(),
            profiles: vec![],
            pr: Some(crate::model::ReviewPr {
                number,
                url: "u".to_string(),
            }),
        };
        runs::entry_in(environment, id, record, None)
    }

    fn watching_on(environment: Option<&str>) -> crate::reviews::store::StateFile {
        let mut state = crate::reviews::view::tests::watching();
        state.reviews.set_watch(
            crate::reviews::view::tests::REPO,
            RepoWatch {
                watch: true,
                auto_review: false,
                environment: environment.map(str::to_string),
            },
        );
        state
    }

    #[test]
    fn remote_runs_join_only_their_environment() {
        use crate::reviews::view::tests::{checked, pr};
        let entries = [
            run_on("local", "review-local", 42),
            run_on("linux-server", "review-remote", 42),
            run_on("win-rig", "review-other", 42),
        ];
        let remote = view::build(
            &checked(vec![pr(42)]),
            &entries,
            &watching_on(Some("linux-server")),
        );
        let ids: Vec<_> = remote.prs[0]
            .reviews
            .iter()
            .map(|r| r.workspace_id.as_str())
            .collect();
        assert_eq!(ids, ["review-remote"]);
        assert_eq!(remote.prs[0].reviews[0].environment, "linux-server");
        let local = view::build(&checked(vec![pr(42)]), &entries, &watching_on(None));
        let ids: Vec<_> = local.prs[0]
            .reviews
            .iter()
            .map(|r| r.workspace_id.as_str())
            .collect();
        assert_eq!(ids, ["review-local"]);
        assert_eq!(local.prs[0].group, view::Group::Reviewed);
    }

    #[test]
    fn a_run_on_another_environment_does_not_make_the_pull_request_reviewed() {
        use crate::reviews::view::tests::{checked, pr};
        let entries = [run_on("linux-server", "review-remote", 42)];
        let view = view::build(&checked(vec![pr(42)]), &entries, &watching_on(None));
        assert_eq!(view.prs[0].group, view::Group::ToReview);
        assert!(view.prs[0].reviews.is_empty());
    }

    #[test]
    fn the_repo_view_names_its_environment() {
        use crate::reviews::view::tests::{checked, pr};
        let view = view::build(
            &checked(vec![pr(42)]),
            &[],
            &watching_on(Some("linux-server")),
        );
        assert_eq!(view.repos[0].environment.as_deref(), Some("linux-server"));
    }

    const NO_REMOTE_RUNS: &str = r#"{"reviews":[],"environment":"linux-server","warnings":[]}"#;

    const REMOTE_LIST: &str = r#"{"reviews":[{"id":"review-buff-bear-42-3f2a9c1-aa","review":{"repo":"github.com/bobcob7/buff-bear","ref":"3f2a9c1e0b6d4a2f9e8c7b6a5d4c3b2a1f0e9d8c","requester":"","started_at":"2026-10-28T09:00:00Z","profiles":[],"pr":{"number":42,"url":"u"}},"agent":null}],"environment":"linux-server","warnings":[]}"#;

    fn env_json(status: &str, claude: &str) -> String {
        format!(
            r#"{{"environments":[{{"id":"e1","name":"linux-server","state":"enrolled","status":"{status}","last_seen":null,"created_at":null,"enrolled_at":null,"cert_not_after":null,"cert_ca":null,"hello":{{"ws_version":"0.9.0","os":"linux","arch":"amd64","claude":"{claude}","claude_version":null,"cert_not_after":"x"}},"workspaces":0}}],"warnings":[]}}"#
        )
    }

    /// `fake_programs` whose `ws env list` prints `env.json` in its
    /// directory, whose remote `ws review list` lists one finished review of
    /// buff-bear#42, and whose remote `ws review start` makes one.
    fn fake_remote(status: &str, claude: &str) -> tempfile::TempDir {
        fake_remote_listing(status, claude, REMOTE_LIST)
    }

    /// `fake_remote` whose remote `ws review list` prints `listing`.
    fn fake_remote_listing(status: &str, claude: &str, listing: &str) -> tempfile::TempDir {
        let dir = fake_programs(&gh_script(&format!("echo '{PRS}'")), "exit 1");
        set_env(&dir, status, claude);
        let log = dir.path().join("ws.log");
        let envfile = dir.path().join("env.json");
        let ws = format!(
            r#"echo "$@" >> '{log}'
case "$1" in
  cache) echo '{WATCHED_CACHE}' ;;
  list) echo '{{"workspaces":[],"warnings":[]}}' ;;
  config) case "$3" in get) echo '{CONFIG_DEFAULT}' ;; *) echo '{CONFIG_CHANGE}' ;; esac ;;
  env) IFS= read -r line < '{envfile}'; echo "$line" ;;
  review) case "$*" in
    *"--json list --env=linux-server"*) echo '{listing}' ;;
    *"--json list"*) echo '{{"reviews":[],"warnings":[]}}' ;;
    *"start --env=linux-server"*) echo '{{"id":"review-buff-bear-42-3f2a9c1-bb","environment":"linux-server"}}' ;;
    *profiles*) echo '{PROFILES}' ;;
    *) exit 1 ;;
  esac ;;
esac"#,
            log = log.display(),
            envfile = envfile.display(),
        );
        let path = dir.path().join("ws");
        std::fs::write(&path, format!("#!/bin/sh\n{ws}\n")).unwrap();
        std::fs::set_permissions(&path, std::fs::Permissions::from_mode(0o755)).unwrap();
        dir
    }

    fn set_env(dir: &tempfile::TempDir, status: &str, claude: &str) {
        std::fs::write(dir.path().join("env.json"), env_json(status, claude)).unwrap();
    }

    fn watch_remote(deps: &Deps, auto_review: bool) {
        deps.store
            .update(|d| {
                d.reviews.set_watch(
                    "github.com/bobcob7/buff-bear",
                    RepoWatch {
                        watch: true,
                        auto_review,
                        environment: Some("linux-server".to_string()),
                    },
                );
            })
            .unwrap();
    }

    fn remote_reviews(checker: &Checker, deps: &Deps) -> Vec<view::ReviewView> {
        let view = checker.view(&deps.store);
        view.prs
            .into_iter()
            .find(|p| p.pr.number == 42)
            .map(|p| p.reviews)
            .unwrap_or_default()
    }

    #[tokio::test]
    async fn a_check_reads_the_runs_of_a_watched_repos_environment() {
        let dir = fake_remote("online", "present");
        let deps = deps(&dir, false);
        watch_remote(&deps, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        let reviews = remote_reviews(&checker, &deps);
        assert_eq!(reviews.len(), 1);
        assert_eq!(reviews[0].environment, "linux-server");
        assert!(!reviews[0].stale);
        assert!(reviews[0].removed);
        assert!(ws_log(&dir).contains("review --json list --env=linux-server\n"));
    }

    #[tokio::test]
    async fn offline_environment_keeps_last_runs_stale() {
        let dir = fake_remote("online", "present");
        let deps = deps(&dir, false);
        watch_remote(&deps, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        set_env(&dir, "offline", "present");
        checker.check(&deps).await;
        let reviews = remote_reviews(&checker, &deps);
        assert_eq!(reviews.len(), 1);
        assert!(reviews[0].stale);
        let remote_lists = ws_log(&dir).matches("list --env=linux-server").count();
        assert_eq!(remote_lists, 1, "an offline environment isn't asked");
        let view = checker.view(&deps.store);
        assert_eq!(view.error, None, "one environment never fails the cycle");
    }

    #[tokio::test]
    async fn a_failing_environment_keeps_its_runs_stale_and_the_cycle_goes_on() {
        let dir = fake_remote("online", "present");
        let deps = deps(&dir, false);
        watch_remote(&deps, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        let ws = std::fs::read_to_string(dir.path().join("ws")).unwrap();
        std::fs::write(
            dir.path().join("ws"),
            ws.replace(
                r#"*"--json list --env=linux-server"*) echo"#,
                r#"*"--json list --env=linux-server"*) echo '{"error":{"code":"environment_failed","message":"no answer"}}' >&2; exit 1; echo"#,
            ),
        )
        .unwrap();
        checker.check(&deps).await;
        let reviews = remote_reviews(&checker, &deps);
        assert_eq!(reviews.len(), 1);
        assert!(reviews[0].stale);
        let view = checker.view(&deps.store);
        assert!(
            view.warnings.iter().any(|w| w.contains("no answer")),
            "{:?}",
            view.warnings
        );
        assert!(!view.prs.is_empty());
    }

    #[tokio::test]
    async fn a_recovered_environment_is_fresh_again() {
        let dir = fake_remote("offline", "present");
        let deps = deps(&dir, false);
        watch_remote(&deps, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        assert!(remote_reviews(&checker, &deps).is_empty());
        set_env(&dir, "online", "present");
        checker.check(&deps).await;
        let reviews = remote_reviews(&checker, &deps);
        assert_eq!(reviews.len(), 1);
        assert!(!reviews[0].stale);
    }

    #[tokio::test]
    async fn auto_review_starts_a_review_on_the_repos_environment() {
        let dir = fake_remote_listing("online", "present", NO_REMOTE_RUNS);
        let deps = deps(&dir, true);
        watch_remote(&deps, true);
        deps.store
            .update(|d| d.reviews.auto_started.clear())
            .unwrap();
        let checker = Checker::default();
        checker.check(&deps).await;
        let log = ws_log(&dir);
        assert!(
            log.contains(
                "review start --env=linux-server --json --pr 42 github.com/bobcob7/buff-bear\n"
            ),
            "{log}"
        );
    }

    #[tokio::test]
    async fn auto_review_skips_offline_environment() {
        let dir = fake_remote_listing("offline", "present", NO_REMOTE_RUNS);
        let deps = deps(&dir, true);
        watch_remote(&deps, true);
        let checker = Checker::default();
        checker.check(&deps).await;
        assert!(!ws_log(&dir).contains("review start"), "{}", ws_log(&dir));
        assert!(deps.store.get().reviews.auto_started.is_empty());
        set_env(&dir, "online", "present");
        checker.check(&deps).await;
        assert!(ws_log(&dir).contains("review start --env=linux-server"));
    }

    #[tokio::test]
    async fn auto_review_skips_an_environment_without_claude() {
        let dir = fake_remote_listing("online", "missing", NO_REMOTE_RUNS);
        let deps = deps(&dir, true);
        watch_remote(&deps, true);
        Checker::default().check(&deps).await;
        assert!(!ws_log(&dir).contains("review start"), "{}", ws_log(&dir));
        assert!(deps.store.get().reviews.auto_started.is_empty());
    }

    #[tokio::test]
    async fn no_env_list_call_without_remote_repos() {
        let dir = fake_programs(&gh_script(&format!("echo '{PRS}'")), "exit 1");
        let deps = deps(&dir, false);
        Checker::default().check(&deps).await;
        let log = ws_log(&dir);
        assert!(!log.contains("env list"), "{log}");
        assert!(!log.contains("--env"), "{log}");
    }

    #[tokio::test]
    async fn unwatched_repo_with_environment_makes_no_remote_call() {
        let dir = fake_remote("online", "present");
        let deps = deps(&dir, false);
        deps.store
            .update(|d| {
                for repo in [
                    "github.com/bobcob7/buff-bear",
                    "github.com/bobcob7/api",
                    SVC,
                ] {
                    d.reviews.set_watch(
                        repo,
                        RepoWatch {
                            watch: false,
                            auto_review: false,
                            environment: Some("linux-server".to_string()),
                        },
                    );
                }
            })
            .unwrap();
        Checker::default().check(&deps).await;
        let log = ws_log(&dir);
        assert!(!log.contains("env list"), "{log}");
        assert!(!log.contains("--env"), "{log}");
    }

    #[tokio::test]
    async fn env_list_runs_once_per_cycle_for_any_number_of_environments() {
        let dir = fake_remote("online", "present");
        let deps = deps(&dir, false);
        watch_remote(&deps, false);
        deps.store
            .update(|d| {
                d.reviews.set_watch(
                    "github.com/bobcob7/api",
                    RepoWatch {
                        watch: true,
                        auto_review: false,
                        environment: Some("linux-server".to_string()),
                    },
                );
            })
            .unwrap();
        Checker::default().check(&deps).await;
        assert_eq!(ws_log(&dir).matches("env list").count(), 1);
    }

    #[tokio::test]
    async fn an_unwatched_environments_runs_are_dropped() {
        let dir = fake_remote("online", "present");
        let deps = deps(&dir, false);
        watch_remote(&deps, false);
        let checker = Checker::default();
        checker.check(&deps).await;
        deps.store
            .update(|d| {
                d.reviews.set_watch(
                    "github.com/bobcob7/buff-bear",
                    RepoWatch {
                        watch: true,
                        ..RepoWatch::default()
                    },
                );
            })
            .unwrap();
        checker.check(&deps).await;
        assert!(checker
            .review_entries()
            .iter()
            .all(|e| e.environment == "local"));
    }

    #[tokio::test]
    async fn auto_review_does_not_start_remote_with_bypass() {
        let dir = fake_remote_listing("online", "present", NO_REMOTE_RUNS);
        let deps = deps(&dir, true);
        watch_remote(&deps, true);
        deps.store
            .update(|d| {
                d.settings.reviews.permission_mode = "bypassPermissions".to_string();
                d.settings.reviews.profiles.insert(
                    "security".to_string(),
                    ProfileSetting {
                        runs: Runs::Always,
                        model: "opus".to_string(),
                    },
                );
                d.reviews.auto_started.clear();
            })
            .unwrap();
        let checker = Checker::default();
        checker.check(&deps).await;
        let log = ws_log(&dir);
        assert!(!log.contains("review start"), "{log}");
        assert!(!log.contains("review profiles"), "{log}");
        assert!(deps.store.get().reviews.auto_started.is_empty());
        let view = checker.view(&deps.store);
        assert!(
            view.warnings
                .iter()
                .any(|w| w.contains("bypassPermissions")),
            "{:?}",
            view.warnings
        );
    }

    #[tokio::test]
    async fn starts_with_the_same_name_on_two_environments_do_not_block_each_other() {
        let started = r#"sleep 1; echo '{"id":"started"}'"#;
        let dir = fake_programs(&gh_script(&format!("echo '{PRS}'")), started);
        let runner = Runner::new(dir.path().display().to_string());
        let local = plan::plan(
            crate::reviews::view::tests::REPO,
            &crate::reviews::view::tests::pr(42),
            &Default::default(),
            vec![],
        );
        let remote = ReviewPlan {
            environment: Some("linux-server".to_string()),
            ..local.clone()
        };
        let checker = Checker::default();
        let (a, b) = tokio::join!(
            checker.start_review(&runner, &local),
            checker.start_review(&runner, &remote)
        );
        let (a, b) = (a.unwrap(), b.unwrap());
        assert!(!a.already && !b.already, "{}", ws_log(&dir));
    }

    #[tokio::test]
    async fn starting_a_remote_review_ignores_a_local_one_of_the_same_name() {
        let checker = Checker::default();
        let dir = fake_remote("online", "present");
        let runner = Runner::new(dir.path().display().to_string());
        let plan = ReviewPlan {
            environment: Some("linux-server".to_string()),
            ..plan::plan(
                crate::reviews::view::tests::REPO,
                &crate::reviews::view::tests::pr(42),
                &Default::default(),
                vec![],
            )
        };
        checker.set_entries(vec![crate::reviews::view::tests::review(
            42,
            crate::reviews::view::tests::HEAD,
            Status::Working,
            "2026-10-24T10:00:00Z",
        )]);
        let started = checker.start_review(&runner, &plan).await.unwrap();
        assert!(!started.already);
        assert_eq!(started.id, "review-buff-bear-42-3f2a9c1-bb");
    }
}

#[cfg(all(test, unix))]
mod added_tests {
    use super::*;
    use crate::reviews::http::FakeHttp;
    use crate::reviews::store::{PrHead, RepoWatch};
    use crate::reviews::tokens::TOKENS_FILE;
    use std::os::unix::fs::PermissionsExt;

    const REPO: &str = "github.com/bobcob7/buff-bear";
    const URL: &str = "https://github.com/bobcob7/buff-bear/pull/38";
    const KEY: &str = "github.com/bobcob7/buff-bear#38";
    const HEAD: &str = "3f2a9c1e0b6d4a2f9e8c7b6a5d4c3b2a1f0e9d8c";

    fn pull(state: &str) -> String {
        format!(
            r#"{{"number":38,"title":"Add it","author":{{"login":"alice"}},"url":"https://evil.example/x","body":"the body","isDraft":false,"headRefOid":"{HEAD}","headRefName":"feat","baseRefName":"main","createdAt":"c","updatedAt":"u","state":"{state}"}}"#
        )
    }

    /// Fake `ws`, `gh`, and `claude` that answer from files in their
    /// directory, so a test can change an answer between calls.
    struct Fakes {
        dir: tempfile::TempDir,
    }

    impl Fakes {
        fn new() -> Self {
            let dir = tempfile::tempdir().unwrap();
            let at = dir.path().display().to_string();
            let ws = format!(
                r#"[ "$1" = probe ] && exit 0
echo "$@" >> '{at}/ws.log'
case "$1" in
  cache) /bin/cat '{at}/cache' ;;
  list) echo '{{"workspaces":[],"warnings":[]}}' ;;
  config) /bin/cat '{at}/config' ;;
  review) case "$*" in
    *resolve*) if [ -f '{at}/resolve' ]; then /bin/cat '{at}/resolve'; else echo '{{"error":{{"code":"host_not_configured","message":"host evil.example is not configured"}}}}' >&2; exit 3; fi ;;
    *list*) /bin/cat '{at}/reviews' ;;
    *) exit 1 ;;
  esac ;;
  *) exit 1 ;;
esac"#
            );
            let gh = format!(
                r#"[ "$1" = probe ] && exit 0
echo "$@" >> '{at}/gh.log'
case "$1 $2" in
  "auth status") /bin/cat '{at}/auth' ;;
  "pr view") if [ -f '{at}/view' ]; then /bin/cat '{at}/view'; else /bin/cat '{at}/view.err' >&2; exit 1; fi ;;
  "pr list") /bin/cat '{at}/list' ;;
  api*) echo '{{"ahead_by":1,"commits":["x"]}}' ;;
esac"#
            );
            for (name, body) in [("ws", ws), ("gh", gh), ("claude", "echo '[]'".to_string())] {
                let path = dir.path().join(name);
                std::fs::write(&path, format!("#!/bin/sh\n{body}\n")).unwrap();
                std::fs::set_permissions(&path, std::fs::Permissions::from_mode(0o755)).unwrap();
                crate::test_support::wait_until_executable(&path);
            }
            let fakes = Self { dir };
            fakes.set("cache", r#"{"repos":[]}"#);
            fakes.set("reviews", r#"{"reviews":[],"warnings":[]}"#);
            fakes.hosts(&[("github.com", "auto")]);
            fakes.set(
                "auth",
                r#"{"hosts":{"github.com":[{"state":"success","active":true,"login":"bobcob7"}]}}"#,
            );
            fakes.resolves("github", REPO, 38, URL);
            fakes.set("view", &pull("OPEN"));
            fakes.set("list", "[]");
            fakes
        }

        fn set(&self, file: &str, text: &str) {
            std::fs::write(self.dir.path().join(file), text).unwrap();
        }

        fn fail_view(&self, stderr: &str) {
            std::fs::remove_file(self.dir.path().join("view")).unwrap();
            self.set("view.err", stderr);
        }

        fn hosts(&self, hosts: &[(&str, &str)]) {
            let value: Vec<_> = hosts
                .iter()
                .map(|(name, kind)| serde_json::json!({"name": name, "kind": kind}))
                .collect();
            let answer = serde_json::json!({"path": "p", "setting": {
                "key": "hosts", "type": "hosts", "value": value, "default": [], "set": true}});
            self.set("config", &answer.to_string());
        }

        fn resolves(&self, forge: &str, repo: &str, number: u64, url: &str) {
            let host = forge::host_of(repo).unwrap();
            let answer = serde_json::json!({"url": url, "host": host, "forge": forge,
                "repo": repo, "number": number, "warnings": []});
            self.set("resolve", &answer.to_string());
        }

        fn log(&self, program: &str) -> String {
            std::fs::read_to_string(self.dir.path().join(format!("{program}.log")))
                .unwrap_or_default()
        }

        fn views(&self) -> usize {
            self.log("gh").matches("pr view").count()
        }

        fn desktop_json(&self) -> PathBuf {
            self.dir.path().join("desktop.json")
        }

        fn deps(&self, http: Arc<FakeHttp>) -> Deps {
            Deps {
                runner: Runner::new(self.dir.path().display().to_string()),
                store: Arc::new(Store::open(Some(self.desktop_json()))),
                jobs_dir: None,
                pr_links: Arc::new(crate::pr_links::PrLinks::default()),
                http,
            }
        }
    }

    async fn add(checker: &Checker, deps: &Deps) -> Result<AddedUrl, AppError> {
        checker
            .add_url(&deps.runner, &deps.store, deps.http.clone(), URL, None)
            .await
    }

    fn row(checker: &Checker, deps: &Deps) -> view::PrView {
        let mut prs = checker.view(&deps.store).prs;
        assert_eq!(prs.len(), 1, "{prs:?}");
        prs.remove(0)
    }

    fn watch(deps: &Deps, environment: Option<&str>) {
        let watch = RepoWatch {
            watch: true,
            auto_review: true,
            environment: environment.map(str::to_string),
        };
        deps.store
            .update(|d| d.reviews.set_watch(REPO, watch))
            .unwrap();
    }

    fn dismiss(deps: &Deps) {
        let head = PrHead {
            repo: REPO.to_string(),
            number: 38,
            head: HEAD.to_string(),
        };
        deps.store.update(|d| d.reviews.dismiss(head)).unwrap();
    }

    #[tokio::test]
    async fn an_added_pull_request_is_listed_kept_and_never_auto_reviewed() {
        let fakes = Fakes::new();
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        let checker = Checker::default();
        let added = add(&checker, &deps).await.unwrap();
        assert_eq!((added.key.as_str(), added.state), (KEY, PrState::Open));
        assert_eq!(added.view.prs.len(), 1);
        let shown = row(&checker, &deps);
        assert!(shown.added);
        assert_eq!(shown.environment, "local");
        assert_eq!(
            (shown.pr.url.as_str(), shown.pr.body.as_str()),
            (URL, "the body")
        );
        let saved = std::fs::read_to_string(fakes.desktop_json()).unwrap();
        assert!(!saved.contains("the body") && !saved.contains("evil.example"));
        assert!(
            checker.forced.load(Ordering::SeqCst),
            "a check is asked for"
        );
        assert_eq!(
            checker.pull_request(&deps.store, REPO, 38).unwrap().body,
            "the body"
        );
        assert_eq!(checker.forge_of(&deps.store, REPO), Some(ForgeKind::Github));

        let restarted = fakes.deps(Arc::new(FakeHttp::new()));
        let checker = Checker::default();
        assert_eq!(row(&checker, &restarted).pr.title, "Add it");
        checker.check(&restarted).await;
        let shown = row(&checker, &restarted);
        assert_eq!(
            (shown.pr.url.as_str(), shown.pr.body.as_str()),
            (URL, "the body")
        );
        assert_eq!(shown.check_error, None);
        assert_eq!(fakes.views(), 2);
        assert!(!fakes.log("ws").contains("review start"));
    }

    #[tokio::test]
    async fn a_refused_url_reaches_no_forge() {
        let fakes = Fakes::new();
        std::fs::remove_file(fakes.dir.path().join("resolve")).unwrap();
        let http = Arc::new(FakeHttp::new());
        let deps = fakes.deps(http.clone());
        let checker = Checker::default();
        let err = add(&checker, &deps).await.unwrap_err();
        assert_eq!(err.code, "host_not_configured");
        assert_eq!(fakes.log("gh"), "");
        assert!(http.calls().is_empty());
        assert!(deps.store.get().reviews.added.is_empty());
    }

    #[tokio::test]
    async fn a_bad_environment_name_runs_nothing() {
        let fakes = Fakes::new();
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        let err = Checker::default()
            .add_url(
                &deps.runner,
                &deps.store,
                deps.http.clone(),
                URL,
                Some("-x"),
            )
            .await
            .unwrap_err();
        assert_eq!(err.code, "bad_args");
        assert_eq!(fakes.log("ws"), "");
    }

    #[tokio::test]
    async fn the_token_goes_only_to_the_resolved_host() {
        let fakes = Fakes::new();
        fakes.hosts(&[("git.example.com", "forgejo")]);
        fakes.resolves(
            "forgejo",
            "git.example.com/team/svc",
            38,
            "https://git.example.com/team/svc/pulls/38",
        );
        std::fs::write(
            fakes.dir.path().join(TOKENS_FILE),
            r#"{"version":1,"tokens":{"git.example.com":"secret","other.example":"no"}}"#,
        )
        .unwrap();
        let api = "https://git.example.com/api/v1";
        let answer = format!(
            r#"{{"number":38,"title":"t","head":{{"ref":"f","sha":"{HEAD}"}},"base":{{"ref":"main","sha":"{HEAD}"}},"user":{{"login":"a"}},"state":"open","created_at":"c","updated_at":"u","html_url":"h","body":"b","draft":false,"mergeable":true}}"#
        );
        let http = Arc::new(FakeHttp::new().route(
            &format!("{api}/repos/team/svc/pulls/38"),
            200,
            &answer,
        ));
        let deps = fakes.deps(http.clone());
        let checker = Checker::default();
        add(&checker, &deps).await.unwrap();
        assert_eq!(row(&checker, &deps).forge, ForgeKind::Forgejo);
        let check_from = http.calls().len();
        checker.check(&deps).await;
        let calls = http.calls();
        assert!(calls.len() > check_from);
        for (url, token) in &calls {
            assert!(url.starts_with(api), "{url}");
            if url.ends_with("/pulls/38") {
                assert_eq!(token.as_deref(), Some("secret"));
            }
        }
        assert_eq!(fakes.views(), 0);
    }

    #[tokio::test]
    async fn a_removed_host_gets_no_call() {
        let fakes = Fakes::new();
        fakes.hosts(&[("git.example.com", "forgejo")]);
        fakes.resolves(
            "forgejo",
            "git.example.com/team/svc",
            38,
            "https://git.example.com/team/svc/pulls/38",
        );
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        deps.store
            .update(|d| {
                for (repo, forge) in [
                    ("git.example.com/team/svc", ForgeKind::Forgejo),
                    ("ghe.example.com/team/svc", ForgeKind::Github),
                ] {
                    d.reviews.added.push(AddedPr {
                        repo: repo.to_string(),
                        number: 38,
                        forge,
                        url: "https://x".to_string(),
                        pr: PullRequest {
                            number: 38,
                            ..PullRequest::default()
                        },
                        ..AddedPr::default()
                    });
                }
            })
            .unwrap();
        fakes.hosts(&[("github.com", "auto")]);
        let http = Arc::new(FakeHttp::new());
        let deps = Deps {
            http: http.clone(),
            ..deps
        };
        let checker = Checker::default();
        checker.check(&deps).await;
        assert!(http.calls().is_empty(), "{:?}", http.calls());
        assert_eq!(fakes.views(), 0);
        assert!(!fakes.log("gh").contains("example.com"));
        let errors: Vec<_> = checker
            .view(&deps.store)
            .prs
            .into_iter()
            .filter_map(|p| p.check_error)
            .collect();
        assert_eq!(
            errors,
            [
                "git.example.com isn't configured any more",
                "ghe.example.com isn't configured any more"
            ]
        );
    }

    #[tokio::test]
    async fn an_unreadable_host_list_or_a_failing_host_skips_added_ones() {
        let fakes = Fakes::new();
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        let checker = Checker::default();
        add(&checker, &deps).await.unwrap();
        fakes.set("config", "nonsense");
        checker.check(&deps).await;
        assert_eq!(fakes.views(), 1);
        assert_eq!(
            row(&checker, &deps).check_error.as_deref(),
            Some("the configured hosts couldn't be read")
        );
        assert_eq!(row(&checker, &deps).pr.body, "the body", "kept");
        fakes.hosts(&[("github.com", "github")]);
        fakes.set("auth", r#"{"hosts":{}}"#);
        checker.check(&deps).await;
        assert_eq!(fakes.views(), 1);
        let error = row(&checker, &deps).check_error.unwrap();
        assert!(error.contains("isn't signed in"), "{error}");
    }

    #[tokio::test]
    async fn a_failed_read_keeps_the_row_and_a_rate_limit_backs_off() {
        let fakes = Fakes::new();
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        let checker = Checker::default();
        add(&checker, &deps).await.unwrap();
        fakes.fail_view("GraphQL: Could not resolve to a PullRequest");
        checker.check(&deps).await;
        let shown = row(&checker, &deps);
        assert!(shown.check_error.unwrap().contains("no pull request #38"));
        assert_eq!(shown.pr.title, "Add it");
        assert_eq!(checker.with_state(|s| s.backoff), Some(0));
        fakes.set("view.err", "API rate limit exceeded");
        checker.check(&deps).await;
        assert_eq!(checker.with_state(|s| s.backoff), Some(1));
    }

    #[tokio::test]
    async fn dismissed_and_merged_ones_are_not_read_again() {
        let fakes = Fakes::new();
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        let checker = Checker::default();
        add(&checker, &deps).await.unwrap();
        dismiss(&deps);
        checker.check(&deps).await;
        assert_eq!(fakes.views(), 1);
        assert_eq!(row(&checker, &deps).group, view::Group::Dismissed);
        add(&checker, &deps).await.unwrap();
        assert_eq!(
            row(&checker, &deps).group,
            view::Group::ToReview,
            "restored"
        );
        fakes.set("view", &pull("CLOSED"));
        checker.check(&deps).await;
        assert_eq!(row(&checker, &deps).state, PrState::Closed);
        fakes.set("view", &pull("MERGED"));
        checker.check(&deps).await;
        assert_eq!(
            row(&checker, &deps).state,
            PrState::Merged,
            "closed is read"
        );
        let views = fakes.views();
        checker.check(&deps).await;
        assert_eq!(fakes.views(), views);
    }

    #[tokio::test]
    async fn a_watched_repos_listed_pull_request_is_not_added() {
        let fakes = Fakes::new();
        fakes.set("cache", &format!(r#"{{"repos":[{{"id":"{REPO}"}}]}}"#));
        fakes.set("list", &format!("[{}]", pull("OPEN")));
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        watch(&deps, None);
        deps.store
            .update(|d| d.settings.reviews.max_auto_reviews = 1)
            .unwrap();
        let checker = Checker::default();
        checker.check(&deps).await;
        dismiss(&deps);
        add(&checker, &deps).await.unwrap();
        assert!(deps.store.get().reviews.added.is_empty());
        assert!(deps.store.get().reviews.dismissed.is_empty());
        assert!(!row(&checker, &deps).added);
    }

    #[tokio::test]
    async fn one_added_before_its_repo_was_watched_shows_once() {
        let fakes = Fakes::new();
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        let checker = Checker::default();
        add(&checker, &deps).await.unwrap();
        fakes.set("cache", &format!(r#"{{"repos":[{{"id":"{REPO}"}}]}}"#));
        fakes.set("list", &format!("[{}]", pull("OPEN")));
        watch(&deps, None);
        checker.check(&deps).await;
        assert!(!row(&checker, &deps).added);
        assert_eq!(fakes.views(), 1, "the list has it");
        dismiss(&deps);
        checker.check(&deps).await;
        assert_eq!(row(&checker, &deps).group, view::Group::Dismissed);
        dismiss(&deps);
        fakes.set("list", "[]");
        fakes.set("view", &pull("MERGED"));
        checker.check(&deps).await;
        assert_eq!(row(&checker, &deps).group, view::Group::Dismissed);
        assert!(row(&checker, &deps).added);
    }

    #[tokio::test]
    async fn an_added_github_one_is_compared_with_its_review() {
        let fakes = Fakes::new();
        fakes.set(
            "reviews",
            r#"{"reviews":[{"id":"review-buff-bear-38-a41c9f2-d8efb24f","review":{"repo":"github.com/bobcob7/buff-bear","ref":"a41c9f2d0b6d4a2f9e8c7b6a5d4c3b2a1f0e9d8c","requester":"","started_at":"2026-10-28T09:00:00Z","profiles":[],"pr":{"number":38,"url":"u"}},"agent":null}],"warnings":[]}"#,
        );
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        let checker = Checker::default();
        add(&checker, &deps).await.unwrap();
        checker.check(&deps).await;
        assert_eq!(row(&checker, &deps).new_commits.unwrap().count, 1);
    }

    #[tokio::test]
    async fn environments_come_from_the_watch_else_the_added_one() {
        let fakes = Fakes::new();
        let deps = fakes.deps(Arc::new(FakeHttp::new()));
        let checker = Checker::default();
        checker
            .add_url(
                &deps.runner,
                &deps.store,
                deps.http.clone(),
                URL,
                Some("box"),
            )
            .await
            .unwrap();
        let state = deps.store.get();
        assert_eq!(view::pr_environment(&state, REPO, 38), "box");
        assert_eq!(view::pr_environment(&state, REPO, 39), "local");
        assert_eq!(
            view::watched_environments(&state),
            BTreeSet::from(["box".to_string()])
        );
        assert_eq!(row(&checker, &deps).environment, "box");
        watch(&deps, None);
        let state = deps.store.get();
        assert_eq!(view::pr_environment(&state, REPO, 38), "local");
        assert!(view::watched_environments(&state).is_empty());
    }
}
