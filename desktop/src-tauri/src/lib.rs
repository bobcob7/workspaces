//! Workspaces desktop: a window onto `ws` workspaces and their Claude Code
//! agents. It runs `ws` and `claude` for everything it does, and reads
//! Claude Code's job state for detail they don't print.

#![cfg_attr(not(feature = "desktop"), allow(dead_code))]
#[cfg(all(feature = "desktop", feature = "online"))]
compile_error!("the desktop and online features can't be enabled together");

mod about;
mod artifacts;
mod cache;
mod citations;
mod commands;
mod daemon_host;
mod env;
mod environments;
mod feed;
mod host;
mod ipc;
mod jobs;
mod loops;
mod mail;
mod model;
#[cfg(feature = "online")]
pub mod online;
mod open;
mod pr_links;
mod pty;
mod reviews;
mod roles;
mod runner;
mod runner_service;
mod secrets;
mod stats;
#[cfg(test)]
mod test_support;
mod transcript;
mod tray;
mod wiki;
#[cfg(feature = "desktop")]
mod wiki_citations;
mod ws_config;

#[cfg(feature = "desktop")]
use commands::AppState;
#[cfg(feature = "desktop")]
use reviews::checker::{Checker, Deps};
#[cfg(feature = "desktop")]
use reviews::store::{self, Store};
#[cfg(feature = "desktop")]
use std::sync::Arc;
#[cfg(feature = "desktop")]
use tauri::Manager;

#[cfg(feature = "desktop")]
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_notification::init())
        .setup(|app| {
            let path = app
                .path()
                .app_config_dir()
                .ok()
                .map(|d| d.join(store::FILE_NAME));
            let pr_links_path = path
                .as_ref()
                .and_then(|p| p.parent())
                .map(|dir| dir.join(pr_links::FILE_NAME));
            let state = AppState {
                runner: runner::Runner::new(env::resolve_path()),
                terminals: pty::Terminals::default(),
                jobs_dir: jobs::jobs_dir(),
                pr_links: Arc::new(pr_links::PrLinks::open(pr_links_path)),
                store: Arc::new(Store::open(path)),
                reviews: Arc::new(Checker::default()),
                reports: reviews::report::Cache::default(),
                watcher: Arc::new(tray::watcher::Watcher::default()),
                stats: Arc::new(stats::Cache::default()),
            };
            let deps = Deps {
                runner: state.runner.clone(),
                store: state.store.clone(),
                jobs_dir: state.jobs_dir.clone(),
                pr_links: state.pr_links.clone(),
                http: Arc::new(reviews::http::ReqwestHttp::new()),
            };
            tauri::async_runtime::spawn(state.reviews.clone().run(deps));
            tauri::async_runtime::spawn(loops::tick_forever(state.runner.clone()));
            tauri::async_runtime::spawn(citations::sweep_forever(
                state.runner.clone(),
                state.jobs_dir.clone(),
            ));
            tauri::async_runtime::spawn(wiki_citations::sweep_forever(
                state.runner.clone(),
                state.jobs_dir.clone(),
            ));
            tauri::async_runtime::spawn(daemon_host::keep_running(
                state.runner.clone(),
                daemon_host::Host::App,
            ));
            app.manage(state);
            tray::menu::create(app.handle())?;
            tauri::async_runtime::spawn(tray::watcher::watch_forever(app.handle().clone()));
            let seen = app.path().app_data_dir().ok();
            let handle = app.handle().clone();
            tauri::async_runtime::spawn(feed::watch_forever(
                app.state::<AppState>().runner.clone(),
                seen.map(|dir| dir.join(feed::FILE_NAME)),
                move |answer| {
                    match answer {
                        feed::Answer::Feed(feed, events) => {
                            tray::publish_feed(&handle, feed, events)
                        }
                        feed::Answer::Offline { events, unread } => {
                            tray::publish_feed_offline(&handle, events, unread)
                        }
                    }
                    true
                },
            ));
            Ok(())
        })
        .on_window_event(|window, event| {
            if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                if window.label() == tray::menu::MAIN_WINDOW {
                    api.prevent_close();
                    if let Err(err) = window.hide() {
                        eprintln!("tray: hiding the window failed: {err}");
                    }
                }
            }
        })
        .invoke_handler(tauri::generate_handler![
            commands::list_entries,
            commands::cache_repos,
            cache::cache_list,
            cache::cache_refs,
            cache::cache_resolve,
            cache::cache_fetch,
            cache::cache_add,
            cache::cache_remove,
            commands::create_agent,
            commands::remove_entry,
            commands::rename_workspace,
            commands::versions,
            commands::set_workspace_hidden,
            commands::reset_progress,
            commands::stop_agent,
            commands::restore_agents,
            commands::resume_agent,
            commands::open_external,
            commands::read_transcript,
            commands::runner_stop,
            commands::terminal_open,
            commands::terminal_write,
            commands::terminal_resize,
            commands::terminal_close,
            reviews::reviews_view,
            reviews::reviews_check_now,
            reviews::reviews_load_repos,
            reviews::reviews_set_watch,
            reviews::reviews_set_hosts,
            reviews::reviews_set_token,
            reviews::reviews_dismiss,
            reviews::reviews_restore,
            reviews::reviews_add_url,
            reviews::reviews_plan,
            reviews::reviews_profiles,
            reviews::reviews_profile_show,
            reviews::reviews_profile_add,
            reviews::reviews_profile_edit,
            reviews::reviews_profile_remove,
            reviews::reviews_start,
            reviews::reviews_ask,
            reviews::ask_timings_record,
            reviews::ask_send,
            reviews::ask_preflight,
            reviews::review_report,
            reviews::review_decide,
            reviews::review_open_report,
            reviews::review_comment_plan,
            reviews::review_comment_post,
            reviews::review_fix_plan,
            reviews::review_fix_start,
            reviews::review_fix_sent,
            reviews::settings_get,
            reviews::settings_set_reviews,
            reviews::settings_set_notifications,
            open::workspace_open,
            open::open_defaults,
            open::settings_set_open,
            ws_config::config_list,
            ws_config::config_set,
            ws_config::config_unset,
            ws_config::runner_settings_get,
            runner_service::daemon_status,
            runner_service::daemon_restart,
            runner_service::runner_check,
            secrets::endpoint_token_set,
            cache::cache_search,
            about::settings_environment,
            mail::mail_send,
            mail::mail_list,
            mail::mail_reply,
            mail::mail_watch,
            roles::roles_list,
            roles::roles_show,
            roles::roles_add,
            roles::roles_edit,
            roles::roles_remove,
            loops::loops_list,
            loops::loops_add,
            loops::loops_edit,
            loops::loops_set_paused,
            loops::loops_remove,
            loops::loops_run_now,
            loops::loops_history,
            loops::loops_history_run,
            loops::loops_history_clear,
            loops::loops_memory,
            loops::loops_memory_set,
            loops::loops_memory_remove,
            loops::loops_memory_clear,
            stats::stats_get,
            environments::environments_list,
            environments::environment_add,
            environments::environment_rotate,
            environments::environment_remove,
            environments::environments_ca_status,
            environments::environments_ca_rotate,
            artifacts::artifact_list,
            artifacts::artifact_show,
            artifacts::artifact_read,
            artifacts::artifact_add,
            artifacts::artifact_remove,
            artifacts::artifact_comments,
            artifacts::artifact_comment_add,
            artifacts::artifact_comment_resolve,
            artifacts::artifact_cite,
            wiki::wiki_scopes,
            wiki::wiki_list,
            wiki::wiki_show,
            wiki::wiki_put,
            wiki::wiki_move,
            wiki::wiki_remove,
            wiki::wiki_search,
            wiki::wiki_links,
            wiki::wiki_graph,
            wiki::wiki_check,
            wiki::wiki_projects,
            wiki::wiki_project_set,
            wiki::wiki_conversations,
            wiki::wiki_cite,
            wiki::wiki_sync,
            feed::feed_get,
            feed::feed_item,
            feed::feed_answer,
            feed::feed_read,
        ])
        .build(tauri::generate_context!())
        .expect("error while building the app")
        .run(|app, event| match event {
            tauri::RunEvent::Exit => app.state::<AppState>().terminals.close_all(),
            #[cfg(target_os = "macos")]
            tauri::RunEvent::Reopen { .. } => tray::menu::show_main(app),
            _ => {}
        });
}
