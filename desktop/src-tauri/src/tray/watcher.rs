//! Feeds each listing to the attention step, and lists by itself when the
//! frontend hasn't for a while, as when the window is closed (ADR 0050).

use super::attention::{
    self, Attention, Candidate, Event, LoopSnapshot, MailSnapshot, OpenMail, Snapshot,
};
use super::view::TrayView;
#[cfg(feature = "desktop")]
use crate::commands::AppState;
use crate::feed::{self, Feed};
use crate::mail::MailBatch;
use crate::model::Entry;
use crate::reviews::store::NotificationSettings;
use std::collections::{BTreeMap, BTreeSet};
use std::sync::{Mutex, PoisonError};
use std::time::Duration;
#[cfg(feature = "desktop")]
use tauri::{AppHandle, Manager};

/// How often the watcher wakes, the same as the frontend's poll.
pub const WATCH_INTERVAL: Duration = Duration::from_secs(4);
const WATCH_INTERVAL_MS: i64 = 4_000;

/// One listing's tracked agents and the events it produced.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Observed {
    /// The tracked agents in the listing.
    pub candidates: Vec<Candidate>,
    /// The agents that started needing input or finished in this listing,
    /// then the loop runs raised in it.
    pub events: Vec<Event>,
}

/// The snapshot and when the last listing arrived, shared by
/// `list_entries` and `watch_forever`.
#[derive(Debug, Default)]
pub struct Watcher {
    inner: Mutex<Inner>,
}

#[derive(Debug, Default)]
struct Inner {
    snapshot: Snapshot,
    loop_snapshot: LoopSnapshot,
    mail_snapshot: MailSnapshot,
    /// The open mail seen in watch batches, by id; one that gets answered,
    /// cancelled or expires leaves it.
    open_mail: BTreeMap<String, OpenMail>,
    /// The (workspace, environment) pairs a watch task runs for.
    watching: BTreeSet<(String, String)>,
    /// The last listing's entries, to name the workspace a message is about.
    last_entries: Vec<Entry>,
    last_observed_ms: Option<i64>,
    last_view: Option<TrayView>,
    /// The workspaces with an open question in the last feed.
    asking: BTreeSet<String>,
    /// The last feed the watcher took in, for the apps to show.
    feed: Option<Feed>,
    /// The feed the last `feed` event announced, so the next one is sent only
    /// when the feed has changed since.
    announced: Option<Feed>,
    /// The watcher's last call failed.
    offline: bool,
}

/// Keeps `feed` as the last snapshot, and the workspaces it asks about.
fn store(inner: &mut Inner, feed: &Feed) {
    inner.feed = Some(feed.clone());
    inner.asking = feed::asking(feed);
}

impl Watcher {
    /// Steps the snapshot with `entries` and records `now_ms` as the last listing.
    pub fn observe(&self, entries: &[Entry], now_ms: i64) -> Observed {
        let candidates = attention::candidates(entries);
        let mut inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        let (mut snapshot, mut events) = attention::step(&inner.snapshot, &candidates, now_ms);
        for key in attention::held_keys(entries) {
            if let Some(held) = inner.snapshot.tracked.get(&key) {
                snapshot.tracked.insert(key, *held);
            }
        }
        let (loop_snapshot, loop_events) =
            attention::loop_step(&inner.loop_snapshot, entries, now_ms);
        // The question has its own alert, so these would be a second one. A
        // prompt or dialog is something else to act on.
        events.retain(|event| {
            !matches!(event.attention, Attention::NeedsInput | Attention::Done)
                || !inner.asking.contains(&event.key)
                || entries.iter().any(|e| e.key == event.key && e.prompting)
        });
        inner.snapshot = snapshot;
        inner.loop_snapshot = loop_snapshot;
        inner.last_observed_ms = Some(now_ms);
        inner.last_entries = entries.to_vec();
        events.extend(loop_events);
        Observed { candidates, events }
    }

    /// Takes an answer of the feed: keeps it for the apps, remembers who is
    /// asking, and returns whether the feed changed.
    pub fn observe_feed(&self, feed: &Feed) -> bool {
        let mut inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        let recovered = std::mem::take(&mut inner.offline);
        let changed = recovered || inner.announced.as_ref() != Some(feed);
        if changed {
            inner.announced = Some(feed.clone());
        }
        store(&mut inner, feed);
        changed
    }

    /// Records that the watcher's call failed, and returns whether the apps
    /// haven't been told yet. A feed that can't be read says nothing about who
    /// is asking, so `unread` forgets it.
    pub fn observe_offline(&self, unread: bool) -> bool {
        let mut inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        if unread {
            inner.asking.clear();
        }
        !std::mem::replace(&mut inner.offline, true)
    }

    /// True while the watcher waits after a failure.
    pub fn feed_offline(&self) -> bool {
        let inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        inner.offline
    }

    /// Keeps a feed the app asked for (a fresh read after an answer) without
    /// announcing it: the next answer of the long-poll still announces the change.
    pub fn store_feed(&self, feed: &Feed) {
        let mut inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        store(&mut inner, feed);
    }

    /// The last feed taken in, or None before the first answer.
    pub fn feed_snapshot(&self) -> Option<Feed> {
        let inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        inner.feed.clone()
    }

    /// The events for a batch of `ws message watch` (design §7.3): the batch
    /// updates the open mail, then every open message is stepped, so a
    /// question to an agent raises once it has been open long enough, also on
    /// an empty batch (the watch hands one over each time a call times out).
    /// One event per message id, named from the last listing.
    pub fn observe_batch(&self, batch: &MailBatch, now_ms: i64) -> Vec<Event> {
        let mut inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        for message in &batch.messages {
            match message.open_mail() {
                Some(open) => inner.open_mail.insert(message.id.clone(), open),
                None => inner.open_mail.remove(&message.id),
            };
        }
        let open: Vec<OpenMail> = inner.open_mail.values().cloned().collect();
        let (snapshot, events) =
            attention::mail_step(&inner.mail_snapshot, &open, &inner.last_entries, now_ms);
        inner.mail_snapshot = snapshot;
        events
    }

    /// True when no watch task runs for the workspace yet; the caller then
    /// owns it until `release_watch`.
    pub fn claim_watch(&self, workspace: &str, environment: &str) -> bool {
        let mut inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        inner
            .watching
            .insert((workspace.to_string(), environment.to_string()))
    }

    pub fn release_watch(&self, workspace: &str, environment: &str) {
        let mut inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        inner
            .watching
            .remove(&(workspace.to_string(), environment.to_string()));
    }

    /// True, and remembers `view`, when it differs from the last one.
    pub fn view_changed(&self, view: &TrayView) -> bool {
        let mut inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        if inner.last_view.as_ref() == Some(view) {
            return false;
        }
        inner.last_view = Some(view.clone());
        true
    }

    /// No listing yet, or none in the last WATCH_INTERVAL.
    pub fn is_stale(&self, now_ms: i64) -> bool {
        let inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        inner
            .last_observed_ms
            .is_none_or(|t| now_ms - t >= WATCH_INTERVAL_MS)
    }
}

/// The events the settings allow, when `enabled`: Done and a message to the
/// person under `done` (design decision 10), everything else but Busy under
/// `needs_input`; in order.
pub fn wanted(events: &[Event], settings: &NotificationSettings) -> Vec<Event> {
    if !settings.enabled {
        return Vec::new();
    }
    events
        .iter()
        .filter(|event| match event.attention {
            Attention::NeedsInput
            | Attention::Blocked
            | Attention::RunNeedsAttention
            | Attention::Asks
            | Attention::ChildAsks
            | Attention::LoopItem
            | Attention::ActionBlocked
            | Attention::Untrusted
            | Attention::FeedUnreadable => settings.needs_input,
            Attention::Done | Attention::Told => settings.done,
            Attention::Busy => false,
        })
        .cloned()
        .collect()
}

/// Every WATCH_INTERVAL, when the watcher is stale, runs `commands::list`
/// and publishes what it observed. Listing errors are logged with
/// `eprintln!("tray: listing failed: {}: {}", err.code, err.message)` and skipped.
#[cfg(feature = "desktop")]
pub async fn watch_forever(app: AppHandle) {
    let mut interval = tokio::time::interval(WATCH_INTERVAL);
    interval.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);
    loop {
        interval.tick().await;
        let state = app.state::<AppState>();
        if !state.watcher.is_stale(crate::commands::now_ms()) {
            continue;
        }
        let mut listing_entries = Vec::new();
        match crate::commands::list(&state.runner, state.jobs_dir.as_deref(), &state.pr_links).await
        {
            Ok(listing) => {
                let observed = state
                    .watcher
                    .observe(&listing.entries, crate::commands::now_ms());
                super::publish(&app, &observed);
                listing_entries = listing.entries;
            }
            Err(err) => eprintln!("tray: listing failed: {}: {}", err.code, err.message),
        }
        spawn_mail_watches(&app, &state, &listing_entries);
    }
}

/// How long a failed mail watch waits before its workspace may be watched again.
#[cfg(feature = "desktop")]
const WATCH_RETRY_DELAY: std::time::Duration = std::time::Duration::from_secs(30);

/// The (workspace, environment) pairs that need a watch of their own: those on
/// other machines. The feed covers this one.
#[cfg(any(feature = "desktop", test))]
fn mail_targets(entries: &[Entry]) -> Vec<(String, String)> {
    entries
        .iter()
        .filter_map(|entry| {
            let workspace = entry.workspace_id.clone()?;
            let environment = crate::pty::remote_env(Some(entry.environment.as_str()))?;
            Some((workspace, environment.to_string()))
        })
        .collect()
}

/// Starts one `mail_watch` loop for each tracked remote workspace that has none, and
/// feeds each batch to the attention step. A loop that fails (the daemon is
/// down) is released and started again by a later listing.
#[cfg(feature = "desktop")]
fn spawn_mail_watches(app: &AppHandle, state: &AppState, entries: &[Entry]) {
    for (workspace, environment) in mail_targets(entries) {
        if !state.watcher.claim_watch(&workspace, &environment) {
            continue;
        }
        let app = app.clone();
        tauri::async_runtime::spawn(async move {
            let state = app.state::<AppState>();
            run_mail_watch(
                &state.runner,
                &state.watcher,
                &workspace,
                &environment,
                crate::commands::now_ms,
                |events| super::publish_events(&app, events),
                WATCH_RETRY_DELAY,
            )
            .await;
        });
    }
}

/// Watches one claimed workspace until its watch fails, then releases the
/// claim. The watch starts after the mailbox's latest seq, so the history that
/// was there when the app started is not announced again as new; every return
/// of the watch, with messages or without, steps the open mail, so a question
/// to an agent raises once it has been open long enough even when nothing else
/// arrives. A failure keeps the claim for `retry_delay` first, so a failing
/// daemon is retried at that pace and not on every listing.
#[cfg(any(feature = "desktop", test))]
async fn run_mail_watch(
    runner: &crate::runner::Runner,
    watcher: &Watcher,
    workspace: &str,
    environment: &str,
    now_ms: impl Fn() -> i64,
    mut publish: impl FnMut(&[Event]),
    retry_delay: Duration,
) {
    let env = (!environment.is_empty()).then_some(environment);
    let outcome = async {
        let after = crate::mail::latest_seq(runner, workspace, env).await?;
        crate::mail::watch_ticking(runner, workspace, env, after, |batch| {
            publish(&watcher.observe_batch(&batch, now_ms()));
            true
        })
        .await
    }
    .await;
    if let Err(err) = outcome {
        eprintln!("tray: watching mail failed: {}: {}", err.code, err.message);
        tokio::time::sleep(retry_delay).await;
    }
    watcher.release_watch(workspace, environment);
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::model::{Status, WsLoopRun};
    use crate::tray::attention::testing::entry;
    use crate::tray::view::tray_view;

    fn settings(enabled: bool, needs_input: bool, done: bool) -> NotificationSettings {
        NotificationSettings {
            enabled,
            needs_input,
            done,
        }
    }

    fn event(key: &str, attention: Attention) -> Event {
        Event {
            key: key.to_string(),
            name: key.to_string(),
            snippet: String::new(),
            attention,
            item: None,
        }
    }

    #[test]
    fn new_watcher_is_stale() {
        let watcher = Watcher::default();
        assert!(watcher.is_stale(0));
        assert!(watcher.is_stale(i64::MAX));
    }

    #[test]
    fn observed_listing_is_fresh_for_one_interval() {
        let watcher = Watcher::default();
        watcher.observe(&[], 10_000);
        assert!(!watcher.is_stale(13_999));
        assert!(watcher.is_stale(14_000));
    }

    #[test]
    fn view_changed_tracks_the_last_view() {
        let watcher = Watcher::default();
        let empty = tray_view(&[]);
        let waiting = Candidate {
            key: "a".to_string(),
            name: "a".to_string(),
            snippet: String::new(),
            attention: Attention::NeedsInput,
            active_at: String::new(),
            loop_raised: false,
        };
        let busy = tray_view(&[waiting]);

        assert!(watcher.view_changed(&empty));
        assert!(!watcher.view_changed(&empty));
        assert!(watcher.view_changed(&busy));
    }

    #[test]
    fn done_after_working_notifies_once_after_dwell() {
        let watcher = Watcher::default();
        let working = [entry("a", Status::Working)];
        let done = [entry("a", Status::Done)];

        assert!(watcher.observe(&working, 0).events.is_empty());
        assert!(watcher.observe(&done, 4_000).events.is_empty());

        let third = watcher.observe(&done, 8_000);
        assert_eq!(third.events, vec![event("a", Attention::Done)]);
        assert_eq!(third.candidates.len(), 1);
        assert_eq!(third.candidates[0].key, "a");
        assert!(watcher.observe(&done, 12_000).events.is_empty());
    }

    fn remote(status: Status, online: bool, stale: bool) -> Entry {
        Entry {
            dialog: None,
            environment: "linux-server".to_string(),
            environment_online: online,
            snapshot_stale: stale,
            ..entry("env:linux-server:a", status)
        }
    }

    #[test]
    fn remote_needs_input_notifies() {
        let watcher = Watcher::default();
        let working = [remote(Status::Working, true, false)];
        let blocked = [remote(Status::NeedsInput, true, false)];
        assert!(watcher.observe(&working, 0).events.is_empty());
        assert!(watcher.observe(&blocked, 4_000).events.is_empty());
        let third = watcher.observe(&blocked, 8_000);
        assert_eq!(
            third.events,
            vec![event("env:linux-server:a", Attention::NeedsInput)]
        );
    }

    #[test]
    fn stale_remote_entry_does_not_notify() {
        let watcher = Watcher::default();
        let working = [remote(Status::Working, true, false)];
        let stale = [remote(Status::NeedsInput, true, true)];
        assert!(watcher.observe(&working, 0).events.is_empty());
        for now in [4_000, 8_000, 12_000] {
            let observed = watcher.observe(&stale, now);
            assert!(observed.events.is_empty());
            assert!(observed.candidates.is_empty());
        }
        let back = watcher.observe(&working, 16_000);
        assert!(back.events.is_empty());
        assert_eq!(back.candidates.len(), 1);
        assert!(watcher.observe(&working, 20_000).events.is_empty());
    }

    #[test]
    fn recovery_in_the_same_state_does_not_fire() {
        let watcher = Watcher::default();
        let blocked = remote(Status::NeedsInput, true, false);
        let offline = remote(Status::NeedsInput, false, false);
        assert!(watcher
            .observe(std::slice::from_ref(&blocked), 0)
            .events
            .is_empty());
        assert!(watcher.observe(&[offline], 4_000).events.is_empty());
        assert!(watcher
            .observe(std::slice::from_ref(&blocked), 8_000)
            .events
            .is_empty());
        assert!(watcher.observe(&[blocked], 12_000).events.is_empty());
    }

    #[test]
    fn a_held_state_survives_an_offline_listing() {
        let watcher = Watcher::default();
        let key = "env:linux-server:a";
        assert!(watcher
            .observe(&[remote(Status::Working, true, false)], 0)
            .events
            .is_empty());
        let offline = [remote(Status::NeedsInput, false, false)];
        assert!(watcher.observe(&offline, 4_000).events.is_empty());
        let held = watcher
            .inner
            .lock()
            .unwrap()
            .snapshot
            .tracked
            .contains_key(key);
        assert!(held);
        let back = [remote(Status::NeedsInput, true, false)];
        assert!(watcher.observe(&back, 8_000).events.is_empty());
        let third = watcher.observe(&back, 12_000);
        assert_eq!(third.events, vec![event(key, Attention::NeedsInput)]);
    }

    #[test]
    fn observe_batch_names_the_entry_of_the_last_listing() {
        let watcher = Watcher::default();
        let mut listed = entry("w1", Status::Working);
        listed.name = "Fix login".to_string();
        watcher.observe(&[listed], 0);
        let events = watcher.observe_batch(
            &batch(vec![batch_message("m-1", "question", "queued")]),
            5_000,
        );
        assert_eq!(events.len(), 1);
        assert_eq!(events[0].name, "Fix login");
    }

    fn batch_message(id: &str, kind: &str, state: &str) -> crate::mail::MailMessage {
        let party = |kind: &str, workspace: &str| crate::mail::MailParty {
            kind: kind.to_string(),
            workspace: workspace.to_string(),
            environment: String::new(),
        };
        crate::mail::MailMessage {
            id: id.to_string(),
            seq: 1,
            thread: id.to_string(),
            reply_to: None,
            kind: kind.to_string(),
            from: party("agent", "w1"),
            to: party("person", ""),
            subject: String::new(),
            body: "v1 or v2?".to_string(),
            data: None,
            options: Vec::new(),
            decision: None,
            state: state.to_string(),
            created_at: "1970-01-01T00:00:01Z".to_string(),
            expires_at: None,
        }
    }

    fn batch(messages: Vec<crate::mail::MailMessage>) -> crate::mail::MailBatch {
        crate::mail::MailBatch {
            workspace: "w1".to_string(),
            environment: String::new(),
            messages,
            next_seq: 1,
        }
    }

    #[test]
    fn observe_batch_raises_an_open_question_once_per_id() {
        let watcher = Watcher::default();
        let first = watcher.observe_batch(
            &batch(vec![batch_message("m-1", "question", "queued")]),
            5_000,
        );
        assert_eq!(first.len(), 1);
        assert_eq!(first[0].attention, Attention::NeedsInput);
        let again = watcher.observe_batch(
            &batch(vec![batch_message("m-1", "question", "queued")]),
            6_000,
        );
        assert!(again.is_empty());
        let other = watcher.observe_batch(
            &batch(vec![batch_message("m-2", "question", "queued")]),
            7_000,
        );
        assert_eq!(other.len(), 1);
    }

    #[test]
    fn observe_batch_ignores_notes_and_answered_questions() {
        let watcher = Watcher::default();
        let events = watcher.observe_batch(
            &batch(vec![
                batch_message("m-1", "note", "queued"),
                batch_message("m-2", "question", "answered"),
            ]),
            5_000,
        );
        assert!(events.is_empty());
    }

    #[test]
    fn observe_batch_keeps_a_question_to_an_agent_until_it_ages() {
        let watcher = Watcher::default();
        let mut ask = batch_message("m-1", "question", "queued");
        ask.to = crate::mail::MailParty {
            kind: "agent".to_string(),
            workspace: "w2".to_string(),
            environment: String::new(),
        };
        ask.from = crate::mail::MailParty {
            kind: "person".to_string(),
            workspace: String::new(),
            environment: String::new(),
        };
        assert!(watcher.observe_batch(&batch(vec![ask]), 2_000).is_empty());
        let late = watcher.observe_batch(&batch(Vec::new()), 1_000 + attention::QUESTION_OPEN_MS);
        assert_eq!(
            late.len(),
            1,
            "an earlier batch's open question still ages in"
        );
    }

    #[test]
    fn observe_batch_drops_a_question_closed_by_a_later_batch() {
        for closed in ["answered", "cancelled", "expired"] {
            let watcher = Watcher::default();
            let agent_to = crate::mail::MailParty {
                kind: "agent".to_string(),
                workspace: "w2".to_string(),
                environment: String::new(),
            };
            let mut ask = batch_message("m-1", "question", "queued");
            ask.to = agent_to.clone();
            assert!(watcher.observe_batch(&batch(vec![ask]), 2_000).is_empty());
            let mut done = batch_message("m-1", "question", closed);
            done.to = agent_to;
            watcher.observe_batch(&batch(vec![done]), 3_000);
            let late =
                watcher.observe_batch(&batch(Vec::new()), 1_000 + attention::QUESTION_OPEN_MS);
            assert!(late.is_empty(), "a {closed} question must not raise");
        }
    }

    const DOWN: &str =
        r#"echo '{"error":{"code":"daemon_unavailable","message":"no daemon"}}' >&2; rc=1"#;
    const QUESTION_TO_AGENT: &str = r#"{"id":"m-01JFA2C7XK3M9V0T8R4Q6W2B1D","seq":5,"thread":"m-01JFA2C7XK3M9V0T8R4Q6W2B1D","reply_to":null,"kind":"question","from":{"kind":"person","workspace":"","environment":""},"to":{"kind":"agent","workspace":"w2","environment":""},"subject":"","body":"v1?","data":null,"options":[],"decision":null,"state":"queued","created_at":"2026-12-08T10:01:55Z","expires_at":null}"#;

    #[tokio::test]
    async fn mail_watch_starts_after_the_latest_seq_and_retries_late() {
        let list = format!(r#"echo '{{"messages":[{QUESTION_TO_AGENT}],"warnings":[]}}'"#);
        let (dir, runner) = crate::test_support::scripted_ws(&[&list, DOWN]);
        let watcher = Watcher::default();
        assert!(watcher.claim_watch("w1", ""));
        let delay = Duration::from_millis(300);
        let started = std::time::Instant::now();
        run_mail_watch(&runner, &watcher, "w1", "", || 0, |_| {}, delay).await;
        assert!(
            started.elapsed() >= delay,
            "a failed watch waits before it releases"
        );
        let calls = crate::test_support::ws_calls(&dir);
        assert!(calls[0].starts_with("message list"), "{calls:?}");
        assert!(
            calls[1].contains("--after-seq=5"),
            "history is not replayed: {calls:?}"
        );
        assert!(watcher.claim_watch("w1", ""), "the claim is released");
    }

    #[tokio::test]
    async fn mail_watch_ages_a_question_to_an_agent_on_an_empty_return() {
        let empty_list = r#"echo '{"messages":[]}'"#;
        let first = format!(r#"echo '{{"messages":[{QUESTION_TO_AGENT}],"next_seq":5}}'"#);
        let empty = r#"echo '{"messages":[],"next_seq":5}'"#;
        let (_dir, runner) = crate::test_support::scripted_ws(&[empty_list, &first, empty, DOWN]);
        let created = crate::stats::time::parse_utc_ms("2026-12-08T10:01:55Z").unwrap();
        let times = [created + 1_000, created + attention::QUESTION_OPEN_MS];
        let tick = std::cell::Cell::new(0);
        let watcher = Watcher::default();
        let mut raised = Vec::new();
        run_mail_watch(
            &runner,
            &watcher,
            "w1",
            "",
            || {
                let i = tick.get();
                tick.set(i + 1);
                times[i.min(1)]
            },
            |events| raised.push(events.len()),
            Duration::ZERO,
        )
        .await;
        assert_eq!(
            raised,
            vec![0, 1],
            "the empty return raises the aged question"
        );
    }

    #[test]
    fn local_workspaces_get_no_mail_watch_of_their_own() {
        let mut entries: Vec<Entry> = (0..10)
            .map(|i| entry(&format!("w{i}"), Status::Working))
            .collect();
        assert!(mail_targets(&entries).is_empty());
        entries.push(remote(Status::Working, true, false));
        assert_eq!(
            mail_targets(&entries),
            [("env:linux-server:a".to_string(), "linux-server".to_string())]
        );
    }

    #[test]
    fn an_open_question_drops_the_listings_needs_input_and_done() {
        for status in [Status::NeedsInput, Status::Done] {
            let watcher = Watcher::default();
            let question = crate::feed::FeedItem {
                workspace: "a".to_string(),
                kind: "question".to_string(),
                open: true,
                ..Default::default()
            };
            let feed = Feed {
                version: String::new(),
                items: vec![question],
            };
            watcher.observe_feed(&feed);
            let now = [entry("a", status), entry("b", status)];
            watcher.observe(
                &[entry("a", Status::Working), entry("b", Status::Working)],
                0,
            );
            watcher.observe(&now, 4_000);
            let events = watcher.observe(&now, 8_000).events;
            assert_eq!(events.len(), 1, "{events:?}");
            assert_eq!(events[0].key, "b");
        }
    }

    #[test]
    fn claim_watch_is_granted_once_per_workspace_and_environment() {
        let watcher = Watcher::default();
        assert!(watcher.claim_watch("w1", ""));
        assert!(!watcher.claim_watch("w1", ""));
        assert!(watcher.claim_watch("w1", "box"));
        watcher.release_watch("w1", "");
        assert!(watcher.claim_watch("w1", ""));
    }

    #[test]
    fn first_seen_needs_input_does_not_notify() {
        let watcher = Watcher::default();
        let observed = watcher.observe(&[entry("a", Status::NeedsInput)], 0);
        assert!(observed.events.is_empty());
        assert_eq!(observed.candidates.len(), 1);
    }

    #[test]
    fn wanted_keeps_events_the_settings_allow() {
        let events = [
            event("a", Attention::NeedsInput),
            event("b", Attention::Done),
        ];

        assert_eq!(
            wanted(&events, &settings(true, true, true)),
            events.to_vec()
        );
        assert_eq!(
            wanted(&events, &settings(true, false, true)),
            vec![event("b", Attention::Done)]
        );
        assert_eq!(
            wanted(&events, &settings(true, true, false)),
            vec![event("a", Attention::NeedsInput)]
        );
        assert!(wanted(&events, &settings(false, true, true)).is_empty());
    }

    #[test]
    fn wanted_puts_each_feed_event_under_its_setting() {
        let under_needs_input = [
            Attention::Asks,
            Attention::ChildAsks,
            Attention::LoopItem,
            Attention::ActionBlocked,
            Attention::Untrusted,
            Attention::FeedUnreadable,
        ];
        let cases = under_needs_input
            .map(|a| (a, true))
            .into_iter()
            .chain([(Attention::Told, false)]);
        for (attention, needs_input) in cases {
            let events = [event("a", attention)];
            let got = |s| !wanted(&events, &s).is_empty();
            assert_eq!(
                got(settings(true, true, false)),
                needs_input,
                "{attention:?}"
            );
            assert_eq!(
                got(settings(true, false, true)),
                !needs_input,
                "{attention:?}"
            );
            assert!(!got(settings(false, true, true)), "{attention:?}");
        }
    }

    #[test]
    fn a_prompt_alerts_while_a_question_is_open_and_a_quiet_one_hides_nothing() {
        for (quiet, prompting) in [(false, true), (true, false)] {
            let watcher = Watcher::default();
            let question = crate::feed::FeedItem {
                workspace: "a".to_string(),
                kind: "question".to_string(),
                open: true,
                quiet,
                ..Default::default()
            };
            watcher.observe_feed(&Feed {
                version: String::new(),
                items: vec![question],
            });
            let mut waiting = entry("a", Status::NeedsInput);
            waiting.prompting = prompting;
            watcher.observe(&[entry("a", Status::Working)], 0);
            watcher.observe(std::slice::from_ref(&waiting), 4_000);
            let events = watcher.observe(&[waiting], 8_000).events;
            assert_eq!(events, vec![event("a", Attention::NeedsInput)], "{quiet}");
        }
    }

    #[test]
    fn observe_returns_loop_events_after_regular_ones() {
        let watcher = Watcher::default();
        let mut run = entry("r", Status::NeedsInput);
        run.loop_run = Some(WsLoopRun {
            loop_name: "deps-bump".to_string(),
            attention: Some("blocked".to_string()),
        });

        watcher.observe(&[entry("a", Status::Working)], 0);
        watcher.observe(&[entry("a", Status::Done), run.clone()], 0);
        let observed = watcher.observe(&[entry("a", Status::Done), run], 4_000);

        assert_eq!(
            observed.events,
            vec![event("a", Attention::Done), event("r", Attention::Blocked),]
        );
    }

    #[test]
    fn wanted_passes_loop_events_with_needs_input() {
        let events = [
            event("a", Attention::Blocked),
            event("b", Attention::RunNeedsAttention),
        ];

        assert_eq!(
            wanted(&events, &settings(true, true, false)),
            events.to_vec()
        );
        assert!(wanted(&events, &settings(true, false, true)).is_empty());
        assert!(wanted(&events, &settings(false, true, true)).is_empty());
    }

    fn remote_loop_run(attention: Option<&str>, online: bool) -> Entry {
        Entry {
            dialog: None,
            loop_run: Some(WsLoopRun {
                loop_name: "deps-bump".to_string(),
                attention: attention.map(str::to_string),
            }),
            status: if attention.is_some() {
                Status::NeedsInput
            } else {
                Status::Working
            },
            ..remote(Status::Working, online, false)
        }
    }

    #[test]
    fn remote_blocked_loop_run_notifies() {
        let watcher = Watcher::default();
        let quiet = [remote_loop_run(None, true)];
        let blocked = [remote_loop_run(Some("blocked"), true)];
        assert!(watcher.observe(&quiet, 0).events.is_empty());
        assert!(watcher.observe(&blocked, 4_000).events.is_empty());
        let third = watcher.observe(&blocked, 8_000);
        let loops: Vec<_> = third
            .events
            .iter()
            .filter(|e| e.attention == Attention::Blocked)
            .collect();
        assert_eq!(loops.len(), 1, "{:?}", third.events);
        assert_eq!(loops[0].key, "env:linux-server:a");
        assert!(watcher.observe(&blocked, 12_000).events.is_empty());
    }

    #[test]
    fn offline_remote_loop_run_does_not_notify() {
        let watcher = Watcher::default();
        let quiet = [remote_loop_run(None, true)];
        let offline = [remote_loop_run(Some("blocked"), false)];
        assert!(watcher.observe(&quiet, 0).events.is_empty());
        for now in [4_000, 8_000, 12_000] {
            let loops = watcher
                .observe(&offline, now)
                .events
                .into_iter()
                .filter(|e| e.attention == Attention::Blocked)
                .count();
            assert_eq!(loops, 0);
        }
    }

    #[test]
    fn remote_finished_review_notifies_done() {
        let watcher = Watcher::default();
        let record = crate::model::ReviewRecord {
            repo: "github.com/o/r".to_string(),
            git_ref: "abc".to_string(),
            requester: String::new(),
            profiles: vec![],
            pr: None,
        };
        let review = |status| Entry {
            dialog: None,
            review: Some(record.clone()),
            ..remote(status, true, false)
        };
        assert!(watcher
            .observe(&[review(Status::Working)], 0)
            .events
            .is_empty());
        assert!(watcher
            .observe(&[review(Status::Done)], 4_000)
            .events
            .is_empty());
        let third = watcher.observe(&[review(Status::Done)], 8_000);
        assert_eq!(
            third.events,
            vec![event("env:linux-server:a", Attention::Done)]
        );
    }
}
