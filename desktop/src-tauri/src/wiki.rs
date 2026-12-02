//! The wiki: the `ws wiki` commands the desktop's Wiki section runs (design.md
//! Desktop). Each command checks its input, runs `ws wiki … --json` and
//! returns what `ws` printed, unchanged. The transcript scan is in
//! `wiki_citations`.

use crate::artifacts::valid_workspace;
use crate::commands::AppState;
use crate::ipc::State;
use crate::runner::{AppError, Runner};
use serde::Deserialize;
use serde_json::{json, Value};

type CmdResult<T> = Result<T, AppError>;

/// Most references one `wiki_cite` takes.
const MAX_CITE_REFS: usize = 100;
/// Longest search query, in bytes.
const MAX_QUERY_BYTES: usize = 1024;
/// Longest reference or page path, in bytes.
const MAX_OPERAND_BYTES: usize = 512;
/// Largest page body `wiki_put` takes, in bytes.
const MAX_BODY_BYTES: usize = 1024 * 1024;
/// How many pages `wiki_list` asks for: the most one call lists.
const LIST_LIMIT: &str = "1000";

/// A page as the editor sends it. `wiki_put` pipes it to `ws wiki put -` as
/// JSON, with `version: 1` added.
#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct PutInput {
    pub scope: String,
    pub id: Option<String>,
    pub path: String,
    pub title: String,
    pub tags: Vec<String>,
    pub frontmatter: Option<Value>,
    pub body: String,
    pub base_etag: Option<String>,
    pub create_only: bool,
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_scopes(
    state: State<'_, AppState>,
    workspace: Option<String>,
) -> CmdResult<Value> {
    scopes(&state.runner, workspace.as_deref()).await
}

async fn scopes(runner: &Runner, workspace: Option<&str>) -> CmdResult<Value> {
    let mut args = strings(&["wiki", "scopes", "--json"]);
    args.extend(workspace_flag(workspace)?);
    run(runner, &args, None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_list(
    state: State<'_, AppState>,
    scope: String,
    prefix: Option<String>,
    tag: Option<String>,
    workspace: Option<String>,
) -> CmdResult<Value> {
    list(
        &state.runner,
        &scope,
        prefix.as_deref(),
        tag.as_deref(),
        workspace.as_deref(),
    )
    .await
}

async fn list(
    runner: &Runner,
    scope: &str,
    prefix: Option<&str>,
    tag: Option<&str>,
    workspace: Option<&str>,
) -> CmdResult<Value> {
    check_scope(scope)?;
    let mut args = strings(&["wiki", "list", "--json"]);
    args.push(format!("--scope={scope}"));
    args.extend(flag("--prefix", prefix));
    args.extend(flag("--tag", tag));
    args.extend(workspace_flag(workspace)?);
    args.extend(strings(&["--limit", LIST_LIMIT]));
    run(runner, &args, None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_show(
    state: State<'_, AppState>,
    reference: String,
    workspace: Option<String>,
) -> CmdResult<Value> {
    show(&state.runner, &reference, workspace.as_deref()).await
}

async fn show(runner: &Runner, reference: &str, workspace: Option<&str>) -> CmdResult<Value> {
    check_operand(reference)?;
    let mut args = strings(&["wiki", "show", "--json"]);
    args.extend(workspace_flag(workspace)?);
    run(runner, &operands(args, &[reference]), None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_put(
    state: State<'_, AppState>,
    page: PutInput,
    workspace: Option<String>,
) -> CmdResult<Value> {
    put(&state.runner, &page, workspace.as_deref()).await
}

async fn put(runner: &Runner, page: &PutInput, workspace: Option<&str>) -> CmdResult<Value> {
    check_scope(&page.scope)?;
    check_body(&page.body)?;
    let mut args = strings(&["wiki", "put", "-", "--json"]);
    args.extend(workspace_flag(workspace)?);
    let input = json!({
        "version": 1,
        "scope": page.scope,
        "id": page.id,
        "path": page.path,
        "title": page.title,
        "tags": page.tags,
        "frontmatter": page.frontmatter,
        "body": page.body,
        "base_etag": page.base_etag,
        "create_only": page.create_only,
    });
    run(runner, &args, Some(input.to_string().as_bytes())).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_move(
    state: State<'_, AppState>,
    reference: String,
    new_path: String,
    base_etag: Option<String>,
    rewrite: bool,
    workspace: Option<String>,
) -> CmdResult<Value> {
    move_page(
        &state.runner,
        &reference,
        &new_path,
        base_etag.as_deref(),
        rewrite,
        workspace.as_deref(),
    )
    .await
}

async fn move_page(
    runner: &Runner,
    reference: &str,
    new_path: &str,
    base_etag: Option<&str>,
    rewrite: bool,
    workspace: Option<&str>,
) -> CmdResult<Value> {
    check_operand(reference)?;
    check_operand(new_path)?;
    let mut args = strings(&["wiki", "mv", "--json"]);
    args.extend(flag("--base-etag", base_etag));
    if !rewrite {
        args.push("--no-rewrite".to_string());
    }
    args.extend(workspace_flag(workspace)?);
    run(runner, &operands(args, &[reference, new_path]), None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_remove(
    state: State<'_, AppState>,
    reference: String,
    base_etag: Option<String>,
    workspace: Option<String>,
) -> CmdResult<Value> {
    remove(
        &state.runner,
        &reference,
        base_etag.as_deref(),
        workspace.as_deref(),
    )
    .await
}

async fn remove(
    runner: &Runner,
    reference: &str,
    base_etag: Option<&str>,
    workspace: Option<&str>,
) -> CmdResult<Value> {
    check_operand(reference)?;
    let mut args = strings(&["wiki", "rm", "--json"]);
    args.extend(flag("--base-etag", base_etag));
    args.extend(workspace_flag(workspace)?);
    run(runner, &operands(args, &[reference]), None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_search(
    state: State<'_, AppState>,
    query: String,
    scopes: Option<Vec<String>>,
    limit: Option<u32>,
    sort: Option<String>,
    workspace: Option<String>,
) -> CmdResult<Value> {
    search(
        &state.runner,
        &query,
        &scopes.unwrap_or_default(),
        limit,
        sort.as_deref(),
        workspace.as_deref(),
    )
    .await
}

async fn search(
    runner: &Runner,
    query: &str,
    scopes: &[String],
    limit: Option<u32>,
    sort: Option<&str>,
    workspace: Option<&str>,
) -> CmdResult<Value> {
    check_query(query)?;
    let mut args = strings(&["wiki", "search", "--json"]);
    args.extend(scope_flags(scopes)?);
    args.extend(limit.map(|n| format!("--limit={n}")));
    args.extend(flag("--sort", sort));
    args.extend(workspace_flag(workspace)?);
    run(runner, &operands(args, &[query]), None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_links(
    state: State<'_, AppState>,
    reference: String,
    workspace: Option<String>,
) -> CmdResult<Value> {
    links(&state.runner, &reference, workspace.as_deref()).await
}

async fn links(runner: &Runner, reference: &str, workspace: Option<&str>) -> CmdResult<Value> {
    check_operand(reference)?;
    let mut args = strings(&["wiki", "links", "--json"]);
    args.extend(workspace_flag(workspace)?);
    run(runner, &operands(args, &[reference]), None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_graph(
    state: State<'_, AppState>,
    scopes: Option<Vec<String>>,
    root: Option<String>,
    depth: Option<u32>,
    limit: Option<u32>,
    workspace: Option<String>,
) -> CmdResult<Value> {
    graph(
        &state.runner,
        &scopes.unwrap_or_default(),
        root.as_deref(),
        depth,
        limit,
        workspace.as_deref(),
    )
    .await
}

async fn graph(
    runner: &Runner,
    scopes: &[String],
    root: Option<&str>,
    depth: Option<u32>,
    limit: Option<u32>,
    workspace: Option<&str>,
) -> CmdResult<Value> {
    let mut args = strings(&["wiki", "graph", "--json"]);
    args.extend(scope_flags(scopes)?);
    if let Some(root) = root {
        check_operand(root)?;
        args.push(format!("--root={root}"));
    }
    args.extend(depth.map(|n| format!("--depth={n}")));
    args.extend(limit.map(|n| format!("--limit={n}")));
    args.extend(workspace_flag(workspace)?);
    run(runner, &args, None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_check(
    state: State<'_, AppState>,
    scopes: Option<Vec<String>>,
    workspace: Option<String>,
) -> CmdResult<Value> {
    check(
        &state.runner,
        &scopes.unwrap_or_default(),
        workspace.as_deref(),
    )
    .await
}

async fn check(runner: &Runner, scopes: &[String], workspace: Option<&str>) -> CmdResult<Value> {
    let mut args = strings(&["wiki", "check", "--json"]);
    args.extend(scope_flags(scopes)?);
    args.extend(workspace_flag(workspace)?);
    run(runner, &args, None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_projects(state: State<'_, AppState>) -> CmdResult<Value> {
    projects(&state.runner).await
}

async fn projects(runner: &Runner) -> CmdResult<Value> {
    run(
        runner,
        &strings(&["wiki", "project", "list", "--json"]),
        None,
    )
    .await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_project_set(
    state: State<'_, AppState>,
    workspace: String,
    project: Option<String>,
    mode: String,
) -> CmdResult<Value> {
    project_set(&state.runner, &workspace, project.as_deref(), &mode).await
}

async fn project_set(
    runner: &Runner,
    workspace: &str,
    project: Option<&str>,
    mode: &str,
) -> CmdResult<Value> {
    let args = project_set_args(workspace, project, mode)?;
    run(runner, &args, None).await
}

/// The `ws wiki project` call for `mode`: `set` names the project, `clear`
/// and `unset` take only the workspace.
fn project_set_args(workspace: &str, project: Option<&str>, mode: &str) -> CmdResult<Vec<String>> {
    check_workspace(workspace)?;
    let verb = match mode {
        "set" => "set",
        "clear" => "clear",
        "unset" => "unset",
        _ => return Err(bad_args(format!("{mode:?} is not a project mode"))),
    };
    let mut parts = vec![workspace];
    if verb == "set" {
        let name = project
            .filter(|name| valid_project_name(name))
            .ok_or_else(|| bad_args("a project name is required to set a project"))?;
        parts.push(name);
    }
    let args = strings(&["wiki", "project", verb, "--json"]);
    Ok(operands(args, &parts))
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_conversations(state: State<'_, AppState>, workspace: String) -> CmdResult<Value> {
    conversations(&state.runner, &workspace).await
}

async fn conversations(runner: &Runner, workspace: &str) -> CmdResult<Value> {
    check_workspace(workspace)?;
    let args = [
        "wiki".to_string(),
        "conversations".to_string(),
        "--json".to_string(),
        format!("--workspace={workspace}"),
    ];
    run(runner, &args, None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_cite(
    state: State<'_, AppState>,
    workspace: String,
    refs: Vec<String>,
) -> CmdResult<Value> {
    cite(&state.runner, &workspace, &refs).await
}

async fn cite(runner: &Runner, workspace: &str, refs: &[String]) -> CmdResult<Value> {
    check_workspace(workspace)?;
    if refs.is_empty() || refs.len() > MAX_CITE_REFS {
        return Err(bad_args(format!("cite 1 to {MAX_CITE_REFS} references")));
    }
    let mut args = strings(&["wiki", "cite", "--json"]);
    args.push(format!("--workspace={workspace}"));
    let parts: Vec<&str> = refs.iter().map(String::as_str).collect();
    for part in &parts {
        check_operand(part)?;
    }
    run(runner, &operands(args, &parts), None).await
}

#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn wiki_sync(state: State<'_, AppState>) -> CmdResult<Value> {
    sync(&state.runner).await
}

async fn sync(runner: &Runner) -> CmdResult<Value> {
    run(runner, &strings(&["wiki", "sync", "--json"]), None).await
}

async fn run(runner: &Runner, args: &[String], input: Option<&[u8]>) -> CmdResult<Value> {
    runner.ws_json_with_input(args, input).await
}

fn strings(parts: &[&str]) -> Vec<String> {
    parts.iter().map(|part| part.to_string()).collect()
}

/// `name=value` when the value is set, nothing otherwise.
fn flag(name: &str, value: Option<&str>) -> Vec<String> {
    value.map_or_else(Vec::new, |value| vec![format!("{name}={value}")])
}

/// `args` followed by `--` and the positional `parts`, so a value that
/// starts with `-` is never read as a flag.
fn operands(mut args: Vec<String>, parts: &[&str]) -> Vec<String> {
    args.push("--".to_string());
    args.extend(parts.iter().map(|part| part.to_string()));
    args
}

fn workspace_flag(workspace: Option<&str>) -> CmdResult<Vec<String>> {
    let Some(id) = workspace else {
        return Ok(Vec::new());
    };
    check_workspace(id)?;
    Ok(vec![format!("--workspace={id}")])
}

fn scope_flags(scopes: &[String]) -> CmdResult<Vec<String>> {
    scopes
        .iter()
        .map(|scope| {
            check_scope(scope)?;
            Ok(format!("--scope={scope}"))
        })
        .collect()
}

fn bad_args(message: impl Into<String>) -> AppError {
    AppError::new("bad_args", message)
}

fn check_workspace(id: &str) -> CmdResult<()> {
    if valid_workspace(id) {
        return Ok(());
    }
    Err(bad_args(format!("{id:?} is not a workspace id")))
}

fn check_scope(scope: &str) -> CmdResult<()> {
    if valid_scope(scope) {
        return Ok(());
    }
    Err(bad_args(format!("{scope:?} is not a wiki scope")))
}

fn check_operand(text: &str) -> CmdResult<()> {
    if valid_operand(text) {
        return Ok(());
    }
    Err(bad_args(format!(
        "{text:?} is not a wiki reference or path"
    )))
}

fn check_query(query: &str) -> CmdResult<()> {
    if query.len() <= MAX_QUERY_BYTES {
        return Ok(());
    }
    Err(bad_args(format!(
        "a query is at most {MAX_QUERY_BYTES} bytes"
    )))
}

fn check_body(body: &str) -> CmdResult<()> {
    if body.len() <= MAX_BODY_BYTES {
        return Ok(());
    }
    Err(bad_args(format!(
        "a page body is at most {MAX_BODY_BYTES} bytes"
    )))
}

/// A scope `ws wiki` accepts: `local`, `global`, `project:<name>`, or
/// `repo:` and 3 to 300 characters with no whitespace.
pub(crate) fn valid_scope(scope: &str) -> bool {
    if scope == "local" || scope == "global" {
        return true;
    }
    if let Some(name) = scope.strip_prefix("project:") {
        return valid_project_name(name);
    }
    scope.strip_prefix("repo:").is_some_and(valid_repo_part)
}

fn valid_repo_part(rest: &str) -> bool {
    (3..=300).contains(&rest.chars().count()) && !rest.chars().any(char::is_whitespace)
}

/// A project name: lower-case letters, digits and `-`, not starting with `-`,
/// at most 63 characters.
fn valid_project_name(name: &str) -> bool {
    let Some((first, rest)) = name.as_bytes().split_first() else {
        return false;
    };
    name.len() <= 63
        && (first.is_ascii_lowercase() || first.is_ascii_digit())
        && rest
            .iter()
            .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || *b == b'-')
}

/// A reference or path passed as a positional: not empty, not starting with
/// `-`, no control characters, at most 512 bytes.
fn valid_operand(text: &str) -> bool {
    !text.is_empty()
        && text.len() <= MAX_OPERAND_BYTES
        && !text.starts_with('-')
        && !text.chars().any(char::is_control)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::fs::PermissionsExt;

    /// A directory holding a fake `ws` script, for PATH. The script writes
    /// its arguments, one per line, to `args` and its stdin to `stdin`.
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
        let runner = Runner::new(format!("{}:/bin:/usr/bin", dir.path().display()));
        (dir, runner)
    }

    fn args_of(dir: &tempfile::TempDir) -> Vec<String> {
        let text = std::fs::read_to_string(dir.path().join("args")).unwrap();
        text.lines().map(str::to_string).collect()
    }

    fn assert_refused(dir: &tempfile::TempDir, result: CmdResult<Value>) {
        let err = result.unwrap_err();
        assert_eq!(err.code, "bad_args", "{}", err.message);
        assert!(!dir.path().join("args").exists(), "ws must not run");
    }

    #[tokio::test]
    async fn scopes_passes_the_workspace_flag() {
        let (dir, runner) = fake_ws(r#"echo '{"scopes":[],"project":null,"warnings":[]}'"#);
        scopes(&runner, Some("w-1")).await.unwrap();
        assert_eq!(
            args_of(&dir),
            strings(&["wiki", "scopes", "--json", "--workspace=w-1"])
        );
    }

    #[tokio::test]
    async fn list_passes_scope_prefix_tag_and_limit() {
        let (dir, runner) = fake_ws(r#"echo '{"pages":[],"warnings":[]}'"#);
        list(&runner, "project:infra", Some("runbooks"), None, None)
            .await
            .unwrap();
        assert_eq!(
            args_of(&dir),
            strings(&[
                "wiki",
                "list",
                "--json",
                "--scope=project:infra",
                "--prefix=runbooks",
                "--limit",
                "1000"
            ])
        );
    }

    #[tokio::test]
    async fn search_puts_the_query_after_the_double_dash() {
        let (dir, runner) = fake_ws(r#"echo '{"results":[],"warnings":[]}'"#);
        let scopes = ["local".to_string()];
        search(&runner, "-deploy", &scopes, Some(5), Some("updated"), None)
            .await
            .unwrap();
        assert_eq!(
            args_of(&dir),
            strings(&[
                "wiki",
                "search",
                "--json",
                "--scope=local",
                "--limit=5",
                "--sort=updated",
                "--",
                "-deploy"
            ])
        );
    }

    #[tokio::test]
    async fn put_pipes_the_page_as_json_with_version_one() {
        let (dir, runner) = fake_ws(r#"echo '{"page":{},"created":true,"warnings":[]}'"#);
        let page = PutInput {
            scope: "local".to_string(),
            path: "notes/a".to_string(),
            title: "A".to_string(),
            body: "# A".to_string(),
            create_only: true,
            ..PutInput::default()
        };
        put(&runner, &page, Some("w-1")).await.unwrap();
        assert_eq!(
            args_of(&dir),
            strings(&["wiki", "put", "-", "--json", "--workspace=w-1"])
        );
        let stdin = std::fs::read_to_string(dir.path().join("stdin")).unwrap();
        assert!(stdin.contains(r#""version":1"#), "{stdin}");
        let sent: Value = serde_json::from_str(&stdin).unwrap();
        assert_eq!(sent["base_etag"], Value::Null);
        assert_eq!(sent["create_only"], Value::Bool(true));
    }

    #[tokio::test]
    async fn move_passes_no_rewrite_only_when_rewrite_is_off() {
        let (dir, runner) = fake_ws(r#"echo '{"page":{},"warnings":[]}'"#);
        move_page(&runner, "local/a", "b", None, false, None)
            .await
            .unwrap();
        assert_eq!(
            args_of(&dir),
            strings(&["wiki", "mv", "--json", "--no-rewrite", "--", "local/a", "b"])
        );
        move_page(&runner, "local/a", "b", None, true, None)
            .await
            .unwrap();
        assert_eq!(
            args_of(&dir),
            strings(&["wiki", "mv", "--json", "--", "local/a", "b"])
        );
    }

    #[tokio::test]
    async fn project_set_names_the_project_only_for_set() {
        let (dir, runner) = fake_ws(r#"echo '{"workspace":"w-1","project":null,"warnings":[]}'"#);
        project_set(&runner, "w-1", Some("infra"), "set")
            .await
            .unwrap();
        assert_eq!(
            args_of(&dir),
            strings(&["wiki", "project", "set", "--json", "--", "w-1", "infra"])
        );
        project_set(&runner, "w-1", None, "clear").await.unwrap();
        assert_eq!(
            args_of(&dir),
            strings(&["wiki", "project", "clear", "--json", "--", "w-1"])
        );
        project_set(&runner, "w-1", None, "unset").await.unwrap();
        assert_eq!(
            args_of(&dir),
            strings(&["wiki", "project", "unset", "--json", "--", "w-1"])
        );
    }

    #[test]
    fn project_set_refuses_an_unknown_mode_or_a_missing_name() {
        assert_eq!(
            project_set_args("w-1", Some("infra"), "rename")
                .unwrap_err()
                .code,
            "bad_args"
        );
        assert_eq!(
            project_set_args("w-1", None, "set").unwrap_err().code,
            "bad_args"
        );
        assert_eq!(
            project_set_args("w-1", Some("Bad Name"), "set")
                .unwrap_err()
                .code,
            "bad_args"
        );
    }

    #[tokio::test]
    async fn commands_refuse_bad_input_without_running_ws() {
        let (dir, runner) = fake_ws("exit 1");
        let long_query = "q".repeat(MAX_QUERY_BYTES + 1);
        let many_refs = vec!["local/a".to_string(); MAX_CITE_REFS + 1];
        let big_page = PutInput {
            scope: "local".to_string(),
            path: "a".to_string(),
            body: "b".repeat(MAX_BODY_BYTES + 1),
            ..PutInput::default()
        };
        assert_refused(&dir, list(&runner, "Project:x", None, None, None).await);
        assert_refused(&dir, show(&runner, "-x", None).await);
        assert_refused(
            &dir,
            search(&runner, &long_query, &[], None, None, None).await,
        );
        assert_refused(&dir, cite(&runner, "w-1", &many_refs).await);
        assert_refused(&dir, put(&runner, &big_page, None).await);
    }

    #[tokio::test]
    async fn scope_and_root_refusals_run_no_ws() {
        let (dir, runner) = fake_ws("exit 1");
        let bad_scopes = ["other".to_string()];
        let bad_page = PutInput {
            scope: "other".to_string(),
            path: "a".to_string(),
            ..PutInput::default()
        };
        assert_refused(
            &dir,
            search(&runner, "deploy", &bad_scopes, None, None, None).await,
        );
        assert_refused(
            &dir,
            graph(&runner, &bad_scopes, None, None, None, None).await,
        );
        assert_refused(&dir, check(&runner, &bad_scopes, None).await);
        assert_refused(&dir, put(&runner, &bad_page, None).await);
        assert_refused(
            &dir,
            graph(&runner, &[], Some("-x"), None, None, None).await,
        );
        assert_refused(&dir, links(&runner, "-x", None).await);
    }

    #[test]
    fn valid_scope_accepts_the_design_forms_only() {
        for good in [
            "local",
            "global",
            "project:infra",
            "project:a-b1",
            "repo:abc",
            "repo:github.com/acme/app",
        ] {
            assert!(valid_scope(good), "{good} should be valid");
        }
        for bad in [
            "",
            "other",
            "local/x",
            "project:",
            "project:-a",
            "project:Infra",
            "repo:ab",
            "repo:a b c",
            "repo:a\u{0b}bc",
            "repo:a\u{3000}bc",
        ] {
            assert!(!valid_scope(bad), "{bad:?} should be invalid");
        }
    }

    #[test]
    fn valid_repo_scope_is_3_to_300_characters() {
        assert!(valid_scope(&format!("repo:{}", "a".repeat(300))));
        assert!(!valid_scope(&format!("repo:{}", "a".repeat(301))));
    }

    #[test]
    fn valid_project_name_is_at_most_63_characters() {
        assert!(valid_project_name(&"a".repeat(63)));
        assert!(!valid_project_name(&"a".repeat(64)));
    }

    #[test]
    fn valid_operand_rejects_flags_empty_and_control_characters() {
        assert!(valid_operand("local/notes"));
        assert!(valid_operand(&"r".repeat(MAX_OPERAND_BYTES)));
        for bad in ["", "-x", "--help", "a\nb", "a\u{7f}b"] {
            assert!(!valid_operand(bad), "{bad:?} should be invalid");
        }
        assert!(!valid_operand(&"r".repeat(MAX_OPERAND_BYTES + 1)));
    }

    #[test]
    fn query_and_body_limits_are_inclusive() {
        assert!(check_query(&"q".repeat(MAX_QUERY_BYTES)).is_ok());
        assert!(check_query(&"q".repeat(MAX_QUERY_BYTES + 1)).is_err());
        assert!(check_body(&"b".repeat(MAX_BODY_BYTES)).is_ok());
        assert!(check_body(&"b".repeat(MAX_BODY_BYTES + 1)).is_err());
    }

    #[tokio::test]
    async fn cite_takes_up_to_100_references() {
        let (_dir, runner) = fake_ws(r#"echo '{"recorded":0,"skipped":[],"warnings":[]}'"#);
        let hundred = vec!["local/a".to_string(); MAX_CITE_REFS];
        assert!(cite(&runner, "w-1", &hundred).await.is_ok());
        let none: Vec<String> = Vec::new();
        assert_eq!(
            cite(&runner, "w-1", &none).await.unwrap_err().code,
            "bad_args"
        );
    }
}
