//! Helpers shared by unit tests.

/// Runs the script once, until the kernel stops answering "text file busy".
/// A `fork` on another test thread can hold the script's write descriptor
/// open until its child execs, so the first `exec` of a freshly written script
/// may fail with ETXTBSY. Once it succeeds no later fork can inherit the write
/// end. The script must be harmless to run with a `probe` argument.
pub fn wait_until_executable(path: &std::path::Path) {
    for _ in 0..500 {
        match std::process::Command::new(path).arg("probe").output() {
            Err(e) if e.raw_os_error() == Some(libc::ETXTBSY) => {
                std::thread::sleep(std::time::Duration::from_millis(10));
            }
            _ => return,
        }
    }
}

/// A `ws` that answers each call from `outputs` in turn (the last one for
/// every call after), and logs the arguments of every call to `calls`.
pub fn scripted_ws(outputs: &[&str]) -> (tempfile::TempDir, crate::runner::Runner) {
    use std::os::unix::fs::PermissionsExt;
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
    wait_until_executable(&path);
    let runner = crate::runner::Runner::new(format!("{}:/bin:/usr/bin", dir.path().display()));
    (dir, runner)
}

/// The arguments of each `ws` call a `scripted_ws` has answered.
pub fn ws_calls(dir: &tempfile::TempDir) -> Vec<String> {
    std::fs::read_to_string(dir.path().join("calls"))
        .unwrap_or_default()
        .lines()
        .map(str::to_string)
        .collect()
}
