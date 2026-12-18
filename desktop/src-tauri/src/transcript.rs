//! A background session's conversation, read from the transcript Claude Code
//! writes as it works (`projects/<dir>/<session>.jsonl`). The format is
//! undocumented, so lines and fields that don't parse are skipped: the
//! conversation is a view, and the terminal stays the source of truth.

use crate::jobs::JobState;
use serde::Serialize;
use serde_json::Value;
use std::io::{Read, Seek, SeekFrom};
use std::path::{Path, PathBuf};

/// Longest text kept for a tool's input or result; the rest is cut.
const MAX_TOOL_TEXT: usize = 4000;
/// Most items returned at once; older ones are counted in `dropped`.
const MAX_ITEMS: usize = 2000;

#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum Item {
    #[serde(rename_all = "camelCase")]
    User {
        id: String,
        at: Option<String>,
        text: String,
    },
    #[serde(rename_all = "camelCase")]
    Assistant {
        id: String,
        at: Option<String>,
        text: String,
    },
    #[serde(rename_all = "camelCase")]
    Thinking {
        id: String,
        at: Option<String>,
        text: String,
    },
    #[serde(rename_all = "camelCase")]
    ToolUse {
        id: String,
        at: Option<String>,
        tool_use_id: String,
        name: String,
        summary: String,
        input: String,
    },
    #[serde(rename_all = "camelCase")]
    ToolResult {
        id: String,
        at: Option<String>,
        tool_use_id: String,
        text: String,
        is_error: bool,
    },
    #[serde(rename_all = "camelCase")]
    Notice {
        id: String,
        at: Option<String>,
        text: String,
    },
    /// A turn ended (`system`/`turn_duration`): the session is idle. Shows
    /// nothing; the Ask dialog reads it to know when to take a question.
    #[serde(rename_all = "camelCase")]
    TurnEnd {
        id: String,
        at: Option<String>,
    },
    /// A mailbox message (design §3.2): `direction` is `in` or `out`, `from`
    /// is who is on the other end (a relation or party kind), `kind` is the
    /// message kind and `message_id` its id.
    #[serde(rename_all = "camelCase")]
    Message {
        id: String,
        at: Option<String>,
        direction: String,
        from: String,
        /// The message kind; `kind` is the row's own tag.
        #[serde(rename = "messageKind")]
        kind: String,
        message_id: String,
        text: String,
    },
    /// A runner's exit for any reason but `done`, in the warning colour.
    #[serde(rename_all = "camelCase")]
    Warning {
        id: String,
        at: Option<String>,
        text: String,
    },
}

#[derive(Debug, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Chunk {
    pub items: Vec<Item>,
    /// The offset to read from next time.
    pub next: u64,
    /// The file is shorter than the offset asked for, so it was read from
    /// the start and `items` replaces what was read before.
    pub reset: bool,
    /// How many items before `items` were left out.
    pub dropped: usize,
    pub found: bool,
    /// The `permissionMode` of the last `permission-mode` line read.
    pub permission_mode: Option<String>,
}

/// The transcript of a background session: the path its job state records,
/// else where Claude Code puts a session's transcript for its directory.
pub fn transcript_path(config_dir: &Path, job: &JobState) -> Option<PathBuf> {
    if let Some(path) = job.link_scan_path.as_deref().map(PathBuf::from) {
        if path.starts_with(config_dir.join("projects")) && path.is_file() {
            return Some(path);
        }
    }
    let session = job.session_id.as_deref()?;
    let cwd = job.cwd.as_deref()?;
    if session.contains('/') || session.contains("..") {
        return None;
    }
    Some(
        config_dir
            .join("projects")
            .join(project_dir_name(cwd))
            .join(format!("{session}.jsonl")),
    )
}

fn project_dir_name(cwd: &str) -> String {
    cwd.chars()
        .map(|c| if c.is_ascii_alphanumeric() { c } else { '-' })
        .collect()
}

/// Reads the whole lines written to path since offset.
pub fn read_from(path: &Path, offset: u64) -> std::io::Result<Chunk> {
    read_lines(path, offset, |_, entry| items_of(entry))
}

/// Reads the whole lines written to path since offset, and maps each one to
/// items. `map` gets the line's byte offset, which keeps item ids unique.
fn read_lines(
    path: &Path,
    offset: u64,
    map: impl Fn(u64, &Value) -> Vec<Item>,
) -> std::io::Result<Chunk> {
    let mut file = match std::fs::File::open(path) {
        Ok(f) => f,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
            return Ok(Chunk {
                items: Vec::new(),
                next: 0,
                reset: offset > 0,
                dropped: 0,
                found: false,
                permission_mode: None,
            })
        }
        Err(e) => return Err(e),
    };
    let len = file.metadata()?.len();
    let reset = len < offset;
    let start = if reset { 0 } else { offset };
    file.seek(SeekFrom::Start(start))?;
    let mut bytes = Vec::new();
    file.read_to_end(&mut bytes)?;
    let complete = bytes.iter().rposition(|&b| b == b'\n').map_or(0, |i| i + 1);
    let mut items: Vec<Item> = Vec::new();
    let mut permission_mode = None;
    let mut line_at = start;
    for line in bytes[..complete].split_inclusive(|&b| b == b'\n') {
        if let Ok(entry) = serde_json::from_slice::<Value>(line) {
            if entry.get("type").and_then(Value::as_str) == Some("permission-mode") {
                if let Some(mode) = entry.get("permissionMode").and_then(Value::as_str) {
                    permission_mode = Some(mode.to_string());
                }
            }
            items.extend(map(line_at, &entry));
        }
        line_at += line.len() as u64;
    }
    let dropped = items.len().saturating_sub(MAX_ITEMS);
    items.drain(..dropped);
    Ok(Chunk {
        items,
        next: start + complete as u64,
        reset,
        dropped,
        found: true,
        permission_mode,
    })
}

/// The items one transcript line shows. A subagent's messages
/// (`isSidechain`) and ones Claude Code adds for the model (`isMeta`) show
/// nothing.
pub(crate) fn items_of(entry: &Value) -> Vec<Item> {
    let flag = |k: &str| entry.get(k).and_then(Value::as_bool).unwrap_or(false);
    if flag("isSidechain") || flag("isMeta") {
        return Vec::new();
    }
    let uuid = entry
        .get("uuid")
        .and_then(Value::as_str)
        .unwrap_or_default();
    let at = entry
        .get("timestamp")
        .and_then(Value::as_str)
        .map(str::to_string);
    let content = entry.get("message").and_then(|m| m.get("content"));
    match entry.get("type").and_then(Value::as_str) {
        Some("user") if flag("isCompactSummary") => vec![Item::Notice {
            id: uuid.to_string(),
            at,
            text: "Conversation compacted".to_string(),
        }],
        Some("user") => user_items(uuid, at, content),
        Some("assistant") => assistant_items(uuid, at, content),
        Some("system") => system_item(uuid, at, entry).into_iter().collect(),
        Some("attachment") => queued_command_item(uuid, at, entry).into_iter().collect(),
        _ => Vec::new(),
    }
}

/// A message typed while the agent was busy: Claude Code records it as a
/// `queued_command` attachment, not a `user` entry.
fn queued_command_item(uuid: &str, at: Option<String>, entry: &Value) -> Option<Item> {
    let attachment = entry.get("attachment")?;
    if attachment.get("type").and_then(Value::as_str) != Some("queued_command") {
        return None;
    }
    let text = attachment.get("prompt").and_then(Value::as_str)?;
    let at = attachment
        .get("timestamp")
        .and_then(Value::as_str)
        .map(str::to_string)
        .or(at);
    Some(Item::User {
        id: uuid.to_string(),
        at,
        text: text.to_string(),
    })
}

fn user_items(uuid: &str, at: Option<String>, content: Option<&Value>) -> Vec<Item> {
    match content {
        Some(Value::String(s)) => user_text(uuid, at, s).into_iter().collect(),
        Some(Value::Array(blocks)) => blocks
            .iter()
            .enumerate()
            .filter_map(|(i, block)| {
                let id = format!("{uuid}:{i}");
                match block.get("type").and_then(Value::as_str)? {
                    "text" => user_text(&id, at.clone(), block.get("text")?.as_str()?),
                    "image" => Some(Item::User {
                        id,
                        at: at.clone(),
                        text: "[image]".to_string(),
                    }),
                    "tool_result" => Some(Item::ToolResult {
                        id,
                        at: at.clone(),
                        tool_use_id: str_field(block, "tool_use_id"),
                        text: truncate(&result_text(block.get("content"))),
                        is_error: block
                            .get("is_error")
                            .and_then(Value::as_bool)
                            .unwrap_or(false),
                    }),
                    _ => None,
                }
            })
            .collect(),
        _ => Vec::new(),
    }
}

/// A user message, or what Claude Code records in one: a slash command, its
/// output, a `!` command, or a background task finishing.
fn user_text(id: &str, at: Option<String>, raw: &str) -> Option<Item> {
    let id = id.to_string();
    let text = strip_tag(raw, "system-reminder");
    let text = text.trim();
    if text.is_empty() {
        return None;
    }
    let notice = |text: String| {
        Some(Item::Notice {
            id: id.clone(),
            at: at.clone(),
            text,
        })
    };
    if let Some(name) = tag(text, "command-name") {
        let args = tag(text, "command-args").unwrap_or_default();
        return notice(format!("{name} {args}").trim_end().to_string());
    }
    if let Some(out) = tag(text, "local-command-stdout") {
        let out = strip_ansi(out);
        return if out.trim().is_empty() {
            None
        } else {
            notice(out.trim().to_string())
        };
    }
    if text.starts_with("<task-notification>") {
        return notice(
            tag(text, "summary")
                .unwrap_or("A background task finished")
                .to_string(),
        );
    }
    if let Some(cmd) = tag(text, "bash-input") {
        return Some(Item::User {
            id,
            at,
            text: format!("! {cmd}"),
        });
    }
    if let Some(out) = tag(text, "bash-stdout") {
        let err = tag(text, "bash-stderr").unwrap_or_default();
        return notice(truncate(format!("{out}{err}").trim()));
    }
    Some(Item::User {
        id,
        at,
        text: text.to_string(),
    })
}

fn assistant_items(uuid: &str, at: Option<String>, content: Option<&Value>) -> Vec<Item> {
    let Some(Value::Array(blocks)) = content else {
        return Vec::new();
    };
    blocks
        .iter()
        .enumerate()
        .filter_map(|(i, block)| {
            let id = format!("{uuid}:{i}");
            let at = at.clone();
            match block.get("type").and_then(Value::as_str)? {
                "text" => {
                    let text = block.get("text")?.as_str()?.trim();
                    (!text.is_empty()).then(|| Item::Assistant {
                        id,
                        at,
                        text: text.to_string(),
                    })
                }
                "thinking" => {
                    let text = block.get("thinking")?.as_str()?.trim();
                    (!text.is_empty()).then(|| Item::Thinking {
                        id,
                        at,
                        text: text.to_string(),
                    })
                }
                "tool_use" => {
                    let name = str_field(block, "name");
                    let input = block.get("input").cloned().unwrap_or(Value::Null);
                    Some(Item::ToolUse {
                        id,
                        at,
                        tool_use_id: str_field(block, "id"),
                        summary: tool_summary(&name, &input),
                        input: truncate(&tool_input(&name, &input)),
                        name,
                    })
                }
                _ => None,
            }
        })
        .collect()
}

fn system_item(uuid: &str, at: Option<String>, entry: &Value) -> Option<Item> {
    if entry.get("subtype").and_then(Value::as_str) == Some("turn_duration") {
        return Some(Item::TurnEnd {
            id: uuid.to_string(),
            at,
        });
    }
    let content = entry
        .get("content")
        .and_then(Value::as_str)
        .unwrap_or_default();
    let text = match entry.get("subtype").and_then(Value::as_str)? {
        "compact_boundary" => "Conversation compacted".to_string(),
        "away_summary" | "informational" => content.trim().to_string(),
        "local_command" => return user_text(uuid, at, content),
        _ => return None,
    };
    (!text.is_empty()).then(|| Item::Notice {
        id: uuid.to_string(),
        at,
        text,
    })
}

fn str_field(value: &Value, key: &str) -> String {
    value
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string()
}

fn result_text(content: Option<&Value>) -> String {
    match content {
        Some(Value::String(s)) => s.clone(),
        Some(Value::Array(parts)) => parts
            .iter()
            .filter_map(|p| match p.get("type").and_then(Value::as_str)? {
                "text" => p.get("text")?.as_str().map(str::to_string),
                "image" => Some("[image]".to_string()),
                "document" => Some("[document]".to_string()),
                _ => None,
            })
            .collect::<Vec<_>>()
            .join("\n"),
        _ => String::new(),
    }
}

/// One line saying what a tool call is about: the command, file, or
/// pattern, as Claude Code's own terminal shows it.
fn tool_summary(name: &str, input: &Value) -> String {
    let field = |k: &str| input.get(k).and_then(Value::as_str);
    let known = match name {
        "Bash" => field("description").or_else(|| field("command")),
        "Read" | "Write" | "Edit" | "NotebookEdit" => {
            field("file_path").or_else(|| field("notebook_path"))
        }
        "Grep" | "Glob" => field("pattern"),
        "WebFetch" => field("url"),
        "WebSearch" => field("query"),
        "Agent" | "Task" => field("description"),
        _ => None,
    };
    let any = || {
        input
            .as_object()?
            .values()
            .find_map(|v| v.as_str().filter(|s| !s.trim().is_empty()))
    };
    let line = known.or_else(any).unwrap_or_default();
    let line = line.lines().next().unwrap_or_default().trim();
    cut(line, 200)
}

fn tool_input(name: &str, input: &Value) -> String {
    if name == "Bash" {
        if let Some(cmd) = input.get("command").and_then(Value::as_str) {
            return cmd.to_string();
        }
    }
    serde_json::to_string_pretty(input).unwrap_or_default()
}

fn truncate(text: &str) -> String {
    cut(text, MAX_TOOL_TEXT)
}

/// text cut to at most max characters, with an ellipsis if it was longer.
fn cut(text: &str, max: usize) -> String {
    match text.char_indices().nth(max) {
        Some((i, _)) => format!("{}…", &text[..i]),
        None => text.to_string(),
    }
}

/// The text inside the first `<name>…</name>` in text.
fn tag<'a>(text: &'a str, name: &str) -> Option<&'a str> {
    let open = format!("<{name}>");
    let close = format!("</{name}>");
    let start = text.find(&open)? + open.len();
    let end = text[start..].find(&close)? + start;
    Some(&text[start..end])
}

fn strip_tag(text: &str, name: &str) -> String {
    let open = format!("<{name}>");
    let close = format!("</{name}>");
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while let Some(start) = rest.find(&open) {
        out.push_str(&rest[..start]);
        match rest[start..].find(&close) {
            Some(end) => rest = &rest[start + end + close.len()..],
            None => {
                rest = "";
                break;
            }
        }
    }
    out.push_str(rest);
    out
}

fn strip_ansi(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    let mut chars = text.chars().peekable();
    while let Some(c) = chars.next() {
        if c != '\x1b' {
            out.push(c);
            continue;
        }
        if chars.next_if_eq(&'[').is_some() {
            while chars.next().is_some_and(|c| !c.is_ascii_alphabetic()) {}
        }
    }
    out
}

/// How many lines of a tool result the conversation shows.
const MAX_RESULT_LINES: usize = 20;
/// How many characters of a tool call's arguments its row shows.
const MAX_ARGUMENT_CHARS: usize = 120;

/// Reads a `ws` runner's transcript from offset on: the `runner/transcript.jsonl`
/// of workspace id under ws's state directory (reference.md).
pub fn runner_transcript(state_dir: &Path, id: &str, offset: u64) -> std::io::Result<Chunk> {
    if id.is_empty() || id.contains('/') || id.contains("..") {
        return Err(std::io::Error::new(
            std::io::ErrorKind::InvalidInput,
            "a workspace id is a directory name",
        ));
    }
    let path = state_dir.join(id).join("runner").join("transcript.jsonl");
    read_lines(&path, offset, runner_items)
}

fn runner_items(line: u64, event: &Value) -> Vec<Item> {
    let mut items = runner_event_items(event);
    for (n, item) in items.iter_mut().enumerate() {
        set_id(item, format!("{line}.{n}"));
    }
    items
}

fn set_id(item: &mut Item, new_id: String) {
    match item {
        Item::User { id, .. }
        | Item::Assistant { id, .. }
        | Item::Thinking { id, .. }
        | Item::ToolUse { id, .. }
        | Item::ToolResult { id, .. }
        | Item::Notice { id, .. }
        | Item::TurnEnd { id, .. }
        | Item::Message { id, .. }
        | Item::Warning { id, .. } => *id = new_id,
    }
}

/// The rows one runner event shows, before ids are set. `request` and any
/// kind not listed here show nothing.
pub(crate) fn runner_event_items(event: &Value) -> Vec<Item> {
    let at = event
        .get("time")
        .and_then(Value::as_str)
        .map(str::to_string);
    let kind = value_text(event, "kind");
    match kind.as_str() {
        "start" => vec![notice(&at, start_text(event))],
        "user" => vec![Item::User {
            id: String::new(),
            at: at.clone(),
            text: value_text(event, "text"),
        }],
        "result" => vec![result_item(event, &at)],
        "permission_denied" => vec![notice(
            &at,
            format!(
                "Denied {}: {}",
                value_text(event, "tool"),
                value_text(event, "message")
            ),
        )],
        "approval_request" => vec![notice(
            &at,
            format!(
                "Approval asked for {}: {}",
                value_text(event, "tool"),
                cut(&value_text(event, "input"), MAX_ARGUMENT_CHARS)
            ),
        )],
        "approval" => vec![notice(&at, approval_text(event))],
        "blocked" => vec![warning(
            &at,
            format!(
                "Blocked ({}): {}",
                value_text(event, "state"),
                value_text(event, "detail")
            ),
        )],
        "interrupted" => vec![warning(
            &at,
            format!("Turn interrupted ({})", value_text(event, "reason")),
        )],
        "response" => response_items(event, &at),
        "tool_result" => vec![tool_result_item(event, &at)],
        "invalid_call" => vec![notice(
            &at,
            format!(
                "Invalid call {}: {}",
                value_text(event, "name"),
                value_text(event, "error")
            ),
        )],
        "nudge" => vec![notice(
            &at,
            format!("Nudged the model: {}", value_text(event, "reason")),
        )],
        "compaction" => vec![notice(&at, compaction_text(event))],
        "truncated" => vec![notice(
            &at,
            format!(
                "Output truncated at {} prompt tokens",
                value_text(event, "prompt_tokens")
            ),
        )],
        "retry" => vec![notice(&at, retry_text(event))],
        "endpoint_changed" => vec![notice(&at, endpoint_changed_text(event))],
        "endpoint_rejected" => vec![notice(
            &at,
            format!(
                "Endpoint {} rejected ({}): {}",
                value_text(event, "endpoint"),
                value_text(event, "code"),
                value_text(event, "message")
            ),
        )],
        "config_warning" => vec![notice(
            &at,
            format!(
                "Config warning ({}): {}",
                value_text(event, "code"),
                value_text(event, "message")
            ),
        )],
        "mcp_start" => vec![notice(&at, mcp_start_text(event))],
        "mcp_error" => vec![notice(&at, mcp_error_text(event))],
        "tool_search" => vec![notice(
            &at,
            format!(
                "Tool search \"{}\": loaded {}; dropped {}",
                value_text(event, "query"),
                value_names(event, "loaded"),
                value_names(event, "dropped")
            ),
        )],
        "restart" => vec![notice(
            &at,
            format!(
                "Restarted ({}): {}",
                value_text(event, "restarts"),
                value_text(event, "reason")
            ),
        )],
        "exit" => vec![exit_item(event, &at)],
        "message_in" => vec![message_item(event, &at, "in", "from")],
        "message_out" => vec![message_item(event, &at, "out", "to")],
        "notice" => vec![notice(&at, value_text(event, "text"))],
        "structured_result" => vec![notice(
            &at,
            format!("Result: {}", value_text(event, "verdict")),
        )],
        // Not rows: `request` is the model call, `usage` is for the stats.
        "request" | "usage" => Vec::new(),
        other => vec![notice(&at, format!("{other}: {}", first_text(event)))],
    }
}

/// A `message_in` or `message_out` row. `party` names the payload's party,
/// `from` or `to`; its relation (`parent`, `child`, `person`) labels the row,
/// else its kind and workspace.
fn message_item(event: &Value, at: &Option<String>, direction: &str, party: &str) -> Item {
    let who = event.get(party).unwrap_or(&Value::Null);
    let label = ["relation", "kind"]
        .iter()
        .map(|key| value_text(who, key))
        .find(|text| !text.is_empty())
        .unwrap_or_default();
    let workspace = value_text(who, "workspace");
    let from = if label == "person" || workspace.is_empty() {
        label
    } else {
        format!("{label} {workspace}")
    };
    let subject = value_text(event, "subject");
    let body = value_text(event, "body");
    let text = if subject.is_empty() {
        body
    } else {
        format!("{subject}\n\n{body}")
    };
    Item::Message {
        id: String::new(),
        at: at.clone(),
        direction: direction.to_string(),
        from,
        kind: value_text(event, "msg_kind"),
        message_id: value_text(event, "id"),
        text,
    }
}

/// The first string field of an event but its time and kind, for the row of
/// a kind this app doesn't know.
fn first_text(event: &Value) -> String {
    event
        .as_object()
        .into_iter()
        .flatten()
        .filter(|(key, _)| !matches!(key.as_str(), "time" | "kind" | "step" | "v" | "seq"))
        .find_map(|(_, v)| v.as_str().filter(|s| !s.is_empty()))
        .unwrap_or_default()
        .to_string()
}

fn notice(at: &Option<String>, text: String) -> Item {
    Item::Notice {
        id: String::new(),
        at: at.clone(),
        text,
    }
}

fn warning(at: &Option<String>, text: String) -> Item {
    Item::Warning {
        id: String::new(),
        at: at.clone(),
        text,
    }
}

/// The start row: a `ws` runner names its endpoint, a `claude-headless`
/// child has none.
fn start_text(event: &Value) -> String {
    let model = value_text(event, "model");
    let endpoint = value_text(event, "endpoint");
    if endpoint.is_empty() {
        return format!("Started on {model}");
    }
    format!("Started on {model} at {endpoint}")
}

fn approval_text(event: &Value) -> String {
    let verdict = if event.get("allow").and_then(Value::as_bool) == Some(true) {
        "allowed"
    } else {
        "denied"
    };
    format!("Approval {verdict} by {}", value_text(event, "by"))
}

/// A headless turn's `result`: a plain notice when it succeeded, a warning
/// with Claude's text when it did not.
fn result_item(event: &Value, at: &Option<String>) -> Item {
    let cost = event.get("cost_usd").and_then(Value::as_f64).unwrap_or(0.0);
    let stats = format!(
        "{} turns, ${cost:.2}, {} denials",
        value_text(event, "num_turns"),
        value_text(event, "denials")
    );
    if event.get("is_error").and_then(Value::as_bool) == Some(true) {
        let text = value_text(event, "text");
        let subtype = value_text(event, "subtype");
        let detail = if text.is_empty() {
            stats
        } else {
            format!("{text}. {stats}")
        };
        return warning(at, format!("Turn failed ({subtype}): {detail}"));
    }
    notice(at, format!("Turn finished: {stats}"))
}

fn response_items(event: &Value, at: &Option<String>) -> Vec<Item> {
    let mut items = Vec::new();
    let reasoning = value_text(event, "reasoning");
    if !reasoning.is_empty() {
        items.push(Item::Thinking {
            id: String::new(),
            at: at.clone(),
            text: reasoning,
        });
    }
    let content = value_text(event, "content");
    if !content.is_empty() {
        items.push(Item::Assistant {
            id: String::new(),
            at: at.clone(),
            text: content,
        });
    }
    let calls = event
        .get("tool_calls")
        .and_then(Value::as_array)
        .into_iter()
        .flatten();
    items.extend(calls.map(|call| tool_call_item(call, at)));
    items
}

fn tool_call_item(call: &Value, at: &Option<String>) -> Item {
    let arguments = value_text(call, "arguments");
    let summary = cut(&arguments, MAX_ARGUMENT_CHARS);
    Item::ToolUse {
        id: String::new(),
        at: at.clone(),
        tool_use_id: value_text(call, "id"),
        name: value_text(call, "name"),
        summary,
        input: arguments,
    }
}

fn tool_result_item(event: &Value, at: &Option<String>) -> Item {
    let body = value_text(event, "text");
    let shown: Vec<&str> = body.lines().take(MAX_RESULT_LINES).collect();
    let text = format!(
        "{} bytes\n{}",
        value_text(event, "bytes"),
        truncate(&shown.join("\n"))
    );
    Item::ToolResult {
        id: String::new(),
        at: at.clone(),
        tool_use_id: value_text(event, "id"),
        text,
        is_error: event.get("ok").and_then(Value::as_bool) == Some(false),
    }
}

fn compaction_text(event: &Value) -> String {
    format!(
        "Compacted: {} to {} tokens, {} elided, {} turns dropped",
        value_text(event, "before_tokens"),
        value_text(event, "after_tokens"),
        value_text(event, "elided"),
        value_text(event, "dropped_turns")
    )
}

fn retry_text(event: &Value) -> String {
    if value_text(event, "endpoint").is_empty() {
        return format!(
            "Attempt {} of {} failed ({}): {}. Retrying in {} ms",
            value_text(event, "attempt"),
            value_text(event, "max"),
            value_text(event, "status"),
            value_text(event, "error"),
            value_text(event, "wait_ms")
        );
    }
    format!(
        "Attempt {} to {} failed: {}. Retrying in {} ms",
        value_text(event, "attempt"),
        value_text(event, "endpoint"),
        value_text(event, "error"),
        value_text(event, "wait_ms")
    )
}

fn endpoint_changed_text(event: &Value) -> String {
    format!(
        "Endpoint changed on {}: {} ({}) to {} ({})",
        value_text(event, "reason"),
        value_text(event, "from_endpoint"),
        value_text(event, "from_model"),
        value_text(event, "to_endpoint"),
        value_text(event, "to_model")
    )
}

fn mcp_start_text(event: &Value) -> String {
    let server = value_text(event, "server");
    let transport = value_text(event, "transport");
    if event.get("ok").and_then(Value::as_bool) == Some(true) {
        return format!(
            "MCP server {server} ({transport}) connected with {} tools",
            value_text(event, "tools")
        );
    }
    format!(
        "MCP server {server} ({transport}) failed: {}",
        value_text(event, "error")
    )
}

fn mcp_error_text(event: &Value) -> String {
    let server = value_text(event, "server");
    let tool = value_text(event, "tool");
    let error = value_text(event, "error");
    if tool.is_empty() {
        return format!("MCP server {server} failed: {error}");
    }
    format!("MCP tool {server}/{tool} failed: {error}")
}

/// The exit row: `done` in the normal colour, any other reason in the warning
/// colour with its message.
fn exit_item(event: &Value, at: &Option<String>) -> Item {
    let reason = value_text(event, "reason");
    let message = value_text(event, "message");
    if reason == "done" {
        return notice(at, "Done".to_string());
    }
    if reason == "idle_exit" {
        return notice(at, "Exited after idling".to_string());
    }
    let text = if message.is_empty() {
        format!("Stopped: {reason}")
    } else {
        format!("Stopped: {reason}. {message}")
    };
    Item::Warning {
        id: String::new(),
        at: at.clone(),
        text,
    }
}

/// A runner event's field as text: strings as they are, numbers and
/// booleans as written, and an absent or null field as "".
fn value_text(value: &Value, key: &str) -> String {
    match value.get(key) {
        Some(Value::String(s)) => s.clone(),
        Some(Value::Null) | None => String::new(),
        Some(other) => other.to_string(),
    }
}

/// A list of names, comma-separated; "none" when it is empty.
fn value_names(value: &Value, key: &str) -> String {
    let names: Vec<&str> = value
        .get(key)
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
        .collect();
    if names.is_empty() {
        return "none".to_string();
    }
    names.join(", ")
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;

    fn items(line: &str) -> Vec<Item> {
        items_of(&serde_json::from_str(line).unwrap())
    }

    fn texts(items: &[Item]) -> Vec<String> {
        items
            .iter()
            .map(|i| match i {
                Item::User { text, .. } => format!("user: {text}"),
                Item::Assistant { text, .. } => format!("assistant: {text}"),
                Item::Thinking { text, .. } => format!("thinking: {text}"),
                Item::ToolUse { name, summary, .. } => format!("tool: {name} {summary}"),
                Item::ToolResult { text, is_error, .. } => format!("result({is_error}): {text}"),
                Item::Notice { text, .. } => format!("notice: {text}"),
                Item::TurnEnd { .. } => "turn end".to_string(),
                Item::Warning { text, .. } => format!("warning: {text}"),
                Item::Message {
                    direction,
                    from,
                    kind,
                    message_id,
                    text,
                    ..
                } => format!("message {direction} {from} {kind} {message_id}: {text}"),
            })
            .collect()
    }

    #[test]
    fn user_prompt_drops_system_reminders() {
        let got = items(
            r#"{"type":"user","uuid":"u1","message":{"role":"user","content":"<system-reminder>x</system-reminder>Fix the login"}}"#,
        );
        assert_eq!(texts(&got), ["user: Fix the login"]);
    }

    #[test]
    fn meta_and_sidechain_messages_are_hidden() {
        assert!(
            items(r#"{"type":"user","isMeta":true,"message":{"content":"caveat"}}"#).is_empty()
        );
        assert!(items(r#"{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"sub"}]}}"#).is_empty());
    }

    #[test]
    fn assistant_blocks_become_text_thinking_and_tool_use() {
        let got = items(
            r#"{"type":"assistant","uuid":"a1","message":{"content":[
            {"type":"thinking","thinking":"hmm"},
            {"type":"thinking","thinking":"","signature":"sig"},
            {"type":"text","text":"Looking."},
            {"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls -la","description":"List files"}}]}}"#,
        );
        assert_eq!(
            texts(&got),
            [
                "thinking: hmm",
                "assistant: Looking.",
                "tool: Bash List files"
            ]
        );
        let Item::ToolUse {
            input, tool_use_id, ..
        } = &got[2]
        else {
            panic!("not a tool use");
        };
        assert_eq!((input.as_str(), tool_use_id.as_str()), ("ls -la", "t1"));
    }

    #[test]
    fn tool_results_keep_their_tool_use_id_and_error() {
        let got = items(
            r#"{"type":"user","uuid":"u2","message":{"content":[
            {"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"boom"},
            {"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"a"},{"type":"image"}]}]}}"#,
        );
        assert_eq!(
            texts(&got),
            ["result(true): boom", "result(false): a\n[image]"]
        );
    }

    #[test]
    fn slash_commands_and_task_notifications_are_notices() {
        let cmd = items(
            r#"{"type":"user","uuid":"u","message":{"content":"<command-name>/compact</command-name>\n<command-args>keep tests</command-args>"}}"#,
        );
        let out = items(
            r#"{"type":"user","uuid":"u","message":{"content":"<local-command-stdout>\u001b[2mCompacted\u001b[22m</local-command-stdout>"}}"#,
        );
        let task = items(
            r#"{"type":"user","uuid":"u","message":{"content":"<task-notification><summary>Agent \"x\" finished</summary></task-notification>"}}"#,
        );
        assert_eq!(
            [texts(&cmd), texts(&out), texts(&task)].concat(),
            [
                "notice: /compact keep tests",
                "notice: Compacted",
                "notice: Agent \"x\" finished"
            ]
        );
    }

    #[test]
    fn compaction_shows_as_one_notice() {
        let summary = items(
            r#"{"type":"user","isCompactSummary":true,"message":{"content":"long summary"}}"#,
        );
        let boundary = items(r#"{"type":"system","subtype":"compact_boundary","content":"x"}"#);
        assert_eq!(
            [texts(&summary), texts(&boundary)].concat(),
            [
                "notice: Conversation compacted",
                "notice: Conversation compacted"
            ]
        );
    }

    #[test]
    fn bookkeeping_lines_show_nothing() {
        assert!(items(r#"{"type":"file-history-snapshot","snapshot":{}}"#).is_empty());
    }

    #[test]
    fn turn_duration_gives_a_turn_end_item_with_its_time() {
        let got = items(
            r#"{"type":"system","subtype":"turn_duration","durationMs":5,"uuid":"u9","timestamp":"2026-12-18T10:00:05Z"}"#,
        );
        assert_eq!(
            got,
            vec![Item::TurnEnd {
                id: "u9".to_string(),
                at: Some("2026-12-18T10:00:05Z".to_string())
            }]
        );
        let json = serde_json::to_value(&got[0]).unwrap();
        assert_eq!(json["kind"], "turnEnd");
    }

    #[test]
    fn tool_summary_falls_back_to_first_string_field() {
        let input = serde_json::json!({"n": 1, "query": "line one\nline two"});
        assert_eq!(tool_summary("mcp__x__search", &input), "line one");
    }

    #[test]
    fn cut_respects_character_boundaries() {
        assert_eq!(cut("héllo", 2), "hé…");
        assert_eq!(cut("hi", 2), "hi");
    }

    #[test]
    fn read_from_returns_whole_lines_and_resumes() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("s.jsonl");
        let mut file = std::fs::File::create(&path).unwrap();
        let first = r#"{"type":"user","uuid":"1","message":{"content":"one"}}"#;
        write!(file, "{first}\n{{\"type\":\"user\",\"uuid\":\"2\"").unwrap();
        let chunk = read_from(&path, 0).unwrap();
        assert_eq!(texts(&chunk.items), ["user: one"]);
        assert_eq!(chunk.next, first.len() as u64 + 1);
        writeln!(file, r#","message":{{"content":"two"}}}}"#).unwrap();
        let next = read_from(&path, chunk.next).unwrap();
        assert_eq!(
            (texts(&next.items), next.reset),
            (vec!["user: two".to_string()], false)
        );
    }

    #[test]
    fn read_from_starts_over_when_the_file_shrinks() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("s.jsonl");
        std::fs::write(
            &path,
            "{\"type\":\"user\",\"uuid\":\"1\",\"message\":{\"content\":\"one\"}}\n",
        )
        .unwrap();
        let chunk = read_from(&path, 10_000).unwrap();
        assert_eq!((chunk.reset, chunk.items.len()), (true, 1));
    }

    #[test]
    fn read_from_missing_file_is_not_found() {
        let dir = tempfile::tempdir().unwrap();
        let chunk = read_from(&dir.path().join("none.jsonl"), 0).unwrap();
        assert!(!chunk.found);
    }

    #[test]
    fn transcript_path_derives_from_cwd_and_session() {
        let job = JobState {
            session_id: Some("abc-123".into()),
            cwd: Some("/Users/me/Application Support/w".into()),
            ..JobState::default()
        };
        assert_eq!(
            transcript_path(Path::new("/c"), &job),
            Some(PathBuf::from(
                "/c/projects/-Users-me-Application-Support-w/abc-123.jsonl"
            ))
        );
    }

    #[test]
    fn transcript_path_ignores_recorded_path_outside_projects() {
        let job = JobState {
            link_scan_path: Some("/etc/passwd".into()),
            ..JobState::default()
        };
        assert_eq!(transcript_path(Path::new("/c"), &job), None);
    }

    const RUNNER_LINES: &str = r#"{"time":"2026-11-13T17:45:58Z","step":0,"kind":"start","model":"qwen/qwen3.5-9b","endpoint":"gpu"}
{"time":"2026-11-13T17:46:01Z","step":1,"kind":"request","messages":2,"tools":7}
{"time":"2026-11-13T17:46:09Z","step":1,"kind":"response","content":"I'll read it.","reasoning":"plan first","tool_calls":[{"id":"call_1","name":"read_file","arguments":"{\"path\":\"tasks.md\"}"}],"stop_reason":"tool_calls","usage":null}
{"time":"2026-11-13T17:46:10Z","step":1,"kind":"tool_result","id":"call_1","name":"read_file","ok":true,"bytes":17,"truncated":false,"text":"line one\nline two"}
{"time":"2026-11-13T17:46:11Z","step":2,"kind":"tool_result","id":"call_2","name":"grep","ok":false,"bytes":4,"truncated":false,"text":"boom"}
{"time":"2026-11-13T17:46:12Z","step":2,"kind":"invalid_call","id":"call_3","name":"nope","error":"unknown tool"}
{"time":"2026-11-13T17:46:13Z","step":2,"kind":"nudge","reason":"no_tool_call"}
{"time":"2026-11-13T17:46:14Z","step":3,"kind":"compaction","before_tokens":9000,"after_tokens":4000,"elided":3,"dropped_turns":2}
{"time":"2026-11-13T17:46:15Z","step":3,"kind":"truncated","estimated_tokens":70000,"prompt_tokens":65000}
{"time":"2026-11-13T17:46:16Z","step":3,"kind":"retry","attempt":1,"error":"timeout","wait_ms":500,"endpoint":"gpu"}
{"time":"2026-11-13T17:46:17Z","step":3,"kind":"endpoint_changed","reason":"retry","attempt":2,"from_endpoint":"gpu","to_endpoint":"lan","from_model":"qwen/qwen3.5-9b","to_model":"qwen/qwen3.5-9b","changed":["endpoint","url"]}
{"time":"2026-11-13T17:46:18Z","step":3,"kind":"endpoint_rejected","reason":"retry","attempt":3,"endpoint":"lan","model":"qwen/qwen3.5-9b","code":"model_not_served","message":"not served","kept_endpoint":"gpu"}
{"time":"2026-11-13T17:46:19Z","step":3,"kind":"config_warning","code":"model_gone","message":"runner.model names no model","kept_endpoint":"gpu"}
{"time":"2026-11-13T17:46:20Z","step":4,"kind":"mcp_start","server":"metrics","transport":"http","ok":true,"tools":6,"allowed":3,"error":null}
{"time":"2026-11-13T17:46:21Z","step":4,"kind":"mcp_error","server":"metrics","tool":"query","error":"boom"}
{"time":"2026-11-13T17:46:22Z","step":4,"kind":"tool_search","query":"graph","loaded":["graph_query"],"dropped":[]}
{"time":"2026-11-13T17:46:23Z","step":4,"kind":"restart","restarts":1,"reason":"crash","trace_id":"abc"}
{"time":"2026-11-13T17:46:24Z","step":5,"kind":"exit","reason":"looping","message":"same call four times","verdict":null}
"#;

    /// A state directory holding workspace t1's transcript; returns it with
    /// the state directory to read from.
    fn runner_file(lines: &str) -> (tempfile::TempDir, PathBuf) {
        let dir = tempfile::tempdir().unwrap();
        let runner = dir.path().join("t1").join("runner");
        std::fs::create_dir_all(&runner).unwrap();
        std::fs::write(runner.join("transcript.jsonl"), lines).unwrap();
        let state = dir.path().to_path_buf();
        (dir, state)
    }

    #[test]
    fn runner_transcript_maps_the_mail_event_kinds() {
        let (_dir, state) = runner_file(
            r#"{"time":"2026-12-08T10:00:00Z","step":1,"kind":"message_in","id":"m-1","msg_kind":"question","from":{"kind":"agent","workspace":"fix-1","relation":"child"},"reply_to":null,"thread":"m-1","subject":"Which?","body":"v1 or v2?","truncated":false}
{"time":"2026-12-08T10:00:01Z","step":1,"kind":"message_in","id":"m-2","msg_kind":"instruction","from":{"kind":"person","workspace":"","relation":"person"},"subject":"","body":"go on"}
{"time":"2026-12-08T10:00:02Z","step":1,"kind":"message_out","id":"m-3","msg_kind":"answer","to":{"kind":"agent","workspace":"plan-1","relation":"parent"},"body":"use v2"}
{"time":"2026-12-08T10:00:03Z","step":1,"kind":"notice","about":"children","ids":[],"text":"A child asked."}
{"time":"2026-12-08T10:00:04Z","step":1,"kind":"structured_result","verdict":"PASS","data":{"n":1}}
{"time":"2026-12-08T10:00:05Z","step":1,"kind":"usage","model":"m","input_tokens":3}
{"time":"2026-12-08T10:00:06Z","step":1,"kind":"future_kind","what":"something new"}
"#,
        );
        let chunk = runner_transcript(&state, "t1", 0).unwrap();
        assert_eq!(
            texts(&chunk.items),
            vec![
                "message in child fix-1 question m-1: Which?\n\nv1 or v2?",
                "message in person instruction m-2: go on",
                "message out parent plan-1 answer m-3: use v2",
                "notice: A child asked.",
                "notice: Result: PASS",
                "notice: future_kind: something new",
            ]
        );
        let ids: Vec<_> = chunk
            .items
            .iter()
            .map(|i| {
                serde_json::to_value(i).unwrap()["id"]
                    .as_str()
                    .unwrap()
                    .to_string()
            })
            .collect();
        // A row's id is its line's offset, then its index in the line.
        assert_eq!(ids[0], "0.0");
        assert!(ids.iter().all(|id| id.ends_with(".0")));
        let unique: std::collections::HashSet<_> = ids.iter().collect();
        assert_eq!(unique.len(), ids.len());
        let json = serde_json::to_value(&chunk.items[0]).unwrap();
        assert_eq!(json["kind"], "message");
        assert_eq!(json["messageKind"], "question");
        assert_eq!(json["messageId"], "m-1");
        assert_eq!(json["direction"], "in");
    }

    #[test]
    fn runner_transcript_maps_every_event_kind() {
        let (_dir, state) = runner_file(RUNNER_LINES);
        let chunk = runner_transcript(&state, "t1", 0).unwrap();
        assert_eq!(
            texts(&chunk.items),
            vec![
                "notice: Started on qwen/qwen3.5-9b at gpu",
                "thinking: plan first",
                "assistant: I'll read it.",
                "tool: read_file {\"path\":\"tasks.md\"}",
                "result(false): 17 bytes\nline one\nline two",
                "result(true): 4 bytes\nboom",
                "notice: Invalid call nope: unknown tool",
                "notice: Nudged the model: no_tool_call",
                "notice: Compacted: 9000 to 4000 tokens, 3 elided, 2 turns dropped",
                "notice: Output truncated at 65000 prompt tokens",
                "notice: Attempt 1 to gpu failed: timeout. Retrying in 500 ms",
                "notice: Endpoint changed on retry: gpu (qwen/qwen3.5-9b) to lan (qwen/qwen3.5-9b)",
                "notice: Endpoint lan rejected (model_not_served): not served",
                "notice: Config warning (model_gone): runner.model names no model",
                "notice: MCP server metrics (http) connected with 6 tools",
                "notice: MCP tool metrics/query failed: boom",
                "notice: Tool search \"graph\": loaded graph_query; dropped none",
                "notice: Restarted (1): crash",
                "warning: Stopped: looping. same call four times",
            ]
        );
    }

    /// What a claude-headless child writes (design §5.4); no endpoint, a `user`
    /// turn, `result` lines and the daemon's own records.
    const HEADLESS_LINES: &str = r#"{"time":"2026-12-07T10:00:00Z","step":0,"kind":"start","provider":"claude","model":"claude-sonnet-5-5","conversation":"c1","resume":false,"tools":["Bash"],"mcp_servers":[],"permission_mode":"auto","claude_version":"2.1.337"}
{"time":"2026-12-07T10:00:01Z","step":0,"kind":"user","text":"fix the bug"}
{"time":"2026-12-07T10:00:02Z","step":0,"kind":"response","content":"On it.","tool_calls":[{"id":"t1","name":"Bash","arguments":"{\"command\":\"ls\"}"}]}
{"time":"2026-12-07T10:00:03Z","step":0,"kind":"tool_result","id":"t1","ok":true,"bytes":3,"text":"a\nb"}
{"time":"2026-12-07T10:00:04Z","step":0,"kind":"permission_denied","tool":"Bash","id":"t2","message":"not allowed"}
{"time":"2026-12-07T10:00:05Z","step":0,"kind":"approval_request","request_id":"r1","tool":"Edit","input":"{\"file\":\"a\"}","blocked_path":""}
{"time":"2026-12-07T10:00:06Z","step":0,"kind":"approval","request_id":"r1","allow":true,"by":"policy"}
{"time":"2026-12-07T10:00:07Z","step":0,"kind":"retry","attempt":1,"max":5,"status":529,"error":"overloaded","wait_ms":2000}
{"time":"2026-12-07T10:00:08Z","step":1,"kind":"result","subtype":"success","is_error":false,"num_turns":4,"stop_reason":"end_turn","terminal_reason":"","api_error_status":0,"api_error_type":"","usage":{"input_tokens":10},"cost_usd":0.0412,"denials":0,"text":"Done: fixed."}
{"time":"2026-12-07T10:00:09Z","step":2,"kind":"result","subtype":"error_max_turns","is_error":true,"num_turns":9,"stop_reason":"","terminal_reason":"max_turns","api_error_status":0,"api_error_type":"","usage":{},"cost_usd":1.5,"denials":2,"text":"ran out"}
{"time":"2026-12-07T10:00:10Z","step":2,"kind":"blocked","state":"needs_approval","detail":"Edit a.go"}
{"time":"2026-12-07T10:00:11Z","step":2,"kind":"interrupted","step":2,"since":"2026-12-07T10:00:00Z","reason":"daemon_restart"}
{"time":"2026-12-07T10:00:12Z","step":2,"kind":"restart","restarts":1,"reason":"boot"}
{"time":"2026-12-07T10:00:13Z","step":2,"kind":"exit","reason":"idle_exit","code":0,"message":""}
{"time":"2026-12-07T10:00:14Z","step":2,"kind":"exit","reason":"failed","code":1,"message":"claude crashed"}
"#;

    #[test]
    fn runner_transcript_maps_the_claude_headless_event_kinds() {
        let (_dir, state) = runner_file(HEADLESS_LINES);
        let chunk = runner_transcript(&state, "t1", 0).unwrap();
        assert_eq!(
            texts(&chunk.items),
            vec![
                "notice: Started on claude-sonnet-5-5",
                "user: fix the bug",
                "assistant: On it.",
                "tool: Bash {\"command\":\"ls\"}",
                "result(false): 3 bytes\na\nb",
                "notice: Denied Bash: not allowed",
                "notice: Approval asked for Edit: {\"file\":\"a\"}",
                "notice: Approval allowed by policy",
                "notice: Attempt 1 of 5 failed (529): overloaded. Retrying in 2000 ms",
                "notice: Turn finished: 4 turns, $0.04, 0 denials",
                "warning: Turn failed (error_max_turns): ran out. 9 turns, $1.50, 2 denials",
                "warning: Blocked (needs_approval): Edit a.go",
                "warning: Turn interrupted (daemon_restart)",
                "notice: Restarted (1): boot",
                "notice: Exited after idling",
                "warning: Stopped: failed. claude crashed",
            ]
        );
    }

    #[test]
    fn runner_transcript_keeps_the_ws_start_and_retry_text_when_there_is_an_endpoint() {
        let (_dir, state) = runner_file(RUNNER_LINES);
        let chunk = runner_transcript(&state, "t1", 0).unwrap();
        let text = texts(&chunk.items);
        assert_eq!(text[0], "notice: Started on qwen/qwen3.5-9b at gpu");
        assert!(text
            .contains(&"notice: Attempt 1 to gpu failed: timeout. Retrying in 500 ms".to_string()));
    }

    #[test]
    fn runner_transcript_marks_only_failed_results_as_errors() {
        let (_dir, state) = runner_file(RUNNER_LINES);
        let chunk = runner_transcript(&state, "t1", 0).unwrap();
        let errors: Vec<bool> = chunk
            .items
            .iter()
            .filter_map(|i| match i {
                Item::ToolResult { is_error, .. } => Some(*is_error),
                _ => None,
            })
            .collect();
        assert_eq!(errors, vec![false, true]);
    }

    #[test]
    fn runner_transcript_cuts_long_tool_arguments_to_a_summary() {
        let long = "x".repeat(150);
        let line = format!(
            r#"{{"kind":"response","content":"","reasoning":"","tool_calls":[{{"id":"c","name":"w","arguments":"{long}"}}]}}"#
        );
        let (_dir, state) = runner_file(&format!("{line}\n"));
        let chunk = runner_transcript(&state, "t1", 0).unwrap();
        let Item::ToolUse { summary, input, .. } = &chunk.items[0] else {
            panic!("expected a tool row, got {:?}", chunk.items[0]);
        };
        assert_eq!(summary.chars().count(), MAX_ARGUMENT_CHARS + 1);
        assert_eq!(input.chars().count(), 150);
    }

    #[test]
    fn runner_transcript_done_exit_is_a_plain_notice() {
        let (_dir, state) = runner_file(
            "{\"time\":\"t\",\"kind\":\"exit\",\"reason\":\"done\",\"message\":\"\",\"verdict\":null}\n",
        );
        let chunk = runner_transcript(&state, "t1", 0).unwrap();
        assert_eq!(texts(&chunk.items), vec!["notice: Done"]);
    }

    #[test]
    fn runner_transcript_gives_each_item_an_id_from_its_line() {
        let (_dir, state) = runner_file(RUNNER_LINES);
        let chunk = runner_transcript(&state, "t1", 0).unwrap();
        let ids: std::collections::HashSet<&str> = chunk
            .items
            .iter()
            .map(|i| match i {
                Item::User { id, .. }
                | Item::Assistant { id, .. }
                | Item::Thinking { id, .. }
                | Item::ToolUse { id, .. }
                | Item::ToolResult { id, .. }
                | Item::Notice { id, .. }
                | Item::TurnEnd { id, .. }
                | Item::Message { id, .. }
                | Item::Warning { id, .. } => id.as_str(),
            })
            .collect();
        assert_eq!(ids.len(), chunk.items.len());
    }

    #[test]
    fn runner_transcript_reads_only_lines_after_offset() {
        let (_dir, state) = runner_file(RUNNER_LINES);
        let first = runner_transcript(&state, "t1", 0).unwrap();
        let rest = runner_transcript(&state, "t1", first.next).unwrap();
        assert!(rest.items.is_empty(), "nothing is new after the end");
        assert_eq!(rest.next, first.next);
    }

    #[test]
    fn runner_transcript_reports_a_missing_run_as_not_found() {
        let dir = tempfile::tempdir().unwrap();
        let chunk = runner_transcript(dir.path(), "t9", 0).unwrap();
        assert!(!chunk.found);
    }

    fn read_text(text: &str) -> Chunk {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("t.jsonl");
        std::fs::write(&path, text).unwrap();
        read_from(&path, 0).unwrap()
    }

    #[test]
    fn a_chunk_reports_the_last_permission_mode_line() {
        let chunk = read_text(
            "{\"type\":\"permission-mode\",\"permissionMode\":\"default\"}\n{\"type\":\"permission-mode\",\"permissionMode\":\"auto\"}\n",
        );
        assert_eq!(chunk.permission_mode.as_deref(), Some("auto"));
        assert!(chunk.items.is_empty());
    }

    #[test]
    fn a_queued_command_attachment_is_a_user_item() {
        let chunk = read_text(
            "{\"type\":\"attachment\",\"uuid\":\"u1\",\"timestamp\":\"2026-12-15T06:00:00Z\",\"attachment\":{\"type\":\"queued_command\",\"prompt\":\"and the tests?\",\"timestamp\":\"2026-12-15T06:00:01Z\"}}\n",
        );
        assert_eq!(
            chunk.items,
            vec![Item::User {
                id: "u1".to_string(),
                at: Some("2026-12-15T06:00:01Z".to_string()),
                text: "and the tests?".to_string(),
            }]
        );
        assert_eq!(chunk.permission_mode, None);
    }

    #[test]
    fn other_lines_change_nothing() {
        let chunk = read_text(
            "{\"type\":\"attachment\",\"uuid\":\"u2\",\"attachment\":{\"type\":\"hook_success\",\"prompt\":\"x\"}}\n{\"type\":\"queue-operation\",\"operation\":\"enqueue\",\"content\":\"x\"}\n",
        );
        assert!(chunk.items.is_empty());
        assert_eq!(chunk.permission_mode, None);
    }

    #[test]
    fn runner_transcript_refuses_a_path_like_workspace_id() {
        let dir = tempfile::tempdir().unwrap();
        for id in ["", "../t1", "a/b"] {
            let err = runner_transcript(dir.path(), id, 0).unwrap_err();
            assert_eq!(err.kind(), std::io::ErrorKind::InvalidInput, "id {id:?}");
        }
    }
}
