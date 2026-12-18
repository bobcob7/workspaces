//! The desktop's marks for starting an Ask agent (Ask Phase 0, S6), kept in
//! `state/<id>/timings.json` beside the marks `ws claude` wrote (schema v1,
//! Ask Phase 0 tasks.md T1). All marks are Unix milliseconds.

use crate::artifacts::valid_workspace;
use crate::runner::AppError;
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;
use std::io::Write;
use std::os::unix::fs::OpenOptionsExt;
use std::path::Path;

/// The marks the desktop may record (S6).
pub const DESKTOP_MARKS: &[&str] = &[
    "t0",
    "dialog_painted",
    "ipc_returned",
    "ready_for_input",
    "first_answer",
    // The name before first_answer: still accepted on record so an old client keeps working. The UI does not display it.
    "first_token",
];

/// The file's name in each workspace's state directory.
pub const TIMINGS_FILE: &str = "timings.json";

const VERSION: u32 = 1;
/// The most marks one call may record.
const MAX_MARKS: usize = 5;
/// The largest mark: the largest integer a JavaScript number holds exactly.
const MAX_MARK: u64 = 1 << 53;
/// A timings file larger than this is replaced rather than read.
const MAX_FILE: u64 = 64 * 1024;

/// The marks `ws claude` recorded when it started the session.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct WsMarks {
    pub ws_started: u64,
    pub workspace_ready: u64,
    pub session_started: u64,
}

/// state/<id>/timings.json (schema v1, tasks.md T1). Serialized as is
/// (snake_case keys) to the frontend too: the names are the spec's.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct Timings {
    pub v: u32,
    pub workspace: String,
    pub ws: Option<WsMarks>,
    #[serde(default)]
    pub desktop: BTreeMap<String, u64>,
}

impl Timings {
    fn new(id: &str) -> Self {
        Self {
            v: VERSION,
            workspace: id.to_string(),
            ws: None,
            desktop: BTreeMap::new(),
        }
    }
}

/// Reads state_dir/<id>/timings.json (missing, unreadable, over 64 KiB or
/// not schema v1: starts from {v:1, workspace:id, ws:null, desktop:{}}),
/// sets each given desktop mark (a later value replaces an earlier one),
/// writes it back atomically (temp file in the same directory, then
/// rename, mode 0o600) and returns it. `ws` is never changed.
///
/// Refuses, writing nothing: a bad workspace id, a mark name not in
/// `DESKTOP_MARKS`, a value of 0 or above 2^53, more than 5 marks, and a
/// missing `state/<id>` directory (the workspace may have been removed).
pub fn record(
    state_dir: &Path,
    id: &str,
    marks: &BTreeMap<String, u64>,
) -> Result<Timings, AppError> {
    check_request(id, marks)?;
    let dir = state_dir.join(id);
    if !dir.is_dir() {
        return Err(AppError::new(
            "workspace_not_found",
            format!("workspace {id} has no state directory"),
        ));
    }
    let path = dir.join(TIMINGS_FILE);
    let mut timings = read(&path, id).unwrap_or_else(|| Timings::new(id));
    timings
        .desktop
        .extend(marks.iter().map(|(name, value)| (name.clone(), *value)));
    write(&path, &timings)?;
    Ok(timings)
}

fn check_request(id: &str, marks: &BTreeMap<String, u64>) -> Result<(), AppError> {
    if !valid_workspace(id) || id.starts_with('-') {
        return Err(bad_args(format!("{id:?} is not a workspace id")));
    }
    if marks.len() > MAX_MARKS {
        return Err(bad_args(format!("at most {MAX_MARKS} marks per call")));
    }
    for (name, value) in marks {
        if !DESKTOP_MARKS.contains(&name.as_str()) {
            return Err(bad_args(format!(
                "{name:?} isn't a mark the desktop records"
            )));
        }
        if *value == 0 || *value > MAX_MARK {
            return Err(bad_args(format!("mark {name} must be from 1 to 2^53")));
        }
    }
    Ok(())
}

fn bad_args(message: impl Into<String>) -> AppError {
    AppError::new("bad_args", message)
}

/// The file's timings if it is a readable, small schema-v1 file for `id`.
fn read(path: &Path, id: &str) -> Option<Timings> {
    let meta = std::fs::metadata(path).ok()?;
    if meta.len() > MAX_FILE {
        return None;
    }
    let bytes = std::fs::read(path).ok()?;
    let timings: Timings = serde_json::from_slice(&bytes).ok()?;
    (timings.v == VERSION && timings.workspace == id).then_some(timings)
}

/// Writes a temp file beside `path` with mode 0600 and renames it into
/// place, so a crash leaves the old file or the new one.
fn write(path: &Path, timings: &Timings) -> Result<(), AppError> {
    let fail = |err: std::io::Error| {
        AppError::new(
            "state_write_failed",
            format!("writing {}: {err}", path.display()),
        )
    };
    let bytes = serde_json::to_vec_pretty(timings)
        .map_err(|err| AppError::new("internal", err.to_string()))?;
    let tmp = path.with_extension("json.tmp");
    // A leftover temp file keeps its old mode, so drop it before creating one.
    std::fs::remove_file(&tmp).ok();
    let mut out = std::fs::OpenOptions::new()
        .write(true)
        .create_new(true)
        .mode(0o600)
        .open(&tmp)
        .map_err(fail)?;
    out.write_all(&bytes).map_err(fail)?;
    std::fs::rename(&tmp, path).map_err(fail)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::fs::PermissionsExt;

    const ID: &str = "ask-buff-bear-42-3f2a9c1-0a1b2c3d";
    const WS_FILE: &str = r#"{"v":1,"workspace":"ask-buff-bear-42-3f2a9c1-0a1b2c3d","ws":{"ws_started":1797263644353,"workspace_ready":1797263646900,"session_started":1797263647230}}"#;

    /// A state directory with `state/<ID>`, holding `file` as its timings if given.
    fn state_for(file: Option<&str>) -> tempfile::TempDir {
        let dir = tempfile::tempdir().unwrap();
        std::fs::create_dir_all(dir.path().join(ID)).unwrap();
        if let Some(body) = file {
            std::fs::write(dir.path().join(ID).join(TIMINGS_FILE), body).unwrap();
        }
        dir
    }

    fn marks(pairs: &[(&str, u64)]) -> BTreeMap<String, u64> {
        pairs.iter().map(|(n, v)| (n.to_string(), *v)).collect()
    }

    fn timings_path(dir: &tempfile::TempDir) -> std::path::PathBuf {
        dir.path().join(ID).join(TIMINGS_FILE)
    }

    fn ws_marks() -> WsMarks {
        WsMarks {
            ws_started: 1797263644353,
            workspace_ready: 1797263646900,
            session_started: 1797263647230,
        }
    }

    #[test]
    fn record_keeps_ws_and_adds_desktop_marks() {
        let dir = state_for(Some(WS_FILE));
        let timings = record(dir.path(), ID, &marks(&[("t0", 7)])).unwrap();
        assert_eq!(timings.ws, Some(ws_marks()));
        assert_eq!(timings.desktop, marks(&[("t0", 7)]));
        let on_disk: Timings =
            serde_json::from_slice(&std::fs::read(timings_path(&dir)).unwrap()).unwrap();
        assert_eq!(on_disk, timings);
    }

    #[test]
    fn record_merges_marks_and_a_later_value_replaces_an_earlier_one() {
        let dir = state_for(Some(WS_FILE));
        record(dir.path(), ID, &marks(&[("t0", 7), ("dialog_painted", 9)])).unwrap();
        let timings = record(dir.path(), ID, &marks(&[("t0", 8), ("first_answer", 30)])).unwrap();
        assert_eq!(
            timings.desktop,
            marks(&[("t0", 8), ("dialog_painted", 9), ("first_answer", 30)])
        );
        assert_eq!(timings.ws, Some(ws_marks()));
    }

    #[test]
    fn record_still_accepts_the_old_first_token_mark() {
        let dir = state_for(None);
        let timings = record(dir.path(), ID, &marks(&[("first_token", 30)])).unwrap();
        assert_eq!(timings.desktop, marks(&[("first_token", 30)]));
    }

    #[test]
    fn record_without_a_file_has_no_ws_marks() {
        let dir = state_for(None);
        let timings = record(dir.path(), ID, &marks(&[("t0", 7)])).unwrap();
        assert_eq!(
            timings,
            Timings {
                v: 1,
                workspace: ID.to_string(),
                ws: None,
                desktop: marks(&[("t0", 7)]),
            }
        );
    }

    #[test]
    fn record_replaces_a_corrupt_file() {
        let dir = state_for(Some("{not json"));
        let timings = record(dir.path(), ID, &marks(&[("t0", 7)])).unwrap();
        assert_eq!(timings.ws, None);
        assert_eq!(timings.desktop, marks(&[("t0", 7)]));
    }

    #[test]
    fn record_replaces_a_file_that_is_not_schema_v1() {
        let newer = WS_FILE.replace(r#""v":1"#, r#""v":2"#);
        let dir = state_for(Some(&newer));
        let timings = record(dir.path(), ID, &marks(&[("t0", 7)])).unwrap();
        assert_eq!(timings.v, 1);
        assert_eq!(timings.ws, None);
    }

    #[test]
    fn record_replaces_a_file_over_64_kib() {
        // A valid v1 file with ws marks: only its size makes it unreadable.
        let padded = format!(
            r#"{{"v":1,"workspace":"{ID}","ws":{{"ws_started":1,"workspace_ready":2,"session_started":3}},"pad":"{}"}}"#,
            "x".repeat(70 * 1024)
        );
        let dir = state_for(Some(&padded));
        let timings = record(dir.path(), ID, &marks(&[("t0", 7)])).unwrap();
        assert_eq!(timings.ws, None);
    }

    #[test]
    fn record_writes_a_private_file() {
        let dir = state_for(None);
        record(dir.path(), ID, &marks(&[("t0", 7)])).unwrap();
        let mode = std::fs::metadata(timings_path(&dir))
            .unwrap()
            .permissions()
            .mode();
        assert_eq!(mode & 0o777, 0o600);
    }

    #[test]
    fn record_refuses_bad_requests_and_writes_nothing() {
        let mut six = marks(&[
            ("t0", 1),
            ("dialog_painted", 2),
            ("ipc_returned", 3),
            ("ready_for_input", 4),
            ("first_token", 5),
        ]);
        six.insert("extra".to_string(), 6);
        let cases: Vec<(&str, BTreeMap<String, u64>)> = vec![
            ("../escape", marks(&[("t0", 7)])),
            ("-flag", marks(&[("t0", 7)])),
            (".hidden", marks(&[("t0", 7)])),
            (ID, marks(&[("ws_started", 7)])),
            (ID, marks(&[("unknown", 7)])),
            (ID, marks(&[("t0", 0)])),
            (ID, marks(&[("t0", (1 << 53) + 1)])),
            (ID, six),
        ];
        for (id, request) in cases {
            let dir = state_for(None);
            let err = record(dir.path(), id, &request).unwrap_err();
            assert_eq!(err.code, "bad_args", "{id:?} with {request:?}");
            assert!(!timings_path(&dir).exists(), "{id:?} wrote a file");
        }
    }

    #[test]
    fn record_accepts_the_largest_mark() {
        let dir = state_for(None);
        let timings = record(dir.path(), ID, &marks(&[("t0", 1 << 53)])).unwrap();
        assert_eq!(timings.desktop["t0"], 1 << 53);
    }

    #[test]
    fn record_refuses_a_workspace_without_a_state_directory() {
        let dir = tempfile::tempdir().unwrap();
        let err = record(dir.path(), ID, &marks(&[("t0", 7)])).unwrap_err();
        assert_eq!(err.code, "workspace_not_found");
        assert!(!dir.path().join(ID).exists(), "record created state/<id>");
    }
}
