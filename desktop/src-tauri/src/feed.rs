//! The person's feed (ADR 0102): one `ws message feed` long-poll for every
//! workspace on this machine, and which of its items are new enough to alert.

use crate::mail::Pace;
use crate::model::Entry;
use crate::runner::{parse_json, ws_error, AppError, Runner};
use crate::tray::attention::{truncate, Attention, Event};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::{BTreeSet, VecDeque};
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::time::{Duration, Instant};
use tokio::io::{AsyncRead, AsyncReadExt};
use tokio::process::Command;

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
pub fn step(seen: &Seen, feed: &Feed, entries: &[Entry]) -> (Seen, Vec<Event>) {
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
    locate(&mut events, entries);
    (seen.with(current.into_iter()), events)
}

/// What an item asks of the person; None for a type this app doesn't know.
fn attention(item: &FeedItem) -> Option<Attention> {
    Some(match item.kind.as_str() {
        "question" if item.via == "child" => Attention::ChildAsks,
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
    let name = clean(&item.workspace_name);
    Event {
        key: item.workspace.clone(),
        name: if name.is_empty() {
            clean(&item.workspace)
        } else {
            name
        },
        snippet: clean(&item.title),
        attention,
        item: Some(item.id.clone()),
    }
}

/// Names each loop run's event after its loop, from the listing.
pub fn locate(events: &mut [Event], entries: &[Entry]) {
    for event in events {
        if event.attention != Attention::LoopItem {
            continue;
        }
        let run = entries
            .iter()
            .find(|entry| entry.environment == "local" && entry.key == event.key)
            .and_then(|entry| entry.loop_run.as_ref());
        if let Some(run) = run {
            event.name = clean(&run.loop_name);
        }
    }
}

/// The workspaces with an open question, whose agents' own "needs input" and
/// "done" would alert a second time.
pub fn asking(feed: &Feed) -> BTreeSet<String> {
    feed.items
        .iter()
        .filter(|item| item.open && item.kind == "question")
        .map(|item| item.workspace.clone())
        .collect()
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

/// Runs until `publish` returns false, or `ws` turns out to have no feed.
/// `publish` gets every answer, with the events of its new items.
pub async fn watch_forever(
    runner: Runner,
    seen_file: Option<PathBuf>,
    publish: impl FnMut(&Feed, &[Event]) -> bool,
) {
    watch(runner, seen_file, TIMING, publish).await
}

async fn watch(
    runner: Runner,
    seen_file: Option<PathBuf>,
    timing: Timing,
    mut publish: impl FnMut(&Feed, &[Event]) -> bool,
) {
    let mut seen = seen_file.as_deref().and_then(Seen::load);
    let mut version = String::new();
    let mut quick = 0u32;
    loop {
        let started = Instant::now();
        let feed = match fetch(&runner, &version, timing.call).await {
            Ok(feed) => feed,
            Err(err) if has_no_feed(&err) => {
                eprintln!(
                    "feed: this `ws` has no feed, not watching it: {}",
                    err.message
                );
                return;
            }
            Err(err) => {
                eprintln!("feed: watching failed: {}: {}", err.code, err.message);
                tokio::time::sleep(timing.retry).await;
                continue;
            }
        };
        // With nothing to compare to, this is the first run: nothing is new.
        let (next, events) = match &seen {
            Some(seen) => step(seen, &feed, &[]),
            None => (Seen::all(&feed), Vec::new()),
        };
        if !publish(&feed, &events) {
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

/// One `ws message feed` call. `Runner` reads all a program prints, so this
/// runs `ws` itself to stop at OUTPUT_MAX.
async fn fetch(runner: &Runner, version: &str, limit: Duration) -> Result<Feed, AppError> {
    let failed = |err: std::io::Error| match err.kind() {
        std::io::ErrorKind::NotFound => AppError::new(
            "ws_missing",
            format!("`ws` isn't on PATH ({})", runner.path()),
        ),
        _ => AppError::new("internal", format!("running ws: {err}")),
    };
    let mut child = Command::new("ws")
        .args(feed_args(version))
        .env("PATH", runner.path())
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true)
        .spawn()
        .map_err(failed)?;
    let stdout = child.stdout.take();
    let stderr = child.stderr.take();
    let finished = async {
        let (out, err) = tokio::try_join!(read_capped(stdout), read_capped(stderr))?;
        let status = child.wait().await.map_err(failed)?;
        Ok::<_, AppError>((status, out, err))
    };
    let (status, out, err) = tokio::time::timeout(limit, finished)
        .await
        .map_err(|_| AppError::new("ws_timeout", "ws message feed didn't finish"))??;
    if !status.success() {
        return Err(ws_error(String::from_utf8_lossy(&err).trim()));
    }
    parse_json(&out, "ws")
}

/// All of `source`, or an error once it has given more than OUTPUT_MAX.
async fn read_capped(source: Option<impl AsyncRead + Unpin>) -> Result<Vec<u8>, AppError> {
    let mut out = Vec::new();
    if let Some(source) = source {
        // A read error ends the output; the exit status says how it went.
        let _ = source
            .take(OUTPUT_MAX as u64 + 1)
            .read_to_end(&mut out)
            .await;
    }
    if out.len() > OUTPUT_MAX {
        return Err(AppError::new(
            "unexpected_output",
            format!("ws printed more than {OUTPUT_MAX} bytes"),
        ));
    }
    Ok(out)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::model::{Status, WsLoopRun};
    use crate::test_support::{scripted_ws, ws_calls};
    use crate::tray::attention::testing::entry;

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
        let (seen, events) = step(&Seen::default(), &feed, &[]);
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
        assert!(step(&seen, &feed, &[]).1.is_empty());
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
        let (seen, events) = step(&Seen::default(), &feed(items), &[]);
        assert!(events.is_empty());
        assert_eq!(seen, Seen::default());
    }

    #[test]
    fn step_maps_each_type() {
        let child = FeedItem {
            via: "child".to_string(),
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
        let got: Vec<Attention> = step(&Seen::default(), &feed(items), &[])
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
    fn step_names_a_loop_run_after_its_loop() {
        let mut run = entry("w1", Status::NeedsInput);
        run.loop_run = Some(WsLoopRun {
            loop_name: "deps-bump".to_string(),
            attention: Some("blocked".to_string()),
        });
        let (_, events) = step(
            &Seen::default(),
            &feed(vec![item("m-1", "loop_blocked")]),
            &[run],
        );
        assert_eq!(events[0].name, "deps-bump");
    }

    #[test]
    fn names_and_titles_lose_control_characters_and_are_cut() {
        let hostile = FeedItem {
            workspace_name: "a\u{1b}[2J\nb\u{7}".to_string(),
            title: "é".repeat(300),
            ..item("m-1", "question")
        };
        let (_, events) = step(&Seen::default(), &feed(vec![hostile]), &[]);
        assert_eq!(events[0].name, "a[2J b");
        assert_eq!(events[0].snippet.chars().count(), TEXT_MAX);
    }

    #[test]
    fn seen_keeps_at_most_500_and_never_forgets_an_open_item() {
        let old: Vec<String> = (0..SEEN_MAX).map(|i| format!("old-{i}")).collect();
        let seen = Seen::default().with(old.iter().map(String::as_str));
        let open = feed(vec![item("old-499", "question"), item("new", "question")]);
        let (next, events) = step(&seen, &open, &[]);
        assert_eq!(ids(&events), ["new"]);
        assert_eq!(next.0.len(), SEEN_MAX);
        assert!(step(&next, &open, &[]).1.is_empty());
    }

    #[test]
    fn asking_names_the_workspaces_with_an_open_question() {
        let other = FeedItem {
            workspace: "w2".to_string(),
            ..item("m-2", "message")
        };
        let got = asking(&feed(vec![item("m-1", "question"), other]));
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
        let publish = |_: &Feed, events: &[Event]| {
            got.push(ids(events).into_iter().map(str::to_string).collect());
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
    async fn a_ws_without_the_feed_stops_the_watcher() {
        for old in [
            r#"echo '{"error":{"code":"usage","message":"unknown flag: --wait"}}' >&2; rc=2"#,
            r#"echo 'ws: unknown command "message" for "ws"' >&2; rc=2"#,
        ] {
            let data = tempfile::tempdir().unwrap();
            let (dir, runner) = scripted_ws(&[old]);
            run(runner, &data.path().join(FILE_NAME), 1).await;
            assert_eq!(ws_calls(&dir).len(), 1);
        }
    }

    #[tokio::test]
    async fn output_past_the_limit_is_refused() {
        let (_dir, runner) = scripted_ws(&["head -c 17000000 /dev/zero"]);
        let err = fetch(&runner, "", QUICK.call).await.unwrap_err();
        assert_eq!(err.code, "unexpected_output");
        assert!(err.message.contains("more than"), "{}", err.message);
    }

    #[test]
    fn a_long_version_is_not_passed_back() {
        let long = "x".repeat(VERSION_MAX + 1);
        assert!(!feed_args(&long).iter().any(|a| a.starts_with("--version")));
    }
}
