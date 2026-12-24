//! Pull requests added by URL (ADR 0098). `ws` parses the URL; what a forge
//! says about the pull request is hostile, and is cut to size here.

use super::forge::ForgeKind;
use super::forgejo;
use super::github::{self, PrState, PullRequest};
use super::http::Http;
use super::merge::{MergeInfo, MergeStatus};
use super::tokens::TokenStore;
use crate::runner::{AppError, Runner};
use serde::Deserialize;
use std::sync::Arc;

/// The longest URL passed to `ws`, in bytes.
const MAX_URL: usize = 2048;
const MAX_TITLE_CHARS: usize = 512;
/// Branch names and logins.
const MAX_NAME_CHARS: usize = 255;
const MAX_TIME_CHARS: usize = 64;
const MAX_BODY_BYTES: usize = 64 * 1024;
const MAX_REVIEW_REQUESTS: usize = 100;
/// A forge's error can carry its whole answer.
const MAX_ERROR_CHARS: usize = 512;

/// What `ws review resolve` says a URL names.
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
            "not a pull request URL: it's empty, too long, or holds a NUL byte",
        ));
    }
    let args = ["review", "resolve", "--", url].map(str::to_string);
    let resolved: Resolved = runner.ws_json(&args).await.map_err(own_error)?;
    // The host chooses the token, so the repo must be on it.
    if github::split_repo(&resolved.repo).is_none_or(|(host, _, _)| host != resolved.host) {
        return Err(AppError::new(
            "unexpected_output",
            "ws review resolve named a repo that isn't on its host",
        ));
    }
    // The review opens this URL and the number names the pull request, so
    // an answer without either is refused.
    if resolved.number == 0 || !resolved.url.starts_with("https://") {
        return Err(AppError::new(
            "unexpected_output",
            "ws review resolve printed a pull request that can't be read",
        ));
    }
    Ok(resolved)
}

/// The message `ws` gave, kept only for the codes that never hold the pasted
/// input. Any other code may echo the URL, so it gets a fixed message, and
/// no details are kept in any case.
fn own_error(err: AppError) -> AppError {
    const KEPT: [&str; 2] = ["pr_url_invalid", "host_not_configured"];
    let message = if KEPT.contains(&err.code.as_str()) {
        err.message
    } else {
        "ws review resolve failed".to_string()
    };
    AppError::new(&err.code, message)
}

/// Title 512 chars, branches 255, body 64 KiB, 100 review requests, cut at
/// char boundaries. The URL, logins and times are bounded too, and what only
/// fed the merge status is dropped.
pub fn clamp(mut pr: PullRequest) -> PullRequest {
    cut_chars(&mut pr.title, MAX_TITLE_CHARS);
    cut_chars(&mut pr.url, MAX_URL);
    cut_chars(&mut pr.author.login, MAX_NAME_CHARS);
    cut_chars(&mut pr.head_ref_name, MAX_NAME_CHARS);
    cut_chars(&mut pr.base_ref_name, MAX_NAME_CHARS);
    cut_chars(&mut pr.created_at, MAX_TIME_CHARS);
    cut_chars(&mut pr.updated_at, MAX_TIME_CHARS);
    if pr.body.len() > MAX_BODY_BYTES {
        let end = (0..=MAX_BODY_BYTES)
            .rev()
            .find(|&at| pr.body.is_char_boundary(at))
            .unwrap_or(0);
        pr.body.truncate(end);
        pr.body.shrink_to_fit();
    }
    pr.review_requests.truncate(MAX_REVIEW_REQUESTS);
    pr.review_requests.shrink_to_fit();
    for login in pr
        .review_requests
        .iter_mut()
        .filter_map(|r| r.login.as_mut())
    {
        cut_chars(login, MAX_NAME_CHARS);
    }
    pr.mergeable = String::new();
    pr.merge_state_status = String::new();
    pr.review_decision = String::new();
    pr.status_check_rollup = Vec::new();
    pr
}

fn cut_chars(text: &mut String, max: usize) {
    if let Some((end, _)) = text.char_indices().nth(max) {
        text.truncate(end);
        text.shrink_to_fit();
    }
}

/// The error with its message cut to size and its details dropped.
pub(super) fn short_error(mut err: AppError) -> AppError {
    cut_chars(&mut err.message, MAX_ERROR_CHARS);
    err.details = None;
    err
}

/// Which pull request to read, and the URL to show for it.
pub(super) struct Target<'a> {
    pub forge: ForgeKind,
    pub repo: &'a str,
    pub number: u64,
    pub url: &'a str,
}

/// Reads one pull request from its forge, cut to size. A Forgejo host's
/// token is the one saved for the repo's host.
pub(super) async fn read(
    runner: &Runner,
    http: Arc<dyn Http>,
    tokens: &TokenStore,
    target: &Target<'_>,
) -> Result<(PullRequest, PrState), AppError> {
    let found = match target.forge {
        ForgeKind::Github => github::view_pr(runner, target.repo, target.number).await,
        ForgeKind::Forgejo => {
            let token = github::split_repo(target.repo)
                .and_then(|(host, _, _)| tokens.token(host))
                .map(|(token, _)| token);
            forgejo::view_pr(http, target.repo, target.number, token.as_deref()).await
        }
    };
    let (pr, state) = found.map_err(short_error)?;
    let mut pr = clamp(pr);
    pr.url = target.url.to_string();
    // A finished pull request has nothing to merge, whatever the forge says.
    if state != PrState::Open {
        pr.merge = MergeInfo {
            status: MergeStatus::Unknown,
            reasons: vec![MergeStatus::Unknown],
            checks: pr.merge.checks,
        };
    }
    Ok((pr, state))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::reviews::github::{Author, ReviewRequest, RollupItem};
    use crate::ws_config::tests::{args, fake_ws};

    const URL: &str = "https://github.com/o/r/pull/5";

    fn answer(host: &str, repo: &str) -> String {
        format!(
            r#"echo '{{"url":"{URL}","host":"{host}","forge":"github","repo":"{repo}","number":5,"warnings":[]}}'"#
        )
    }

    #[tokio::test]
    async fn resolve_asks_ws_and_reads_its_answer() {
        let (dir, runner) = fake_ws(&answer("github.com", "github.com/o/r"));
        let resolved = resolve(&runner, "-x y").await.unwrap();
        assert_eq!(
            (resolved.repo.as_str(), resolved.number, resolved.forge),
            ("github.com/o/r", 5, ForgeKind::Github)
        );
        assert_eq!(args(&dir), "review --json resolve -- -x y");
    }

    #[tokio::test]
    async fn resolve_refuses_a_bad_url_without_running_ws() {
        let (dir, runner) = fake_ws("exit 1");
        for url in [String::new(), "a".repeat(2049), "a\0b".to_string()] {
            let err = resolve(&runner, &url).await.unwrap_err();
            assert_eq!(err.code, "pr_url_invalid", "{}", url.len());
        }
        assert!(!dir.path().join("args").exists(), "ws never ran");
        let longest = resolve(&runner, &"a".repeat(2048)).await.unwrap_err();
        assert_eq!(longest.code, "ws_failed");
        assert!(dir.path().join("args").exists());
    }

    #[tokio::test]
    async fn resolve_errors_never_repeat_the_url() {
        let (_dir, runner) = fake_ws("for last; do :; done; echo \"bad $last\" >&2; exit 1");
        let err = resolve(&runner, "https://u:hunter2@h/o/r/pull/1")
            .await
            .unwrap_err();
        assert_eq!(err.message, "ws review resolve failed");
    }

    #[tokio::test]
    async fn resolve_errors_drop_the_echo_of_a_padded_url_and_its_details() {
        let padded = format!("  {URL}  ");
        let body = format!(
            r#"echo '{{"error":{{"code":"forge_failed","message":"no such pull request: {padded}","details":{{"url":"{padded}"}}}}}}' >&2; exit 1"#
        );
        let (_dir, runner) = fake_ws(&body);
        let err = resolve(&runner, &padded).await.unwrap_err();
        assert_eq!(err.code, "forge_failed");
        assert_eq!(err.message, "ws review resolve failed");
        assert_eq!(err.details, None);
    }

    #[tokio::test]
    async fn resolve_keeps_the_message_of_a_code_that_never_holds_the_url() {
        let body = r#"echo '{"error":{"code":"pr_url_invalid","message":"URL needs https:// and a number"}}' >&2; exit 1"#;
        let (_dir, runner) = fake_ws(body);
        let err = resolve(&runner, "URL").await.unwrap_err();
        assert_eq!(err.code, "pr_url_invalid");
        assert_eq!(err.message, "URL needs https:// and a number");
    }

    #[tokio::test]
    async fn resolve_refuses_an_answer_with_number_zero_or_a_url_that_isnt_https() {
        let zero = answer("github.com", "github.com/o/r").replace("\"number\":5", "\"number\":0");
        let plain =
            answer("github.com", "github.com/o/r").replace(URL, "http://github.com/o/r/pull/5");
        for script in [zero, plain] {
            let (_dir, runner) = fake_ws(&script);
            let err = resolve(&runner, URL).await.unwrap_err();
            assert_eq!(err.code, "unexpected_output");
        }
    }

    #[tokio::test]
    async fn resolve_refuses_a_repo_on_another_host() {
        for repo in ["evil.example/o/r", "github.com/o"] {
            let (_dir, runner) = fake_ws(&answer("github.com", repo));
            let err = resolve(&runner, URL).await.unwrap_err();
            assert_eq!(err.code, "unexpected_output", "{repo}");
        }
    }

    #[test]
    fn clamp_cuts_every_field_at_a_char_boundary() {
        let long = "é".repeat(100_000);
        let pr = clamp(PullRequest {
            title: long.clone(),
            author: Author {
                login: long.clone(),
            },
            url: long.clone(),
            body: format!("a{long}"),
            head_ref_name: long.clone(),
            base_ref_name: long.clone(),
            created_at: long.clone(),
            updated_at: long.clone(),
            review_requests: vec![
                ReviewRequest {
                    login: Some(long.clone()),
                };
                101
            ],
            mergeable: long.clone(),
            merge_state_status: long.clone(),
            review_decision: long.clone(),
            status_check_rollup: vec![RollupItem::default()],
            ..PullRequest::default()
        });
        let chars = |s: &str| s.chars().count();
        assert_eq!(chars(&pr.title), 512);
        assert_eq!(chars(&pr.url), 2048);
        assert_eq!(chars(&pr.author.login), 255);
        assert_eq!(chars(&pr.head_ref_name), 255);
        assert_eq!(chars(&pr.base_ref_name), 255);
        assert_eq!(chars(&pr.created_at), 64);
        assert_eq!(chars(&pr.updated_at), 64);
        assert_eq!(pr.body.len(), 64 * 1024 - 1);
        assert_eq!(pr.review_requests.len(), 100);
        assert_eq!(chars(pr.review_requests[0].login.as_deref().unwrap()), 255);
        assert!(pr.mergeable.is_empty() && pr.merge_state_status.is_empty());
        assert!(pr.review_decision.is_empty() && pr.status_check_rollup.is_empty());
    }

    #[test]
    fn clamp_leaves_a_small_pull_request_alone() {
        let pr = crate::reviews::view::tests::pr(5);
        assert_eq!(clamp(pr.clone()), pr);
    }

    #[test]
    fn short_error_cuts_the_message_and_drops_details() {
        let mut err = AppError::new("forge_failed", "é".repeat(100_000));
        err.details = Some(serde_json::json!({"a": 1}));
        let err = short_error(err);
        assert_eq!(err.message.chars().count(), 512);
        assert_eq!((err.code.as_str(), err.details), ("forge_failed", None));
    }
}
