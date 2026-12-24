//! `desktop.json`: watched repos, dismissals, auto-review records, and
//! settings (ADR 0034). The backend is its only writer.

use super::forge::{ForgeChoice, ForgeKind};
use super::github::{PrState, PullRequest};
use crate::runner::AppError;
use serde::{Deserialize, Deserializer, Serialize};
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::sync::Mutex;

pub const FILE_NAME: &str = "desktop.json";
const VERSION: u32 = 1;

/// When a reviewer profile joins a review: `ws review profiles`' `when`
/// (ADR 0038).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Runs {
    Always,
    Auto,
    Off,
}

/// A profile's row in the Reviewer profiles table, once changed from what
/// `ws review profiles` lists. `model` is "" for the review agent's.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ProfileSetting {
    pub runs: Runs,
    #[serde(default)]
    pub model: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct ReviewSettings {
    pub check_interval_minutes: u32,
    pub skip_drafts: bool,
    pub skip_mine: bool,
    pub only_requested: bool,
    pub max_auto_reviews: u32,
    /// The review agent's model and permission mode.
    pub model: String,
    pub permission_mode: String,
    /// The Ask Claude agent's model; "" leaves it to Claude Code.
    pub ask_model: String,
    /// The Reviewer profiles rows changed from `ws`'s, by profile name.
    /// Empty leaves the choice to `ws`.
    pub profiles: BTreeMap<String, ProfileSetting>,
}

impl Default for ReviewSettings {
    fn default() -> Self {
        Self {
            check_interval_minutes: 5,
            skip_drafts: true,
            skip_mine: true,
            only_requested: false,
            max_auto_reviews: 2,
            model: String::new(),
            permission_mode: String::new(),
            ask_model: "sonnet".to_string(),
            profiles: BTreeMap::new(),
        }
    }
}

impl ReviewSettings {
    /// Rejects values the app can't use, so a bad one never reaches the file.
    pub fn validate(&self) -> Result<(), AppError> {
        if !(1..=1440).contains(&self.check_interval_minutes) {
            return Err(AppError::new(
                "setting_invalid",
                "the check interval must be 1 to 1440 minutes",
            ));
        }
        if !(1..=20).contains(&self.max_auto_reviews) {
            return Err(AppError::new(
                "setting_invalid",
                "at most 1 to 20 auto-reviews can run at once",
            ));
        }
        if has_space(&self.model) {
            return Err(AppError::new(
                "setting_invalid",
                "a model is an alias or a model id, without spaces",
            ));
        }
        if has_space(&self.ask_model) {
            return Err(AppError::new(
                "setting_invalid",
                "the Ask model is an alias or a model id, without spaces",
            ));
        }
        for (name, setting) in &self.profiles {
            if !is_profile_name(name) {
                return Err(AppError::new(
                    "setting_invalid",
                    format!("{name:?} isn't a profile name: lowercase letters, digits, and -"),
                ));
            }
            if setting.model != setting.model.trim() || has_space(&setting.model) {
                return Err(AppError::new(
                    "setting_invalid",
                    format!("{name}'s model is an alias or a model id, without spaces"),
                ));
            }
        }
        Ok(())
    }
}

fn has_space(s: &str) -> bool {
    s.chars().any(char::is_whitespace)
}

/// A name `ws review start --profile` accepts.
fn is_profile_name(name: &str) -> bool {
    !name.is_empty()
        && name
            .bytes()
            .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-')
}

/// Which native notifications the app sends (ADR 0050). All on by default.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct NotificationSettings {
    /// Off sends none; the tray still updates.
    pub enabled: bool,
    /// When a top-level agent starts needing input.
    pub needs_input: bool,
    /// When a top-level agent finishes.
    pub done: bool,
}

impl Default for NotificationSettings {
    fn default() -> Self {
        Self {
            enabled: true,
            needs_input: true,
            done: true,
        }
    }
}

/// The commands that open a workspace (ADR 0051). "" uses the platform's
/// default.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct OpenSettings {
    pub file_manager: String,
    pub editor: String,
}

/// A host's forge setting (ADR 0060).
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct ForgeHost {
    pub kind: ForgeChoice,
}

/// Legacy (ADR 0060): moved to config.toml by ADR 0061; read once by hosts::migrate.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct ForgeSettings {
    pub hosts: BTreeMap<String, ForgeHost>,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Settings {
    pub reviews: ReviewSettings,
    pub notifications: NotificationSettings,
    pub open: OpenSettings,
    pub forges: ForgeSettings,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct RepoWatch {
    pub watch: bool,
    pub auto_review: bool,
    /// The environment the repo's reviews run on; `None` is this machine.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub environment: Option<String>,
}

/// A pull request at one head commit.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct PrHead {
    pub repo: String,
    pub number: u64,
    pub head: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AutoStarted {
    pub repo: String,
    pub number: u64,
    pub head: String,
    pub workspace: String,
}

/// A pull request added by its URL (ADR 0098).
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct AddedPr {
    pub repo: String,
    pub number: u64,
    pub forge: ForgeKind,
    /// The canonical URL `ws` printed.
    pub url: String,
    /// None is this machine. A watched repo's own environment wins.
    pub environment: Option<String>,
    pub added_at_ms: i64,
    pub state: PrState,
    /// As last read, with an empty body.
    #[serde(deserialize_with = "pull_request_or_default")]
    pub pr: PullRequest,
}

/// The most pull requests kept in `ReviewsState::added`.
pub const MAX_ADDED: usize = 50;

/// A `pr` that no longer parses is empty until the next check reads it.
fn pull_request_or_default<'de, D: Deserializer<'de>>(from: D) -> Result<PullRequest, D::Error> {
    let value = serde_json::Value::deserialize(from)?;
    Ok(serde_json::from_value(value).unwrap_or_default())
}

/// Reads `added` one entry at a time, so a broken one is dropped rather than
/// resetting the whole file.
fn added_entries<'de, D: Deserializer<'de>>(from: D) -> Result<Vec<AddedPr>, D::Error> {
    let serde_json::Value::Array(entries) = serde_json::Value::deserialize(from)? else {
        return Ok(Vec::new());
    };
    Ok(entries
        .into_iter()
        .filter_map(|entry| serde_json::from_value(entry).ok())
        .collect())
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct ReviewsState {
    pub repos: BTreeMap<String, RepoWatch>,
    pub dismissed: Vec<PrHead>,
    pub auto_started: Vec<AutoStarted>,
    /// Left out when empty, so a file without any is written as before.
    #[serde(
        skip_serializing_if = "Vec::is_empty",
        deserialize_with = "added_entries"
    )]
    pub added: Vec<AddedPr>,
}

impl ReviewsState {
    pub fn watch(&self, repo: &str) -> RepoWatch {
        self.repos.get(repo).cloned().unwrap_or_default()
    }

    pub fn set_watch(&mut self, repo: &str, watch: RepoWatch) {
        let watch = RepoWatch {
            watch: watch.watch,
            auto_review: watch.watch && watch.auto_review,
            environment: watch.environment,
        };
        if watch == RepoWatch::default() {
            self.repos.remove(repo);
        } else {
            self.repos.insert(repo.to_string(), watch);
        }
    }

    pub fn is_dismissed(&self, repo: &str, number: u64, head: &str) -> bool {
        self.dismissed
            .iter()
            .any(|d| d.repo == repo && d.number == number && d.head == head)
    }

    pub fn dismiss(&mut self, pr: PrHead) {
        self.restore(&pr.repo, pr.number);
        self.dismissed.push(pr);
    }

    pub fn restore(&mut self, repo: &str, number: u64) {
        self.dismissed
            .retain(|d| !(d.repo == repo && d.number == number));
    }

    pub fn added(&self, repo: &str, number: u64) -> Option<&AddedPr> {
        self.added
            .iter()
            .find(|a| a.repo == repo && a.number == number)
    }

    /// Inserts or replaces. When full, drops the oldest dismissed, else the
    /// oldest merged or closed (with its dismissal), else `too_many_added`.
    pub fn put_added(&mut self, pr: AddedPr) -> Result<(), AppError> {
        if let Some(kept) = self
            .added
            .iter_mut()
            .find(|a| a.repo == pr.repo && a.number == pr.number)
        {
            *kept = pr;
            return Ok(());
        }
        if self.added.len() >= MAX_ADDED {
            self.drop_one_added()?;
        }
        self.added.push(pr);
        Ok(())
    }

    fn drop_one_added(&mut self) -> Result<(), AppError> {
        let dismissed = |a: &AddedPr| self.is_dismissed(&a.repo, a.number, &a.pr.head_ref_oid);
        let oldest = |wanted: &dyn Fn(&AddedPr) -> bool| {
            self.added
                .iter()
                .enumerate()
                .filter(|(_, a)| wanted(a))
                .min_by_key(|(_, a)| a.added_at_ms)
                .map(|(index, _)| index)
        };
        let index = oldest(&dismissed)
            .or_else(|| oldest(&|a| a.state != PrState::Open))
            .ok_or_else(|| {
                AppError::new(
                    "too_many_added",
                    format!(
                        "{MAX_ADDED} pull requests are already added by URL; dismiss one first"
                    ),
                )
            })?;
        let gone = self.added.remove(index);
        // A watched repo still lists it, so its dismissal still counts.
        if !self.watch(&gone.repo).watch {
            self.restore(&gone.repo, gone.number);
        }
        Ok(())
    }

    pub fn was_auto_started(&self, repo: &str, number: u64, head: &str) -> bool {
        self.auto_started
            .iter()
            .any(|a| a.repo == repo && a.number == number && a.head == head)
    }

    pub fn is_auto_workspace(&self, workspace: &str) -> bool {
        self.auto_started.iter().any(|a| a.workspace == workspace)
    }

    /// Drops dismissals and auto-review records for `repo` whose pull
    /// request is no longer open at that head. `open` is every open pull
    /// request's number and head, from a successful check. A pull request
    /// added by URL keeps its dismissal.
    pub fn prune(&mut self, repo: &str, open: &[(u64, &str)]) {
        let is_open = |number: u64, head: &str| open.iter().any(|&(n, h)| n == number && h == head);
        let added = &self.added;
        let is_added = |number: u64| added.iter().any(|a| a.repo == repo && a.number == number);
        self.dismissed
            .retain(|d| d.repo != repo || is_open(d.number, &d.head) || is_added(d.number));
        self.auto_started
            .retain(|a| a.repo != repo || is_open(a.number, &a.head));
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct StateFile {
    pub version: u32,
    pub settings: Settings,
    pub reviews: ReviewsState,
}

impl Default for StateFile {
    fn default() -> Self {
        Self {
            version: VERSION,
            settings: Settings::default(),
            reviews: ReviewsState::default(),
        }
    }
}

/// Holds the file in memory and writes each change through to disk.
#[derive(Debug)]
pub struct Store {
    path: Option<PathBuf>,
    data: Mutex<StateFile>,
}

impl Store {
    /// Loads the file at `path`, or defaults when it's missing or unreadable.
    /// With no path, changes are kept in memory only.
    /// A file from before reviews ran through `ws review` loses its Review
    /// task setting (ADR 0039) and is rewritten without it.
    pub fn open(path: Option<PathBuf>) -> Self {
        let loaded = path.as_deref().and_then(load);
        let data = match loaded {
            Some(Loaded { data, stale: true }) => {
                if let Some(path) = &path {
                    if data.version <= VERSION {
                        write(path, &data).ok();
                    }
                }
                data
            }
            Some(Loaded { data, .. }) => data,
            None => StateFile::default(),
        };
        Self {
            path,
            data: Mutex::new(data),
        }
    }

    /// The file the store writes to, or None when it keeps changes in memory.
    pub fn path(&self) -> Option<&Path> {
        self.path.as_deref()
    }

    pub fn get(&self) -> StateFile {
        self.data.lock().map(|d| d.clone()).unwrap_or_default()
    }

    /// Applies `change` and writes the result; on a failed write, keeps the
    /// old contents and returns the error.
    pub fn update<T>(&self, change: impl FnOnce(&mut StateFile) -> T) -> Result<T, AppError> {
        let mut data = self
            .data
            .lock()
            .map_err(|_| AppError::new("internal", "state lock poisoned"))?;
        if data.version > VERSION {
            return Err(AppError::new(
                "state_newer",
                "desktop.json was written by a newer version of the app; it isn't changed",
            ));
        }
        let mut next = data.clone();
        let out = change(&mut next);
        if next != *data {
            if let Some(path) = &self.path {
                write(path, &next)?;
            }
            *data = next;
        }
        Ok(out)
    }
}

struct Loaded {
    data: StateFile,
    /// It has settings this version of the app no longer keeps.
    stale: bool,
}

/// Settings the app no longer keeps, under `settings.reviews`.
const DROPPED_REVIEW_SETTINGS: &[&str] = &["taskTemplate"];

fn load(path: &Path) -> Option<Loaded> {
    let bytes = std::fs::read(path).ok()?;
    let value: serde_json::Value = serde_json::from_slice(&bytes).ok()?;
    let stale = value
        .pointer("/settings/reviews")
        .and_then(serde_json::Value::as_object)
        .is_some_and(|r| DROPPED_REVIEW_SETTINGS.iter().any(|k| r.contains_key(*k)));
    let mut data: StateFile = serde_json::from_value(value).ok()?;
    tidy_added(&mut data.reviews.added);
    Some(Loaded { data, stale })
}

/// Drops entries that name nothing, and makes each `pr` agree with its entry:
/// the URL shown is always the one `ws` built.
fn tidy_added(added: &mut Vec<AddedPr>) {
    added.retain(|a| !a.repo.is_empty() && !a.url.is_empty());
    for entry in added {
        entry.pr.url.clone_from(&entry.url);
        entry.pr.number = entry.number;
    }
}

/// Writes a temp file beside `path` and renames it into place, so a crash
/// leaves the old file or the new one.
fn write(path: &Path, data: &StateFile) -> Result<(), AppError> {
    let fail = |e: std::io::Error| {
        AppError::new(
            "state_write_failed",
            format!("writing {}: {e}", path.display()),
        )
    };
    if let Some(dir) = path.parent() {
        std::fs::create_dir_all(dir).map_err(fail)?;
    }
    let tmp = path.with_extension("json.tmp");
    let bytes =
        serde_json::to_vec_pretty(data).map_err(|e| AppError::new("internal", e.to_string()))?;
    std::fs::write(&tmp, bytes).map_err(fail)?;
    std::fs::rename(&tmp, path).map_err(fail)
}

#[cfg(test)]
mod tests {
    use super::*;

    const REPO: &str = "github.com/bobcob7/buff-bear";

    fn temp_store() -> (tempfile::TempDir, Store) {
        let dir = tempfile::tempdir().unwrap();
        let store = Store::open(Some(dir.path().join("app").join(FILE_NAME)));
        (dir, store)
    }

    fn pr(number: u64, head: &str) -> PrHead {
        PrHead {
            repo: REPO.to_string(),
            number,
            head: head.to_string(),
        }
    }

    #[test]
    fn missing_file_gives_defaults() {
        let (_dir, store) = temp_store();
        assert_eq!(store.get(), StateFile::default());
    }

    #[test]
    fn missing_keys_take_defaults() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        std::fs::write(
            &path,
            r#"{"version":1,"settings":{"reviews":{"skipDrafts":false}}}"#,
        )
        .unwrap();
        let data = Store::open(Some(path)).get();
        assert!(!data.settings.reviews.skip_drafts);
        assert_eq!(data.settings.reviews.check_interval_minutes, 5);
    }

    #[test]
    fn unreadable_file_gives_defaults() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        std::fs::write(&path, "{not json").unwrap();
        assert_eq!(Store::open(Some(path)).get(), StateFile::default());
    }

    #[test]
    fn update_writes_file_that_reopens_the_same() {
        let (dir, store) = temp_store();
        store.update(|d| d.reviews.dismiss(pr(40, "abc"))).unwrap();
        let path = dir.path().join("app").join(FILE_NAME);
        assert_eq!(Store::open(Some(path)).get(), store.get());
        assert!(!dir.path().join("app").join("desktop.json.tmp").exists());
    }

    #[test]
    fn update_refuses_to_write_newer_version() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        std::fs::write(&path, r#"{"version":2}"#).unwrap();
        let store = Store::open(Some(path.clone()));
        let err = store
            .update(|d| d.settings.reviews.skip_mine = false)
            .unwrap_err();
        assert_eq!(err.code, "state_newer");
        assert_eq!(std::fs::read_to_string(path).unwrap(), r#"{"version":2}"#);
    }

    #[test]
    fn failed_write_keeps_old_value() {
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(dir.path().join("file"), "").unwrap();
        let store = Store::open(Some(dir.path().join("file").join(FILE_NAME)));
        let result = store.update(|d| d.settings.reviews.skip_mine = false);
        assert_eq!(result.unwrap_err().code, "state_write_failed");
        assert!(store.get().settings.reviews.skip_mine);
    }

    #[test]
    fn repo_watch_environment_round_trips() {
        let mut state = ReviewsState::default();
        state.set_watch(
            REPO,
            RepoWatch {
                watch: true,
                auto_review: true,
                environment: Some("linux-server".to_string()),
            },
        );
        let json = serde_json::to_string(&state).unwrap();
        assert!(json.contains(r#""environment":"linux-server""#), "{json}");
        let back: ReviewsState = serde_json::from_str(&json).unwrap();
        assert_eq!(
            back.watch(REPO).environment.as_deref(),
            Some("linux-server")
        );
    }

    #[test]
    fn old_desktop_json_has_no_environment() {
        let old = r#"{"repos":{"github.com/bobcob7/buff-bear":{"watch":true,"autoReview":false}},"dismissed":[],"autoStarted":[]}"#;
        let state: ReviewsState = serde_json::from_str(old).unwrap();
        assert_eq!(state.watch(REPO).environment, None);
        assert_eq!(serde_json::to_string(&state).unwrap(), old);
    }

    #[test]
    fn auto_review_needs_watch() {
        let mut state = ReviewsState::default();
        state.set_watch(
            REPO,
            RepoWatch {
                watch: false,
                auto_review: true,
                ..RepoWatch::default()
            },
        );
        assert_eq!(state.watch(REPO), RepoWatch::default());
        assert!(state.repos.is_empty());
    }

    #[test]
    fn dismissal_is_per_head() {
        let mut state = ReviewsState::default();
        state.dismiss(pr(40, "abc"));
        assert!(state.is_dismissed(REPO, 40, "abc"));
        assert!(!state.is_dismissed(REPO, 40, "def"));
    }

    #[test]
    fn restore_removes_dismissal() {
        let mut state = ReviewsState::default();
        state.dismiss(pr(40, "abc"));
        state.restore(REPO, 40);
        assert!(state.dismissed.is_empty());
    }

    #[test]
    fn prune_drops_closed_and_pushed_pull_requests_of_that_repo_only() {
        let mut state = ReviewsState::default();
        state.dismiss(pr(1, "a"));
        state.dismiss(pr(2, "b"));
        state.dismiss(pr(3, "c"));
        state.dismiss(PrHead {
            repo: "github.com/o/other".to_string(),
            number: 9,
            head: "z".to_string(),
        });
        state.prune(REPO, &[(1, "a"), (2, "moved")]);
        let left: Vec<_> = state.dismissed.iter().map(|d| d.number).collect();
        assert_eq!(left, [1, 9]);
    }

    fn added(number: u64, added_at_ms: i64) -> AddedPr {
        AddedPr {
            repo: REPO.to_string(),
            number,
            url: format!("https://github.com/bobcob7/buff-bear/pull/{number}"),
            added_at_ms,
            pr: PullRequest {
                number,
                url: format!("https://github.com/bobcob7/buff-bear/pull/{number}"),
                head_ref_oid: "abc".to_string(),
                ..PullRequest::default()
            },
            ..AddedPr::default()
        }
    }

    /// A full list, added at 100, 101 and so on.
    fn full() -> ReviewsState {
        let mut state = ReviewsState::default();
        for n in 1..=50 {
            state
                .put_added(added(n, 99 + i64::try_from(n).unwrap()))
                .unwrap();
        }
        state
    }

    #[test]
    fn put_added_replaces_the_same_pull_request() {
        let mut state = full();
        state.put_added(added(7, 900)).unwrap();
        assert_eq!(state.added.len(), MAX_ADDED);
        assert_eq!(state.added(REPO, 7).unwrap().added_at_ms, 900);
    }

    #[test]
    fn full_list_drops_the_oldest_dismissed_first() {
        let mut state = full();
        state.added[2].state = PrState::Merged;
        state.dismiss(pr(30, "abc"));
        state.dismiss(pr(20, "abc"));
        state.put_added(added(51, 900)).unwrap();
        assert!(state.added(REPO, 20).is_none());
        assert!(state.added(REPO, 30).is_some() && state.added(REPO, 3).is_some());
        assert!(!state.is_dismissed(REPO, 20, "abc"));
        assert!(state.added(REPO, 51).is_some());
        assert_eq!(state.added.len(), MAX_ADDED);
    }

    #[test]
    fn full_list_then_drops_the_oldest_merged_or_closed() {
        let mut state = full();
        state.added[8].state = PrState::Merged;
        state.added[4].state = PrState::Closed;
        state.dismiss(pr(5, "older"));
        state.put_added(added(51, 900)).unwrap();
        assert!(state.added(REPO, 5).is_none());
        assert!(state.added(REPO, 9).is_some());
        assert!(state.dismissed.is_empty(), "its dismissal goes with it");
    }

    #[test]
    fn full_list_of_open_pull_requests_refuses_another() {
        let mut state = full();
        let before = state.clone();
        let err = state.put_added(added(51, 900)).unwrap_err();
        assert_eq!(err.code, "too_many_added");
        assert_eq!(state, before);
    }

    #[test]
    fn dropping_an_entry_of_a_watched_repo_keeps_its_dismissal() {
        let mut state = full();
        state.set_watch(
            REPO,
            RepoWatch {
                watch: true,
                ..RepoWatch::default()
            },
        );
        state.dismiss(pr(20, "abc"));
        state.put_added(added(51, 900)).unwrap();
        assert!(state.added(REPO, 20).is_none());
        assert!(state.is_dismissed(REPO, 20, "abc"));
    }

    #[test]
    fn prune_keeps_dismissals_of_added_pull_requests() {
        let mut state = ReviewsState::default();
        state.put_added(added(1, 1)).unwrap();
        state.dismiss(pr(1, "abc"));
        state.dismiss(pr(2, "abc"));
        state.prune(REPO, &[]);
        let left: Vec<_> = state.dismissed.iter().map(|d| d.number).collect();
        assert_eq!(left, [1]);
    }

    fn open_with_added(added: &str) -> StateFile {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        let raw = format!(
            r#"{{"version":1,"settings":{{"reviews":{{"skipDrafts":false}}}},"reviews":{{"added":{added}}}}}"#
        );
        std::fs::write(&path, raw).unwrap();
        Store::open(Some(path)).get()
    }

    #[test]
    fn broken_added_entries_are_dropped_without_resetting_the_file() {
        let data = open_with_added(
            r#"[{"repo":"github.com/o/r","number":"one","url":"u"},
                {"repo":"github.com/o/r","number":2,"url":"u","forge":"gitlab"},
                null, 5,
                {"repo":"","number":3,"url":"u"},
                {"repo":"github.com/o/r","number":4},
                {"repo":"github.com/o/r","number":5,"url":"https://github.com/o/r/pull/5","pr":{"title":7}},
                {"repo":"github.com/o/r","number":6,"url":"https://github.com/o/r/pull/6","pr":null}]"#,
        );
        assert!(!data.settings.reviews.skip_drafts);
        let numbers: Vec<_> = data.reviews.added.iter().map(|a| a.number).collect();
        assert_eq!(numbers, [5, 6]);
        let broken = &data.reviews.added[0].pr;
        assert_eq!((broken.number, broken.title.as_str()), (5, ""));
        assert_eq!(broken.url, "https://github.com/o/r/pull/5");
    }

    #[test]
    fn added_that_is_not_a_list_is_empty() {
        for raw in [r#"{"a":1}"#, "null", "3"] {
            let data = open_with_added(raw);
            assert!(!data.settings.reviews.skip_drafts, "{raw}");
            assert!(data.reviews.added.is_empty(), "{raw}");
        }
    }

    #[test]
    fn loaded_pull_request_takes_the_entry_url_and_number() {
        let mut entry = added(5, 1);
        entry.pr.url = "https://evil.example/x".to_string();
        entry.pr.number = 9;
        let data = open_with_added(&serde_json::to_string(&[&entry]).unwrap());
        let pr = &data.reviews.added[0].pr;
        assert_eq!((pr.url.as_str(), pr.number), (entry.url.as_str(), 5));
        assert_eq!(pr.head_ref_oid, "abc");
    }

    #[test]
    fn added_pull_request_is_there_after_reopening() {
        let (dir, store) = temp_store();
        let mut entry = added(5, 1);
        entry.environment = Some("linux-server".to_string());
        entry.forge = ForgeKind::Forgejo;
        entry.state = PrState::Closed;
        store
            .update(|d| d.reviews.put_added(entry.clone()))
            .unwrap()
            .unwrap();
        let reopened = Store::open(Some(dir.path().join("app").join(FILE_NAME))).get();
        assert_eq!(reopened.reviews.added, [entry]);
    }

    #[test]
    fn task_template_is_dropped_from_the_file_on_load() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        std::fs::write(
            &path,
            r#"{"version":1,"settings":{"reviews":{"skipDrafts":false,"taskTemplate":"Review {repo}"}}}"#,
        )
        .unwrap();
        let store = Store::open(Some(path.clone()));
        assert!(!store.get().settings.reviews.skip_drafts);
        let written = std::fs::read_to_string(path).unwrap();
        assert!(!written.contains("taskTemplate"), "{written}");
        assert!(written.contains(r#""skipDrafts": false"#), "{written}");
    }

    #[test]
    fn file_without_dropped_settings_is_not_rewritten() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        let raw = r#"{"version":1,"settings":{"reviews":{"skipDrafts":false}}}"#;
        std::fs::write(&path, raw).unwrap();
        Store::open(Some(path.clone()));
        assert_eq!(std::fs::read_to_string(path).unwrap(), raw);
    }

    #[test]
    fn profile_settings_round_trip_in_camel_case_json() {
        let mut settings = ReviewSettings::default();
        settings.profiles.insert(
            "go".to_string(),
            ProfileSetting {
                runs: Runs::Auto,
                model: "sonnet".to_string(),
            },
        );
        let json = serde_json::to_value(&settings).unwrap();
        assert_eq!(json["profiles"]["go"]["runs"], "auto");
        assert_eq!(json["profiles"]["go"]["model"], "sonnet");
        assert!(json.get("taskTemplate").is_none());
        let back: ReviewSettings = serde_json::from_value(json).unwrap();
        assert_eq!(back, settings);
    }

    #[test]
    fn validate_rejects_bad_profile_name_or_model() {
        let mut settings = ReviewSettings::default();
        settings.profiles.insert(
            "Go".to_string(),
            ProfileSetting {
                runs: Runs::Always,
                model: String::new(),
            },
        );
        assert_eq!(settings.validate().unwrap_err().code, "setting_invalid");
        let mut settings = ReviewSettings::default();
        settings.profiles.insert(
            "go".to_string(),
            ProfileSetting {
                runs: Runs::Always,
                model: "claude opus".to_string(),
            },
        );
        assert_eq!(settings.validate().unwrap_err().code, "setting_invalid");
    }

    #[test]
    fn validate_accepts_typed_model_id() {
        let mut settings = ReviewSettings::default();
        settings.profiles.insert(
            "security".to_string(),
            ProfileSetting {
                runs: Runs::Always,
                model: "us.anthropic.claude-opus-5-5-v1:0".to_string(),
            },
        );
        assert!(settings.validate().is_ok());
    }

    #[test]
    fn settings_without_ask_model_default_to_sonnet() {
        let settings: ReviewSettings = serde_json::from_str(r#"{"skipDrafts":false}"#).unwrap();
        assert_eq!(settings.ask_model, "sonnet");
        assert!(!settings.skip_drafts);
    }

    #[test]
    fn validate_rejects_an_ask_model_with_a_space() {
        let settings = ReviewSettings {
            ask_model: "claude opus".to_string(),
            ..ReviewSettings::default()
        };
        assert_eq!(settings.validate().unwrap_err().code, "setting_invalid");
    }

    #[test]
    fn validate_rejects_zero_interval() {
        let settings = ReviewSettings {
            check_interval_minutes: 0,
            ..ReviewSettings::default()
        };
        assert_eq!(settings.validate().unwrap_err().code, "setting_invalid");
    }

    #[test]
    fn notifications_default_to_all_on() {
        let notifications = Settings::default().notifications;
        assert!(notifications.enabled);
        assert!(notifications.needs_input);
        assert!(notifications.done);
    }

    #[test]
    fn file_without_notifications_opens_with_them_on() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        std::fs::write(
            &path,
            r#"{"version":1,"settings":{"reviews":{"skipDrafts":false}}}"#,
        )
        .unwrap();
        let data = Store::open(Some(path)).get();
        assert_eq!(data.settings.notifications, NotificationSettings::default());
        assert!(!data.settings.reviews.skip_drafts);
    }

    #[test]
    fn partial_notifications_keep_other_keys_on() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        std::fs::write(
            &path,
            r#"{"version":1,"settings":{"notifications":{"done":false}}}"#,
        )
        .unwrap();
        let data = Store::open(Some(path)).get();
        assert!(data.settings.notifications.enabled);
        assert!(data.settings.notifications.needs_input);
        assert!(!data.settings.notifications.done);
        assert_eq!(data.settings.reviews, ReviewSettings::default());
    }

    #[test]
    fn notifications_serialize_in_camel_case_and_round_trip() {
        let notifications = NotificationSettings {
            enabled: false,
            needs_input: true,
            done: false,
        };
        let json = serde_json::to_value(notifications).unwrap();
        assert_eq!(
            json,
            serde_json::json!({"enabled": false, "needsInput": true, "done": false})
        );
        let back: NotificationSettings = serde_json::from_value(json).unwrap();
        assert_eq!(back, notifications);
    }

    #[test]
    fn update_notifications_writes_file_that_reopens_the_same() {
        let (dir, store) = temp_store();
        store
            .update(|d| d.settings.notifications.done = false)
            .unwrap();
        let path = dir.path().join("app").join(FILE_NAME);
        let reopened = Store::open(Some(path)).get();
        assert!(!reopened.settings.notifications.done);
        assert_eq!(reopened, store.get());
    }

    #[test]
    fn file_without_open_settings_opens_with_empty_commands() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        let raw = r#"{"version":1,"settings":{"reviews":{"skipDrafts":false}}}"#;
        std::fs::write(&path, raw).unwrap();
        let data = Store::open(Some(path.clone())).get();
        assert_eq!(data.settings.open, OpenSettings::default());
        assert_eq!(std::fs::read_to_string(path).unwrap(), raw);
    }

    #[test]
    fn open_settings_serialize_in_camel_case_and_round_trip() {
        let raw = r#"{"fileManager":"open -R","editor":"zed"}"#;
        let open: OpenSettings = serde_json::from_str(raw).unwrap();
        assert_eq!(open.file_manager, "open -R");
        assert_eq!(open.editor, "zed");
        let json = serde_json::to_value(&open).unwrap();
        assert_eq!(
            json,
            serde_json::from_str::<serde_json::Value>(raw).unwrap()
        );
    }

    #[test]
    fn partial_open_settings_keep_the_other_key_empty() {
        let settings: Settings = serde_json::from_str(r#"{"open":{"editor":"zed"}}"#).unwrap();
        assert_eq!(settings.open.file_manager, "");
        assert_eq!(settings.open.editor, "zed");
    }

    #[test]
    fn file_without_forges_loads_defaults() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join(FILE_NAME);
        std::fs::write(
            &path,
            r#"{"version":1,"settings":{"reviews":{"skipDrafts":false}}}"#,
        )
        .unwrap();
        let data = Store::open(Some(path)).get();
        assert_eq!(data.settings.forges, ForgeSettings::default());
    }

    #[test]
    fn legacy_forges_still_load() {
        let forges: ForgeSettings =
            serde_json::from_str(r#"{"hosts":{"git.example.com":{"kind":"forgejo"}}}"#).unwrap();
        assert_eq!(
            forges.hosts.into_iter().collect::<Vec<_>>(),
            vec![(
                "git.example.com".to_string(),
                ForgeHost {
                    kind: ForgeChoice::Forgejo
                }
            )]
        );
    }

    #[test]
    fn forges_serialize_as_in_reference() {
        let forges = ForgeSettings {
            hosts: BTreeMap::from([(
                "git.example.com".to_string(),
                ForgeHost {
                    kind: ForgeChoice::Forgejo,
                },
            )]),
        };
        assert_eq!(
            serde_json::to_value(&forges).unwrap(),
            serde_json::json!({"hosts": {"git.example.com": {"kind": "forgejo"}}})
        );
    }
}
