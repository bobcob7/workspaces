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

/// Takes one answer of the feed: tells the window when there is something new to
/// read, and sends the notifications for its new items.
#[cfg(feature = "desktop")]
pub fn publish_feed(app: &AppHandle, answer: &crate::feed::Answer) {
    let state = app.state::<AppState>();
    state.watcher.observe_feed(answer);
    if state.feed.observe(answer) {
        emit_feed(app);
    }
    publish_events(app, answer.events());
}

#[cfg(feature = "desktop")]
fn emit_feed(app: &AppHandle) {
    if let Err(err) = app.emit(crate::feed::EVENT, ()) {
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
