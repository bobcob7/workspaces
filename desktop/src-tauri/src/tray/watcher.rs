//! Feeds each listing to the attention step, and lists by itself when the
//! frontend hasn't for a while, as when the window is closed (ADR 0050).

use super::attention::{
    self, Attention, Candidate, Event, LoopSnapshot, MailSnapshot, OpenMail, Snapshot,
};
use super::view::TrayView;
#[cfg(feature = "desktop")]
use crate::commands::AppState;
use crate::model::Entry;
use crate::reviews::store::NotificationSettings;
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
    /// The last listing's entries, to name the workspace a message is about.
    last_entries: Vec<Entry>,
    last_observed_ms: Option<i64>,
    last_view: Option<TrayView>,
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
        inner.snapshot = snapshot;
        inner.loop_snapshot = loop_snapshot;
        inner.last_observed_ms = Some(now_ms);
        inner.last_entries = entries.to_vec();
        events.extend(loop_events);
        Observed { candidates, events }
    }

    /// The events for open mail (design §7.3), one per message id, named from
    /// the last listing.
    pub fn observe_mail(&self, open: &[OpenMail], now_ms: i64) -> Vec<Event> {
        let mut inner = self.inner.lock().unwrap_or_else(PoisonError::into_inner);
        let (snapshot, events) =
            attention::mail_step(&inner.mail_snapshot, open, &inner.last_entries, now_ms);
        inner.mail_snapshot = snapshot;
        events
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

/// The events the settings allow: NeedsInput, and loop runs that are Blocked
/// or RunNeedsAttention, when `enabled && needs_input`; Done when
/// `enabled && done`; in order.
pub fn wanted(events: &[Event], settings: &NotificationSettings) -> Vec<Event> {
    if !settings.enabled {
        return Vec::new();
    }
    events
        .iter()
        .filter(|event| match event.attention {
            Attention::NeedsInput | Attention::Blocked | Attention::RunNeedsAttention => {
                settings.needs_input
            }
            Attention::Done => settings.done,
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
        match crate::commands::list(&state.runner, state.jobs_dir.as_deref(), &state.pr_links).await
        {
            Ok(listing) => {
                let observed = state
                    .watcher
                    .observe(&listing.entries, crate::commands::now_ms());
                super::publish(&app, &observed);
            }
            Err(err) => eprintln!("tray: listing failed: {}: {}", err.code, err.message),
        }
        match crate::mail::list_open(&state.runner).await {
            Ok(messages) => {
                let open: Vec<OpenMail> = messages
                    .iter()
                    .filter_map(crate::mail::MailMessage::open_mail)
                    .collect();
                let events = state.watcher.observe_mail(&open, crate::commands::now_ms());
                super::publish_events(&app, &events);
            }
            Err(err) => eprintln!("tray: listing mail failed: {}: {}", err.code, err.message),
        }
    }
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
    fn observe_mail_names_the_entry_of_the_last_listing_once() {
        let watcher = Watcher::default();
        let mut listed = entry("w1", Status::Working);
        listed.name = "Fix login".to_string();
        watcher.observe(&[listed], 0);
        let open = [OpenMail {
            id: "m-1".to_string(),
            kind: "question".to_string(),
            workspace: "w1".to_string(),
            environment: String::new(),
            body: "v1 or v2?".to_string(),
            to_person: true,
            created_ms: Some(0),
        }];
        let events = watcher.observe_mail(&open, 5_000);
        assert_eq!(events.len(), 1);
        assert_eq!(events[0].name, "Fix login");
        assert!(watcher.observe_mail(&open, 9_000).is_empty());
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
