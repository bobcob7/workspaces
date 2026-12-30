//! Which agents the tray tracks, and when one starts needing the user
//! (ADR 0050). Pure: no I/O, no tauri.

use crate::model::{Entry, Kind, Status};
use std::collections::{BTreeMap, BTreeSet};

/// How long a state must hold before it's announced, so a state seen in
/// only one listing (4 s apart) never notifies.
pub const DWELL_MS: i64 = 3_000;

/// Longest snippet, in characters, before it's cut with `…`.
pub const SNIPPET_MAX: usize = 80;

/// What a tracked agent asks of the user.
// `RunNeedsAttention` is the name the ADR 0057 contract gives the variant.
#[allow(clippy::enum_variant_names)]
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Attention {
    NeedsInput,
    Done,
    Busy,
    /// A loop run is blocked and waits for an answer (ADR 0057).
    Blocked,
    /// A loop run stopped without a verdict (ADR 0057).
    RunNeedsAttention,
    /// A feed item (ADR 0102): an agent's question, its child's, a message, a
    /// blocked loop run, a blocked action, and a folder that isn't trusted.
    Asks,
    ChildAsks,
    Told,
    LoopItem,
    ActionBlocked,
    Untrusted,
    /// The feed can't be read, so its items won't alert.
    FeedUnreadable,
}

/// `needsInput` and `idle` need input (the Agents list's Needs input
/// group), `done` is done, everything else is busy.
pub fn attention_of(status: Status) -> Attention {
    match status {
        Status::NeedsInput | Status::Idle => Attention::NeedsInput,
        Status::Done => Attention::Done,
        Status::Working
        | Status::Starting
        | Status::Stopped
        | Status::Running
        | Status::Pending
        | Status::Unknown => Attention::Busy,
    }
}

/// An agent in a workspace, with no parent, not hidden (ADRs 0043, 0044, 0082).
pub fn is_tracked(entry: &Entry) -> bool {
    entry.kind == Kind::Agent
        && entry.workspace_id.is_some()
        && entry.parent_id.is_none()
        && entry.scope_parent.is_none()
        && !entry.hidden
}

/// A remote entry whose environment is offline or whose snapshot is stale:
/// it never counts and never starts an event (ADR 0076, D3).
pub fn is_unreliable(entry: &Entry) -> bool {
    entry.environment != "local" && (!entry.environment_online || entry.snapshot_stale)
}

/// The keys of tracked entries that are unreliable, whose last state the
/// watcher keeps so that recovery doesn't fire.
pub fn held_keys(entries: &[Entry]) -> Vec<String> {
    entries
        .iter()
        .filter(|entry| is_tracked(entry) && is_unreliable(entry))
        .map(|entry| entry.key.clone())
        .collect()
}

/// `s` if it has at most `max` chars, else its first `max - 1` chars
/// followed by `…`. Counts chars, not bytes.
pub fn truncate(s: &str, max: usize) -> String {
    if s.chars().count() <= max {
        return s.to_string();
    }
    let mut out: String = s.chars().take(max.saturating_sub(1)).collect();
    out.push('…');
    out
}

/// The first non-empty line, trimmed, of: for NeedsInput and Busy,
/// `detail` then `intent`; for Done, `result` then `detail` then
/// `intent`. Cut to SNIPPET_MAX. "" when none has text.
pub fn snippet(entry: &Entry, attention: Attention) -> String {
    let sources: [Option<&String>; 3] = match attention {
        Attention::Done => [
            entry.result.as_ref(),
            entry.detail.as_ref(),
            entry.intent.as_ref(),
        ],
        Attention::NeedsInput
        | Attention::Busy
        | Attention::Blocked
        | Attention::RunNeedsAttention
        | Attention::Asks
        | Attention::ChildAsks
        | Attention::Told
        | Attention::LoopItem
        | Attention::ActionBlocked
        | Attention::Untrusted
        | Attention::FeedUnreadable => [entry.detail.as_ref(), entry.intent.as_ref(), None],
    };
    sources
        .into_iter()
        .flatten()
        .find_map(|text| first_line(text))
        .map(|line| truncate(line, SNIPPET_MAX))
        .unwrap_or_default()
}

fn first_line(text: &str) -> Option<&str> {
    text.lines().map(str::trim).find(|line| !line.is_empty())
}

/// A tracked agent as the tray and notifications see it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Candidate {
    pub key: String,
    pub name: String,
    pub snippet: String,
    pub attention: Attention,
    /// `updated_at`, else `created_at`, else "" (RFC 3339, so it sorts).
    pub active_at: String,
    /// A loop run that is blocked or needs attention; `loop_step` notifies it.
    pub loop_raised: bool,
}

/// The tracked entries, in listing order.
pub fn candidates(entries: &[Entry]) -> Vec<Candidate> {
    entries
        .iter()
        .filter(|entry| is_tracked(entry) && !is_unreliable(entry))
        .map(|entry| {
            let attention = attention_of(entry.status);
            Candidate {
                key: entry.key.clone(),
                name: entry.name.clone(),
                snippet: snippet(entry, attention),
                attention,
                active_at: entry
                    .updated_at
                    .clone()
                    .or_else(|| entry.created_at.clone())
                    .unwrap_or_default(),
                loop_raised: loop_attention(entry).is_some(),
            }
        })
        .collect()
}

/// What the watcher remembers of one agent.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Tracked {
    pub attention: Attention,
    /// When it entered `attention` (ms since the epoch).
    pub since_ms: i64,
    /// A notification for this stretch was sent, or it was first seen in it.
    pub announced: bool,
}

/// Every tracked agent's record, by `Candidate::key`.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Snapshot {
    pub tracked: BTreeMap<String, Tracked>,
}

/// An agent that started needing input (`NeedsInput`) or finished (`Done`),
/// or a loop run that is `Blocked` or `RunNeedsAttention`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Event {
    pub key: String,
    pub name: String,
    pub snippet: String,
    pub attention: Attention,
    /// The feed item it is about, if it came from the feed.
    pub item: Option<String>,
}

/// The next snapshot and the events for one listing (README "Behavior").
pub fn step(prev: &Snapshot, current: &[Candidate], now_ms: i64) -> (Snapshot, Vec<Event>) {
    let mut next = Snapshot::default();
    let mut events = Vec::new();
    for candidate in current {
        let record = match prev.tracked.get(&candidate.key) {
            None => Tracked {
                attention: candidate.attention,
                since_ms: now_ms,
                announced: true,
            },
            Some(old) if old.attention != candidate.attention => Tracked {
                attention: candidate.attention,
                since_ms: now_ms,
                announced: false,
            },
            Some(old) => {
                let due = candidate.attention != Attention::Busy
                    && !candidate.loop_raised
                    && !old.announced
                    && now_ms - old.since_ms >= DWELL_MS;
                if due {
                    events.push(Event {
                        key: candidate.key.clone(),
                        name: candidate.name.clone(),
                        snippet: candidate.snippet.clone(),
                        attention: candidate.attention,
                        item: None,
                    });
                }
                Tracked {
                    announced: old.announced || due,
                    ..*old
                }
            }
        };
        next.tracked.insert(candidate.key.clone(), record);
    }
    (next, events)
}

/// What loop_step remembers of loop runs (ADR 0057).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct LoopSnapshot {
    /// A listing has been stepped (the first one notifies nothing).
    pub seeded: bool,
    /// Raised runs not yet notified: key → when first seen raised (ms).
    pub pending: BTreeMap<String, i64>,
    /// Runs already notified, or raised in the first listing; never pruned.
    pub notified: BTreeSet<String>,
}

/// The loop attention of entry: Blocked for "blocked", RunNeedsAttention for
/// "needs_attention", None otherwise or without a workspace.
pub fn loop_attention(entry: &Entry) -> Option<Attention> {
    entry.workspace_id.as_ref()?;
    match entry.loop_run.as_ref()?.attention.as_deref()? {
        "blocked" => Some(Attention::Blocked),
        "needs_attention" => Some(Attention::RunNeedsAttention),
        _ => None,
    }
}

/// One notification per raised loop run (ADR 0057): a run raised for
/// DWELL_MS is announced once, and never again.
pub fn loop_step(
    prev: &LoopSnapshot,
    entries: &[Entry],
    now_ms: i64,
) -> (LoopSnapshot, Vec<Event>) {
    let mut next = LoopSnapshot {
        seeded: true,
        pending: BTreeMap::new(),
        notified: prev.notified.clone(),
    };
    let mut events = Vec::new();
    for entry in entries.iter().filter(|entry| !is_unreliable(entry)) {
        let Some(attention) = loop_attention(entry) else {
            continue;
        };
        if next.notified.contains(&entry.key) {
            continue;
        }
        if !prev.seeded {
            next.notified.insert(entry.key.clone());
            continue;
        }
        let since = prev.pending.get(&entry.key).copied().unwrap_or(now_ms);
        if now_ms - since < DWELL_MS {
            next.pending.insert(entry.key.clone(), since);
            continue;
        }
        events.push(Event {
            key: entry.key.clone(),
            name: entry.name.clone(),
            snippet: snippet(entry, Attention::NeedsInput),
            attention,
            item: None,
        });
        next.notified.insert(entry.key.clone());
    }
    (next, events)
}

/// How long a question may stay open before it raises attention.
pub const QUESTION_OPEN_MS: i64 = 10 * 60 * 1_000;

/// A message that waits for an answer, as the mail attention sees it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct OpenMail {
    pub id: String,
    /// `question` or `approval_request`; others never raise attention.
    pub kind: String,
    /// The workspace on the other end, and its environment ("" is local).
    pub workspace: String,
    pub environment: String,
    pub body: String,
    /// The addressee is the person (not another agent).
    pub to_person: bool,
    /// When it was sent (ms since the epoch); None when unparseable.
    pub created_ms: Option<i64>,
}

/// The message ids already announced; never pruned within a run.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct MailSnapshot {
    pub notified: BTreeSet<String>,
}

/// Attention for open mail (design §7.3): a `question` or `approval_request`
/// to the person raises it at once; a question to an agent that nobody has
/// answered for QUESTION_OPEN_MS does too. One event per message id.
pub fn mail_step(
    prev: &MailSnapshot,
    open: &[OpenMail],
    entries: &[Entry],
    now_ms: i64,
) -> (MailSnapshot, Vec<Event>) {
    let mut next = prev.clone();
    let mut events = Vec::new();
    for mail in open {
        if next.notified.contains(&mail.id) || !raises(mail, now_ms) {
            continue;
        }
        let entry = entries.iter().find(|entry| {
            entry.workspace_id.as_deref() == Some(mail.workspace.as_str())
                && environment_of(entry) == environment_name(&mail.environment)
        });
        if entry.is_some_and(is_unreliable) {
            continue;
        }
        next.notified.insert(mail.id.clone());
        events.push(Event {
            key: entry.map_or_else(|| mail.workspace.clone(), |entry| entry.key.clone()),
            name: entry.map_or_else(|| mail.workspace.clone(), |entry| entry.name.clone()),
            snippet: first_line(&mail.body)
                .map(|line| truncate(line, SNIPPET_MAX))
                .unwrap_or_default(),
            attention: Attention::NeedsInput,
            item: None,
        });
    }
    (next, events)
}

/// Whether open mail raises attention now: a question or approval request to
/// the person, or a question to an agent open for QUESTION_OPEN_MS.
fn raises(mail: &OpenMail, now_ms: i64) -> bool {
    match (mail.kind.as_str(), mail.to_person) {
        ("question" | "approval_request", true) => true,
        ("question", false) => mail
            .created_ms
            .is_some_and(|created| now_ms - created >= QUESTION_OPEN_MS),
        _ => false,
    }
}

fn environment_of(entry: &Entry) -> &str {
    environment_name(&entry.environment)
}

/// "" and "local" both name this machine.
fn environment_name(environment: &str) -> &str {
    if environment.is_empty() {
        "local"
    } else {
        environment
    }
}

#[cfg(test)]
pub(crate) mod testing {
    use crate::model::{Entry, Kind, Status};

    /// A tracked agent `key` with `status`; tests change fields as needed.
    pub fn entry(key: &str, status: Status) -> Entry {
        Entry {
            dialog: None,
            key: key.to_string(),
            kind: Kind::Agent,
            name: key.to_string(),
            workspace_id: Some(key.to_string()),
            session_id: Some(format!("s-{key}")),
            path: format!("/w/{key}"),
            status,
            stale: Some(false),
            created_at: Some("2026-11-06T10:00:00Z".to_string()),
            updated_at: None,
            detail: None,
            intent: None,
            result: None,
            links: Vec::new(),
            repos: Vec::new(),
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
}

#[cfg(test)]
mod tests {
    use super::testing::entry;
    use super::*;
    use crate::model::{ScopeParent, WsLoopRun};

    fn c(key: &str, attention: Attention) -> Candidate {
        Candidate {
            key: key.to_string(),
            name: key.to_string(),
            snippet: String::new(),
            attention,
            active_at: String::new(),
            loop_raised: false,
        }
    }

    fn open_mail(id: &str, kind: &str, to_person: bool, created_ms: Option<i64>) -> OpenMail {
        OpenMail {
            id: id.to_string(),
            kind: kind.to_string(),
            workspace: "w1".to_string(),
            environment: String::new(),
            body: "v1 or v2?\nmore".to_string(),
            to_person,
            created_ms,
        }
    }

    #[test]
    fn mail_step_raises_a_question_to_the_person_once() {
        let entries = [entry("w1", Status::Working)];
        let open = [open_mail("m-1", "question", true, Some(0))];
        let (snap, events) = mail_step(&MailSnapshot::default(), &open, &entries, 1_000);
        assert_eq!(events.len(), 1);
        assert_eq!(events[0].key, "w1");
        assert_eq!(events[0].name, "w1");
        assert_eq!(events[0].snippet, "v1 or v2?");
        assert_eq!(events[0].attention, Attention::NeedsInput);
        let (_, again) = mail_step(&snap, &open, &entries, 2_000);
        assert!(again.is_empty());
    }

    #[test]
    fn mail_step_raises_an_approval_request_to_the_person() {
        let open = [open_mail("m-2", "approval_request", true, None)];
        let (_, events) = mail_step(&MailSnapshot::default(), &open, &[], 0);
        assert_eq!(events.len(), 1);
        // No entry for the workspace: the workspace id names it.
        assert_eq!(events[0].key, "w1");
        assert_eq!(events[0].name, "w1");
    }

    #[test]
    fn mail_step_ignores_other_kinds_for_the_person() {
        let open = [
            open_mail("m-3", "note", true, Some(0)),
            open_mail("m-4", "instruction", true, Some(0)),
        ];
        let (snap, events) = mail_step(&MailSnapshot::default(), &open, &[], 0);
        assert!(events.is_empty());
        assert!(snap.notified.is_empty());
    }

    #[test]
    fn mail_step_raises_a_question_to_an_agent_only_after_ten_minutes() {
        let open = [open_mail("m-5", "question", false, Some(1_000))];
        let (snap, early) = mail_step(
            &MailSnapshot::default(),
            &open,
            &[],
            1_000 + QUESTION_OPEN_MS - 1,
        );
        assert!(early.is_empty());
        assert!(snap.notified.is_empty());
        let (snap, late) = mail_step(&snap, &open, &[], 1_000 + QUESTION_OPEN_MS);
        assert_eq!(late.len(), 1);
        let (_, never_again) = mail_step(&snap, &open, &[], 1_000 + 2 * QUESTION_OPEN_MS);
        assert!(never_again.is_empty());
    }

    #[test]
    fn mail_step_never_raises_a_question_to_an_agent_without_a_created_time() {
        // A timestamp the desktop could not parse leaves created_ms None; the
        // question then stays quiet however long it has been open.
        let open = [open_mail("m-7", "question", false, None)];
        let (snap, events) = mail_step(
            &MailSnapshot::default(),
            &open,
            &[],
            1_000 * QUESTION_OPEN_MS,
        );
        assert!(events.is_empty());
        assert!(snap.notified.is_empty());
    }

    #[test]
    fn mail_step_does_not_age_an_approval_request_to_an_agent() {
        let open = [open_mail("m-6", "approval_request", false, Some(0))];
        let (_, events) = mail_step(&MailSnapshot::default(), &open, &[], 3 * QUESTION_OPEN_MS);
        assert!(events.is_empty());
    }

    #[test]
    fn mail_step_names_the_entry_of_the_same_environment() {
        let local = entry("w1", Status::Working);
        let mut remote = entry("box/w1", Status::Working);
        remote.workspace_id = Some("w1".to_string());
        remote.environment = "box".to_string();
        remote.name = "remote one".to_string();
        let mut mail = open_mail("m-7", "question", true, Some(0));
        mail.environment = "box".to_string();
        let (_, events) = mail_step(&MailSnapshot::default(), &[mail], &[local, remote], 0);
        assert_eq!(events[0].key, "box/w1");
        assert_eq!(events[0].name, "remote one");
    }

    #[test]
    fn mail_step_skips_an_unreliable_remote_entry() {
        let mut remote = entry("box/w1", Status::Working);
        remote.workspace_id = Some("w1".to_string());
        remote.environment = "box".to_string();
        remote.environment_online = false;
        let mut mail = open_mail("m-8", "question", true, Some(0));
        mail.environment = "box".to_string();
        let (snap, events) = mail_step(&MailSnapshot::default(), &[mail], &[remote], 0);
        assert!(events.is_empty());
        assert!(snap.notified.is_empty());
    }

    fn loop_entry(key: &str, attention: Option<&str>) -> Entry {
        let mut e = entry(key, Status::NeedsInput);
        e.loop_run = Some(WsLoopRun {
            loop_name: "deps-bump".to_string(),
            attention: attention.map(str::to_string),
            blocked_at: None,
        });
        e
    }

    fn seeded() -> LoopSnapshot {
        LoopSnapshot {
            seeded: true,
            ..LoopSnapshot::default()
        }
    }

    #[test]
    fn needs_input_and_idle_statuses_need_input() {
        assert_eq!(attention_of(Status::NeedsInput), Attention::NeedsInput);
        assert_eq!(attention_of(Status::Idle), Attention::NeedsInput);
    }

    #[test]
    fn done_status_is_done() {
        assert_eq!(attention_of(Status::Done), Attention::Done);
    }

    #[test]
    fn other_statuses_are_busy() {
        for status in [
            Status::Working,
            Status::Starting,
            Status::Stopped,
            Status::Running,
            Status::Pending,
            Status::Unknown,
        ] {
            assert_eq!(attention_of(status), Attention::Busy);
        }
    }

    #[test]
    fn top_level_workspace_agent_is_tracked() {
        assert!(is_tracked(&entry("a", Status::Done)));
    }

    #[test]
    fn hidden_child_or_workspaceless_or_shell_is_not_tracked() {
        let mut hidden = entry("a", Status::Done);
        hidden.hidden = true;
        assert!(!is_tracked(&hidden));

        let mut child = entry("a", Status::Done);
        child.parent_id = Some("p".to_string());
        assert!(!is_tracked(&child));

        let mut scoped_child = entry("a", Status::Done);
        scoped_child.scope_parent = Some(ScopeParent {
            environment: "local".to_string(),
            workspace_id: "p".to_string(),
        });
        assert!(!is_tracked(&scoped_child));

        let mut no_workspace = entry("a", Status::Done);
        no_workspace.workspace_id = None;
        assert!(!is_tracked(&no_workspace));

        let mut shell = entry("a", Status::Done);
        shell.kind = Kind::Shell;
        assert!(!is_tracked(&shell));
    }

    fn remote(key: &str, status: Status, online: bool, stale: bool) -> Entry {
        Entry {
            dialog: None,
            environment: "linux-server".to_string(),
            environment_online: online,
            snapshot_stale: stale,
            ..entry(key, status)
        }
    }

    #[test]
    fn offline_remote_entry_does_not_count() {
        let entries = [
            remote("env:linux-server:a", Status::NeedsInput, false, false),
            remote("env:linux-server:b", Status::NeedsInput, true, false),
        ];
        let keys: Vec<String> = candidates(&entries).into_iter().map(|c| c.key).collect();
        assert_eq!(keys, ["env:linux-server:b"]);
        assert_eq!(held_keys(&entries), ["env:linux-server:a"]);
    }

    #[test]
    fn unreliable_remote_loop_run_never_notifies() {
        for (online, stale) in [(false, false), (true, true)] {
            let mut raised = loop_entry("env:linux-server:a", Some("blocked"));
            raised.environment = "linux-server".to_string();
            raised.environment_online = online;
            raised.snapshot_stale = stale;
            let entries = [raised];
            let (s0, _) = loop_step(&seeded(), &entries, 0);
            let (s1, events) = loop_step(&s0, &entries, DWELL_MS);
            assert!(events.is_empty());
            assert!(s1.pending.is_empty());
            assert!(s1.notified.is_empty());
        }
    }

    #[test]
    fn truncate_keeps_short_text() {
        assert_eq!(truncate("abc", 3), "abc");
    }

    #[test]
    fn truncate_cuts_long_text_with_ellipsis() {
        assert_eq!(truncate("abcd", 3), "ab…");
    }

    #[test]
    fn truncate_counts_chars_not_bytes() {
        assert_eq!(truncate("ééééé", 4), "ééé…");
    }

    #[test]
    fn done_snippet_uses_first_line_of_result() {
        let mut e = entry("a", Status::Done);
        e.result = Some("\n  shipped PR #4  \nmore".to_string());
        assert_eq!(snippet(&e, Attention::Done), "shipped PR #4");
    }

    #[test]
    fn done_snippet_falls_back_to_detail() {
        let mut e = entry("a", Status::Done);
        e.detail = Some("d".to_string());
        assert_eq!(snippet(&e, Attention::Done), "d");
    }

    #[test]
    fn needs_input_snippet_prefers_detail_over_result() {
        let mut e = entry("a", Status::NeedsInput);
        e.detail = Some("Allow Bash?".to_string());
        e.result = Some("r".to_string());
        assert_eq!(snippet(&e, Attention::NeedsInput), "Allow Bash?");
    }

    #[test]
    fn needs_input_snippet_falls_back_to_intent() {
        let mut e = entry("a", Status::NeedsInput);
        e.intent = Some("i".to_string());
        assert_eq!(snippet(&e, Attention::NeedsInput), "i");
    }

    #[test]
    fn snippet_is_empty_without_text() {
        let e = entry("a", Status::Done);
        assert_eq!(snippet(&e, Attention::Done), "");
    }

    #[test]
    fn snippet_is_cut_to_snippet_max() {
        let mut e = entry("a", Status::Working);
        e.detail = Some("x".repeat(100));
        let text = snippet(&e, Attention::Busy);
        assert_eq!(text.chars().count(), SNIPPET_MAX);
        assert!(text.ends_with('…'));
    }

    #[test]
    fn candidates_keep_tracked_entries_in_order() {
        let mut hidden = entry("b", Status::Done);
        hidden.hidden = true;
        let mut child = entry("c", Status::Done);
        child.parent_id = Some("p".to_string());
        let entries = [
            entry("a", Status::Done),
            hidden,
            child,
            entry("d", Status::Working),
        ];
        let found = candidates(&entries);
        let keys: Vec<&str> = found.iter().map(|c| c.key.as_str()).collect();
        let attentions: Vec<Attention> = found.iter().map(|c| c.attention).collect();
        assert_eq!(keys, ["a", "d"]);
        assert_eq!(attentions, [Attention::Done, Attention::Busy]);
    }

    #[test]
    fn candidate_active_at_prefers_updated_at() {
        let mut e = entry("a", Status::Done);
        assert_eq!(
            candidates(&[e.clone()])[0].active_at,
            "2026-11-06T10:00:00Z"
        );
        e.updated_at = Some("2026-11-06T11:00:00Z".to_string());
        assert_eq!(candidates(&[e])[0].active_at, "2026-11-06T11:00:00Z");
    }

    #[test]
    fn first_seen_needs_input_is_announced_without_event() {
        let (next, events) = step(&Snapshot::default(), &[c("a", Attention::NeedsInput)], 0);
        assert!(events.is_empty());
        assert!(next.tracked["a"].announced);
    }

    #[test]
    fn needs_input_notifies_once_after_dwell() {
        let first = [c("a", Attention::Busy)];
        let (s0, e0) = step(&Snapshot::default(), &first, 0);
        assert!(e0.is_empty());

        let waiting = [c("a", Attention::NeedsInput)];
        let (s1, e1) = step(&s0, &waiting, 4_000);
        assert!(e1.is_empty());

        let (s2, e2) = step(&s1, &waiting, 8_000);
        assert_eq!(
            e2,
            [Event {
                key: "a".to_string(),
                name: "a".to_string(),
                snippet: String::new(),
                attention: Attention::NeedsInput,
                item: None,
            }]
        );

        let (_, e3) = step(&s2, &waiting, 12_000);
        assert!(e3.is_empty());
    }

    #[test]
    fn done_notifies_once_after_dwell() {
        let (s0, _) = step(&Snapshot::default(), &[c("a", Attention::Busy)], 0);
        let (s1, e1) = step(&s0, &[c("a", Attention::Done)], 4_000);
        assert!(e1.is_empty());
        let (s2, e2) = step(&s1, &[c("a", Attention::Done)], 8_000);
        assert_eq!(e2.len(), 1);
        assert_eq!(e2[0].attention, Attention::Done);
        let (_, e3) = step(&s2, &[c("a", Attention::Done)], 12_000);
        assert!(e3.is_empty());
    }

    #[test]
    fn done_again_after_work_notifies_again() {
        let (s0, _) = step(&Snapshot::default(), &[c("a", Attention::Done)], 0);
        let (s1, e1) = step(&s0, &[c("a", Attention::Busy)], 4_000);
        assert!(e1.is_empty());
        let (s2, e2) = step(&s1, &[c("a", Attention::Done)], 8_000);
        assert!(e2.is_empty());
        let (_, e3) = step(&s2, &[c("a", Attention::Done)], 12_000);
        assert_eq!(e3.len(), 1);
        assert_eq!(e3[0].attention, Attention::Done);
    }

    #[test]
    fn brief_needs_input_flicker_is_not_notified() {
        let (s0, _) = step(&Snapshot::default(), &[c("a", Attention::Busy)], 0);
        let (s1, _) = step(&s0, &[c("a", Attention::NeedsInput)], 4_000);
        let (s2, _) = step(&s1, &[c("a", Attention::Done)], 8_000);
        let (_, events) = step(&s2, &[c("a", Attention::Done)], 12_000);
        assert_eq!(events.len(), 1);
        assert_eq!(events[0].attention, Attention::Done);
    }

    #[test]
    fn dwell_is_inclusive_at_exactly_dwell_ms() {
        let (s0, _) = step(&Snapshot::default(), &[c("a", Attention::Busy)], 0);
        let (s1, e1) = step(&s0, &[c("a", Attention::NeedsInput)], 1_000);
        assert!(e1.is_empty());
        let (s2, e2) = step(&s1, &[c("a", Attention::NeedsInput)], 3_999);
        assert!(e2.is_empty());
        let (_, e3) = step(&s2, &[c("a", Attention::NeedsInput)], 4_000);
        assert_eq!(e3.len(), 1);
    }

    #[test]
    fn busy_is_never_an_event() {
        let (s0, _) = step(&Snapshot::default(), &[c("a", Attention::NeedsInput)], 0);
        let (s1, e1) = step(&s0, &[c("a", Attention::Busy)], 4_000);
        let (_, e2) = step(&s1, &[c("a", Attention::Busy)], 100_000);
        assert!(e1.is_empty());
        assert!(e2.is_empty());
    }

    #[test]
    fn dropped_key_seen_again_in_done_has_no_event() {
        let (s0, _) = step(&Snapshot::default(), &[c("a", Attention::Busy)], 0);
        let (s1, _) = step(&s0, &[], 4_000);
        assert!(!s1.tracked.contains_key("a"));
        let (_, events) = step(&s1, &[c("a", Attention::Done)], 8_000);
        assert!(events.is_empty());
    }

    #[test]
    fn event_carries_current_name() {
        let (s0, _) = step(&Snapshot::default(), &[c("a", Attention::Busy)], 0);
        let (s1, _) = step(&s0, &[c("a", Attention::NeedsInput)], 4_000);
        let mut renamed = c("a", Attention::NeedsInput);
        renamed.name = "renamed".to_string();
        let (_, events) = step(&s1, &[renamed], 8_000);
        assert_eq!(events[0].name, "renamed");
    }

    #[test]
    fn loop_attention_maps_blocked_and_needs_attention() {
        assert_eq!(
            loop_attention(&loop_entry("a", Some("blocked"))),
            Some(Attention::Blocked)
        );
        assert_eq!(
            loop_attention(&loop_entry("a", Some("needs_attention"))),
            Some(Attention::RunNeedsAttention)
        );
        assert_eq!(loop_attention(&loop_entry("a", Some("other"))), None);
        assert_eq!(loop_attention(&loop_entry("a", None)), None);
    }

    #[test]
    fn loop_attention_is_none_without_workspace_or_loop_run() {
        let mut no_workspace = loop_entry("a", Some("blocked"));
        no_workspace.workspace_id = None;
        assert_eq!(loop_attention(&no_workspace), None);
        assert_eq!(loop_attention(&entry("a", Status::NeedsInput)), None);
    }

    #[test]
    fn loop_run_raised_in_first_listing_is_not_notified() {
        let (next, events) = loop_step(
            &LoopSnapshot::default(),
            &[loop_entry("a", Some("blocked"))],
            0,
        );
        assert!(events.is_empty());
        assert!(next.seeded);
        assert!(next.notified.contains("a"));
    }

    #[test]
    fn loop_run_raised_later_notifies_once_after_dwell() {
        let (s0, _) = loop_step(&LoopSnapshot::default(), &[entry("a", Status::Done)], 0);
        let raised = [loop_entry("a", Some("blocked"))];
        let (s1, e1) = loop_step(&s0, &raised, 0);
        assert!(e1.is_empty());
        let (s2, e2) = loop_step(&s1, &raised, DWELL_MS - 1);
        assert!(e2.is_empty());
        let (s3, e3) = loop_step(&s2, &raised, DWELL_MS);
        assert_eq!(
            e3,
            [Event {
                key: "a".to_string(),
                name: "a".to_string(),
                snippet: String::new(),
                attention: Attention::Blocked,
                item: None,
            }]
        );
        let (_, e4) = loop_step(&s3, &raised, 100_000);
        assert!(e4.is_empty());
    }

    #[test]
    fn loop_run_moving_to_blocked_after_notice_is_not_renotified() {
        let (s0, _) = loop_step(&seeded(), &[loop_entry("a", Some("needs_attention"))], 0);
        let (s1, e1) = loop_step(&s0, &[loop_entry("a", Some("needs_attention"))], DWELL_MS);
        assert_eq!(e1.len(), 1);
        assert_eq!(e1[0].attention, Attention::RunNeedsAttention);
        let (_, e2) = loop_step(&s1, &[loop_entry("a", Some("blocked"))], DWELL_MS * 2);
        assert!(e2.is_empty());
    }

    #[test]
    fn loop_run_raised_again_after_resolving_is_not_renotified() {
        let (s0, _) = loop_step(&seeded(), &[loop_entry("a", Some("blocked"))], 0);
        let (s1, e1) = loop_step(&s0, &[loop_entry("a", Some("blocked"))], DWELL_MS);
        assert_eq!(e1.len(), 1);
        let (s2, _) = loop_step(&s1, &[loop_entry("a", None)], DWELL_MS * 2);
        let (_, e3) = loop_step(&s2, &[loop_entry("a", Some("blocked"))], DWELL_MS * 3);
        assert!(e3.is_empty());
    }

    #[test]
    fn loop_run_needs_attention_gives_run_needs_attention() {
        let (s0, _) = loop_step(&seeded(), &[], 0);
        let raised = [loop_entry("a", Some("needs_attention"))];
        let (s1, _) = loop_step(&s0, &raised, 0);
        let (_, events) = loop_step(&s1, &raised, DWELL_MS);
        assert_eq!(events[0].attention, Attention::RunNeedsAttention);
    }

    #[test]
    fn entries_without_workspace_or_loop_run_give_no_loop_event() {
        let mut no_workspace = loop_entry("b", Some("blocked"));
        no_workspace.workspace_id = None;
        let entries = [no_workspace, entry("c", Status::NeedsInput)];
        let (s0, _) = loop_step(&seeded(), &entries, 0);
        let (s1, events) = loop_step(&s0, &entries, DWELL_MS);
        assert!(events.is_empty());
        assert!(s1.pending.is_empty());
    }

    #[test]
    fn loop_raised_candidate_gets_no_regular_event() {
        let raised = Candidate {
            loop_raised: true,
            ..c("a", Attention::NeedsInput)
        };
        let (s0, _) = step(&Snapshot::default(), &[c("a", Attention::Busy)], 0);
        let (s1, _) = step(&s0, std::slice::from_ref(&raised), 4_000);
        let (_, events) = step(&s1, &[raised], 8_000);
        assert!(events.is_empty());
    }

    #[test]
    fn candidates_mark_loop_raised_runs() {
        let found = candidates(&[loop_entry("a", Some("blocked")), entry("b", Status::Done)]);
        assert!(found[0].loop_raised);
        assert!(!found[1].loop_raised);
    }
}
