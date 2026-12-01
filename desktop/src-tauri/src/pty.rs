//! Terminals: `claude attach <id>` or `ws shell` in a pseudo-terminal,
//! streamed to an xterm.js view in the frontend.

use crate::ipc::Channel;
use crate::runner::AppError;
use portable_pty::{native_pty_system, ChildKiller, CommandBuilder, MasterPty, PtySize};
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::{Arc, Mutex};

/// What a terminal runs.
#[derive(Debug, Clone, Deserialize)]
#[serde(
    tag = "kind",
    rename_all = "camelCase",
    rename_all_fields = "camelCase"
)]
pub enum TermSpec {
    /// `claude attach <session_id>`, which also resumes a stopped session.
    /// On a remote environment it is `ws attach --env <name> -- <workspace_id>`.
    Attach {
        session_id: String,
        /// The session's directory; a local attach needs it.
        #[serde(default)]
        cwd: Option<String>,
        #[serde(default)]
        environment: Option<String>,
        #[serde(default)]
        workspace_id: Option<String>,
    },
    /// `ws shell [--name <name>] <specs>...`: a new shell workspace that
    /// lives as long as this terminal. On a remote environment it gets
    /// `--env <name>`.
    Shell {
        name: Option<String>,
        specs: Vec<String>,
        #[serde(default)]
        environment: Option<String>,
    },
    /// The user's shell, started in `cwd`. Local only.
    Dir {
        cwd: String,
        #[serde(default)]
        environment: Option<String>,
    },
}

#[derive(Debug, Clone, Serialize)]
#[serde(tag = "event", rename_all = "camelCase")]
pub enum TermEvent {
    Data { data: String },
    Exit { code: Option<u32> },
}

/// Chunks of input a terminal queues before `write` waits.
const INPUT_QUEUE: usize = 32;

struct Term {
    /// Feeds the terminal's writer thread, so a program that isn't reading
    /// its input stalls only writes to this terminal.
    input: tokio::sync::mpsc::Sender<Vec<u8>>,
    master: Box<dyn MasterPty + Send>,
    killer: Box<dyn ChildKiller + Send + Sync>,
}

/// The open terminals, by id.
#[derive(Default)]
pub struct Terminals {
    next: AtomicU32,
    terms: Arc<Mutex<HashMap<u32, Term>>>,
}

fn size(cols: u16, rows: u16) -> PtySize {
    PtySize {
        rows: rows.max(1),
        cols: cols.max(1),
        pixel_width: 0,
        pixel_height: 0,
    }
}

fn pty_error(what: &str, err: impl std::fmt::Display) -> AppError {
    AppError::new("terminal_failed", format!("{what}: {err}"))
}

/// Finds program in a PATH string, since the pty's child gets the PATH the
/// app resolved rather than the app's own.
fn find_program(program: &str, path: &str) -> Option<PathBuf> {
    if program.starts_with('/') {
        let candidate = PathBuf::from(program);
        return candidate.is_file().then_some(candidate);
    }
    path.split(':')
        .map(|dir| Path::new(dir).join(program))
        .find(|candidate| candidate.is_file())
}

/// The shell a `Dir` terminal runs: `$SHELL` when it is set and non-empty.
fn shell_program(shell: Option<String>) -> String {
    shell
        .filter(|shell| !shell.is_empty())
        .unwrap_or_else(|| "sh".to_string())
}

/// A program, its arguments and its working directory.
type Command = (String, Vec<String>, Option<String>);

/// The environment name when it names a remote one: not blank, not `local`.
pub fn remote_env(environment: Option<&str>) -> Option<&str> {
    environment.filter(|e| !e.is_empty() && *e != "local")
}

/// Refuses an environment name `ws` could take for an option or split into
/// several arguments.
pub fn check_env_name(environment: &str) -> Result<(), AppError> {
    if environment.starts_with('-') || environment.contains(char::is_whitespace) {
        return Err(AppError::new(
            "bad_args",
            format!("{environment:?} isn't a valid environment name"),
        ));
    }
    Ok(())
}

fn command_for(spec: &TermSpec) -> Result<Command, AppError> {
    match spec {
        TermSpec::Attach {
            session_id,
            cwd,
            environment,
            workspace_id,
        } => {
            let Some(env) = remote_env(environment.as_deref()) else {
                let cwd = cwd
                    .as_deref()
                    .filter(|cwd| !cwd.is_empty())
                    .ok_or_else(|| {
                        AppError::new("bad_args", "attaching to an agent needs its directory")
                    })?;
                return Ok((
                    "claude".to_string(),
                    vec!["attach".to_string(), session_id.clone()],
                    Some(cwd.to_string()),
                ));
            };
            let id = workspace_id
                .as_deref()
                .filter(|id| !id.is_empty())
                .ok_or_else(|| {
                    AppError::new(
                        "bad_args",
                        "attaching to a remote agent needs its workspace id",
                    )
                })?;
            let args = ["attach", &format!("--env={env}"), "--", id];
            Ok(("ws".to_string(), args.map(str::to_string).to_vec(), None))
        }
        TermSpec::Shell {
            name,
            specs,
            environment,
        } => {
            let mut args = vec!["shell".to_string()];
            let remote = remote_env(environment.as_deref());
            if let Some(env) = remote {
                args.push(format!("--env={env}"));
            }
            if let Some(name) = name.as_ref().filter(|n| !n.is_empty()) {
                args.extend(["--name".to_string(), name.clone()]);
            }
            if remote.is_some() {
                args.push("--".to_string());
            }
            args.extend(specs.iter().cloned());
            Ok(("ws".to_string(), args, None))
        }
        TermSpec::Dir { cwd, environment } => {
            if let Some(env) = remote_env(environment.as_deref()) {
                return Err(AppError::new(
                    "local_only",
                    format!(
                        "The files are on {env}; a shell in a folder opens only on this machine"
                    ),
                ));
            }
            Ok((
                shell_program(std::env::var("SHELL").ok()),
                Vec::new(),
                Some(cwd.clone()),
            ))
        }
    }
}

impl Terminals {
    pub fn open(
        &self,
        spec: &TermSpec,
        path_env: &str,
        cols: u16,
        rows: u16,
        events: Channel<TermEvent>,
    ) -> Result<u32, AppError> {
        let (program, args, cwd) = command_for(spec)?;
        let resolved = find_program(&program, path_env).ok_or_else(|| {
            AppError::new(
                &format!("{program}_missing"),
                format!("`{program}` isn't on PATH ({path_env})"),
            )
        })?;
        let pair = native_pty_system()
            .openpty(size(cols, rows))
            .map_err(|e| pty_error("opening a terminal", e))?;
        let mut cmd = CommandBuilder::new(resolved);
        cmd.args(&args);
        cmd.env("PATH", path_env);
        cmd.env("TERM", "xterm-256color");
        cmd.env("COLORTERM", "truecolor");
        let home = std::env::var("HOME").unwrap_or_else(|_| "/".to_string());
        let dir = cwd.filter(|d| Path::new(d).is_dir()).unwrap_or(home);
        cmd.cwd(dir);
        let mut child = pair
            .slave
            .spawn_command(cmd)
            .map_err(|e| pty_error(&format!("starting {program}"), e))?;
        drop(pair.slave);
        let reader = pair
            .master
            .try_clone_reader()
            .map_err(|e| pty_error("reading the terminal", e))?;
        let writer = pair
            .master
            .take_writer()
            .map_err(|e| pty_error("writing the terminal", e))?;
        let id = self.next.fetch_add(1, Ordering::Relaxed) + 1;
        let (input, queued) = tokio::sync::mpsc::channel(INPUT_QUEUE);
        std::thread::spawn(move || feed(writer, queued));
        let term = Term {
            input,
            master: pair.master,
            killer: child.clone_killer(),
        };
        self.lock().insert(id, term);
        let terms = Arc::clone(&self.terms);
        std::thread::spawn(move || {
            pump(reader, &events);
            let code = child.wait().ok().map(|status| status.exit_code());
            if let Ok(mut terms) = terms.lock() {
                terms.remove(&id);
            }
            let _ = events.send(TermEvent::Exit { code });
        });
        Ok(id)
    }

    /// Queues data for the terminal's writer thread, waiting for room while
    /// its input queue is full. The map lock is not held while waiting, so a
    /// stalled terminal blocks no other terminal; it does park the caller, so
    /// a caller that serves other work too should use `try_write`.
    pub async fn write(&self, id: u32, data: &str) -> Result<(), AppError> {
        let input = self
            .lock()
            .get(&id)
            .map(|term| term.input.clone())
            .ok_or_else(|| not_open(id))?;
        input
            .send(data.as_bytes().to_vec())
            .await
            .map_err(|_| pty_error("writing the terminal", "its input is closed"))
    }

    /// Queues data without waiting. A full input queue (the program isn't
    /// reading) is a `terminal_busy` error and nothing is queued, so input
    /// is never reordered or partly sent. Workspace Online uses this to keep
    /// one stuck terminal from parking the socket it shares with others.
    #[cfg_attr(not(feature = "online"), allow(dead_code))]
    pub fn try_write(&self, id: u32, data: &str) -> Result<(), AppError> {
        let input = self
            .lock()
            .get(&id)
            .map(|term| term.input.clone())
            .ok_or_else(|| not_open(id))?;
        input
            .try_send(data.as_bytes().to_vec())
            .map_err(|e| match e {
                tokio::sync::mpsc::error::TrySendError::Full(_) => {
                    AppError::new("terminal_busy", format!("terminal {id} input queue full"))
                }
                tokio::sync::mpsc::error::TrySendError::Closed(_) => {
                    pty_error("writing the terminal", "its input is closed")
                }
            })
    }

    pub fn resize(&self, id: u32, cols: u16, rows: u16) -> Result<(), AppError> {
        let terms = self.lock();
        let term = terms.get(&id).ok_or_else(|| not_open(id))?;
        term.master
            .resize(size(cols, rows))
            .map_err(|e| pty_error("resizing the terminal", e))
    }

    /// Ends the terminal's process. For `claude attach` that only detaches:
    /// the session keeps running in Claude Code's background service.
    pub fn close(&self, id: u32) -> Result<(), AppError> {
        let Some(mut term) = self.lock().remove(&id) else {
            return Ok(());
        };
        term.killer
            .kill()
            .map_err(|e| pty_error("closing the terminal", e))
    }

    pub fn close_all(&self) {
        let ids: Vec<u32> = self.lock().keys().copied().collect();
        for id in ids {
            let _ = self.close(id);
        }
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, HashMap<u32, Term>> {
        self.terms
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
    }
}

/// Writes queued input to the pty until the queue closes or a write fails.
fn feed(mut writer: Box<dyn Write + Send>, mut queued: tokio::sync::mpsc::Receiver<Vec<u8>>) {
    while let Some(bytes) = queued.blocking_recv() {
        if writer
            .write_all(&bytes)
            .and_then(|()| writer.flush())
            .is_err()
        {
            return;
        }
    }
}

fn not_open(id: u32) -> AppError {
    AppError::new("terminal_closed", format!("terminal {id} isn't open"))
}

fn pump(mut reader: Box<dyn Read + Send>, events: &Channel<TermEvent>) {
    let mut buf = [0u8; 8192];
    let mut pending = Vec::new();
    loop {
        let n = match reader.read(&mut buf) {
            Ok(0) | Err(_) => return,
            Ok(n) => n,
        };
        pending.extend_from_slice(&buf[..n]);
        let data = take_text(&mut pending);
        if !data.is_empty() && events.send(TermEvent::Data { data }).is_err() {
            return;
        }
    }
}

/// Takes the complete UTF-8 text from the front of pending, leaving a
/// character split across reads for the next one. Invalid bytes become
/// U+FFFD.
fn take_text(pending: &mut Vec<u8>) -> String {
    let mut out = String::new();
    loop {
        match std::str::from_utf8(pending) {
            Ok(text) => {
                out.push_str(text);
                pending.clear();
                return out;
            }
            Err(err) => {
                let valid = err.valid_up_to();
                out.push_str(std::str::from_utf8(&pending[..valid]).unwrap_or_default());
                match err.error_len() {
                    None => {
                        pending.drain(..valid);
                        return out;
                    }
                    Some(len) => {
                        out.push(char::REPLACEMENT_CHARACTER);
                        pending.drain(..valid + len);
                    }
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn write_blocking(terminals: &Terminals, id: u32, data: &str) -> Result<(), AppError> {
        tokio::runtime::Builder::new_current_thread()
            .build()
            .unwrap()
            .block_on(terminals.write(id, data))
    }

    #[test]
    fn take_text_keeps_split_character_for_next_read() {
        let bytes = "a·b".as_bytes();
        let mut pending = bytes[..2].to_vec();
        assert_eq!(take_text(&mut pending), "a");
        pending.extend_from_slice(&bytes[2..]);
        assert_eq!(take_text(&mut pending), "·b");
        assert!(pending.is_empty());
    }

    #[test]
    fn take_text_replaces_invalid_bytes() {
        let mut pending = vec![b'x', 0xff, b'y'];
        assert_eq!(take_text(&mut pending), "x\u{FFFD}y");
    }

    #[test]
    fn shell_command_passes_name_and_specs() {
        let spec = TermSpec::Shell {
            name: Some("try".into()),
            specs: vec!["api@v2".into()],
            environment: None,
        };
        let (program, args, cwd) = command_for(&spec).unwrap();
        assert_eq!((program.as_str(), cwd), ("ws", None));
        assert_eq!(args, ["shell", "--name", "try", "api@v2"]);
    }

    #[test]
    fn shell_command_omits_empty_name() {
        let spec = TermSpec::Shell {
            name: Some(String::new()),
            specs: vec![],
            environment: Some("local".into()),
        };
        assert_eq!(command_for(&spec).unwrap().1, ["shell"]);
    }

    #[test]
    fn attach_command_runs_in_session_directory() {
        let spec: TermSpec =
            serde_json::from_str(r#"{"kind":"attach","sessionId":"e8cdf5d8","cwd":"/w/x"}"#)
                .unwrap();
        let (program, args, cwd) = command_for(&spec).unwrap();
        assert_eq!((program.as_str(), cwd.as_deref()), ("claude", Some("/w/x")));
        assert_eq!(args, ["attach", "e8cdf5d8"]);
    }

    #[test]
    fn remote_attach_runs_ws_attach() {
        let spec: TermSpec = serde_json::from_str(
            r#"{"kind":"attach","sessionId":"e8cdf5d8","cwd":"/w/x","environment":"linux-server","workspaceId":"fix-1"}"#,
        )
        .unwrap();
        let (program, args, cwd) = command_for(&spec).unwrap();
        assert_eq!((program.as_str(), cwd), ("ws", None));
        assert_eq!(args, ["attach", "--env=linux-server", "--", "fix-1"]);
    }

    #[test]
    fn remote_shell_runs_ws_shell_env() {
        let spec = TermSpec::Shell {
            name: Some("try".into()),
            specs: vec!["api@v2".into()],
            environment: Some("linux-server".into()),
        };
        let (program, args, cwd) = command_for(&spec).unwrap();
        assert_eq!((program.as_str(), cwd), ("ws", None));
        assert_eq!(
            args,
            [
                "shell",
                "--env=linux-server",
                "--name",
                "try",
                "--",
                "api@v2"
            ]
        );
    }

    #[test]
    fn remote_attach_without_workspace_is_bad_args() {
        let spec: TermSpec = serde_json::from_str(
            r#"{"kind":"attach","sessionId":"e8cdf5d8","environment":"linux-server"}"#,
        )
        .unwrap();
        assert_eq!(command_for(&spec).unwrap_err().code, "bad_args");
    }

    #[test]
    fn remote_attach_with_a_blank_workspace_id_is_bad_args() {
        let spec: TermSpec = serde_json::from_str(
            r#"{"kind":"attach","sessionId":"s","environment":"linux-server","workspaceId":""}"#,
        )
        .unwrap();
        assert_eq!(command_for(&spec).unwrap_err().code, "bad_args");
    }

    #[test]
    fn local_attach_needs_a_directory() {
        for json in [
            r#"{"kind":"attach","sessionId":"s"}"#,
            r#"{"kind":"attach","sessionId":"s","cwd":""}"#,
        ] {
            let spec: TermSpec = serde_json::from_str(json).unwrap();
            assert_eq!(command_for(&spec).unwrap_err().code, "bad_args", "{json}");
        }
    }

    #[test]
    fn a_blank_environment_is_not_remote() {
        assert_eq!(remote_env(Some("")), None);
        assert_eq!(remote_env(Some("local")), None);
        assert_eq!(remote_env(None), None);
        assert_eq!(remote_env(Some("linux-server")), Some("linux-server"));
    }

    #[test]
    fn a_shell_with_a_blank_environment_adds_no_env_flag() {
        let spec = TermSpec::Shell {
            name: None,
            specs: vec!["api".into()],
            environment: Some(String::new()),
        };
        let (_, args, _) = command_for(&spec).unwrap();
        assert_eq!(args, ["shell", "api"]);
    }

    #[test]
    fn remote_dir_terminal_is_refused_as_local_only() {
        let spec = TermSpec::Dir {
            cwd: "/w/x".into(),
            environment: Some("linux-server".into()),
        };
        let err = command_for(&spec).unwrap_err();
        assert_eq!(err.code, "local_only");
        assert!(err.message.contains("linux-server"));
    }

    #[test]
    fn shell_program_uses_shell_variable() {
        assert_eq!(shell_program(Some("/bin/zsh".into())), "/bin/zsh");
    }

    #[test]
    fn shell_program_falls_back_to_sh_when_shell_is_unset_or_empty() {
        assert_eq!(shell_program(None), "sh");
        assert_eq!(shell_program(Some(String::new())), "sh");
    }

    #[test]
    fn dir_command_runs_shell_in_directory_without_args() {
        let spec = TermSpec::Dir {
            cwd: "/w/x".into(),
            environment: None,
        };
        let (_, args, cwd) = command_for(&spec).unwrap();
        assert!(args.is_empty(), "args: {args:?}");
        assert_eq!(cwd.as_deref(), Some("/w/x"));
    }

    #[test]
    fn dir_spec_deserializes_from_camel_case_json() {
        let spec: TermSpec = serde_json::from_str(r#"{"kind":"dir","cwd":"/x"}"#).unwrap();
        assert!(matches!(spec, TermSpec::Dir { cwd, .. } if cwd == "/x"));
    }

    #[test]
    #[cfg(feature = "desktop")]
    fn terminal_streams_output_takes_input_and_reports_exit() {
        use std::os::unix::fs::PermissionsExt;
        use std::sync::mpsc;
        use std::time::Duration;
        use tauri::ipc::InvokeResponseBody;
        let dir = tempfile::tempdir().unwrap();
        let ws = dir.path().join("ws");
        std::fs::write(
            &ws,
            "#!/bin/sh\necho \"args: $*\"\nread line\necho \"got: $line\"\nexit 3\n",
        )
        .unwrap();
        std::fs::set_permissions(&ws, std::fs::Permissions::from_mode(0o755)).unwrap();
        let (tx, rx) = mpsc::channel::<String>();
        let channel = Channel::new(move |body| {
            if let InvokeResponseBody::Json(json) = body {
                let _ = tx.send(json);
            }
            Ok(())
        });
        let terminals = Terminals::default();
        let spec = TermSpec::Shell {
            name: Some("t".into()),
            specs: vec!["r@main".into()],
            environment: None,
        };
        let id = terminals
            .open(
                &spec,
                &format!("{}:/bin:/usr/bin", dir.path().display()),
                80,
                24,
                channel,
            )
            .unwrap();
        write_blocking(&terminals, id, "hello\r").unwrap();
        let mut output = String::new();
        let mut exit = None;
        while let Ok(json) = rx.recv_timeout(Duration::from_secs(5)) {
            let event: serde_json::Value = serde_json::from_str(&json).unwrap();
            match event["event"].as_str() {
                Some("data") => output.push_str(event["data"].as_str().unwrap()),
                _ => {
                    exit = Some(event["code"].clone());
                    break;
                }
            }
        }
        assert!(
            output.contains("args: shell --name t r@main"),
            "output: {output:?}"
        );
        assert!(output.contains("got: hello"), "output: {output:?}");
        assert_eq!(exit, Some(serde_json::json!(3)));
    }

    #[test]
    #[cfg(not(feature = "desktop"))]
    fn terminal_streams_output_through_the_shim_channel() {
        use crate::ipc::ChannelClosed;
        use std::os::unix::fs::PermissionsExt;
        use std::sync::mpsc;
        use std::time::Duration;
        let dir = tempfile::tempdir().unwrap();
        let ws = dir.path().join("ws");
        std::fs::write(
            &ws,
            "#!/bin/sh\necho \"args: $*\"\nread line\necho \"got: $line\"\nexit 3\n",
        )
        .unwrap();
        std::fs::set_permissions(&ws, std::fs::Permissions::from_mode(0o755)).unwrap();
        let (tx, rx) = mpsc::channel::<serde_json::Value>();
        let channel = Channel::new(move |value| tx.send(value).map_err(|_| ChannelClosed));
        let terminals = Terminals::default();
        let spec = TermSpec::Shell {
            name: Some("t".into()),
            specs: vec!["r@main".into()],
            environment: None,
        };
        let id = terminals
            .open(
                &spec,
                &format!("{}:/bin:/usr/bin", dir.path().display()),
                80,
                24,
                channel,
            )
            .unwrap();
        write_blocking(&terminals, id, "hello\r").unwrap();
        let mut output = String::new();
        let mut exit = None;
        while let Ok(event) = rx.recv_timeout(Duration::from_secs(5)) {
            match event["event"].as_str() {
                Some("data") => output.push_str(event["data"].as_str().unwrap()),
                _ => {
                    exit = Some(event["code"].clone());
                    break;
                }
            }
        }
        assert!(
            output.contains("args: shell --name t r@main"),
            "output: {output:?}"
        );
        assert!(output.contains("got: hello"), "output: {output:?}");
        assert_eq!(exit, Some(serde_json::json!(3)));
    }

    /// A terminal whose program never reads its input.
    fn stuck_terminal(terminals: &Terminals, dir: &tempfile::TempDir) -> u32 {
        use std::os::unix::fs::PermissionsExt;
        let ws = dir.path().join("ws");
        std::fs::write(&ws, "#!/bin/sh\n[ \"$1\" = probe ] && exit 0\nsleep 30\n").unwrap();
        std::fs::set_permissions(&ws, std::fs::Permissions::from_mode(0o755)).unwrap();
        crate::test_support::wait_until_executable(&ws);
        let spec = TermSpec::Shell {
            name: None,
            specs: vec![],
            environment: None,
        };
        let channel = Channel::new(|_| Ok(()));
        terminals
            .open(
                &spec,
                &format!("{}:/bin:/usr/bin", dir.path().display()),
                80,
                24,
                channel,
            )
            .unwrap()
    }

    #[test]
    fn try_write_to_a_full_input_queue_fails_without_waiting() {
        let dir = tempfile::tempdir().unwrap();
        let terminals = Terminals::default();
        let id = stuck_terminal(&terminals, &dir);
        let chunk = "xxxxxxx\n".repeat(8 * 1024);
        let mut busy = None;
        for _ in 0..4096 {
            match terminals.try_write(id, &chunk) {
                Ok(()) => {}
                Err(e) => {
                    busy = Some(e);
                    break;
                }
            }
        }
        assert_eq!(busy.expect("the queue never filled").code, "terminal_busy");
        assert_eq!(
            terminals.try_write(99, "x").unwrap_err().code,
            "terminal_closed"
        );
        terminals.close_all();
    }

    #[test]
    fn a_blocked_write_does_not_block_other_terminals() {
        use std::sync::atomic::{AtomicUsize, Ordering};
        use std::sync::mpsc;
        use std::time::{Duration, Instant};
        let dir_a = tempfile::tempdir().unwrap();
        let dir_b = tempfile::tempdir().unwrap();
        let terminals = Arc::new(Terminals::default());
        let a = stuck_terminal(&terminals, &dir_a);
        let b = stuck_terminal(&terminals, &dir_b);
        let flood = Arc::clone(&terminals);
        let chunks_written = Arc::new(AtomicUsize::new(0));
        let progress = Arc::clone(&chunks_written);
        // Far more than the tty queue and any write buffer hold.
        let (flood_tx, flood_rx) = mpsc::channel();
        std::thread::spawn(move || {
            // Whole lines: a canonical tty discards an over-long unterminated line
            // instead of blocking the writer.
            let chunk = "xxxxxxx\n".repeat(8 * 1024);
            let outcome = (0..256).try_for_each(|_| {
                write_blocking(&flood, a, &chunk)?;
                progress.fetch_add(1, Ordering::SeqCst);
                Ok::<(), AppError>(())
            });
            let _ = flood_tx.send(outcome);
        });
        // Nothing may have come back from the flood while a is stalled: an
        // `Ok` means it never blocked, an `Err` is a real failure.
        let still_blocked = |when: &str| {
            assert!(
                matches!(flood_rx.try_recv(), Err(mpsc::TryRecvError::Empty)),
                "terminal a's flood ended {when}"
            );
        };
        // Terminal A is stalled once its writer has made no progress for a
        // whole window while the flood is still unfinished.
        let deadline = Instant::now() + Duration::from_secs(20);
        let mut last = usize::MAX;
        loop {
            assert!(Instant::now() < deadline, "terminal a never stalled");
            std::thread::sleep(Duration::from_millis(300));
            still_blocked("without stalling");
            let now = chunks_written.load(Ordering::SeqCst);
            if now == last {
                break;
            }
            last = now;
        }
        let (done_tx, done_rx) = mpsc::channel();
        let other = Arc::clone(&terminals);
        std::thread::spawn(move || {
            let outcome = (
                write_blocking(&other, b, "hi"),
                other.resize(b, 100, 30),
                other.close(b),
            );
            let _ = done_tx.send(outcome);
        });
        let outcome = done_rx
            .recv_timeout(Duration::from_secs(3))
            .expect("terminal b's write, resize and close were blocked by terminal a");
        assert!(outcome.0.is_ok() && outcome.1.is_ok() && outcome.2.is_ok());
        still_blocked("while b was being served");
        // Closing doesn't interrupt the OS write stuck in the writer
        // thread, so the flood thread is left to end with the process.
        terminals.close_all();
    }

    /// Attaches to a real session for a few seconds, then detaches:
    /// `WS_DESKTOP_ATTACH=<id> cargo test attach_live -- --ignored`.
    #[test]
    #[cfg(feature = "desktop")]
    #[ignore = "attaches to a real Claude Code session"]
    fn attach_live() {
        use std::time::Duration;
        let id = std::env::var("WS_DESKTOP_ATTACH").expect("WS_DESKTOP_ATTACH");
        let received = Arc::new(Mutex::new(0usize));
        let counter = Arc::clone(&received);
        let channel = Channel::new(move |body| {
            if let tauri::ipc::InvokeResponseBody::Json(json) = body {
                *counter.lock().unwrap() += json.len();
            }
            Ok(())
        });
        let terminals = Terminals::default();
        let spec = TermSpec::Attach {
            session_id: id,
            cwd: Some("/".into()),
            environment: None,
            workspace_id: None,
        };
        let term = terminals
            .open(&spec, &crate::env::resolve_path(), 120, 40, channel)
            .unwrap();
        std::thread::sleep(Duration::from_secs(4));
        terminals.close(term).unwrap();
        let bytes = *received.lock().unwrap();
        println!("received {bytes} bytes of events");
        assert!(bytes > 1000);
    }

    #[test]
    fn find_program_searches_each_directory() {
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(dir.path().join("ws"), "").unwrap();
        let path = format!("/nonexistent:{}", dir.path().display());
        assert_eq!(find_program("ws", &path), Some(dir.path().join("ws")));
        assert_eq!(find_program("claude", &path), None);
    }

    #[test]
    fn find_program_uses_absolute_path_directly() {
        let dir = tempfile::tempdir().unwrap();
        let script = dir.path().join("sh");
        std::fs::write(&script, "").unwrap();
        let program = script.display().to_string();
        assert_eq!(find_program(&program, "/nonexistent"), Some(script));
    }

    #[test]
    fn find_program_rejects_missing_absolute_path() {
        assert_eq!(find_program("/nonexistent/sh", "/bin:/usr/bin"), None);
    }
}
