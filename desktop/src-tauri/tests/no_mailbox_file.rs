//! The desktop never opens the mailbox: the daemon owns it (design §7.3), and
//! the app reaches it through `ws message … --json`. Transcript files are not
//! the mailbox and stay readable.

use std::fs;
use std::path::{Path, PathBuf};

/// Whether `line` names the mailbox log or a mail path under `state/`.
fn names_mailbox_file(line: &str) -> bool {
    line.contains("log.jsonl") || (line.contains("state/") && line.contains("mail"))
}

fn sources(dir: &Path, out: &mut Vec<PathBuf>) {
    let Ok(entries) = fs::read_dir(dir) else {
        return;
    };
    for entry in entries.flatten() {
        let path = entry.path();
        if path.is_dir() {
            if path.file_name().is_some_and(|n| n == "node_modules") {
                continue;
            }
            sources(&path, out);
        } else if path
            .extension()
            .is_some_and(|e| matches!(e.to_str(), Some("rs" | "ts" | "tsx")))
        {
            out.push(path);
        }
    }
}

fn offenders(root: &Path) -> Vec<String> {
    let mut files = Vec::new();
    sources(root, &mut files);
    let mut found = Vec::new();
    for file in files {
        let Ok(text) = fs::read_to_string(&file) else {
            continue;
        };
        for (n, line) in text.lines().enumerate() {
            if names_mailbox_file(line) {
                found.push(format!("{}:{}: {}", file.display(), n + 1, line.trim()));
            }
        }
    }
    found
}

#[test]
fn the_detector_flags_mailbox_paths() {
    assert!(names_mailbox_file(r#"let p = dir.join("mail/log.jsonl");"#));
    assert!(names_mailbox_file("open(state/ws/mail/inbox)"));
    assert!(!names_mailbox_file("const KEY = \"mail/send\";"));
    assert!(!names_mailbox_file("runner/transcript.jsonl"));
}

#[test]
fn no_desktop_source_names_a_mailbox_file() {
    let manifest = Path::new(env!("CARGO_MANIFEST_DIR"));
    let rust = manifest.join("src");
    let ts = manifest.join("../src");
    assert!(rust.is_dir() && ts.is_dir(), "source roots moved");
    let mut found = offenders(&rust);
    found.extend(offenders(&ts));
    assert!(
        found.is_empty(),
        "mailbox file named:\n{}",
        found.join("\n")
    );
}
