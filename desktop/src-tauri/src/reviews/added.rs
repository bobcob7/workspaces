//! Pull requests added by their URL (ADR 0098). `ws` reads the URL; the
//! forge's answer is untrusted and cut to size before it is kept.

use super::forge::ForgeKind;
use super::forgejo;
use super::github::{self, PrState, PullRequest};
use super::http::Http;
use crate::runner::{AppError, Runner};
use serde::Deserialize;
use std::sync::Arc;

const MAX_URL: usize = 2048;
const MAX_TITLE: usize = 512;
/// Characters of a branch name or a login.
const MAX_NAME: usize = 255;
const MAX_DATE: usize = 64;
/// Bytes of a description.
const MAX_BODY: usize = 64 * 1024;
const MAX_REVIEW_REQUESTS: usize = 100;

/// What `ws review resolve` reads in a pull request URL.
#[derive(Debug, Clone, PartialEq, Deserialize)]
pub struct Resolved {
    pub url: String,
    pub host: String,
    pub forge: ForgeKind,
    pub repo: String,
    pub number: u64,
}

/// 1..=2048 bytes and no NUL, else `pr_url_invalid`; then
/// `ws review resolve --json -- <url>`. No error repeats the URL.
pub async fn resolve(runner: &Runner, url: &str) -> Result<Resolved, AppError> {
    if url.is_empty() || url.len() > MAX_URL || url.contains('\0') {
        return Err(AppError::new(
            "pr_url_invalid",
            format!("not a pull request URL: it must be 1 to {MAX_URL} bytes, without NUL"),
        ));
    }
    let args = ["review", "resolve", "--", url].map(str::to_string);
    let found: Resolved = runner
        .ws_json(&args)
        .await
        .map_err(|err| without_url(err, url))?;
    // The token is looked up by `host` and sent to the host in `repo`.
    let same_host = github::split_repo(&found.repo).is_some_and(|(host, _, _)| host == found.host);
    if !same_host || found.number == 0 || !found.url.starts_with("https://") {
        return Err(AppError::new(
            "unexpected_output",
            "ws review resolve printed an answer that doesn't agree with itself",
        ));
    }
    Ok(found)
}

/// A `ws` too old for `resolve`, or one that fails oddly, may echo its
/// arguments, and the URL may hold a password.
fn without_url(err: AppError, url: &str) -> AppError {
    let pasted = url.trim();
    let message = if !pasted.is_empty() && err.message.contains(pasted) {
        "ws review resolve failed".to_string()
    } else {
        err.message
    };
    AppError::new(&err.code, message)
}

/// Reads one pull request from its forge.
pub(super) async fn read(
    runner: &Runner,
    http: Arc<dyn Http>,
    forge: ForgeKind,
    repo: &str,
    number: u64,
    token: Option<String>,
) -> Result<(PullRequest, PrState), AppError> {
    match forge {
        ForgeKind::Github => github::view_pr(runner, repo, number).await,
        ForgeKind::Forgejo => forgejo::view_pr(http, repo, number, token.as_deref()).await,
    }
}

/// Title 512 chars, branches 255, body 64 KiB, 100 review requests, cut at
/// char boundaries. Logins and dates are cut too.
pub fn clamp(mut pr: PullRequest) -> PullRequest {
    cut_chars(&mut pr.title, MAX_TITLE);
    cut_chars(&mut pr.head_ref_name, MAX_NAME);
    cut_chars(&mut pr.base_ref_name, MAX_NAME);
    cut_chars(&mut pr.author.login, MAX_NAME);
    cut_chars(&mut pr.created_at, MAX_DATE);
    cut_chars(&mut pr.updated_at, MAX_DATE);
    let mut end = MAX_BODY.min(pr.body.len());
    while !pr.body.is_char_boundary(end) {
        end -= 1;
    }
    pr.body.truncate(end);
    pr.review_requests.truncate(MAX_REVIEW_REQUESTS);
    for login in pr
        .review_requests
        .iter_mut()
        .filter_map(|r| r.login.as_mut())
    {
        cut_chars(login, MAX_NAME);
    }
    pr
}

fn cut_chars(text: &mut String, most: usize) {
    if let Some((end, _)) = text.char_indices().nth(most) {
        text.truncate(end);
    }
}

#[cfg(all(test, unix))]
mod tests {
    use super::*;
    use crate::reviews::github::{Author, ReviewRequest};
    use std::os::unix::fs::PermissionsExt;

    /// A `ws` that logs its arguments, then runs `body`.
    fn fake_ws(body: &str) -> (tempfile::TempDir, Runner) {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("ws");
        let log = dir.path().join("log");
        let script = format!(
            "#!/bin/sh\n[ \"$1\" = probe ] && exit 0\necho \"$@\" >> '{}'\n{body}\n",
            log.display()
        );
        std::fs::write(&path, script).unwrap();
        std::fs::set_permissions(&path, std::fs::Permissions::from_mode(0o755)).unwrap();
        crate::test_support::wait_until_executable(&path);
        let runner = Runner::new(dir.path().display().to_string());
        (dir, runner)
    }

    fn answer(host: &str, repo: &str, number: u64, url: &str) -> String {
        format!(
            r#"echo '{{"url":"{url}","host":"{host}","forge":"github","repo":"{repo}","number":{number},"warnings":[]}}'"#
        )
    }

    fn log(dir: &tempfile::TempDir) -> String {
        std::fs::read_to_string(dir.path().join("log")).unwrap_or_default()
    }

    const URL: &str = "https://github.com/o/r/pull/5";

    #[tokio::test]
    async fn resolve_asks_ws_with_the_url_after_the_dashes() {
        let (dir, runner) = fake_ws(&answer("github.com", "github.com/o/r", 5, URL));
        let found = resolve(&runner, "--help").await.unwrap();
        assert_eq!(found.repo, "github.com/o/r");
        assert_eq!((found.number, found.forge), (5, ForgeKind::Github));
        assert_eq!(log(&dir), "review --json resolve -- --help\n");
    }

    #[tokio::test]
    async fn resolve_refuses_a_bad_length_or_nul_without_running_ws() {
        let (dir, runner) = fake_ws("exit 1");
        for url in ["", "a\0b", &"a".repeat(2049)] {
            let err = resolve(&runner, url).await.unwrap_err();
            assert_eq!(err.code, "pr_url_invalid");
        }
        assert_eq!(log(&dir), "");
        resolve(&runner, &"a".repeat(2048)).await.unwrap_err();
        assert!(log(&dir).contains("resolve"));
    }

    #[tokio::test]
    async fn resolve_never_repeats_the_url_in_an_error() {
        let (_dir, runner) =
            fake_ws("for last; do :; done; echo \"bad argument $last\" >&2; exit 1");
        let pasted = "https://me:hunter2@github.com/o/r/pull/5";
        let err = resolve(&runner, pasted).await.unwrap_err();
        assert_eq!(err.code, "ws_failed");
        assert!(!err.message.contains("hunter2"), "{}", err.message);
    }

    #[tokio::test]
    async fn resolve_refuses_an_answer_that_disagrees_with_itself() {
        for body in [
            answer("github.com", "evil.example/o/r", 5, URL),
            answer("github.com", "github.com/r", 5, URL),
            answer("github.com", "github.com/o/r", 0, URL),
            answer("github.com", "github.com/o/r", 5, ""),
        ] {
            let (_dir, runner) = fake_ws(&body);
            let err = resolve(&runner, URL).await.unwrap_err();
            assert_eq!(err.code, "unexpected_output", "{body}");
        }
    }

    #[test]
    fn clamp_cuts_at_char_boundaries() {
        let long = "é".repeat(70_000);
        let pr = clamp(PullRequest {
            title: long.clone(),
            head_ref_name: long.clone(),
            base_ref_name: long.clone(),
            body: format!("a{long}"),
            author: Author {
                login: long.clone(),
            },
            created_at: long.clone(),
            updated_at: long.clone(),
            review_requests: vec![
                ReviewRequest {
                    login: Some(long.clone())
                };
                101
            ],
            ..PullRequest::default()
        });
        let chars = |s: &str| s.chars().count();
        assert_eq!(chars(&pr.title), 512);
        assert_eq!(chars(&pr.head_ref_name), 255);
        assert_eq!(chars(&pr.base_ref_name), 255);
        assert_eq!(chars(&pr.author.login), 255);
        assert_eq!((chars(&pr.created_at), chars(&pr.updated_at)), (64, 64));
        assert_eq!(pr.body.len(), 64 * 1024 - 1);
        assert_eq!(pr.review_requests.len(), 100);
        assert_eq!(chars(pr.review_requests[0].login.as_deref().unwrap()), 255);
    }

    #[test]
    fn clamp_leaves_short_text_alone() {
        let pr = PullRequest {
            title: "t".repeat(512),
            body: "b".repeat(64 * 1024),
            ..PullRequest::default()
        };
        assert_eq!(clamp(pr.clone()), pr);
    }
}
