//! Runs `ws` and `claude` and turns their failures into [`AppError`]s.

use serde::de::DeserializeOwned;
use serde::Serialize;
use serde_json::Value;
use std::process::Stdio;
use std::time::Duration;
use tokio::io::AsyncWriteExt;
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
        let stdin = if input.is_some() {
            Stdio::piped()
        } else {
            Stdio::null()
        };
        let mut child = self.spawn(program, args, envs, stdin, false)?;
        if let (Some(input), Some(mut stdin)) = (input, child.stdin.take()) {
            // A program that exits without reading all of stdin isn't an
            // error here; its status says how it went.
            let _ = stdin.write_all(input).await;
        }
        let output = child
            .wait_with_output()
            .await
            .map_err(|err| self.spawn_error(program, err))?;
        Ok(Outcome {
            stdout: output.stdout,
            stderr: String::from_utf8_lossy(&output.stderr).trim().to_string(),
            success: output.status.success(),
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
    /// cancels on SIGTERM, cmd/ws/main.go:24), then SIGKILL 5 s later if it
    /// is still alive, from a spawned task so the caller doesn't wait.
    /// Times out with AppError code "ws_timeout".
    pub async fn ws_json_within<T: DeserializeOwned>(
        &self,
        args: &[String],
        limit: Duration,
    ) -> Result<T, AppError> {
        let mut args = args.to_vec();
        args.insert(1.min(args.len()), "--json".to_string());
        // Unix stops the child by pid (below). Elsewhere, dropping the child
        // is the only way to stop it.
        let mut child = self.spawn("ws", &args, &[], Stdio::null(), !cfg!(unix))?;
        let pid = child.id();
        let output = match tokio::time::timeout(limit, child.wait_with_output()).await {
            Ok(output) => output.map_err(|err| self.spawn_error("ws", err))?,
            Err(_) => {
                stop_child(pid);
                let command = args.first().map(String::as_str).unwrap_or("");
                return Err(AppError::new(
                    "ws_timeout",
                    format!(
                        "ws {command} didn't finish in {} s and was stopped; check the network and try again",
                        limit.as_secs()
                    ),
                ));
            }
        };
        if !output.status.success() {
            let stderr = String::from_utf8_lossy(&output.stderr).trim().to_string();
            return Err(ws_error(&stderr));
        }
        parse_json(&output.stdout, "ws")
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
        if !outcome.success {
            return Err(ws_error(&outcome.stderr));
        }
        parse_json(&outcome.stdout, "ws")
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

/// Sends SIGTERM to a child we gave up on, and SIGKILL 5 s later if it is
/// still there (signal 0 only checks that the pid exists).
#[cfg(unix)]
fn stop_child(pid: Option<u32>) {
    let Some(pid) = pid.and_then(|pid| libc::pid_t::try_from(pid).ok()) else {
        return;
    };
    // SAFETY: kill sends a signal to a pid of a child this process started;
    // it reads and writes no memory.
    unsafe { libc::kill(pid, libc::SIGTERM) };
    tokio::spawn(async move {
        tokio::time::sleep(Duration::from_secs(5)).await;
        // SAFETY: as above.
        if unsafe { libc::kill(pid, 0) } == 0 {
            // SAFETY: as above.
            unsafe { libc::kill(pid, libc::SIGKILL) };
        }
    });
}

/// Elsewhere the child is stopped by dropping it (see `ws_json_within`).
#[cfg(not(unix))]
fn stop_child(_pid: Option<u32>) {}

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
}
