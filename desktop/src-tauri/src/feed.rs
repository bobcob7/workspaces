//! The person's feed (ADR 0102): one `ws message feed` long-poll for every
//! workspace on this machine, and which of its items are new enough to alert.

use crate::commands::AppState;
use crate::ipc::State;
use crate::mail::Pace;
use crate::runner::{AppError, Runner};
use crate::tray::attention::{truncate, Attention, Event};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::{BTreeMap, BTreeSet, VecDeque};
use std::path::{Path, PathBuf};
use std::sync::{Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

/// The event that tells the apps to read the feed again.
pub const EVENT: &str = "feed";
/// The file in the app's data folder that keeps what has been seen.
pub const FILE_NAME: &str = "feed-seen.json";
/// How many ids `Seen` keeps.
const SEEN_MAX: usize = 500;
/// The most `ws` may print in one call.
const OUTPUT_MAX: usize = 16 * 1024 * 1024;
/// The longest name or title a notification takes, in characters.
const TEXT_MAX: usize = 200;
/// The longest version `ws` takes back.
const VERSION_MAX: usize = 64;

/// One item of `ws message feed --json` (design section 8).
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default, rename_all(serialize = "camelCase"))]
pub struct FeedItem {
    pub id: String,
    pub workspace: String,
    pub workspace_name: String,
    /// The loop's name, for `loop_blocked`; "" otherwise.
    #[serde(rename = "loop")]
    pub loop_name: String,
    /// The parent workspace's name, for `via` "child"; "" otherwise.
    pub parent_name: String,
    #[serde(rename = "type")]
    pub kind: String,
    pub via: String,
    pub title: String,
    pub body: String,
    pub truncated: bool,
    pub options: Vec<String>,
    pub quiet: bool,
    pub open: bool,
    pub closed: Option<String>,
    pub created_at: String,
    pub closed_at: Option<String>,
    pub answer: Option<Value>,
    pub blocked: Option<Value>,
    pub untrusted: Option<Value>,
    /// "claude", "claude-headless" or "ws"; "" from an older `ws`.
    pub runner: String,
    /// The agent has exited and can't be started again.
    pub agent_ended: bool,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
pub struct Feed {
    pub version: String,
    pub items: Vec<FeedItem>,
}

/// The ids that have alerted or were there before, oldest first.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Seen(VecDeque<String>);

impl Seen {
    /// Every open item of `feed`, for the first run ever.
    fn all(feed: &Feed) -> Seen {
        let open = feed.items.iter().filter(|item| item.open);
        Seen::default().with(open.map(|item| item.id.as_str()).take(SEEN_MAX))
    }

    /// These ids and `current`, which are the last to be forgotten.
    fn with<'a>(&self, current: impl Iterator<Item = &'a str>) -> Seen {
        let current: Vec<&str> = current.collect();
        let kept: BTreeSet<&str> = current.iter().copied().collect();
        let mut ids: VecDeque<String> = self
            .0
            .iter()
            .filter(|id| !kept.contains(id.as_str()))
            .cloned()
            .collect();
        ids.extend(current.iter().rev().map(|id| id.to_string()));
        let excess = ids.len().saturating_sub(SEEN_MAX);
        ids.drain(..excess);
        Seen(ids)
    }

    /// None when the file is missing, empty or broken.
    fn load(path: &Path) -> Option<Seen> {
        serde_json::from_slice(&std::fs::read(path).ok()?).ok()
    }

    fn save(&self, path: &Path) -> std::io::Result<()> {
        if let Some(dir) = path.parent() {
            std::fs::create_dir_all(dir)?;
        }
        let tmp = path.with_extension("json.tmp");
        let mut options = std::fs::OpenOptions::new();
        options.write(true).create(true).truncate(true);
        #[cfg(unix)]
        std::os::unix::fs::OpenOptionsExt::mode(&mut options, 0o600);
        std::io::Write::write_all(&mut options.open(&tmp)?, &serde_json::to_vec(self)?)?;
        std::fs::rename(&tmp, path)
    }
}

/// The next `Seen`, and an event for each open item that isn't quiet and
/// hasn't been seen.
pub fn step(seen: &Seen, feed: &Feed) -> (Seen, Vec<Event>) {
    let known: BTreeSet<&str> = seen.0.iter().map(String::as_str).collect();
    let mut current = Vec::new();
    let mut events = Vec::new();
    let open = feed.items.iter().filter(|item| item.open);
    for (item, attention) in open
        .filter_map(|item| Some((item, attention(item)?)))
        .take(SEEN_MAX)
    {
        if !known.contains(item.id.as_str()) {
            if item.quiet {
                continue;
            }
            events.push(event(item, attention));
        }
        current.push(item.id.as_str());
    }
    (seen.with(current.into_iter()), events)
}

/// What an item asks of the person; None for a type this app doesn't know.
fn attention(item: &FeedItem) -> Option<Attention> {
    Some(match item.kind.as_str() {
        // Without the parent's name, the child is named as the one asking.
        "question" if item.via == "child" && !clean(&item.parent_name).is_empty() => {
            Attention::ChildAsks
        }
        "question" => Attention::Asks,
        "approval" => Attention::NeedsInput,
        "message" => Attention::Told,
        "loop_blocked" => Attention::LoopItem,
        "blocked_action" => Attention::ActionBlocked,
        "untrusted" => Attention::Untrusted,
        _ => return None,
    })
}

/// The event of an item, keyed by its workspace id: the key of a local entry.
fn event(item: &FeedItem, attention: Attention) -> Event {
    let named = match attention {
        Attention::LoopItem => &item.loop_name,
        Attention::ChildAsks => &item.parent_name,
        _ => &item.workspace_name,
    };
    let name = [named, &item.workspace_name, &item.workspace]
        .into_iter()
        .map(|text| clean(text))
        .find(|text| !text.is_empty())
        .unwrap_or_default();
    Event {
        key: item.workspace.clone(),
        name,
        snippet: clean(&item.title),
        attention,
        item: Some(item.id.clone()),
    }
}

/// The event that says the feed can't be read, so no item will alert.
fn unreadable_event() -> Event {
    Event {
        key: String::new(),
        name: "Inbox".to_string(),
        snippet: String::new(),
        attention: Attention::FeedUnreadable,
        item: Some("feed-unreadable".to_string()),
    }
}

/// The workspaces with an open question, whose agents' own "needs input" and
/// "done" would alert a second time. A quiet question never alerts, so it
/// stands in for nothing.
pub fn asking(feed: &Feed) -> BTreeSet<String> {
    feed.items
        .iter()
        .filter(|item| item.open && !item.quiet && item.kind == "question")
        .map(|item| item.workspace.clone())
        .collect()
}

/// The workspaces of the loop runs whose block the feed alerts on, read since or
/// not; the listing's own alert for one would be a second. Each has when its
/// newest item was made (ms since the epoch, None when unparseable), for the
/// caller to tell that item from an earlier block's. A quiet item never alerts,
/// so it stands in for nothing.
pub fn blocked_runs(feed: &Feed) -> BTreeMap<String, Option<i64>> {
    let mut runs = BTreeMap::new();
    for item in &feed.items {
        if item.quiet || item.kind != "loop_blocked" {
            continue;
        }
        let made = crate::stats::time::parse_utc_ms(&item.created_at);
        let newest = runs.entry(item.workspace.clone()).or_insert(made);
        *newest = made.max(*newest);
    }
    runs
}

/// `text` without control characters, cut to TEXT_MAX.
fn clean(text: &str) -> String {
    let plain: String = text
        .chars()
        .map(|c| if c.is_whitespace() { ' ' } else { c })
        .filter(|c| !c.is_control())
        .collect();
    truncate(plain.trim(), TEXT_MAX)
}

/// How the watcher waits: after a failure, and between calls that return at
/// once with nothing new.
#[derive(Debug, Clone, Copy)]
struct Timing {
    retry: Duration,
    /// How long one call may take before `ws` is stopped.
    call: Duration,
    pace: Pace,
}

const TIMING: Timing = Timing {
    retry: Duration::from_secs(30),
    call: Duration::from_secs(60),
    pace: Pace::DEFAULT,
};

/// What one call of the watcher gave.
pub enum Answer<'a> {
    /// The feed, and the events of its new items.
    Feed(&'a Feed, &'a [Event]),
    /// The call failed; the watcher waits before the next one.
    Offline {
        /// What to alert: that the feed can't be read, or nothing.
        events: &'a [Event],
        /// `ws` answered, and the answer couldn't be read.
        unreadable: bool,
    },
    /// This `ws` has no feed; the watcher has stopped and nothing follows.
    Stopped,
}

impl Answer<'_> {
    /// What to alert for this answer.
    pub fn events(&self) -> &[Event] {
        match self {
            Answer::Feed(_, events) | Answer::Offline { events, .. } => events,
            Answer::Stopped => &[],
        }
    }
}

/// Runs until `publish` returns false, or `ws` turns out to have no feed.
/// `publish` gets every answer, and every failure. The first failure to read an
/// answer, until a later one is read, carries an event saying so.
pub async fn watch_forever(
    runner: Runner,
    seen_file: Option<PathBuf>,
    publish: impl FnMut(Answer) -> bool,
) {
    watch(runner, seen_file, TIMING, publish).await
}

async fn watch(
    runner: Runner,
    seen_file: Option<PathBuf>,
    timing: Timing,
    mut publish: impl FnMut(Answer) -> bool,
) {
    let mut seen = seen_file.as_deref().and_then(Seen::load);
    let mut version = String::new();
    let mut quick = 0u32;
    let mut told_unreadable = false;
    loop {
        let started = Instant::now();
        let feed = match fetch(&runner, &version, timing.call).await {
            Ok(feed) => feed,
            Err(err) if has_no_feed(&err) => {
                eprintln!(
                    "feed: this `ws` has no feed, not watching it: {}",
                    err.message
                );
                publish(Answer::Stopped);
                return;
            }
            Err(err) => {
                eprintln!("feed: watching failed: {}: {}", err.code, err.message);
                let unreadable = err.code == "unexpected_output";
                let tell = unreadable && !told_unreadable;
                told_unreadable |= tell;
                let events: Vec<Event> = tell.then(unreadable_event).into_iter().collect();
                if !publish(Answer::Offline {
                    events: &events,
                    unreadable,
                }) {
                    return;
                }
                // Without a version the next call returns at once, so the
                // recovery shows without waiting out a long-poll.
                version.clear();
                tokio::time::sleep(timing.retry).await;
                continue;
            }
        };
        told_unreadable = false;
        // With nothing to compare to, this is the first run: nothing is new.
        let (next, events) = match &seen {
            Some(seen) => step(seen, &feed),
            None => (Seen::all(&feed), Vec::new()),
        };
        if !publish(Answer::Feed(&feed, &events)) {
            return;
        }
        if seen.as_ref() != Some(&next) {
            if let Some(Err(err)) = seen_file.as_deref().map(|path| next.save(path)) {
                eprintln!("feed: saving what was seen failed: {err}");
            }
            seen = Some(next);
        }
        if feed.version == version && started.elapsed() < timing.pace.min_call {
            quick = quick.saturating_add(1);
            tokio::time::sleep(timing.pace.pause(quick)).await;
        } else {
            quick = 0;
        }
        version = feed.version;
    }
}

/// True for the error of a `ws` from before `ws message feed`: cobra doesn't
/// know the command, or its flags.
fn has_no_feed(err: &AppError) -> bool {
    [
        "unknown command",
        "unknown flag: --wait",
        "unknown flag: --version",
    ]
    .iter()
    .any(|text| err.message.contains(text))
}

fn feed_args(version: &str) -> Vec<String> {
    let mut args: Vec<String> = ["message", "feed", "--json", "--wait=25s"]
        .map(str::to_string)
        .to_vec();
    if !version.is_empty() && version.len() <= VERSION_MAX {
        args.push(format!("--version={version}"));
    }
    args
}

/// One `ws message feed` call.
async fn fetch(runner: &Runner, version: &str, limit: Duration) -> Result<Feed, AppError> {
    runner
        .ws_json_capped(&feed_args(version), limit, OUTPUT_MAX)
        .await
}

/// The longest answer `ws message reply` takes, in bytes.
const ANSWER_MAX: usize = 32 * 1024;

/// The feed as the apps show it: the last snapshot.
#[derive(Debug, Clone, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct FeedState {
    /// "loading" until the first answer, then "ready"; "offline" while the
    /// watcher waits after a failure; "unsupported" when this `ws` has no
    /// feed, so the watcher has stopped.
    pub status: &'static str,
    pub items: Vec<FeedItem>,
}

/// The last feed taken in, shared by the watcher and the commands.
#[derive(Debug, Default)]
pub struct FeedStore {
    inner: Mutex<Stored>,
}

#[derive(Debug, Default)]
struct Stored {
    feed: Option<Feed>,
    /// The feed the watcher last announced.
    announced: Option<Feed>,
    offline: bool,
    stopped: bool,
    /// Counts the feeds stored, so a read that another one overtook is dropped.
    generation: u64,
}

impl Stored {
    fn keep(&mut self, feed: &Feed) {
        self.feed = Some(feed.clone());
        self.generation += 1;
    }
}

impl FeedStore {
    fn lock(&self) -> MutexGuard<'_, Stored> {
        self.inner.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Takes an answer of the watcher, and returns whether the apps have
    /// something new to read.
    pub fn observe(&self, answer: &Answer) -> bool {
        let mut stored = self.lock();
        match answer {
            Answer::Feed(feed, _) => {
                let recovered = std::mem::take(&mut stored.offline);
                // A fresh read may have left the snapshot apart from what was
                // announced, so either one differing is a change.
                let changed = recovered
                    || stored.announced.as_ref() != Some(*feed)
                    || stored.feed.as_ref() != Some(*feed);
                stored.announced = Some((*feed).clone());
                stored.keep(feed);
                changed
            }
            Answer::Offline { .. } => !std::mem::replace(&mut stored.offline, true),
            Answer::Stopped => !std::mem::replace(&mut stored.stopped, true),
        }
    }

    /// Marks the start of a fresh read, for `keep_fresh`.
    fn generation(&self) -> u64 {
        self.lock().generation
    }

    /// Keeps a feed the app asked for, unless another was stored since the read
    /// began at `since`: the two have no order, and the watcher's next call
    /// brings the latest. It isn't announced; the watcher's answer does that.
    fn keep_fresh(&self, feed: &Feed, since: u64) {
        let mut stored = self.lock();
        if stored.generation == since {
            stored.keep(feed);
        }
    }

    /// The last feed taken in, or None before the first answer.
    fn snapshot(&self) -> Option<Feed> {
        self.lock().feed.clone()
    }

    /// What the apps show.
    pub fn state(&self) -> FeedState {
        let stored = self.lock();
        let status = if stored.stopped {
            "unsupported"
        } else if stored.offline {
            "offline"
        } else if stored.feed.is_some() {
            "ready"
        } else {
            "loading"
        };
        let items = stored.feed.as_ref().map(|feed| feed.items.clone());
        FeedState {
            status,
            items: items.unwrap_or_default(),
        }
    }
}

/// True for an id `ws` makes: `m-` and 26 characters of `0-9A-Z`
/// (internal/mail/id.go). Anything else never reaches `ws`.
pub fn valid_id(id: &str) -> bool {
    id.len() == 28
        && id.starts_with("m-")
        && id[2..]
            .bytes()
            .all(|b| b.is_ascii_digit() || b.is_ascii_uppercase())
}

fn bad_id() -> AppError {
    AppError::new("bad_args", "not a feed item id")
}

fn args(parts: &[&str]) -> Vec<String> {
    parts.iter().map(|part| part.to_string()).collect()
}

/// One item (`ws message item`).
pub async fn fetch_item(runner: &Runner, id: &str) -> Result<FeedItem, AppError> {
    if !valid_id(id) {
        return Err(bad_id());
    }
    runner
        .ws_json_as_given(&args(&["message", "--json", "item", id]))
        .await
}

/// Types `text` as the answer to a question (`ws message reply`, the text on
/// stdin), then takes the feed at once.
pub async fn send_answer(
    runner: &Runner,
    store: &FeedStore,
    id: &str,
    text: &str,
) -> Result<Value, AppError> {
    if !valid_id(id) {
        return Err(bad_id());
    }
    if text.trim().is_empty() || text.len() > ANSWER_MAX {
        return Err(AppError::new(
            "bad_args",
            "an answer is 1 to 32 KiB of text",
        ));
    }
    let argv = args(&["message", "--json", "reply", id, "--file", "-"]);
    let reply = runner
        .ws_json_with_input(&argv, Some(text.as_bytes()))
        .await?;
    refresh(runner, store).await;
    Ok(reply)
}

/// Marks items read (`ws message read`), then takes the feed at once. A
/// child's question isn't addressed to the person, and `ws` marks nothing when
/// given one, so those are left out.
pub async fn mark_read(
    runner: &Runner,
    store: &FeedStore,
    ids: &[String],
) -> Result<Value, AppError> {
    if ids.is_empty() || ids.iter().any(|id| !valid_id(id)) {
        return Err(bad_id());
    }
    let items = store.snapshot().unwrap_or_default().items;
    let child = |id: &str| {
        items
            .iter()
            .any(|item| item.id == id && item.via == "child")
    };
    let mine: Vec<String> = ids.iter().filter(|id| !child(id)).cloned().collect();
    if mine.is_empty() {
        return Ok(serde_json::json!({"marked": 0, "warnings": []}));
    }
    let mut argv = args(&["message", "--json", "read"]);
    argv.extend(mine);
    let outcome = runner.ws_json_as_given(&argv).await?;
    refresh(runner, store).await;
    Ok(outcome)
}

/// Approves a blocked action (`ws message allow`), then takes the feed at once.
/// `sha256` is the `command_sha256` the app got with the command it showed;
/// `ws` refuses it if it isn't that of the stored command.
pub async fn allow(
    runner: &Runner,
    store: &FeedStore,
    id: &str,
    sha256: &str,
) -> Result<Value, AppError> {
    if !valid_id(id) {
        return Err(bad_id());
    }
    if !valid_sha256(sha256) {
        return Err(AppError::new("bad_args", "not a command hash"));
    }
    let argv = args(&["message", "--json", "allow", id, "--sha256", sha256]);
    let outcome = runner.ws_json_as_given(&argv).await?;
    refresh(runner, store).await;
    Ok(outcome)
}

/// Whether `hash` is a SHA-256 as `ws` writes it: 64 lowercase hex digits.
fn valid_sha256(hash: &str) -> bool {
    hash.len() == 64 && hash.bytes().all(|b| matches!(b, b'0'..=b'9' | b'a'..=b'f'))
}

/// Takes the feed now, so the snapshot shows the change without waiting for
/// the long-poll. A failure is only logged: the long-poll brings it anyway.
async fn refresh(runner: &Runner, store: &FeedStore) {
    let since = store.generation();
    match fetch(runner, "", TIMING.call).await {
        Ok(feed) => store.keep_fresh(&feed, since),
        Err(err) => eprintln!("feed: refreshing failed: {}: {}", err.code, err.message),
    }
}

/// The watcher's last snapshot.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn feed_get(state: State<'_, AppState>) -> Result<FeedState, AppError> {
    Ok(state.feed.state())
}

/// One feed item, with its whole body (`ws message item`).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn feed_item(state: State<'_, AppState>, id: String) -> Result<FeedItem, AppError> {
    fetch_item(&state.runner, &id).await
}

/// Answers a question with `text` (`ws message reply`).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn feed_answer(
    state: State<'_, AppState>,
    id: String,
    text: String,
) -> Result<Value, AppError> {
    send_answer(&state.runner, &state.feed, &id, &text).await
}

/// Approves a blocked action (`ws message allow`).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn feed_allow(
    state: State<'_, AppState>,
    id: String,
    sha256: String,
) -> Result<Value, AppError> {
    allow(&state.runner, &state.feed, &id, &sha256).await
}

/// Marks feed items read (`ws message read`).
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn feed_read(state: State<'_, AppState>, ids: Vec<String>) -> Result<Value, AppError> {
    mark_read(&state.runner, &state.feed, &ids).await
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::test_support::{scripted_ws, ws_calls};

    fn item(id: &str, kind: &str) -> FeedItem {
        FeedItem {
            id: id.to_string(),
            workspace: "w1".to_string(),
            workspace_name: "Fix login".to_string(),
            kind: kind.to_string(),
            via: "person".to_string(),
            title: "Merge now?".to_string(),
            open: true,
            ..FeedItem::default()
        }
    }

    fn feed(items: Vec<FeedItem>) -> Feed {
        Feed {
            version: "v1".to_string(),
            items,
        }
    }

    fn ids(events: &[Event]) -> Vec<&str> {
        events.iter().filter_map(|e| e.item.as_deref()).collect()
    }

    #[test]
    fn step_raises_an_open_item_once() {
        let feed = feed(vec![item("m-1", "question")]);
        let (seen, events) = step(&Seen::default(), &feed);
        assert_eq!(
            events,
            vec![Event {
                key: "w1".to_string(),
                name: "Fix login".to_string(),
                snippet: "Merge now?".to_string(),
                attention: Attention::Asks,
                item: Some("m-1".to_string()),
            }]
        );
        assert!(step(&seen, &feed).1.is_empty());
    }

    #[test]
    fn blocked_runs_keeps_the_newest_time_whatever_the_order() {
        let at = |id: &str, created_at: &str| FeedItem {
            created_at: created_at.to_string(),
            ..item(id, "loop_blocked")
        };
        let runs = blocked_runs(&feed(vec![
            at("m-1", "2026-12-01T10:00:00Z"),
            at("m-2", "2026-12-08T10:00:00Z"),
            at("m-3", "2026-12-04T10:00:00Z"),
        ]));
        let newest = crate::stats::time::parse_utc_ms("2026-12-08T10:00:00Z");
        assert!(newest.is_some());
        assert_eq!(runs.get("w1"), Some(&newest));
    }

    #[test]
    fn the_runner_and_its_end_reach_the_app() {
        let read = |json: &str| {
            let item: FeedItem = serde_json::from_str(json).unwrap();
            serde_json::to_value(item).unwrap()
        };
        let ended = read(r#"{"id":"m-1","runner":"ws","agent_ended":true}"#);
        assert_eq!(ended["runner"], "ws");
        assert_eq!(ended["agentEnded"], true);
        let older = read(r#"{"id":"m-1"}"#);
        assert_eq!(older["runner"], "");
        assert_eq!(older["agentEnded"], false);
    }

    #[test]
    fn step_skips_quiet_closed_and_unknown_items() {
        let quiet = FeedItem {
            quiet: true,
            ..item("m-1", "question")
        };
        let closed = FeedItem {
            open: false,
            ..item("m-2", "question")
        };
        let items = vec![quiet, closed, item("m-3", "from_the_future")];
        let (seen, events) = step(&Seen::default(), &feed(items));
        assert!(events.is_empty());
        assert_eq!(seen, Seen::default());
    }

    #[test]
    fn step_maps_each_type() {
        let child = FeedItem {
            via: "child".to_string(),
            parent_name: "Parent".to_string(),
            ..item("m-1", "question")
        };
        let items = vec![
            child,
            item("m-2", "approval"),
            item("m-3", "message"),
            item("m-4", "loop_blocked"),
            item("m-5", "blocked_action"),
            item("m-6", "untrusted"),
        ];
        let got: Vec<Attention> = step(&Seen::default(), &feed(items))
            .1
            .iter()
            .map(|e| e.attention)
            .collect();
        assert_eq!(
            got,
            [
                Attention::ChildAsks,
                Attention::NeedsInput,
                Attention::Told,
                Attention::LoopItem,
                Attention::ActionBlocked,
                Attention::Untrusted,
            ]
        );
    }

    #[test]
    fn step_names_a_loop_item_and_a_childs_question_after_their_fields() {
        let items = r#"[
            {"id":"m-1","workspace":"w1","workspace_name":"run-7","type":"loop_blocked",
             "loop":"deps-bump","parent_name":"","open":true},
            {"id":"m-2","workspace":"w2","workspace_name":"t1-impl","type":"question",
             "via":"child","loop":"","parent_name":"Fix login","open":true}
        ]"#;
        let items: Vec<FeedItem> = serde_json::from_str(items).unwrap();
        let (_, events) = step(&Seen::default(), &feed(items));
        let got: Vec<(&str, Attention)> = events
            .iter()
            .map(|e| (e.name.as_str(), e.attention))
            .collect();
        assert_eq!(
            got,
            [
                ("deps-bump", Attention::LoopItem),
                ("Fix login", Attention::ChildAsks),
            ]
        );
        assert_eq!(events[1].key, "w2", "a tap opens the child");
    }

    #[test]
    fn step_without_the_new_fields_names_the_items_own_workspace() {
        let child = FeedItem {
            via: "child".to_string(),
            ..item("m-1", "question")
        };
        let items = vec![child, item("m-2", "loop_blocked")];
        let (_, events) = step(&Seen::default(), &feed(items));
        assert_eq!(events[0].attention, Attention::Asks);
        assert_eq!(events[0].name, "Fix login");
        assert_eq!(events[1].name, "Fix login");
    }

    #[test]
    fn names_and_titles_lose_control_characters_and_are_cut() {
        let hostile = FeedItem {
            workspace_name: "a\u{1b}[2J\nb\u{7}".to_string(),
            title: "é".repeat(300),
            ..item("m-1", "question")
        };
        let (_, events) = step(&Seen::default(), &feed(vec![hostile]));
        assert_eq!(events[0].name, "a[2J b");
        assert_eq!(events[0].snippet.chars().count(), TEXT_MAX);
    }

    #[test]
    fn seen_keeps_at_most_500_and_never_forgets_an_open_item() {
        let old: Vec<String> = (0..SEEN_MAX).map(|i| format!("old-{i}")).collect();
        let seen = Seen::default().with(old.iter().map(String::as_str));
        let open = feed(vec![item("old-499", "question"), item("new", "question")]);
        let (next, events) = step(&seen, &open);
        assert_eq!(ids(&events), ["new"]);
        assert_eq!(next.0.len(), SEEN_MAX);
        assert!(step(&next, &open).1.is_empty());
    }

    #[test]
    fn asking_names_the_workspaces_with_an_open_question() {
        let other = FeedItem {
            workspace: "w2".to_string(),
            ..item("m-2", "message")
        };
        let quiet = FeedItem {
            workspace: "w3".to_string(),
            quiet: true,
            ..item("m-3", "question")
        };
        let got = asking(&feed(vec![item("m-1", "question"), other, quiet]));
        assert_eq!(got, BTreeSet::from(["w1".to_string()]));
    }

    const QUICK: Timing = Timing {
        retry: Duration::from_millis(10),
        call: Duration::from_secs(10),
        pace: Pace {
            min_call: Duration::ZERO,
            base: Duration::ZERO,
            max: Duration::ZERO,
        },
    };

    /// A `ws` answer with the open questions `ids`.
    fn answer(version: &str, ids: &[&str]) -> String {
        let items: Vec<String> = ids
            .iter()
            .map(|id| {
                format!(
                    r#"{{"id":"{id}","workspace":"w1","type":"question","open":true,"new_field":1}}"#
                )
            })
            .collect();
        format!(
            r#"echo '{{"version":"{version}","items":[{}],"warnings":[]}}'"#,
            items.join(",")
        )
    }

    /// The ids of each answer's events, until `answers` have been published.
    async fn run(runner: Runner, file: &Path, answers: usize) -> Vec<Vec<String>> {
        let mut got = Vec::new();
        let publish = |answer: Answer| {
            if let Answer::Feed(_, events) = answer {
                got.push(ids(events).into_iter().map(str::to_string).collect());
            }
            got.len() < answers
        };
        watch(runner, Some(file.to_path_buf()), QUICK, publish).await;
        got
    }

    #[tokio::test]
    async fn the_first_run_is_silent_and_a_restart_repeats_nothing() {
        let data = tempfile::tempdir().unwrap();
        let file = data.path().join("new").join(FILE_NAME);
        let (dir, runner) = scripted_ws(&[&answer("a", &["m-1"]), &answer("b", &["m-2", "m-1"])]);
        let got = run(runner, &file, 3).await;
        // The last answer is the one `publish` stops at.
        assert_eq!(got, [vec![], vec!["m-2".to_string()], vec![]]);
        let calls = ws_calls(&dir);
        assert_eq!(calls[0], "message feed --json --wait=25s");
        assert_eq!(calls[1], "message feed --json --wait=25s --version=a");
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let mode = std::fs::metadata(&file).unwrap().permissions().mode();
            assert_eq!(mode & 0o777, 0o600);
        }
        // Restarted: one item arrived while the app was off.
        let (_dir, runner) = scripted_ws(&[&answer("c", &["m-3", "m-2", "m-1"])]);
        let got = run(runner, &file, 2).await;
        assert_eq!(got, [vec!["m-3".to_string()], vec![]]);
    }

    #[tokio::test]
    async fn an_empty_or_broken_seen_file_is_a_first_run() {
        for content in ["", "{not json"] {
            let data = tempfile::tempdir().unwrap();
            let file = data.path().join(FILE_NAME);
            std::fs::write(&file, content).unwrap();
            let (_dir, runner) = scripted_ws(&[&answer("a", &["m-1"])]);
            // Saved after the first answer; `publish` stops at the second.
            assert_eq!(run(runner, &file, 2).await, [vec![], Vec::<String>::new()]);
            assert!(Seen::load(&file).is_some(), "{content:?}");
        }
    }

    #[tokio::test]
    async fn a_failed_call_is_retried() {
        let data = tempfile::tempdir().unwrap();
        let down =
            r#"echo '{"error":{"code":"daemon_unavailable","message":"no daemon"}}' >&2; rc=1"#;
        let (dir, runner) = scripted_ws(&[down, &answer("a", &[])]);
        run(runner, &data.path().join(FILE_NAME), 1).await;
        assert_eq!(ws_calls(&dir).len(), 2);
    }

    #[tokio::test]
    async fn a_failure_shows_offline_until_the_next_answer() {
        let data = tempfile::tempdir().unwrap();
        let down =
            r#"echo '{"error":{"code":"daemon_unavailable","message":"no daemon"}}' >&2; rc=1"#;
        let same = answer("a", &["m-1"]);
        let (dir, runner) = scripted_ws(&[&same, down, &same]);
        let store = FeedStore::default();
        let mut got = Vec::new();
        let publish = |answer: Answer| {
            let changed = store.observe(&answer);
            let state = store.state();
            got.push((changed, state.status, state.items.len()));
            got.len() < 3
        };
        watch(runner, Some(data.path().join(FILE_NAME)), QUICK, publish).await;
        assert_eq!(
            got,
            [(true, "ready", 1), (true, "offline", 1), (true, "ready", 1),]
        );
        assert_eq!(ws_calls(&dir)[2], "message feed --json --wait=25s");
    }

    #[test]
    fn offline_is_announced_once() {
        let store = FeedStore::default();
        assert!(store.observe(&offline()));
        assert!(!store.observe(&offline()));
        assert_eq!(store.state().status, "offline");
    }

    #[tokio::test]
    async fn a_ws_without_the_feed_stops_the_watcher() {
        for old in [
            r#"echo '{"error":{"code":"usage","message":"unknown flag: --wait"}}' >&2; rc=2"#,
            r#"echo 'ws: unknown command "message" for "ws"' >&2; rc=2"#,
        ] {
            let data = tempfile::tempdir().unwrap();
            let (dir, runner) = scripted_ws(&[old]);
            let store = FeedStore::default();
            let mut told = Vec::new();
            let publish = |answer: Answer| {
                told.push(store.observe(&answer));
                true
            };
            watch(runner, Some(data.path().join(FILE_NAME)), QUICK, publish).await;
            assert_eq!(ws_calls(&dir).len(), 1);
            assert_eq!(told, [true], "the apps are told of the stop");
            assert_eq!(store.state().status, "unsupported");
        }
    }

    #[tokio::test]
    async fn output_past_the_limit_is_refused() {
        let (_dir, runner) = scripted_ws(&["head -c 17000000 /dev/zero"]);
        let err = fetch(&runner, "", QUICK.call).await.unwrap_err();
        assert_eq!(err.code, "unexpected_output");
        assert!(err.message.contains("more than"), "{}", err.message);
    }

    const ID: &str = "m-01ARZ3NDEKTSV4RRFFQ69G5FAV";

    #[test]
    fn an_id_is_checked_as_ws_makes_it() {
        assert!(valid_id(ID));
        for bad in [
            "--file",
            "../x",
            "",
            "m-01arz3ndektsv4rrffq69g5fav",
            "m-01ARZ3NDEKTSV4RRFFQ69G5FA",
            "m-01ARZ3NDEKTSV4RRFFQ69G5FAVX",
            "m-01ARZ3NDEKTSV4RRFFQ69G5FÄ",
        ] {
            assert!(!valid_id(bad), "{bad:?}");
        }
    }

    #[tokio::test]
    async fn a_hostile_id_or_text_never_reaches_ws() {
        let store = FeedStore::default();
        let (dir, runner) = scripted_ws(&["echo '{}'"]);
        for result in [
            send_answer(&runner, &store, "--file", "yes").await,
            send_answer(&runner, &store, "../x", "yes").await,
            send_answer(&runner, &store, ID, "  ").await,
            send_answer(&runner, &store, ID, &"x".repeat(ANSWER_MAX + 1)).await,
        ] {
            assert_eq!(result.unwrap_err().code, "bad_args");
        }
        let flag = ["--file".to_string()];
        assert_eq!(
            mark_read(&runner, &store, &flag).await.unwrap_err().code,
            "bad_args"
        );
        assert_eq!(
            mark_read(&runner, &store, &[]).await.unwrap_err().code,
            "bad_args"
        );
        assert_eq!(
            fetch_item(&runner, "../x").await.unwrap_err().code,
            "bad_args"
        );
        assert!(ws_calls(&dir).is_empty());
    }

    #[tokio::test]
    async fn an_answer_goes_on_stdin_and_then_the_feed_is_taken() {
        let store = FeedStore::default();
        let reply = format!(r#"echo '{{"id":"{ID}","closed":"answered"}}'"#);
        let (dir, runner) = scripted_ws(&[reply.as_str(), &answer("v9", &[ID])]);
        let got = send_answer(&runner, &store, ID, "main").await.unwrap();
        assert_eq!(got["closed"], "answered");
        let calls = ws_calls(&dir);
        assert_eq!(calls[0], format!("message --json reply {ID} --file -"));
        assert_eq!(calls[1], "message feed --json --wait=25s");
        let state = store.state();
        assert_eq!(state.status, "ready");
        assert_eq!(state.items[0].id, ID);
    }

    const HASH: &str = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08";

    #[tokio::test]
    async fn an_approval_names_the_hash_and_then_the_feed_is_taken() {
        let store = FeedStore::default();
        let (dir, runner) = scripted_ws(&["echo '{\"state\":\"queued\"}'", &answer("v9", &[ID])]);
        let got = allow(&runner, &store, ID, HASH).await.unwrap();
        assert_eq!(got["state"], "queued");
        let calls = ws_calls(&dir);
        assert_eq!(
            calls[0],
            format!("message --json allow {ID} --sha256 {HASH}")
        );
        assert_eq!(calls[1], "message feed --json --wait=25s");
        assert!(store.snapshot().is_some());
    }

    #[tokio::test]
    async fn a_hostile_id_or_hash_is_never_allowed() {
        let store = FeedStore::default();
        let (dir, runner) = scripted_ws(&["echo '{}'"]);
        for (id, hash) in [
            ("--file", HASH),
            (ID, ""),
            (ID, "--help"),
            (ID, &HASH[1..]),
            (ID, &HASH.to_uppercase()),
        ] {
            let got = allow(&runner, &store, id, hash).await;
            assert_eq!(got.unwrap_err().code, "bad_args", "{id} {hash}");
        }
        assert!(ws_calls(&dir).is_empty());
    }

    #[test]
    fn a_blocked_actions_alert_never_holds_the_command() {
        let blocked = FeedItem {
            title: "Claude Code blocked an action".to_string(),
            body: "curl -H 'Authorization: hunter2'".to_string(),
            blocked: Some(serde_json::json!({"command": "curl hunter2"})),
            ..item(ID, "blocked_action")
        };
        let (_, events) = step(&Seen::default(), &feed(vec![blocked]));
        assert_eq!(events.len(), 1);
        assert!(!format!("{events:?}").contains("hunter2"));
    }

    #[tokio::test]
    async fn a_read_takes_the_feed_at_once() {
        let store = FeedStore::default();
        let (dir, runner) = scripted_ws(&["echo '{\"read\":[1]}'", &answer("v9", &[])]);
        mark_read(&runner, &store, &[ID.to_string()]).await.unwrap();
        let calls = ws_calls(&dir);
        assert_eq!(calls[0], format!("message --json read {ID}"));
        assert_eq!(calls[1], "message feed --json --wait=25s");
        assert!(store.snapshot().is_some());
    }

    #[tokio::test]
    async fn a_childs_question_is_never_marked_read() {
        let child = "m-01ARZ3NDEKTSV4RRFFQ69G5FAW";
        let store = FeedStore::default();
        store.observe(&Answer::Feed(
            &feed(vec![
                item(ID, "message"),
                FeedItem {
                    via: "child".to_string(),
                    ..item(child, "question")
                },
            ]),
            &[],
        ));
        let (dir, runner) = scripted_ws(&["echo '{\"marked\":1}'", &answer("v9", &[])]);
        let got = mark_read(&runner, &store, &[child.to_string()])
            .await
            .unwrap();
        assert_eq!(got["marked"], 0);
        assert!(ws_calls(&dir).is_empty());
        mark_read(&runner, &store, &[child.to_string(), ID.to_string()])
            .await
            .unwrap();
        assert_eq!(ws_calls(&dir)[0], format!("message --json read {ID}"));
    }

    #[test]
    fn the_new_names_of_an_item_reach_the_app() {
        let item: FeedItem =
            serde_json::from_str(r#"{"parent_name":"Fix login","loop":"deps-bump"}"#).unwrap();
        let value = serde_json::to_value(&item).unwrap();
        assert_eq!(value["parentName"], "Fix login");
        assert_eq!(value["loop"], "deps-bump");
    }

    #[tokio::test]
    async fn one_item_is_read_with_its_body() {
        let body = format!(
            r#"echo '{{"id":"{ID}","workspace":"w1","type":"question","body":"Which branch?","open":true}}'"#
        );
        let (dir, runner) = scripted_ws(&[body.as_str()]);
        let got = fetch_item(&runner, ID).await.unwrap();
        assert_eq!(got.body, "Which branch?");
        assert_eq!(ws_calls(&dir)[0], format!("message --json item {ID}"));
    }

    fn offline() -> Answer<'static> {
        Answer::Offline {
            events: &[],
            unreadable: false,
        }
    }

    #[test]
    fn the_state_is_loading_until_the_first_answer() {
        let store = FeedStore::default();
        assert_eq!(store.state().status, "loading");
        store.observe(&Answer::Feed(&feed(vec![item("m-1", "question")]), &[]));
        assert_eq!(store.state().status, "ready");
        assert_eq!(store.state().items.len(), 1);
    }

    #[test]
    fn a_feed_is_announced_once_and_a_fresh_read_does_not_hide_a_change() {
        let store = FeedStore::default();
        let observe = |feed: &Feed| store.observe(&Answer::Feed(feed, &[]));
        let first = feed(vec![item("m-1", "question")]);
        assert!(observe(&first));
        assert!(!observe(&first));
        let second = feed(vec![item("m-1", "question"), item("m-2", "message")]);
        store.keep_fresh(&second, store.generation());
        assert!(observe(&second));
        assert!(!observe(&second));
        // A fresh read the long-poll's answer does not match is told again.
        store.keep_fresh(&first, store.generation());
        assert!(observe(&second));
    }

    #[test]
    fn a_fresh_read_overtaken_by_the_watcher_is_dropped() {
        let store = FeedStore::default();
        let older = feed(vec![item("m-1", "question")]);
        let newer = feed(vec![item("m-2", "message")]);
        let since = store.generation();
        store.observe(&Answer::Feed(&newer, &[]));
        store.keep_fresh(&older, since);
        assert_eq!(store.snapshot(), Some(newer));
    }

    #[tokio::test]
    async fn a_delivered_write_succeeds_when_the_read_after_it_fails() {
        let down =
            r#"echo '{"error":{"code":"daemon_unavailable","message":"no daemon"}}' >&2; rc=1"#;
        let store = FeedStore::default();
        let (dir, runner) = scripted_ws(&["echo '{\"closed\":\"answered\"}'", down]);
        let got = send_answer(&runner, &store, ID, "main").await.unwrap();
        assert_eq!(got["closed"], "answered");
        assert_eq!(ws_calls(&dir).len(), 2);
        let (dir, runner) = scripted_ws(&["echo '{\"marked\":1}'", down]);
        let got = mark_read(&runner, &store, &[ID.to_string()]).await.unwrap();
        assert_eq!(got["marked"], 1);
        assert_eq!(ws_calls(&dir).len(), 2);
    }

    #[tokio::test]
    async fn an_oversized_answer_is_told_once_until_one_is_read() {
        let data = tempfile::tempdir().unwrap();
        let big = "head -c 17000000 /dev/zero";
        let (_dir, runner) = scripted_ws(&[big, big, &answer("a", &[]), big]);
        let mut got = Vec::new();
        let publish = |answer: Answer| {
            let events = match answer {
                Answer::Feed(feed, events) => {
                    assert!(feed.items.is_empty());
                    events
                }
                Answer::Offline { events, unreadable } => {
                    assert!(unreadable);
                    events
                }
                Answer::Stopped => panic!("the watcher stopped"),
            };
            got.push(
                ids(events)
                    .into_iter()
                    .map(str::to_string)
                    .collect::<Vec<_>>(),
            );
            got.len() < 4
        };
        watch(runner, Some(data.path().join(FILE_NAME)), QUICK, publish).await;
        let told = vec!["feed-unreadable".to_string()];
        assert_eq!(got, [told.clone(), vec![], vec![], told]);
    }

    #[tokio::test]
    async fn a_ws_that_returns_at_once_with_nothing_new_is_slowed_down() {
        let data = tempfile::tempdir().unwrap();
        let (dir, runner) = scripted_ws(&[&answer("a", &[])]);
        let timing = Timing {
            pace: Pace {
                min_call: Duration::from_secs(10),
                base: Duration::from_millis(200),
                max: Duration::from_millis(200),
            },
            ..QUICK
        };
        let file = Some(data.path().join(FILE_NAME));
        let watching = watch(runner, file, timing, |_| true);
        let _ = tokio::time::timeout(Duration::from_secs(1), watching).await;
        let calls = ws_calls(&dir).len();
        assert!((2..=8).contains(&calls), "{calls} calls in 1 s");
    }

    #[test]
    fn a_long_version_is_not_passed_back() {
        let long = "x".repeat(VERSION_MAX + 1);
        assert!(!feed_args(&long).iter().any(|a| a.starts_with("--version")));
    }
}
