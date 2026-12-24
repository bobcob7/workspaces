//! Runs `ws` and `claude` and turns their failures into [`AppError`]s.

use serde::de::DeserializeOwned;
use serde::Serialize;
use serde_json::Value;
use std::process::Stdio;
use std::time::Duration;
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWriteExt};
use tokio::process::{Child, Command};

/// An error the frontend can show: a `ws` error code where `ws` gave one
/// (ADR 0016), otherwise one of this app's own codes.
#[derive(Debug, Clone, Serialize, PartialEq)]
pub struct AppError {
    pub code: String,
    pub message: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub details: Option<Value>,
}

impl AppError {
    pub fn new(code: &str, message: impl Into<String>) -> Self {
        Self {
            code: code.to_string(),
            message: message.into(),
            details: None,
        }
    }
}

/// What a finished command printed and whether it succeeded.
#[derive(Debug)]
pub struct Outcome {
    pub stdout: Vec<u8>,
    pub stderr: String,
    pub success: bool,
}

/// Runs programs with a fixed PATH and no stdin.
#[derive(Debug, Clone)]
pub struct Runner {
    path: String,
}

impl Runner {
    pub fn new(path: String) -> Self {
        Self { path }
    }

    pub fn path(&self) -> &str {
        &self.path
    }

    pub async fn run(&self, program: &str, args: &[String]) -> Result<Outcome, AppError> {
        self.run_with_env(program, args, &[]).await
    }

    pub async fn run_with_env(
        &self,
        program: &str,
        args: &[String],
        envs: &[(&str, &str)],
    ) -> Result<Outcome, AppError> {
        self.run_with_input(program, args, envs, None).await
    }

    /// Runs a program with `input`, if any, as its stdin.
    pub async fn run_with_input(
        &self,
        program: &str,
        args: &[String],
        envs: &[(&str, &str)],
        input: Option<&[u8]>,
    ) -> Result<Outcome, AppError> {
        self.run_limited(program, args, envs, input, None, usize::MAX)
            .await
    }

    /// Runs a program like `run_with_input`. With a `limit`, a program that
    /// is still running when `limit.after` passes is stopped (see
    /// `stop_child`) and the result is an `{program}_timeout` error. One
    /// that prints more than `max_output` bytes to stdout or stderr gives an
    /// `unexpected_output` error; no more than that is kept.
    async fn run_limited(
        &self,
        program: &str,
        args: &[String],
        envs: &[(&str, &str)],
        input: Option<&[u8]>,
        limit: Option<Limit>,
        max_output: usize,
    ) -> Result<Outcome, AppError> {
        let stdin = if input.is_some() {
            Stdio::piped()
        } else {
            Stdio::null()
        };
        // Off Unix, dropping the child is the only way to stop it.
        let kill_on_drop = limit.is_some() && !cfg!(unix);
        let mut child = self.spawn(program, args, envs, stdin, kill_on_drop)?;
        let mut stdout = child.stdout.take();
        let mut stderr = child.stderr.take();
        let mut out = Vec::new();
        let mut err = Vec::new();
        let finished = async {
            if let (Some(input), Some(mut stdin)) = (input, child.stdin.take()) {
                // A program that exits without reading all of stdin isn't an
                // error here; its status says how it went.
                let _ = stdin.write_all(input).await;
            }
            let (status, _, _) = tokio::join!(
                child.wait(),
                read_all(&mut stdout, &mut out, max_output),
                read_all(&mut stderr, &mut err, max_output)
            );
            status
        };
        let status = match limit {
            None => Some(finished.await),
            Some(limit) => tokio::time::timeout(limit.after, finished).await.ok(),
        };
        let Some(status) = status else {
            stop_child(child, limit.map_or(KILL_GRACE, |limit| limit.grace));
            let command = args.first().map(String::as_str).unwrap_or("");
            let after = limit.map_or(0, |limit| limit.after.as_secs());
            return Err(AppError::new(
                &format!("{program}_timeout"),
                format!(
                    "{program} {command} didn't finish in {after} s and was stopped; check the network and try again"
                ),
            ));
        };
        let status = status.map_err(|err| self.spawn_error(program, err))?;
        if out.len() > max_output || err.len() > max_output {
            return Err(AppError::new(
                "unexpected_output",
                format!("{program} printed more than {max_output} bytes"),
            ));
        }
        Ok(Outcome {
            stdout: out,
            stderr: String::from_utf8_lossy(&err).trim().to_string(),
            success: status.success(),
        })
    }

    /// Starts `program` with stdout and stderr piped. `kill_on_drop` makes
    /// dropping the child kill it.
    fn spawn(
        &self,
        program: &str,
        args: &[String],
        envs: &[(&str, &str)],
        stdin: Stdio,
        kill_on_drop: bool,
    ) -> Result<Child, AppError> {
        Command::new(program)
            .args(args)
            .env("PATH", &self.path)
            .envs(envs.iter().copied())
            .stdin(stdin)
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .kill_on_drop(kill_on_drop)
            .spawn()
            .map_err(|err| self.spawn_error(program, err))
    }

    fn spawn_error(&self, program: &str, err: std::io::Error) -> AppError {
        match err.kind() {
            std::io::ErrorKind::NotFound => AppError::new(
                &format!("{program}_missing"),
                format!("`{program}` isn't on PATH ({})", self.path),
            ),
            _ => AppError::new("internal", format!("running {program}: {err}")),
        }
    }

    /// Runs `ws <args> --json` and parses its result, or its error.
    pub async fn ws_json<T: DeserializeOwned>(&self, args: &[String]) -> Result<T, AppError> {
        let mut args = args.to_vec();
        args.insert(1.min(args.len()), "--json".to_string());
        self.ws_json_as_given(&args).await
    }

    /// Runs `ws <args> --json` like `ws_json`, but gives up after `limit`:
    /// the child gets SIGTERM (so `ws` can remove a half-made workspace; it
    /// cancels on SIGTERM, cmd/ws/main.go:24), then SIGKILL `KILL_GRACE`
    /// later if it is still alive, from a spawned task so the caller doesn't
    /// wait. Times out with AppError code "ws_timeout".
    pub async fn ws_json_within<T: DeserializeOwned>(
        &self,
        args: &[String],
        limit: Duration,
    ) -> Result<T, AppError> {
        self.ws_json_within_grace(args, limit, KILL_GRACE).await
    }

    /// `ws_json_within` with the SIGTERM-to-SIGKILL grace period given.
    async fn ws_json_within_grace<T: DeserializeOwned>(
        &self,
        args: &[String],
        limit: Duration,
        grace: Duration,
    ) -> Result<T, AppError> {
        let mut args = args.to_vec();
        args.insert(1.min(args.len()), "--json".to_string());
        let limit = Limit {
            after: limit,
            grace,
        };
        let outcome = self
            .run_limited("ws", &args, &[], None, Some(limit), usize::MAX)
            .await?;
        ws_json_result(outcome)
    }

    /// Runs `ws <args>`, which place `--json` themselves, like
    /// `ws_json_within`, and refuses more than `max_output` bytes of output.
    pub async fn ws_json_capped<T: DeserializeOwned>(
        &self,
        args: &[String],
        limit: Duration,
        max_output: usize,
    ) -> Result<T, AppError> {
        let limit = Limit {
            after: limit,
            grace: KILL_GRACE,
        };
        let outcome = self
            .run_limited("ws", args, &[], None, Some(limit), max_output)
            .await?;
        ws_json_result(outcome)
    }

    /// Runs `ws <args>`, which place `--json` themselves, and parses its
    /// result, or its error.
    pub async fn ws_json_as_given<T: DeserializeOwned>(
        &self,
        args: &[String],
    ) -> Result<T, AppError> {
        self.ws_json_with_input(args, None).await
    }

    /// Runs `ws <args>`, which place `--json` themselves, with `input`, if
    /// any, as its stdin, and parses its result, or its error.
    pub async fn ws_json_with_input<T: DeserializeOwned>(
        &self,
        args: &[String],
        input: Option<&[u8]>,
    ) -> Result<T, AppError> {
        let outcome = self.run_with_input("ws", args, &[], input).await?;
        ws_json_result(outcome)
    }

    /// Runs `claude <args>` and returns its stdout.
    pub async fn claude(&self, args: &[String]) -> Result<Vec<u8>, AppError> {
        let outcome = self.run("claude", args).await?;
        if !outcome.success {
            let message = if outcome.stderr.is_empty() {
                format!("claude {} failed", args.join(" "))
            } else {
                outcome.stderr
            };
            return Err(AppError::new("claude_failed", message));
        }
        Ok(outcome.stdout)
    }
}

/// How long a program may run, and how long it gets to exit on SIGTERM.
#[derive(Debug, Clone, Copy)]
struct Limit {
    after: Duration,
    grace: Duration,
}

/// How long `ws` gets to exit after SIGTERM before it is killed.
const KILL_GRACE: Duration = Duration::from_secs(5);

/// Keeps one byte more than `max`, to show the limit was passed, and
/// discards the rest so the program can still exit.
async fn read_all<R: AsyncRead + Unpin>(source: &mut Option<R>, into: &mut Vec<u8>, max: usize) {
    if let Some(source) = source {
        // A read error ends the output; the exit status says how it went.
        let _ = (&mut *source)
            .take((max as u64).saturating_add(1))
            .read_to_end(into)
            .await;
        let _ = tokio::io::copy(source, &mut tokio::io::sink()).await;
    }
}

/// What a finished `ws --json` command printed: its result, or its error.
fn ws_json_result<T: DeserializeOwned>(outcome: Outcome) -> Result<T, AppError> {
    if !outcome.success {
        return Err(ws_error(&outcome.stderr));
    }
    parse_json(&outcome.stdout, "ws")
}

/// Sends SIGTERM to a child we gave up on, and kills it if it is still
/// running `grace` later. The task owns the `Child`, which stays unreaped
/// until it is waited on, so its pid can't be reused and the kill goes to
/// the handle, never to a bare pid.
#[cfg(unix)]
fn stop_child(mut child: Child, grace: Duration) {
    if let Some(pid) = child.id().and_then(|pid| libc::pid_t::try_from(pid).ok()) {
        // SAFETY: kill sends a signal to a child this process started and
        // has not reaped; it reads and writes no memory.
        unsafe { libc::kill(pid, libc::SIGTERM) };
    }
    tokio::spawn(async move {
        if tokio::time::timeout(grace, child.wait()).await.is_err() {
            let _ = child.start_kill();
            let _ = child.wait().await;
        }
    });
}

/// Elsewhere the child was spawned with `kill_on_drop`; dropping stops it.
#[cfg(not(unix))]
fn stop_child(child: Child, _grace: Duration) {
    drop(child);
}

pub fn parse_json<T: DeserializeOwned>(bytes: &[u8], program: &str) -> Result<T, AppError> {
    serde_json::from_slice(bytes).map_err(|err| {
        AppError::new(
            "unexpected_output",
            format!("{program} printed unexpected JSON: {err}"),
        )
    })
}

/// Reads `{"error": {"code", "message", "details"}}` from ws's stderr; any
/// other stderr becomes a `ws_failed` error carrying it.
pub fn ws_error(stderr: &str) -> AppError {
    let parsed = stderr
        .lines()
        .rev()
        .find_map(|line| serde_json::from_str::<Value>(line).ok())
        .and_then(|v| v.get("error").cloned());
    let Some(error) = parsed else {
        let message = if stderr.is_empty() {
            "ws failed"
        } else {
            stderr
        };
        return AppError::new("ws_failed", message);
    };
    AppError {
        code: error["code"].as_str().unwrap_or("ws_failed").to_string(),
        message: error["message"].as_str().unwrap_or(stderr).to_string(),
        details: error.get("details").cloned().filter(|d| !d.is_null()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ws_error_reads_json_error() {
        let stderr = r#"{"error":{"code":"claude_untrusted","message":"not trusted","details":{"directory":"/w"}}}"#;
        let err = ws_error(stderr);
        assert_eq!(err.code, "claude_untrusted");
        assert_eq!(err.message, "not trusted");
        assert_eq!(err.details.unwrap()["directory"], "/w");
    }

    #[test]
    fn ws_error_keeps_plain_stderr() {
        let err = ws_error("panic: something");
        assert_eq!(err, AppError::new("ws_failed", "panic: something"));
    }

    #[test]
    fn ws_error_with_empty_stderr_has_message() {
        assert_eq!(ws_error("").message, "ws failed");
    }

    #[tokio::test]
    async fn run_with_input_passes_stdin() {
        let runner = Runner::new("/bin:/usr/bin".to_string());
        let args = ["-c".to_string(), "cat".to_string()];
        let outcome = runner
            .run_with_input("sh", &args, &[], Some(b"{\"a\":1}"))
            .await
            .unwrap();
        assert_eq!(outcome.stdout, b"{\"a\":1}");
    }

    #[tokio::test]
    async fn run_reports_missing_program() {
        let runner = Runner::new("/nonexistent".to_string());
        let err = runner.run("ws", &[]).await.unwrap_err();
        assert_eq!(err.code, "ws_missing");
    }

    /// True while `pid` is a live process (signal 0 only checks existence).
    fn alive(pid: i32) -> bool {
        // SAFETY: signal 0 sends nothing; it reads and writes no memory.
        unsafe { libc::kill(pid, 0) == 0 }
    }

    async fn wait_for_file(path: &std::path::Path) -> String {
        for _ in 0..100 {
            if let Ok(text) = std::fs::read_to_string(path) {
                if text.ends_with('\n') {
                    return text.trim().to_string();
                }
            }
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
        panic!("{} was not written within 5 s", path.display());
    }

    /// A `ws` that ignores SIGTERM must be killed once the grace is over,
    /// and not before.
    #[tokio::test]
    async fn ws_json_within_kills_a_ws_that_ignores_sigterm() {
        let dir = tempfile::tempdir().unwrap();
        let pidfile = dir.path().join("pid");
        let script = format!(
            "trap '' TERM; echo $$ > {}; while :; do /bin/sleep 0.1; done",
            pidfile.display()
        );
        let bin = dir.path().join("bin");
        std::fs::create_dir(&bin).unwrap();
        let ws = bin.join("ws");
        std::fs::write(&ws, format!("#!/bin/sh\n{script}\n")).unwrap();
        std::fs::set_permissions(&ws, std::os::unix::fs::PermissionsExt::from_mode(0o755)).unwrap();
        let runner = Runner::new(format!("{}:/bin:/usr/bin", bin.display()));
        let grace = Duration::from_millis(600);
        let err = runner
            .ws_json_within_grace::<Value>(&["claude".to_string()], Duration::from_secs(2), grace)
            .await
            .unwrap_err();
        assert_eq!(err.code, "ws_timeout");
        let pid: i32 = wait_for_file(&pidfile).await.parse().unwrap();
        assert!(alive(pid), "ws exited on SIGTERM, so SIGKILL wasn't tested");
        let mut gone = false;
        for _ in 0..100 {
            if !alive(pid) {
                gone = true;
                break;
            }
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
        assert!(gone, "ws still running long after the grace period");
    }

    #[tokio::test]
    async fn ws_json_within_returns_the_ws_error() {
        let dir = tempfile::tempdir().unwrap();
        let ws = dir.path().join("ws");
        let body = r#"echo '{"error":{"code":"claude_untrusted","message":"no"}}' >&2; exit 1"#;
        std::fs::write(&ws, format!("#!/bin/sh\n{body}\n")).unwrap();
        std::fs::set_permissions(&ws, std::os::unix::fs::PermissionsExt::from_mode(0o755)).unwrap();
        let runner = Runner::new(format!("{}:/bin:/usr/bin", dir.path().display()));
        let err = runner
            .ws_json_within::<Value>(&["claude".to_string()], Duration::from_secs(5))
            .await
            .unwrap_err();
        assert_eq!(err.code, "claude_untrusted");
    }
}
