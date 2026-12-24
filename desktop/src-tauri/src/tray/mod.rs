//! The menu-bar tray and native notifications for top-level agents that
//! need input or are done (ADR 0050).

pub mod attention;
#[cfg(feature = "desktop")]
pub mod menu;
pub mod view;
pub mod watcher;

#[cfg(feature = "desktop")]
use crate::commands::AppState;
#[cfg(feature = "desktop")]
use attention::Event;
#[cfg(feature = "desktop")]
use tauri::{AppHandle, Emitter, Manager};
#[cfg(feature = "desktop")]
use tauri_plugin_notification::NotificationExt;
#[cfg(feature = "desktop")]
use watcher::Observed;

/// Sends the notifications the settings allow for one listing. Native and
/// thin: verified by cargo build and clippy, and by hand.
#[cfg(feature = "desktop")]
pub fn publish(app: &AppHandle, observed: &Observed) {
    let state = app.state::<AppState>();
    let view = view::tray_view(&observed.candidates);
    if state.watcher.view_changed(&view) {
        menu::refresh(app, &view);
    }
    publish_events(app, &observed.events);
}

/// Sends the notifications for the new items of one answer of the feed.
#[cfg(feature = "desktop")]
pub fn publish_feed(app: &AppHandle, feed: &crate::feed::Feed, events: &[Event]) {
    if app.state::<AppState>().watcher.observe_feed(feed) {
        emit_feed(app);
    }
    publish_events(app, events);
}

/// Tells the window that the feed's watcher failed, once per outage, and sends
/// the notifications for `events`.
#[cfg(feature = "desktop")]
pub fn publish_feed_offline(app: &AppHandle, events: &[Event], unread: bool) {
    if app.state::<AppState>().watcher.observe_offline(unread) {
        emit_feed(app);
    }
    publish_events(app, events);
}

#[cfg(feature = "desktop")]
fn emit_feed(app: &AppHandle) {
    if let Err(err) = app.emit("feed", ()) {
        eprintln!("tray: emitting the feed failed: {err}");
    }
}

/// Sends the notifications the settings allow for `events`.
#[cfg(feature = "desktop")]
pub fn publish_events(app: &AppHandle, events: &[Event]) {
    let state = app.state::<AppState>();
    let settings = state.store.get().settings.notifications;
    for notice in view::notices(&watcher::wanted(events, &settings)) {
        if let Err(err) = app
            .notification()
            .builder()
            .title(&notice.title)
            .body(&notice.body)
            .show()
        {
            eprintln!("tray: notification failed: {err}");
        }
    }
}
