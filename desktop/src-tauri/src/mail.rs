//! The person's side of the mailbox (design §7.3): sends, lists and answers
//! messages through `ws message … --json`. The app never reads or writes a
//! mailbox file itself.

use crate::artifacts::valid_workspace;
use crate::commands::AppState;
use crate::ipc::{Channel, State};
use crate::pty::{check_env_name, remote_env};
use crate::runner::{AppError, Runner};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::time::{Duration, Instant};

type CmdResult<T> = Result<T, AppError>;

/// The longest message body the mailbox takes (design §4.7).
const MAX_TEXT_BYTES: usize = 32 * 1024;

/// The kinds a person sends with `ws message send`.
const SEND_KINDS: [&str; 4] = ["instruction", "note", "cancel", "question"];

/// A message as `ws message list --json` prints it.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct MailMessage {
    pub id: String,
    #[serde(default)]
    pub seq: i64,
    #[serde(default)]
    pub thread: String,
    #[serde(default)]
    pub reply_to: Option<String>,
    pub kind: String,
    pub from: MailParty,
    pub to: MailParty,
    #[serde(default)]
    pub subject: String,
    #[serde(default)]
    pub body: String,
    #[serde(default)]
    pub data: Option<Value>,
    #[serde(default)]
    pub options: Vec<String>,
    #[serde(default)]
    pub decision: Option<Value>,
    #[serde(default)]
    pub state: String,
    #[serde(default)]
    pub created_at: String,
    #[serde(default)]
    pub expires_at: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct MailParty {
    pub kind: String,
    #[serde(default)]
    pub workspace: String,
    #[serde(default)]
    pub environment: String,
}

/// What `ws message send` and `reply` print.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct MailSent {
    pub id: String,
    #[serde(default)]
    pub seq: i64,
    #[serde(default)]
    pub thread: String,
    pub kind: String,
    #[serde(default)]
    pub state: String,
    #[serde(default)]
    pub duplicate: bool,
    /// What `ws` did not do, such as telling a child that stopped waiting.
    #[serde(default)]
    pub warnings: Vec<String>,
}

#[derive(Deserialize)]
struct MailList {
    messages: Vec<MailMessage>,
}

impl MailMessage {
    /// This message as attention input, when it waits for an answer from the
    /// person or from an agent; None for kinds that never wait.
    pub fn open_mail(&self) -> Option<crate::tray::attention::OpenMail> {
        if !matches!(self.kind.as_str(), "question" | "approval_request") {
            return None;
        }
        if matches!(self.state.as_str(), "answered" | "cancelled" | "expired") {
            return None;
        }
        let to_person = self.to.kind == "person";
        let peer = if to_person { &self.from } else { &self.to };
        Some(crate::tray::attention::OpenMail {
            id: self.id.clone(),
            kind: self.kind.clone(),
            workspace: peer.workspace.clone(),
            environment: peer.environment.clone(),
            body: self.body.clone(),
            to_person,
            created_ms: crate::stats::time::parse_utc_ms(&self.created_at),
        })
    }
}

fn bad_args(message: impl Into<String>) -> AppError {
    AppError::new("bad_args", message)
}

/// Sends a message to a workspace. With `reply_to` it answers that message
/// instead (`ws message send` has no reply flag), and `kind` is only checked.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn mail_send(
    state: State<'_, AppState>,
    workspace_id: String,
    environment: Option<String>,
    kind: String,
    text: String,
    reply_to: Option<String>,
) -> CmdResult<MailSent> {
    send(
        &state.runner,
        &workspace_id,
        environment.as_deref(),
        &kind,
        &text,
        reply_to.as_deref(),
    )
    .await
}

/// The messages to and from the person with a workspace.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn mail_list(
    state: State<'_, AppState>,
    workspace_id: String,
    environment: Option<String>,
    open_only: bool,
) -> CmdResult<Vec<MailMessage>> {
    list(
        &state.runner,
        &workspace_id,
        environment.as_deref(),
        open_only,
    )
    .await
}

/// Answers a question, or decides an approval request with `allow`.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn mail_reply(
    state: State<'_, AppState>,
    id: String,
    text: String,
    allow: Option<bool>,
) -> CmdResult<MailSent> {
    reply(&state.runner, &id, &text, allow).await
}

/// One answer of `ws message watch --json`, as the live view gets it.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct MailBatch {
    /// The workspace and environment the batch is about (each batch names its own workspace).
    #[serde(default, skip_deserializing)]
    pub workspace: String,
    #[serde(default, skip_deserializing)]
    pub environment: String,
    pub messages: Vec<MailMessage>,
    /// Where to continue: pass it as `after_seq` on the next call.
    #[serde(default)]
    pub next_seq: i64,
}

/// How long one `ws message watch` call blocks (the daemon's limit is 30s).
const WATCH_WAIT: &str = "25s";

/// Watches the mailbox of a workspace: sends every non-empty batch to the
/// live view over the `on_batch` channel until the receiver is gone, and
/// returns the error of `ws` when a call fails, `daemon_unavailable` when the
/// daemon is not running ("mailbox offline").
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn mail_watch(
    state: State<'_, AppState>,
    workspace_id: String,
    environment: Option<String>,
    after_seq: i64,
    on_batch: Channel<MailBatch>,
) -> CmdResult<()> {
    watch(
        &state.runner,
        &workspace_id,
        environment.as_deref(),
        after_seq,
        |batch| on_batch.send(batch).is_ok(),
    )
    .await
}

/// One `ws message watch` call: the messages after `after_seq`.
pub async fn watch_once(
    runner: &Runner,
    workspace_id: &str,
    environment: Option<&str>,
    after_seq: i64,
) -> CmdResult<MailBatch> {
    let args = watch_args(workspace_id, environment, after_seq)?;
    let mut batch: MailBatch = runner.ws_json_as_given(&args).await?;
    batch.workspace = workspace_id.to_string();
    batch.environment = remote_env(environment).unwrap_or_default().to_string();
    Ok(batch)
}

/// How `watch` slows down when a call returns at once with nothing: a call
/// that takes less than `min_call` and has no messages (an older daemon that
/// ignores the wait, a fast failure that still parses) is followed by a pause
/// of `base`, doubling for each such call in a row up to `max`.
#[derive(Clone, Copy, Debug)]
pub struct Pace {
    pub min_call: Duration,
    pub base: Duration,
    pub max: Duration,
}

impl Pace {
    pub const DEFAULT: Pace = Pace {
        min_call: Duration::from_secs(1),
        base: Duration::from_millis(500),
        max: Duration::from_secs(30),
    };

    /// The pause after the `quick`th quick empty call in a row (1 is the first).
    pub(crate) fn pause(&self, quick: u32) -> Duration {
        self.base
            .saturating_mul(1u32 << quick.saturating_sub(1).min(16))
            .min(self.max)
    }
}

/// Calls `watch_once` over and over, handing each non-empty batch (and, with
/// `emit_empty`, each empty one) to `emit`,
/// which returns false to stop. Calls that return at once with nothing are
/// paced by `Pace::DEFAULT`.
pub async fn watch(
    runner: &Runner,
    workspace_id: &str,
    environment: Option<&str>,
    after_seq: i64,
    emit: impl FnMut(MailBatch) -> bool,
) -> CmdResult<()> {
    watch_paced(
        runner,
        workspace_id,
        environment,
        after_seq,
        Pace::DEFAULT,
        false,
        emit,
    )
    .await
}

/// Like `watch`, but also hands over the empty batch of a call that timed out
/// with nothing new, so the caller can re-evaluate what it holds as time
/// passes (a question that has now been open long enough).
pub async fn watch_ticking(
    runner: &Runner,
    workspace_id: &str,
    environment: Option<&str>,
    after_seq: i64,
    emit: impl FnMut(MailBatch) -> bool,
) -> CmdResult<()> {
    watch_paced(
        runner,
        workspace_id,
        environment,
        after_seq,
        Pace::DEFAULT,
        true,
        emit,
    )
    .await
}

/// The highest seq in the workspace's mailbox, 0 when it is empty: where a
/// watch starts to see only what arrives from now on.
pub async fn latest_seq(
    runner: &Runner,
    workspace_id: &str,
    environment: Option<&str>,
) -> CmdResult<i64> {
    let messages = list(runner, workspace_id, environment, false).await?;
    Ok(messages.iter().map(|m| m.seq).max().unwrap_or(0))
}

async fn watch_paced(
    runner: &Runner,
    workspace_id: &str,
    environment: Option<&str>,
    after_seq: i64,
    pace: Pace,
    emit_empty: bool,
    mut emit: impl FnMut(MailBatch) -> bool,
) -> CmdResult<()> {
    let mut after = after_seq;
    let mut quick = 0u32;
    loop {
        let started = Instant::now();
        let batch = watch_once(runner, workspace_id, environment, after).await?;
        after = after.max(batch.next_seq);
        if batch.messages.is_empty() {
            if emit_empty && !emit(batch) {
                return Ok(());
            }
            if started.elapsed() < pace.min_call {
                quick = quick.saturating_add(1);
                tokio::time::sleep(pace.pause(quick)).await;
            } else {
                quick = 0;
            }
        } else {
            quick = 0;
            if !emit(batch) {
                return Ok(());
            }
        }
    }
}

fn watch_args(
    workspace_id: &str,
    environment: Option<&str>,
    after_seq: i64,
) -> CmdResult<Vec<String>> {
    check_workspace(workspace_id)?;
    check_env(environment)?;
    if after_seq < 0 {
        return Err(bad_args("after_seq is not negative"));
    }
    let mut args = base_args("watch", environment);
    args.push(format!("--after-seq={after_seq}"));
    args.push(format!("--wait={WATCH_WAIT}"));
    args.push("--".to_string());
    args.push(workspace_id.to_string());
    Ok(args)
}

async fn send(
    runner: &Runner,
    workspace_id: &str,
    environment: Option<&str>,
    kind: &str,
    text: &str,
    reply_to: Option<&str>,
) -> CmdResult<MailSent> {
    let args = send_args(workspace_id, environment, kind, reply_to)?;
    check_text(text)?;
    runner
        .ws_json_with_input(&args, Some(text.as_bytes()))
        .await
}

async fn list(
    runner: &Runner,
    workspace_id: &str,
    environment: Option<&str>,
    open_only: bool,
) -> CmdResult<Vec<MailMessage>> {
    let args = list_args(workspace_id, environment, open_only)?;
    let listing: MailList = runner.ws_json_as_given(&args).await?;
    Ok(listing.messages)
}

async fn reply(runner: &Runner, id: &str, text: &str, allow: Option<bool>) -> CmdResult<MailSent> {
    let args = reply_args(id, allow)?;
    check_text(text)?;
    runner
        .ws_json_with_input(&args, Some(text.as_bytes()))
        .await
}

fn send_args(
    workspace_id: &str,
    environment: Option<&str>,
    kind: &str,
    reply_to: Option<&str>,
) -> CmdResult<Vec<String>> {
    check_kind(kind)?;
    check_workspace(workspace_id)?;
    check_env(environment)?;
    if let Some(id) = reply_to {
        check_message_id(id)?;
        return reply_args(id, None);
    }
    let mut args = base_args("send", environment);
    args.push(format!("--kind={kind}"));
    args.push("--file=-".to_string());
    args.push("--".to_string());
    args.push(workspace_id.to_string());
    Ok(args)
}

fn list_args(
    workspace_id: &str,
    environment: Option<&str>,
    open_only: bool,
) -> CmdResult<Vec<String>> {
    check_workspace(workspace_id)?;
    check_env(environment)?;
    let mut args = base_args("list", environment);
    if open_only {
        args.push("--open".to_string());
    }
    args.push("--".to_string());
    args.push(workspace_id.to_string());
    Ok(args)
}

fn reply_args(id: &str, allow: Option<bool>) -> CmdResult<Vec<String>> {
    check_message_id(id)?;
    let mut args = base_args("reply", None);
    match allow {
        Some(true) => args.push("--allow".to_string()),
        Some(false) => args.push("--deny".to_string()),
        None => {}
    }
    args.push("--file=-".to_string());
    args.push("--".to_string());
    args.push(id.to_string());
    Ok(args)
}

/// `message <op> --json`, and `--env=<name>` for a remote environment.
fn base_args(op: &str, environment: Option<&str>) -> Vec<String> {
    let mut args = vec!["message".to_string(), op.to_string(), "--json".to_string()];
    if let Some(env) = remote_env(environment) {
        args.push(format!("--env={env}"));
    }
    args
}

fn check_kind(kind: &str) -> CmdResult<()> {
    if SEND_KINDS.contains(&kind) {
        return Ok(());
    }
    Err(bad_args(format!(
        "{kind:?} is not a kind a person sends: use instruction, note, cancel or question"
    )))
}

fn check_workspace(id: &str) -> CmdResult<()> {
    if valid_workspace(id) && !id.starts_with('-') {
        return Ok(());
    }
    Err(bad_args(format!("{id:?} is not a workspace id")))
}

fn check_env(environment: Option<&str>) -> CmdResult<()> {
    match remote_env(environment) {
        Some(env) => check_env_name(env),
        None => Ok(()),
    }
}

fn check_text(text: &str) -> CmdResult<()> {
    if text.len() <= MAX_TEXT_BYTES {
        return Ok(());
    }
    Err(bad_args(format!(
        "a message is at most {MAX_TEXT_BYTES} bytes"
    )))
}

/// A message id: `m-` and 26 Crockford base32 characters.
pub(crate) fn valid_message_id(id: &str) -> bool {
    let Some(rest) = id.strip_prefix("m-") else {
        return false;
    };
    rest.len() == 26
        && rest
            .bytes()
            .all(|b| b"0123456789ABCDEFGHJKMNPQRSTVWXYZ".contains(&b))
}

fn check_message_id(id: &str) -> CmdResult<()> {
    if valid_message_id(id) {
        return Ok(());
    }
    Err(bad_args(format!("{id:?} is not a message id")))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::fs::PermissionsExt;

    const ID: &str = "m-01JFA2C7XK3M9V0T8R4Q6W2B1D";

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
        crate::test_support::wait_until_executable(&path);
        let runner = Runner::new(format!("{}:/bin:/usr/bin", dir.path().display()));
        (dir, runner)
    }

    fn lines(dir: &tempfile::TempDir) -> Vec<String> {
        std::fs::read_to_string(dir.path().join("args"))
            .unwrap()
            .lines()
            .map(str::to_string)
            .collect()
    }

    fn strs(parts: &[&str]) -> Vec<String> {
        parts.iter().map(|s| s.to_string()).collect()
    }

    fn code<T: std::fmt::Debug>(r: CmdResult<T>) -> String {
        r.unwrap_err().code
    }

    const SENT: &str = r#"{"id":"m-01JFA2C7XK3M9V0T8R4Q6W2B1D","seq":3,"thread":"m-01JFA2C7XK3M9V0T8R4Q6W2B1D","kind":"instruction","to":{"kind":"agent","workspace":"w","environment":""},"state":"queued","duplicate":false,"warnings":[]}"#;

    #[test]
    fn valid_message_id_accepts_only_prefix_and_26_base32() {
        assert!(valid_message_id(ID));
        for bad in [
            "",
            "m-",
            "--flag",
            "-m-01JFA2C7XK3M9V0T8R4Q6W2B1D",
            "m-01JFA2C7XK3M9V0T8R4Q6W2B1",
            "m-01JFA2C7XK3M9V0T8R4Q6W2B1DD",
            "m-01JFA2C7XK3M9V0T8R4Q6W2B1U",
            "m-01jfa2c7xk3m9v0t8r4q6w2b1d",
            "x-01JFA2C7XK3M9V0T8R4Q6W2B1D",
        ] {
            assert!(!valid_message_id(bad), "{bad:?}");
        }
    }

    #[test]
    fn send_args_name_kind_and_workspace_after_the_separator() {
        let args = send_args("fix-login-d8efb24f", None, "note", None).unwrap();
        assert_eq!(
            args,
            strs(&[
                "message",
                "send",
                "--json",
                "--kind=note",
                "--file=-",
                "--",
                "fix-login-d8efb24f"
            ])
        );
        let remote = send_args("w1", Some("box"), "question", None).unwrap();
        assert!(remote.contains(&"--env=box".to_string()));
        let local = send_args("w1", Some("local"), "question", None).unwrap();
        assert!(!local.iter().any(|a| a.starts_with("--env")));
    }

    #[test]
    fn send_args_with_reply_to_answer_that_message() {
        let args = send_args("w1", None, "note", Some(ID)).unwrap();
        assert_eq!(&args[..2], strs(&["message", "reply"]).as_slice());
        assert_eq!(args.last().map(String::as_str), Some(ID));
    }

    #[test]
    fn send_args_refuse_bad_input() {
        for kind in [
            "",
            "answer",
            "decision",
            "approval_request",
            "--kind",
            "Note",
        ] {
            assert_eq!(
                code(send_args("w1", None, kind, None)),
                "bad_args",
                "{kind}"
            );
        }
        for ws in ["", "-rf", "--all", "a/b", ".hidden", "a\nb"] {
            assert_eq!(code(send_args(ws, None, "note", None)), "bad_args", "{ws}");
        }
        for env in ["-x", "a b"] {
            assert_eq!(
                code(send_args("w1", Some(env), "note", None)),
                "bad_args",
                "{env}"
            );
        }
        for id in ["", "--allow", "m-short", "-m-01JFA2C7XK3M9V0T8R4Q6W2B1D"] {
            assert_eq!(
                code(send_args("w1", None, "note", Some(id))),
                "bad_args",
                "{id}"
            );
        }
    }

    #[test]
    fn list_args_open_flag_and_checks() {
        let all = list_args("w1", None, false).unwrap();
        assert_eq!(all, strs(&["message", "list", "--json", "--", "w1"]));
        let open = list_args("w1", Some("box"), true).unwrap();
        assert_eq!(
            open,
            strs(&[
                "message",
                "list",
                "--json",
                "--env=box",
                "--open",
                "--",
                "w1"
            ])
        );
        assert_eq!(code(list_args("-x", None, false)), "bad_args");
        assert_eq!(code(list_args("", None, true)), "bad_args");
        assert_eq!(code(list_args("w1", Some("--env"), true)), "bad_args");
    }

    #[test]
    fn reply_args_allow_and_deny() {
        assert_eq!(
            reply_args(ID, None).unwrap(),
            strs(&["message", "reply", "--json", "--file=-", "--", ID])
        );
        assert!(reply_args(ID, Some(true))
            .unwrap()
            .contains(&"--allow".to_string()));
        let deny = reply_args(ID, Some(false)).unwrap();
        assert!(deny.contains(&"--deny".to_string()));
        assert!(!deny.contains(&"--allow".to_string()));
        for id in ["", "--deny", "-m-01JFA2C7XK3M9V0T8R4Q6W2B1D", "m-0"] {
            assert_eq!(code(reply_args(id, None)), "bad_args", "{id}");
        }
    }

    fn message(kind: &str, to: &str, state: &str) -> MailMessage {
        let party = |kind: &str, workspace: &str| MailParty {
            kind: kind.to_string(),
            workspace: workspace.to_string(),
            environment: "box".to_string(),
        };
        MailMessage {
            id: ID.to_string(),
            seq: 1,
            thread: ID.to_string(),
            reply_to: None,
            kind: kind.to_string(),
            from: if to == "person" {
                party("agent", "w1")
            } else {
                party("person", "")
            },
            to: if to == "person" {
                party("person", "")
            } else {
                party("agent", "w2")
            },
            subject: String::new(),
            body: "hi".to_string(),
            data: None,
            options: Vec::new(),
            decision: None,
            state: state.to_string(),
            created_at: "1970-01-01T00:00:01Z".to_string(),
            expires_at: None,
        }
    }

    #[test]
    fn open_mail_names_the_peer_and_skips_closed_or_other_kinds() {
        let open = message("question", "person", "queued").open_mail().unwrap();
        assert_eq!((open.workspace.as_str(), open.to_person), ("w1", true));
        assert_eq!(open.environment, "box");
        assert_eq!(open.created_ms, Some(1_000));
        let to_agent = message("question", "agent", "delivered")
            .open_mail()
            .unwrap();
        assert_eq!(
            (to_agent.workspace.as_str(), to_agent.to_person),
            ("w2", false)
        );
        for state in ["answered", "cancelled", "expired"] {
            assert!(
                message("question", "person", state).open_mail().is_none(),
                "{state}"
            );
        }
        assert!(message("note", "person", "queued").open_mail().is_none());
        assert!(message("approval_request", "person", "queued")
            .open_mail()
            .is_some());
    }

    #[test]
    fn check_text_limit() {
        assert!(check_text(&"x".repeat(MAX_TEXT_BYTES)).is_ok());
        assert_eq!(
            code(check_text(&"x".repeat(MAX_TEXT_BYTES + 1))),
            "bad_args"
        );
    }

    #[tokio::test]
    async fn send_passes_the_text_on_stdin() {
        let (dir, runner) = fake_ws(&format!("echo '{SENT}'"));
        let sent = send(&runner, "w1", None, "instruction", "do it -- now", None)
            .await
            .unwrap();
        assert_eq!(sent.id, ID);
        assert_eq!(sent.state, "queued");
        assert_eq!(lines(&dir).last().map(String::as_str), Some("w1"));
        assert_eq!(
            std::fs::read_to_string(dir.path().join("stdin")).unwrap(),
            "do it -- now"
        );
    }

    #[tokio::test]
    async fn bad_arguments_never_run_ws() {
        let (dir, runner) = fake_ws(&format!("echo '{SENT}'"));
        // The readiness probe in fake_ws ran the script once.
        let _ = std::fs::remove_file(dir.path().join("args"));
        assert_eq!(
            code(send(&runner, "w1", None, "answer", "x", None).await),
            "bad_args"
        );
        assert_eq!(
            code(
                send(
                    &runner,
                    "w1",
                    None,
                    "note",
                    &"x".repeat(MAX_TEXT_BYTES + 1),
                    None
                )
                .await
            ),
            "bad_args"
        );
        assert_eq!(
            code(reply(&runner, "--allow", "x", Some(true)).await),
            "bad_args"
        );
        assert_eq!(code(list(&runner, "-x", None, false).await), "bad_args");
        assert!(!dir.path().join("args").exists());
    }

    #[tokio::test]
    async fn list_parses_messages() {
        let json = r#"{"messages":[{"id":"m-01JFA2C7XK3M9V0T8R4Q6W2B1D","seq":18,"thread":"m-01JFA2C7XK3M9V0T8R4Q6W2B1D","reply_to":null,"kind":"question","from":{"kind":"agent","workspace":"fix-1","environment":""},"to":{"kind":"person","workspace":"","environment":""},"subject":"Which?","body":"v1 or v2?","data":null,"options":["v1","v2"],"state":"queued","created_at":"2026-12-08T10:01:55Z","expires_at":null}],"warnings":[]}"#;
        let (dir, runner) = fake_ws(&format!("echo '{json}'"));
        let got = list(&runner, "fix-1", None, true).await.unwrap();
        assert_eq!(got.len(), 1);
        assert_eq!(got[0].kind, "question");
        assert_eq!(got[0].from.workspace, "fix-1");
        assert_eq!(got[0].options, strs(&["v1", "v2"]));
        assert!(lines(&dir).contains(&"--open".to_string()));
        let value = serde_json::to_value(&got[0]).unwrap();
        assert_eq!(value["createdAt"], "2026-12-08T10:01:55Z");
        assert_eq!(value["replyTo"], Value::Null);
    }

    #[tokio::test]
    async fn ws_errors_keep_their_code() {
        let (_dir, runner) =
            fake_ws(r#"echo '{"error":{"code":"already_answered","message":"gone"}}' >&2; exit 1"#);
        assert_eq!(
            code(reply(&runner, ID, "yes", None).await),
            "already_answered"
        );
    }

    #[tokio::test]
    async fn a_reply_keeps_the_warnings_for_the_app() {
        let warned = SENT.replace(
            r#""warnings":[]"#,
            r#""warnings":["w2 is no longer waiting on this request"]"#,
        );
        let (_dir, runner) = fake_ws(&format!("echo '{warned}'"));
        let sent = reply(&runner, ID, "", Some(true)).await.unwrap();
        assert_eq!(
            serde_json::to_value(&sent).unwrap()["warnings"],
            serde_json::json!(["w2 is no longer waiting on this request"])
        );
    }

    #[tokio::test]
    async fn reply_sends_decision_flag_and_text() {
        let (dir, runner) = fake_ws(&format!("echo '{SENT}'"));
        reply(&runner, ID, "ok", Some(true)).await.unwrap();
        assert!(lines(&dir).contains(&"--allow".to_string()));
        assert_eq!(
            std::fs::read_to_string(dir.path().join("stdin")).unwrap(),
            "ok"
        );
    }

    /// A `ws` that answers each call from `outputs` in turn (the last one for
    /// every call after), and logs the arguments of every call.
    fn scripted_ws(outputs: &[&str]) -> (tempfile::TempDir, Runner) {
        let dir = tempfile::tempdir().unwrap();
        let mut body = String::new();
        for (i, out) in outputs.iter().enumerate() {
            body.push_str(&format!(
                "if [ \"$n\" = {} ]; then {out}; exit $rc; fi\n",
                i + 1
            ));
        }
        let last = outputs.last().unwrap();
        let script = format!(
            "#!/bin/sh\nif [ \"$1\" = probe ]; then exit 0; fi\nlog=\"{dir}/calls\"\nprintf '%s\\n' \"$*\" >> \"$log\"\nn=$(wc -l < \"$log\")\nrc=0\n{body}{last}; exit $rc\n",
            dir = dir.path().display(),
        );
        let path = dir.path().join("ws");
        std::fs::write(&path, script).unwrap();
        std::fs::set_permissions(&path, std::fs::Permissions::from_mode(0o755)).unwrap();
        crate::test_support::wait_until_executable(&path);
        let runner = Runner::new(format!("{}:/bin:/usr/bin", dir.path().display()));
        (dir, runner)
    }

    fn calls(dir: &tempfile::TempDir) -> Vec<String> {
        std::fs::read_to_string(dir.path().join("calls"))
            .unwrap()
            .lines()
            .map(str::to_string)
            .collect()
    }

    const MSG: &str = r#"{"id":"m-01JFA2C7XK3M9V0T8R4Q6W2B1D","seq":5,"thread":"m-01JFA2C7XK3M9V0T8R4Q6W2B1D","reply_to":null,"kind":"question","from":{"kind":"agent","workspace":"w1","environment":""},"to":{"kind":"person","workspace":"","environment":""},"subject":"","body":"v1?","data":null,"options":[],"decision":null,"state":"queued","created_at":"2026-12-08T10:01:55Z","expires_at":null}"#;
    const DOWN: &str =
        r#"echo '{"error":{"code":"daemon_unavailable","message":"no daemon"}}' >&2; rc=1"#;

    #[test]
    fn watch_args_pass_after_seq_wait_and_workspace() {
        assert_eq!(
            watch_args("w1", None, 7).unwrap(),
            strs(&[
                "message",
                "watch",
                "--json",
                "--after-seq=7",
                "--wait=25s",
                "--",
                "w1"
            ])
        );
        let remote = watch_args("w1", Some("box"), 0).unwrap();
        assert!(remote.contains(&"--env=box".to_string()));
        for ws in ["", "-x", "--after-seq", "a/b"] {
            assert_eq!(code(watch_args(ws, None, 0)), "bad_args", "{ws}");
        }
        assert_eq!(code(watch_args("w1", Some("-x"), 0)), "bad_args");
        assert_eq!(code(watch_args("w1", None, -1)), "bad_args");
    }

    #[tokio::test]
    async fn watch_emits_one_event_per_batch_and_continues_from_next_seq() {
        let batch1 = format!(r#"echo '{{"messages":[{MSG}],"next_seq":5,"warnings":[]}}'"#);
        let empty = r#"echo '{"messages":[],"next_seq":5,"warnings":[]}'"#;
        let batch2 = format!(r#"echo '{{"messages":[{MSG}],"next_seq":9,"warnings":[]}}'"#);
        let (dir, runner) = scripted_ws(&[&batch1, empty, &batch2, DOWN]);
        let mut got = Vec::new();
        let err = watch(&runner, "w1", None, 2, |batch| {
            got.push(batch);
            true
        })
        .await
        .unwrap_err();
        assert_eq!(err.code, "daemon_unavailable");
        assert_eq!(got.len(), 2, "the empty timeout batch emits nothing");
        assert_eq!((got[0].next_seq, got[1].next_seq), (5, 9));
        assert_eq!(got[0].workspace, "w1");
        assert_eq!(got[0].messages[0].id, ID);
        let calls = calls(&dir);
        assert_eq!(calls.len(), 4);
        assert!(calls[0].contains("--after-seq=2"), "{calls:?}");
        assert!(calls[1].contains("--after-seq=5"), "{calls:?}");
        assert!(calls[2].contains("--after-seq=5"), "{calls:?}");
        assert!(calls[3].contains("--after-seq=9"), "{calls:?}");
    }

    #[tokio::test]
    async fn watch_ticking_hands_over_empty_batches_too() {
        let empty = r#"echo '{"messages":[],"next_seq":5,"warnings":[]}'"#;
        let (_dir, runner) = scripted_ws(&[empty, empty, DOWN]);
        let mut got = Vec::new();
        let err = watch_ticking(&runner, "w1", None, 0, |batch| {
            got.push(batch.messages.len());
            true
        })
        .await
        .unwrap_err();
        assert_eq!(err.code, "daemon_unavailable");
        assert_eq!(got, vec![0, 0], "every return is a tick");
    }

    #[tokio::test]
    async fn latest_seq_is_the_highest_seq_listed() {
        let list = format!(r#"echo '{{"messages":[{MSG}],"warnings":[]}}'"#);
        let (dir, runner) = scripted_ws(&[&list]);
        assert_eq!(latest_seq(&runner, "w1", None).await.unwrap(), 5);
        assert!(
            calls(&dir)[0].starts_with("message list"),
            "{:?}",
            calls(&dir)
        );
        let (_dir, runner) = scripted_ws(&[r#"echo '{"messages":[]}'"#]);
        assert_eq!(latest_seq(&runner, "w1", None).await.unwrap(), 0);
    }

    #[test]
    fn pace_doubles_up_to_the_cap() {
        let pace = Pace::DEFAULT;
        let pauses: Vec<u64> = [1, 2, 3, 4, 7, 40]
            .iter()
            .map(|n| pace.pause(*n).as_millis() as u64)
            .collect();
        assert_eq!(pauses, [500, 1_000, 2_000, 4_000, 30_000, 30_000]);
    }

    #[tokio::test]
    async fn watch_pauses_between_calls_that_return_at_once_with_nothing() {
        let empty = r#"echo '{"messages":[],"next_seq":0,"warnings":[]}'"#;
        let (dir, runner) = scripted_ws(&[empty, empty, empty, DOWN]);
        let pace = Pace {
            min_call: Duration::from_secs(10),
            base: Duration::from_millis(40),
            max: Duration::from_secs(1),
        };
        let started = Instant::now();
        let err = watch_paced(&runner, "w1", None, 0, pace, false, |_| true)
            .await
            .unwrap_err();
        assert_eq!(err.code, "daemon_unavailable");
        assert_eq!(calls(&dir).len(), 4);
        assert!(
            started.elapsed() >= Duration::from_millis(40 + 80 + 160),
            "paused only {:?}",
            started.elapsed()
        );
    }

    #[tokio::test]
    async fn watch_does_not_pause_after_a_batch_with_messages() {
        let batch = format!(r#"echo '{{"messages":[{MSG}],"next_seq":5,"warnings":[]}}'"#);
        let (_dir, runner) = scripted_ws(&[&batch, &batch, DOWN]);
        let pace = Pace {
            min_call: Duration::from_secs(10),
            base: Duration::from_secs(30),
            max: Duration::from_secs(30),
        };
        let started = Instant::now();
        let err = watch_paced(&runner, "w1", None, 0, pace, false, |_| true)
            .await
            .unwrap_err();
        assert_eq!(err.code, "daemon_unavailable");
        assert!(started.elapsed() < Duration::from_secs(5));
    }

    #[tokio::test]
    async fn watch_stops_when_the_receiver_is_gone() {
        let batch = format!(r#"echo '{{"messages":[{MSG}],"next_seq":5,"warnings":[]}}'"#);
        let (dir, runner) = scripted_ws(&[&batch]);
        watch(&runner, "w1", None, 0, |_| false).await.unwrap();
        assert_eq!(calls(&dir).len(), 1);
    }

    #[tokio::test]
    async fn watch_with_a_bad_id_never_runs_ws() {
        let (dir, runner) = scripted_ws(&["echo '{}'"]);
        assert_eq!(
            code(watch(&runner, "--all", None, 0, |_| true).await),
            "bad_args"
        );
        assert!(!dir.path().join("calls").exists());
    }

    #[tokio::test]
    async fn watch_daemon_unavailable_returns_that_code() {
        let (_dir, runner) = scripted_ws(&[DOWN]);
        let err = watch(&runner, "w1", None, 0, |_| true).await.unwrap_err();
        assert_eq!(err.code, "daemon_unavailable");
    }
}
