//! The wiki scan (design.md Desktop, Desktop scan): every 30 s, read what each
//! local agent's transcript gained, find `@wiki:` references outside code in
//! user messages and agent replies, and hand them to `ws wiki scan record -`,
//! which records each (message, page) pair once. It walks transcripts with
//! the artifact scan's helpers in `citations`; only the marker and the
//! reference grammar differ.

use crate::citations::{self, Citation, Cursor, Format, ScanInput, Step, Target};
use crate::model::WsList;
use crate::runner::Runner;
use crate::transcript::{self, Item};
use serde::Deserialize;
use serde_json::Value;
use std::collections::HashMap;
use std::io::{Read, Seek, SeekFrom};
use std::path::{Path, PathBuf};

const REF_PREFIX: &str = "@wiki:";
const MARKER: &[u8] = REF_PREFIX.as_bytes();
const HINT_MARKER: &str = "run \"ws machine wiki get <ref>\"";
const WP_HEX: usize = 12;
const MAX_PATH_BYTES: usize = 200;
const MAX_FRAGMENT_BYTES: usize = 128;

/// The wiki references in text outside code, as `@wiki:<scope>/<path>` or
/// `@wiki:wp-<12 hex>`, without `#heading` and without repeats, in
/// first-seen order.
pub fn refs_in(text: &str) -> Vec<String> {
    let plain = citations::blank_code(text);
    let mut refs: Vec<String> = Vec::new();
    let mut rest = plain.as_str();
    while let Some(at) = rest.find(REF_PREFIX) {
        rest = &rest[at + REF_PREFIX.len()..];
        if let Some(found) = reference_at(rest) {
            if !refs.contains(&found) {
                refs.push(found);
            }
        }
    }
    refs
}

/// The reference at the start of text, just past `@wiki:`. The candidate is
/// the run of reference characters, less trailing sentence punctuation.
fn reference_at(text: &str) -> Option<String> {
    let end = text
        .find(|c: char| !(c.is_ascii_alphanumeric() || "._/:#-".contains(c)))
        .unwrap_or(text.len());
    let run = text[..end].trim_end_matches(['.', ',', ')', '/', '#', ':']);
    let (target, fragment) = match run.split_once('#') {
        Some((target, fragment)) => (target, Some(fragment)),
        None => (run, None),
    };
    if fragment.is_some_and(|f| !valid_fragment(f)) {
        return None;
    }
    valid_target(target).then(|| format!("{REF_PREFIX}{target}"))
}

fn valid_fragment(fragment: &str) -> bool {
    (1..=MAX_FRAGMENT_BYTES).contains(&fragment.len())
        && fragment
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b"._-".contains(&b))
}

/// `wp-` and 12 lower-case hex digits, or a scope and a page path.
fn valid_target(target: &str) -> bool {
    if let Some(hex) = target.strip_prefix("wp-") {
        return hex.len() == WP_HEX
            && hex
                .bytes()
                .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b));
    }
    let Some((scope, path)) = split_scope(target) else {
        return false;
    };
    crate::wiki::valid_scope(scope) && valid_path(path)
}

/// The scope and the path of a target. A `repo:` scope has three parts
/// (host, owner, name); the others have one.
fn split_scope(target: &str) -> Option<(&str, &str)> {
    let parts = if target.starts_with("repo:") { 3 } else { 1 };
    let cut = target.match_indices('/').nth(parts - 1)?.0;
    Some((&target[..cut], &target[cut + 1..]))
}

/// A page path: `[a-z0-9][a-z0-9._/-]*`, at most 200 bytes.
fn valid_path(path: &str) -> bool {
    let Some((first, rest)) = path.as_bytes().split_first() else {
        return false;
    };
    path.len() <= MAX_PATH_BYTES
        && (first.is_ascii_lowercase() || first.is_ascii_digit())
        && rest
            .iter()
            .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b"._/-".contains(b))
}

/// The citation one transcript line holds: user messages without the hint
/// line, and agent replies, as `citations::citations_of` reads them.
fn citation_of(format: Format, line_at: u64, entry: &Value) -> Option<Citation> {
    let items = match format {
        Format::Claude => transcript::items_of(entry),
        Format::Runner => transcript::runner_event_items(entry),
    };
    let mut refs: Vec<String> = Vec::new();
    let mut at = None;
    for item in &items {
        let (text, when) = match item {
            Item::User { text, at, .. } if !text.contains(HINT_MARKER) => (text, at),
            Item::Assistant { text, at, .. } => (text, at),
            // Only the person's own messages count as a user's (design §3.6).
            Item::Message {
                direction,
                from,
                text,
                at,
                ..
            } if direction == "in" && from == "person" && !text.contains(HINT_MARKER) => (text, at),
            _ => continue,
        };
        for r in refs_in(text) {
            if !refs.contains(&r) {
                refs.push(r);
            }
        }
        at = at.or_else(|| when.clone());
    }
    let key = citations::message_key(format, line_at, entry)?;
    (!refs.is_empty()).then_some(Citation { key, at, refs })
}

/// Reads up to STEP_BYTES of whole lines of path from offset, or from 0 when
/// the file is shorter than offset, and returns their citations. Same rules
/// as `citations::scan_step`, with this module's marker.
fn scan_step(path: &Path, offset: u64, format: Format) -> std::io::Result<Option<Step>> {
    let mut file = match std::fs::File::open(path) {
        Ok(f) => f,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(e) => return Err(e),
    };
    let len = file.metadata()?.len();
    let reset = len < offset;
    let start = if reset { 0 } else { offset };
    file.seek(SeekFrom::Start(start))?;
    let mut bytes = Vec::new();
    file.take(citations::STEP_BYTES).read_to_end(&mut bytes)?;
    let complete = bytes.iter().rposition(|&b| b == b'\n').map_or(0, |i| i + 1);
    if complete == 0 {
        let skip = if bytes.len() as u64 == citations::STEP_BYTES {
            citations::STEP_BYTES
        } else {
            0
        };
        return Ok(Some(Step {
            citations: Vec::new(),
            next: start + skip,
            reset,
        }));
    }
    let (found, used) = citations_in(&bytes[..complete], start, format);
    Ok(Some(Step {
        citations: found,
        next: start + used as u64,
        reset,
    }))
}

/// The citations in whole lines, and how many bytes were used: all of them,
/// unless MAX_CITATIONS was reached first.
fn citations_in(bytes: &[u8], start: u64, format: Format) -> (Vec<Citation>, usize) {
    let mut found: Vec<Citation> = Vec::new();
    let mut used = 0;
    for line in bytes.split_inclusive(|&b| b == b'\n') {
        let line_at = start + used as u64;
        used += line.len();
        if !citations::contains(line, MARKER) {
            continue;
        }
        let Ok(entry) = serde_json::from_slice::<Value>(line) else {
            continue;
        };
        if let Some(c) = citation_of(format, line_at, &entry) {
            found.push(c);
        }
        if found.len() == citations::MAX_CITATIONS {
            break;
        }
    }
    (found, used)
}

#[derive(Deserialize)]
struct Cursors {
    cursors: Vec<StoredCursor>,
}

#[derive(Deserialize)]
struct StoredCursor {
    workspace: String,
    transcript: String,
    offset: u64,
}

#[derive(Deserialize)]
struct Recorded {
    offset: u64,
}

/// The sweep's state: each workspace's cursor, loaded once from `ws`.
#[derive(Default)]
struct Sweeper {
    cursors: HashMap<String, Cursor>,
    loaded: bool,
}

impl Sweeper {
    async fn load(&mut self, runner: &Runner) {
        let args = strings(&["wiki", "scan", "cursors", "--json"]);
        let Ok(stored) = runner.ws_json_as_given::<Cursors>(&args).await else {
            return;
        };
        for c in stored.cursors {
            let cursor = Cursor {
                transcript: PathBuf::from(c.transcript),
                offset: c.offset,
                stored: c.offset,
            };
            self.cursors.insert(c.workspace, cursor);
        }
        self.loaded = true;
    }

    /// One pass over every local agent. Failures leave the cursor where it
    /// was, so the next pass tries again.
    async fn sweep(&mut self, runner: &Runner, state_dir: &Path, jobs_dir: Option<&Path>) {
        if !self.loaded {
            self.load(runner).await;
            if !self.loaded {
                return;
            }
        }
        let Ok(list) = runner.ws_json::<WsList>(&strings(&["list", "--all"])).await else {
            return;
        };
        let found = citations::targets(&list, state_dir, jobs_dir);
        self.cursors
            .retain(|id, _| found.iter().any(|t| &t.workspace == id));
        for target in found {
            self.scan(runner, target).await;
        }
    }

    async fn scan(&mut self, runner: &Runner, target: Target) {
        let cursor = self.cursors.get(&target.workspace).cloned();
        let start = citations::start_of(cursor.as_ref(), &target.path);
        let path = target.path.clone();
        let format = target.format;
        let read = tokio::task::spawn_blocking(move || scan_step(&path, start, format)).await;
        let Ok(Ok(Some(step))) = read else {
            return;
        };
        if step.next == start && !step.reset && cursor.is_some() {
            return;
        }
        if !citations::should_record(cursor.as_ref(), &target.path, &step) {
            let stored = cursor.map_or(0, |c| c.stored);
            self.cursors.insert(
                target.workspace,
                Cursor {
                    transcript: target.path,
                    offset: step.next,
                    stored,
                },
            );
            return;
        }
        self.record(runner, target, step).await;
    }

    async fn record(&mut self, runner: &Runner, target: Target, step: Step) {
        let input = ScanInput {
            version: 1,
            workspace: target.workspace.clone(),
            transcript: target.path.to_string_lossy().into_owned(),
            offset: step.next,
            citations: step.citations,
        };
        let bytes = serde_json::to_vec(&input).unwrap_or_default();
        let args = strings(&["wiki", "scan", "record", "-", "--json"]);
        match runner
            .ws_json_with_input::<Recorded>(&args, Some(&bytes))
            .await
        {
            Ok(done) => {
                let offset = done.offset.max(step.next);
                self.cursors.insert(
                    target.workspace,
                    Cursor {
                        transcript: target.path,
                        offset,
                        stored: offset,
                    },
                );
            }
            Err(err) if err.code == "workspace_not_found" => {
                self.cursors.remove(&target.workspace);
            }
            Err(_) => {}
        }
    }
}

/// Runs the wiki scan every SWEEP_EVERY while the app runs.
pub async fn sweep_forever(runner: Runner, jobs_dir: Option<PathBuf>) {
    let Some(state_dir) = crate::commands::ws_state_dir(|name| std::env::var(name).ok()) else {
        return;
    };
    let mut sweeper = Sweeper::default();
    loop {
        sweeper
            .sweep(&runner, &state_dir, jobs_dir.as_deref())
            .await;
        tokio::time::sleep(citations::SWEEP_EVERY).await;
    }
}

fn strings(args: &[&str]) -> Vec<String> {
    args.iter().map(|s| s.to_string()).collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;
    use std::os::unix::fs::PermissionsExt;

    const TIME: &str = "2026-12-01T10:00:00Z";

    fn user_line(uuid: &str, text: &str) -> String {
        let line = serde_json::json!({"type": "user", "uuid": uuid, "timestamp": TIME, "message": {"content": text}});
        format!("{line}\n")
    }

    fn assistant_line(uuid: &str, text: &str) -> String {
        let content = serde_json::json!([{"type": "text", "text": text}]);
        let line = serde_json::json!({"type": "assistant", "uuid": uuid, "timestamp": TIME, "message": {"content": content}});
        format!("{line}\n")
    }

    fn write(dir: &Path, lines: &[String]) -> PathBuf {
        let path = dir.join("t.jsonl");
        std::fs::write(&path, lines.concat()).unwrap();
        path
    }

    /// A directory holding a fake `ws` script, for PATH. The script writes
    /// its arguments to `args` and its stdin to `stdin`.
    fn fake_ws(body: &str) -> (tempfile::TempDir, Runner) {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("ws");
        let script = format!(
            "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"{args}\"\ncat > \"{stdin}\"\n{body}\n",
            args = dir.path().join("args").display(),
            stdin = dir.path().join("stdin").display(),
        );
        std::fs::write(&path, script).unwrap();
        std::fs::set_permissions(&path, std::fs::Permissions::from_mode(0o755)).unwrap();
        let runner = Runner::new(format!("{}:/bin:/usr/bin", dir.path().display()));
        (dir, runner)
    }

    #[test]
    fn only_a_message_from_the_person_counts_as_a_user_message() {
        let person = serde_json::json!({"kind": "message_in", "time": TIME, "id": "m-1", "msg_kind": "note", "from": {"kind": "person", "relation": "person"}, "body": "see @wiki:local/notes"});
        let agent = serde_json::json!({"kind": "message_in", "time": TIME, "id": "m-2", "msg_kind": "note", "from": {"kind": "agent", "workspace": "w1", "relation": "child"}, "body": "see @wiki:local/notes"});
        let found = citation_of(Format::Runner, 7, &person).unwrap();
        assert_eq!(found.key, "r7");
        assert_eq!(found.refs, ["@wiki:local/notes"]);
        assert!(citation_of(Format::Runner, 8, &agent).is_none());
    }

    #[test]
    fn refs_in_finds_wiki_references_outside_code() {
        let text = "see @wiki:local/notes, `@wiki:global/x` and\n```\n@wiki:local/code\n```\nthen @wiki:wp-3f9a0c1d2e4b#intro.";
        assert_eq!(
            refs_in(text),
            ["@wiki:local/notes", "@wiki:wp-3f9a0c1d2e4b"]
        );
    }

    #[test]
    fn refs_in_keeps_repo_and_project_scopes_and_drops_punctuation() {
        assert_eq!(
            refs_in("(@wiki:project:infra/runbooks/deploy) and @wiki:repo:github.com/acme/app/docs/readme."),
            [
                "@wiki:project:infra/runbooks/deploy",
                "@wiki:repo:github.com/acme/app/docs/readme"
            ]
        );
    }

    #[test]
    fn refs_in_stops_a_reference_before_a_colon_ending_the_sentence() {
        assert_eq!(refs_in("@wiki:local/a: see it"), ["@wiki:local/a"]);
    }

    #[test]
    fn refs_in_skips_what_is_not_a_reference() {
        for bad in [
            "@wiki:",
            "@wiki:Local/notes",
            "@wiki:local",
            "@wiki:wp-XYZ",
            "@wiki:wp-3f9a0c1d2e4",
            "@wiki:project:Infra/a",
            "@wiki:local/a#bad#frag",
        ] {
            assert!(refs_in(bad).is_empty(), "{bad:?} should find nothing");
        }
    }

    #[test]
    fn citation_of_reads_agent_replies_and_keys_them_by_uuid() {
        let line = assistant_line("a1", "read @wiki:local/a");
        let entry: Value = serde_json::from_str(&line).unwrap();
        let found = citation_of(Format::Claude, 0, &entry).unwrap();
        assert_eq!(found.key, "a1");
        assert_eq!(found.refs, ["@wiki:local/a"]);
    }

    #[test]
    fn citation_of_skips_the_hint_line() {
        let hint =
            format!("(Wiki pages @wiki:local/a: {HINT_MARKER} for each, then read the file.)");
        let line = user_line("u1", &hint);
        let entry: Value = serde_json::from_str(&line).unwrap();
        let items = transcript::items_of(&entry);
        assert!(
            matches!(items.as_slice(), [Item::User { .. }]),
            "the hint must reach the user-item check: {items:?}"
        );
        assert!(citation_of(Format::Claude, 0, &entry).is_none());
    }

    #[test]
    fn citation_of_needs_a_key_ws_accepts() {
        let line = serde_json::json!({"type": "user", "message": {"content": "@wiki:local/a"}});
        assert!(citation_of(Format::Claude, 0, &line).is_none());
    }

    #[test]
    fn scan_step_reads_whole_lines_and_leaves_a_partial_one() {
        let dir = tempfile::tempdir().unwrap();
        let first = user_line("u1", "@wiki:local/a");
        let path = write(dir.path(), std::slice::from_ref(&first));
        let mut file = std::fs::OpenOptions::new()
            .append(true)
            .open(&path)
            .unwrap();
        file.write_all(b"{\"type\":\"user\"").unwrap();
        let step = scan_step(&path, 0, Format::Claude).unwrap().unwrap();
        assert_eq!(step.citations.len(), 1);
        assert_eq!(step.next, first.len() as u64);
        assert!(!step.reset);
    }

    #[test]
    fn scan_step_resets_when_the_transcript_is_shorter_than_the_cursor() {
        let dir = tempfile::tempdir().unwrap();
        let path = write(dir.path(), &[user_line("u1", "@wiki:local/a")]);
        let step = scan_step(&path, 10_000, Format::Claude).unwrap().unwrap();
        assert!(step.reset);
        assert_eq!(step.citations.len(), 1);
    }

    #[test]
    fn scan_step_is_none_for_a_missing_transcript() {
        let dir = tempfile::tempdir().unwrap();
        let missing = dir.path().join("none.jsonl");
        assert!(scan_step(&missing, 0, Format::Claude).unwrap().is_none());
    }

    #[tokio::test]
    async fn load_reads_each_workspaces_stored_cursor() {
        let body = r#"echo '{"cursors":[{"workspace":"w-1","transcript":"/t/x.jsonl","offset":42,"updated_at":"t"}],"warnings":[]}'"#;
        let (dir, runner) = fake_ws(body);
        let mut sweeper = Sweeper::default();
        sweeper.load(&runner).await;
        assert!(sweeper.loaded);
        let cursor = &sweeper.cursors["w-1"];
        assert_eq!(cursor.offset, 42);
        assert_eq!(cursor.transcript, PathBuf::from("/t/x.jsonl"));
        let args = std::fs::read_to_string(dir.path().join("args")).unwrap();
        assert_eq!(
            args.lines().collect::<Vec<_>>(),
            ["wiki", "scan", "cursors", "--json"]
        );
    }

    #[tokio::test]
    async fn record_sends_version_one_and_the_citations_on_stdin() {
        let (dir, runner) =
            fake_ws(r#"echo '{"offset":7,"recorded":1,"skipped":0,"failed":0,"warnings":[]}'"#);
        let target = Target {
            workspace: "w-1".to_string(),
            path: PathBuf::from("/t/x.jsonl"),
            format: Format::Claude,
        };
        let step = Step {
            citations: vec![Citation {
                key: "u1".to_string(),
                at: None,
                refs: vec!["@wiki:local/a".to_string()],
            }],
            next: 7,
            reset: false,
        };
        let mut sweeper = Sweeper::default();
        sweeper.record(&runner, target, step).await;
        let args = std::fs::read_to_string(dir.path().join("args")).unwrap();
        assert_eq!(
            args.lines().collect::<Vec<_>>(),
            ["wiki", "scan", "record", "-", "--json"]
        );
        let stdin: Value =
            serde_json::from_str(&std::fs::read_to_string(dir.path().join("stdin")).unwrap())
                .unwrap();
        assert_eq!(stdin["version"], 1);
        assert_eq!(stdin["workspace"], "w-1");
        assert_eq!(stdin["citations"][0]["refs"][0], "@wiki:local/a");
        assert_eq!(sweeper.cursors["w-1"].offset, 7);
    }
}
