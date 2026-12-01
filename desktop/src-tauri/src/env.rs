//! The PATH that `ws` and `claude` run with. An app opened from Finder or
//! the Dock gets launchd's minimal PATH, not the one the user's shell sets.

use std::io::Read;
use std::process::{Command, Stdio};
use std::sync::mpsc;
use std::time::{Duration, Instant};

const MARKER: &str = "__WS_DESKTOP_PATH__";
const SHELL_TIMEOUT: Duration = Duration::from_secs(5);

/// Returns the user's login-shell PATH, followed by this process's PATH and
/// the usual install locations of `ws` and `claude`, without duplicates.
pub fn resolve_path() -> String {
    let home = std::env::var("HOME").unwrap_or_default();
    let current = std::env::var("PATH").unwrap_or_default();
    let shell = std::env::var("SHELL").unwrap_or_else(|_| "/bin/zsh".to_string());
    let from_shell = shell_path(&shell, SHELL_TIMEOUT).unwrap_or_default();
    merge_paths(&[&from_shell, &current, &fallbacks(&home).join(":")])
}

/// This process's PATH followed by the usual install locations, without
/// asking a login shell: for ws-online, whose environment is the
/// container's.
#[cfg(feature = "online")]
pub fn fallback_path() -> String {
    let home = std::env::var("HOME").unwrap_or_default();
    let current = std::env::var("PATH").unwrap_or_default();
    merge_paths(&[&current, &fallbacks(&home).join(":")])
}

fn fallbacks(home: &str) -> [String; 7] {
    [
        format!("{home}/.local/bin"),
        format!("{home}/go/bin"),
        format!("{home}/.cargo/bin"),
        "/opt/homebrew/bin".to_string(),
        "/usr/local/bin".to_string(),
        "/usr/bin".to_string(),
        "/bin".to_string(),
    ]
}

/// Asks an interactive login shell for its PATH, since tools such as nvm set
/// it in rc files. Output around the markers, such as a banner, is ignored.
fn shell_path(shell: &str, timeout: Duration) -> Option<String> {
    let script = format!("printf '%s%s%s' {MARKER} \"$PATH\" {MARKER}");
    let mut child = Command::new(shell)
        .args(["-i", "-l", "-c", &script])
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .spawn()
        .ok()?;
    // Drain stdout while waiting: a shell that prints more than the pipe
    // buffer would otherwise block on write until the timeout.
    let mut stdout = child.stdout.take()?;
    let (sender, receiver) = mpsc::channel();
    std::thread::spawn(move || {
        let mut bytes = Vec::new();
        let _ = stdout.read_to_end(&mut bytes);
        let _ = sender.send(bytes);
    });
    let deadline = Instant::now() + timeout;
    loop {
        if child.try_wait().ok()?.is_some() {
            break;
        }
        if Instant::now() >= deadline {
            let _ = child.kill();
            let _ = child.wait();
            return None;
        }
        std::thread::sleep(Duration::from_millis(20));
    }
    let remaining = deadline.saturating_duration_since(Instant::now());
    let bytes = receiver.recv_timeout(remaining).ok()?;
    let out = String::from_utf8_lossy(&bytes);
    extract_marked(&out)
}

fn extract_marked(out: &str) -> Option<String> {
    let start = out.find(MARKER)? + MARKER.len();
    let len = out[start..].find(MARKER)?;
    Some(out[start..start + len].to_string())
}

fn merge_paths(lists: &[&str]) -> String {
    let mut seen: Vec<&str> = Vec::new();
    for dir in lists.iter().flat_map(|l| l.split(':')) {
        if !dir.is_empty() && !seen.contains(&dir) {
            seen.push(dir);
        }
    }
    seen.join(":")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn merge_paths_keeps_first_occurrence_order() {
        let merged = merge_paths(&["/a:/b", "/b:/c:", ":/a:/d"]);
        assert_eq!(merged, "/a:/b:/c:/d");
    }

    #[test]
    fn extract_marked_ignores_shell_banner() {
        let out = format!("Welcome!\n{MARKER}/x:/y{MARKER}");
        assert_eq!(extract_marked(&out).as_deref(), Some("/x:/y"));
    }

    #[test]
    fn extract_marked_without_markers_is_none() {
        assert_eq!(extract_marked("no markers here"), None);
    }

    #[cfg(unix)]
    fn fake_shell(dir: &tempfile::TempDir, body: &str) -> String {
        use std::os::unix::fs::PermissionsExt;
        let path = dir.path().join("fake-shell");
        std::fs::write(&path, format!("#!/bin/sh\n{body}\n")).unwrap();
        std::fs::set_permissions(&path, std::fs::Permissions::from_mode(0o755)).unwrap();
        path.to_string_lossy().into_owned()
    }

    #[test]
    #[cfg(unix)]
    fn shell_path_survives_output_larger_than_the_pipe_buffer() {
        let dir = tempfile::tempdir().unwrap();
        let shell = fake_shell(
            &dir,
            &format!(
                "head -c 204800 /dev/zero | tr '\\0' x\nprintf '%s%s%s' {MARKER} /a:/b {MARKER}"
            ),
        );
        let path = shell_path(&shell, Duration::from_secs(3));
        assert_eq!(path.as_deref(), Some("/a:/b"));
    }

    #[test]
    #[cfg(unix)]
    fn shell_path_kills_and_reaps_a_hung_shell() {
        let dir = tempfile::tempdir().unwrap();
        let pid_file = dir.path().join("pid");
        let shell = fake_shell(
            &dir,
            &format!("echo $$ > '{}'\nexec sleep 30", pid_file.display()),
        );
        let start = Instant::now();
        assert_eq!(shell_path(&shell, Duration::from_millis(500)), None);
        assert!(start.elapsed() < Duration::from_secs(5));
        let pid: i32 = std::fs::read_to_string(&pid_file)
            .unwrap()
            .trim()
            .parse()
            .unwrap();
        // A killed but unreaped child is a zombie: signal 0 still succeeds.
        let alive = unsafe { libc::kill(pid, 0) } == 0;
        assert!(!alive, "hung shell {pid} was killed but not reaped");
    }

    #[test]
    fn fallbacks_start_with_the_user_bin_directory() {
        assert_eq!(fallbacks("/home/ws")[0], "/home/ws/.local/bin");
    }

    #[test]
    #[cfg(feature = "online")]
    fn fallback_path_lists_each_directory_once() {
        let path = fallback_path();
        let dirs: Vec<&str> = path.split(':').collect();
        let unique: std::collections::HashSet<&str> = dirs.iter().copied().collect();
        assert_eq!(dirs.len(), unique.len());
        assert!(dirs.contains(&"/usr/local/bin"));
    }
}
