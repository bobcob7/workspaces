//! Messages shared by the online server's modules (ADR 0053).

use crate::runner::AppError;
use serde::{Deserialize, Serialize};
use serde_json::Value;

/// A frame the server sends on `/api/ws`.
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(tag = "type", rename_all = "camelCase")]
pub enum ServerMsg {
    /// The first frame: the id to send as `X-WS-Connection`.
    Hello { connection: String },
    /// A message on a channel the browser passed as `{"__channel": id}`.
    Channel { id: u64, payload: Value },
    /// A server event, such as `notify`.
    Event { event: String, payload: Value },
    /// The answer to an invoke frame.
    Result {
        id: u64,
        ok: bool,
        #[serde(skip_serializing_if = "Option::is_none")]
        value: Option<Value>,
        #[serde(skip_serializing_if = "Option::is_none")]
        error: Option<AppError>,
    },
}

/// Whether a frame may be dropped for a client that reads too slowly.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum FrameClass {
    /// Terminal output on this channel: droppable, with a marker owed.
    Output(u64),
    /// Anything else (exit, events, results, hello): never dropped silently.
    Control,
}

/// The `event` tag of a channel payload, read without copying its data.
#[derive(Deserialize)]
struct EventTag {
    event: EventKind,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
enum EventKind {
    Data,
    #[serde(other)]
    Other,
}

impl ServerMsg {
    /// Terminal output is the only droppable frame.
    pub fn class(&self) -> FrameClass {
        match self {
            Self::Channel { id, payload }
                if matches!(
                    EventTag::deserialize(payload),
                    Ok(EventTag {
                        event: EventKind::Data
                    })
                ) =>
            {
                FrameClass::Output(*id)
            }
            _ => FrameClass::Control,
        }
    }
}

/// A frame the browser sends on `/api/ws`.
#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(tag = "type", rename_all = "camelCase")]
pub enum ClientMsg {
    /// Runs a command, as `POST /api/invoke/<command>` does.
    Invoke {
        id: u64,
        command: String,
        #[serde(default)]
        args: Value,
    },
    /// Keeps the socket alive; no answer.
    Ping,
}

/// One notification, sent by Web Push and as the `notify` event.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct PushPayload {
    pub title: String,
    pub body: String,
    /// `needsInput:<key>`, `done:<key>`, or `agents` for a summary.
    pub tag: String,
    /// The agent's entry key, or `None` for a summary.
    pub key: Option<String>,
    /// The feed item the notification is about, or `None`.
    #[serde(default)]
    pub item: Option<String>,
    /// Where a click opens: `/?item=<id>`, `/?agent=<key>` or `/`.
    pub url: String,
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::pty::TermEvent;

    fn channel(event: TermEvent) -> ServerMsg {
        ServerMsg::Channel {
            id: 4,
            payload: serde_json::to_value(event).unwrap(),
        }
    }

    #[test]
    fn only_terminal_data_is_droppable_output() {
        let data = channel(TermEvent::Data { data: "x".into() });
        assert_eq!(data.class(), FrameClass::Output(4));
        let exit = channel(TermEvent::Exit { code: Some(0) });
        assert_eq!(exit.class(), FrameClass::Control);
        let hello = ServerMsg::Hello {
            connection: "c".into(),
        };
        assert_eq!(hello.class(), FrameClass::Control);
    }
}
