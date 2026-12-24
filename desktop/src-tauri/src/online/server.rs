//! The axum router, middleware, WebSocket and notifier loop (ADR 0053).

use super::auth::{self, Credentials, RateLimiter, Sessions};
use super::config::Config;
use super::dispatch::{dispatch, ChannelSink, Ctx, DispatchError};
use super::push::{self, Pusher, Subscriptions, VapidKeys};
use super::wire::{ClientMsg, FrameClass, PushPayload, ServerMsg};
use crate::commands::{self, AppState};
use crate::daemon_host;
use crate::feed;
use crate::loops;
use crate::model::Entry;
use crate::pty::{TermEvent, Terminals};
use crate::reviews::checker::{Checker, Deps};
use crate::reviews::report;
use crate::reviews::store::{self, Store};
use crate::runner::{AppError, Runner};
use crate::tray::attention::Event;
use crate::tray::watcher::{wanted, Watcher, WATCH_INTERVAL};
use axum::body::Bytes;
use axum::extract::ws::{Message, WebSocket, WebSocketUpgrade};
use axum::extract::{ConnectInfo, DefaultBodyLimit, Path, Request, State};
use axum::http::header::{self, HeaderValue};
use axum::http::{HeaderMap, Method, StatusCode};
use axum::middleware::{from_fn, from_fn_with_state, Next};
use axum::response::{IntoResponse, Json, Response};
use axum::routing::{any, get, post};
use axum::Router;
use serde::Deserialize;
use serde_json::{json, Value};
use std::collections::{HashMap, HashSet};
use std::net::SocketAddr;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;
use tokio::net::TcpListener;
use tokio::sync::mpsc::{self, error::TrySendError, Receiver, Sender};
use tokio::sync::Notify;
use tokio::time::Instant;

const VERSION: &str = env!("CARGO_PKG_VERSION");
const PING_INTERVAL: Duration = Duration::from_secs(30);
const SILENT_LIMIT: Duration = Duration::from_secs(90);
const CONNECTION_HEADER: &str = "x-ws-connection";
const CONTENT_SECURITY_POLICY: &str = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'";

/// Everything the routes share.
pub struct Online {
    config: Config,
    ctx: Ctx,
    credentials: Credentials,
    sessions: Sessions,
    limiter: RateLimiter,
    pusher: Arc<Pusher>,
    hub: Arc<Hub>,
    notifier: Arc<Notifier>,
}

/// The open WebSocket connections, by id.
#[derive(Default)]
pub struct Hub {
    conns: Mutex<HashMap<String, Arc<Conn>>>,
}

impl Hub {
    fn insert(&self, conn: Arc<Conn>) {
        self.conns().insert(conn.id.clone(), conn);
    }

    fn remove(&self, id: &str) {
        self.conns().remove(id);
    }

    fn get(&self, id: &str) -> Option<Arc<Conn>> {
        self.conns().get(id).cloned()
    }

    /// Sends `msg` to every socket. One that can't take it closes itself.
    fn broadcast(&self, msg: &ServerMsg) {
        for conn in self.conns().values() {
            conn.send(msg.clone());
        }
    }

    fn conns(&self) -> std::sync::MutexGuard<'_, HashMap<String, Arc<Conn>>> {
        self.conns.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

/// Frames a socket may have queued. Terminal output is dropped (with a
/// marker) once only the eighth of the queue kept for control frames is
/// left; a control frame that finds the queue full closes the connection.
const OUTGOING_FRAMES: usize = 256;

/// The marker a terminal gets in place of the output dropped for a slow client.
const DROPPED_MARKER: &str = "\r\n[output dropped: the connection is too slow]\r\n";

/// One WebSocket: its outgoing frames and the terminals opened through it.
pub struct Conn {
    id: String,
    tx: Sender<ServerMsg>,
    /// Queue slots only control frames (exit, events, results) may take, so
    /// a flood of output can't crowd them out.
    reserve: usize,
    /// Channels that lost output and are owed a marker.
    dropped: Mutex<HashSet<u64>>,
    terminals: Mutex<Vec<u32>>,
    /// Set when a control frame found the queue full even with the reserve.
    /// The connection is then closed so the client reconnects, rather than
    /// carry on after missing a frame.
    overflow: AtomicBool,
    closing: Notify,
}

impl Conn {
    fn new(id: String, tx: Sender<ServerMsg>) -> Self {
        Self {
            id,
            reserve: (tx.max_capacity() / 8).max(1),
            tx,
            dropped: Mutex::new(HashSet::new()),
            terminals: Mutex::new(Vec::new()),
            overflow: AtomicBool::new(false),
            closing: Notify::new(),
        }
    }

    fn is_overflowed(&self) -> bool {
        self.overflow.load(Ordering::SeqCst)
    }

    fn take_terminals(&self) -> Vec<u32> {
        let mut terminals = self
            .terminals
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        std::mem::take(&mut *terminals)
    }

    fn dropped(&self) -> std::sync::MutexGuard<'_, HashSet<u64>> {
        self.dropped.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Queues terminal output without waiting. A full queue drops it and
    /// owes the channel a marker; false only when the socket is gone.
    fn send_output(&self, id: u64, msg: ServerMsg) -> bool {
        if self.tx.capacity() <= self.reserve {
            self.dropped().insert(id);
            return !self.tx.is_closed();
        }
        if self.dropped().contains(&id) {
            let marker = ServerMsg::Channel {
                id,
                payload: serde_json::to_value(TermEvent::Data {
                    data: DROPPED_MARKER.to_string(),
                })
                .unwrap_or(Value::Null),
            };
            if self.tx.try_send(marker).is_ok() {
                self.dropped().remove(&id);
            }
        }
        match self.tx.try_send(msg) {
            Ok(()) => true,
            Err(TrySendError::Full(_)) => {
                self.dropped().insert(id);
                true
            }
            Err(TrySendError::Closed(_)) => false,
        }
    }

    /// Queues a frame that must arrive, using the reserve. When even that
    /// is full the frame is lost, so the connection is closed (the client
    /// reconnects) and false is returned.
    fn send_control(&self, msg: ServerMsg) -> bool {
        if self.is_overflowed() {
            return false;
        }
        match self.tx.try_send(msg) {
            Ok(()) => true,
            Err(TrySendError::Closed(_)) => false,
            Err(TrySendError::Full(_)) => {
                self.overflow.store(true, Ordering::SeqCst);
                self.closing.notify_one();
                false
            }
        }
    }
}

impl ChannelSink for Conn {
    fn send(&self, msg: ServerMsg) -> bool {
        match msg.class() {
            FrameClass::Output(id) => self.send_output(id, msg),
            FrameClass::Control => self.send_control(msg),
        }
    }

    fn terminal_opened(&self, id: u32) {
        self.terminals
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .push(id);
    }
}

/// Turns each listing into notifications for the sockets and the subscriptions.
pub struct Notifier {
    watcher: Arc<Watcher>,
    store: Arc<Store>,
    pusher: Arc<Pusher>,
    hub: Arc<Hub>,
    runner: Runner,
    jobs_dir: Option<PathBuf>,
    pr_links: Arc<crate::pr_links::PrLinks>,
}

impl Notifier {
    fn observe(&self, entries: &[Entry]) {
        let observed = self.watcher.observe(entries, commands::now_ms());
        self.notify(&observed.events);
    }

    /// Sends what the settings allow of `events` to the sockets and the
    /// subscriptions.
    fn notify(&self, events: &[Event]) {
        let events = wanted(events, &self.store.get().settings.notifications);
        for payload in push::payloads(&events) {
            let value = serde_json::to_value(&payload).unwrap_or(Value::Null);
            self.hub.broadcast(&ServerMsg::Event {
                event: "notify".into(),
                payload: value,
            });
            let pusher = Arc::clone(&self.pusher);
            tokio::spawn(async move {
                pusher.send_all(&payload).await;
            });
        }
    }

    /// Watches the feed and sends its new items.
    async fn watch_feed(self: Arc<Self>, seen_file: PathBuf) {
        feed::watch_forever(self.runner.clone(), Some(seen_file), |answer| {
            let changed = match answer {
                feed::Answer::Feed(feed, events) => {
                    let changed = self.watcher.observe_feed(feed);
                    self.notify(events);
                    changed
                }
                feed::Answer::Offline { events, unread } => {
                    let changed = self.watcher.observe_offline(unread);
                    self.notify(events);
                    changed
                }
            };
            if changed {
                self.hub.broadcast(&ServerMsg::Event {
                    event: "feed".into(),
                    payload: Value::Object(serde_json::Map::new()),
                });
            }
            true
        })
        .await;
    }

    async fn run(self: Arc<Self>) {
        let mut interval = tokio::time::interval(WATCH_INTERVAL);
        interval.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);
        loop {
            interval.tick().await;
            if !self.watcher.is_stale(commands::now_ms()) {
                continue;
            }
            match commands::list(&self.runner, self.jobs_dir.as_deref(), &self.pr_links).await {
                Ok(listing) => self.observe(&listing.entries),
                Err(e) => eprintln!("notify: listing failed: {}: {}", e.code, e.message),
            }
        }
    }
}

/// Builds the state, starts the background tasks, and serves until SIGTERM or Ctrl-C.
pub async fn run(config: Config) -> Result<(), String> {
    let addr = config.addr;
    let online = build(config)?;
    let listener = TcpListener::bind(addr)
        .await
        .map_err(|e| format!("bind {addr}: {e}"))?;
    start_background(&online);
    eprintln!("ws-online: listening on {addr}");
    let app = router(Arc::clone(&online)).into_make_service_with_connect_info::<SocketAddr>();
    let served = axum::serve(listener, app)
        .with_graceful_shutdown(shutdown_signal())
        .await;
    online.ctx.state.terminals.close_all();
    served.map_err(|e| e.to_string())
}

/// The router, for run and tests.
pub fn router(online: Arc<Online>) -> Router {
    let public = Router::new()
        .route("/healthz", get(healthz))
        .route("/api/session", get(session))
        .route("/api/login", post(login));
    let protected = Router::new()
        .route("/api/logout", post(logout))
        .route(
            "/api/invoke/{command}",
            post(invoke).layer(DefaultBodyLimit::max(16 * 1024 * 1024)),
        )
        .route("/api/ws", get(ws_upgrade))
        .route("/api/reports/{file}", get(report_file))
        .route("/api/push/vapid", get(vapid))
        .route("/api/push/subscribe", post(subscribe))
        .route("/api/push/unsubscribe", post(unsubscribe))
        .route("/api/push/test", post(push_test))
        .route_layer(from_fn_with_state(Arc::clone(&online), session_guard));
    let web_dir = online.config.web_dir.clone();
    let statics = tower_http::services::ServeDir::new(&web_dir).fallback(
        tower_http::services::ServeFile::new(web_dir.join("index.html")),
    );
    Router::new()
        .merge(public)
        .merge(protected)
        .route("/api", any(api_not_found))
        .route("/api/{*rest}", any(api_not_found))
        .fallback_service(statics)
        .layer(from_fn_with_state(Arc::clone(&online), origin_guard))
        .layer(from_fn(security_headers))
        .with_state(online)
}

/// Builds `Online` from a config without starting anything (tests use a temp data dir).
pub fn build(config: Config) -> Result<Arc<Online>, String> {
    build_with(config, Runner::new(crate::env::fallback_path()))
}

/// `build` with the runner given, so a test can stand in for `ws`.
fn build_with(config: Config, runner: Runner) -> Result<Arc<Online>, String> {
    let data_dir = config.data_dir.clone();
    let now = commands::now_ms();
    let store = Arc::new(Store::open(Some(data_dir.join(store::FILE_NAME))));
    let state = AppState {
        runner,
        terminals: Terminals::default(),
        jobs_dir: crate::jobs::jobs_dir(),
        pr_links: Arc::new(crate::pr_links::PrLinks::open(Some(
            data_dir.join(crate::pr_links::FILE_NAME),
        ))),
        store: Arc::clone(&store),
        reviews: Arc::new(Checker::default()),
        reports: report::Cache::default(),
        watcher: Arc::new(Watcher::default()),
        stats: Arc::new(crate::stats::Cache::default()),
    };
    let notifier = Arc::new(Notifier {
        watcher: Arc::clone(&state.watcher),
        store,
        pusher: Arc::new(Pusher::new(
            VapidKeys::load_or_create(&data_dir.join("vapid.json"))
                .map_err(|e| format!("vapid keys: {e}"))?,
            config.vapid_subject.clone(),
            Subscriptions::load(data_dir.join("subscriptions.json")),
        )),
        hub: Arc::new(Hub::default()),
        runner: state.runner.clone(),
        jobs_dir: state.jobs_dir.clone(),
        pr_links: state.pr_links.clone(),
    });
    let credentials = Credentials::new(config.username.clone(), config.password.clone());
    let sessions = Sessions::load(
        data_dir.join("sessions.json"),
        config.session_days,
        credentials.fingerprint(),
        now,
    );
    let listing_notifier = Arc::clone(&notifier);
    let ctx = Ctx {
        state,
        reports_dir: data_dir.join("reports"),
        on_listing: Box::new(move |entries: &[Entry]| listing_notifier.observe(entries)),
        online: Some(config.summary()),
        state_dir: crate::commands::ws_state_dir(|name| std::env::var(name).ok()),
    };
    Ok(Arc::new(Online {
        config,
        ctx,
        credentials,
        sessions,
        limiter: RateLimiter::default(),
        pusher: Arc::clone(&notifier.pusher),
        hub: Arc::clone(&notifier.hub),
        notifier,
    }))
}

fn start_background(online: &Arc<Online>) {
    let state = &online.ctx.state;
    let deps = Deps {
        runner: state.runner.clone(),
        store: state.store.clone(),
        jobs_dir: state.jobs_dir.clone(),
        pr_links: state.pr_links.clone(),
        http: Arc::new(crate::reviews::http::ReqwestHttp::new()),
    };
    tokio::spawn(state.reviews.clone().run(deps));
    tokio::spawn(loops::tick_forever(state.runner.clone()));
    tokio::spawn(daemon_host::keep_running(
        state.runner.clone(),
        daemon_host::Host::Online,
    ));
    tokio::spawn(Arc::clone(&online.notifier).run());
    let seen_file = online.config.data_dir.join(feed::FILE_NAME);
    tokio::spawn(Arc::clone(&online.notifier).watch_feed(seen_file));
}

async fn shutdown_signal() {
    let terminate = async {
        match tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate()) {
            Ok(mut signal) => {
                signal.recv().await;
            }
            Err(_) => std::future::pending::<()>().await,
        }
    };
    tokio::select! {
        _ = tokio::signal::ctrl_c() => {}
        _ = terminate => {}
    }
}

impl Online {
    fn is_authenticated(&self, headers: &HeaderMap) -> bool {
        let token = cookie_token_of(headers);
        token.is_some_and(|token| self.sessions.is_valid(token, commands::now_ms()))
    }

    fn origin_ok(&self, headers: &HeaderMap) -> bool {
        auth::origin_allowed(
            header_str(headers, "origin"),
            header_str(headers, "host"),
            self.config.public_origin.as_deref(),
        )
    }

    fn sink_for(&self, headers: &HeaderMap) -> Option<Arc<dyn ChannelSink>> {
        let conn = self.hub.get(header_str(headers, CONNECTION_HEADER)?)?;
        let sink: Arc<dyn ChannelSink> = conn;
        Some(sink)
    }
}

fn header_str<'a>(headers: &'a HeaderMap, name: &str) -> Option<&'a str> {
    headers.get(name).and_then(|value| value.to_str().ok())
}

fn cookie_token_of(headers: &HeaderMap) -> Option<&str> {
    header_str(headers, "cookie").and_then(auth::cookie_token)
}

fn error(status: StatusCode, code: &str, message: &str) -> Response {
    (status, Json(AppError::new(code, message))).into_response()
}

fn dispatch_failure(failure: &DispatchError) -> Response {
    let status =
        StatusCode::from_u16(failure.status()).unwrap_or(StatusCode::INTERNAL_SERVER_ERROR);
    (status, Json(failure.to_app_error())).into_response()
}

async fn origin_guard(State(online): State<Arc<Online>>, request: Request, next: Next) -> Response {
    let guarded = *request.method() == Method::POST || request.uri().path() == "/api/ws";
    if !guarded || online.origin_ok(request.headers()) {
        return next.run(request).await;
    }
    error(
        StatusCode::FORBIDDEN,
        "forbidden_origin",
        "request origin isn't allowed",
    )
}

async fn session_guard(
    State(online): State<Arc<Online>>,
    request: Request,
    next: Next,
) -> Response {
    if online.is_authenticated(request.headers()) {
        return next.run(request).await;
    }
    error(StatusCode::UNAUTHORIZED, "unauthenticated", "log in first")
}

async fn security_headers(request: Request, next: Next) -> Response {
    let path = request.uri().path().to_owned();
    let mut response = next.run(request).await;
    let headers = response.headers_mut();
    headers.insert(
        header::X_CONTENT_TYPE_OPTIONS,
        HeaderValue::from_static("nosniff"),
    );
    headers.insert(
        header::REFERRER_POLICY,
        HeaderValue::from_static("same-origin"),
    );
    headers.insert(header::X_FRAME_OPTIONS, HeaderValue::from_static("DENY"));
    headers.insert(
        header::CONTENT_SECURITY_POLICY,
        HeaderValue::from_static(CONTENT_SECURITY_POLICY),
    );
    if let Some(policy) = cache_policy(&path) {
        headers.insert(header::CACHE_CONTROL, HeaderValue::from_static(policy));
    }
    response
}

fn cache_policy(path: &str) -> Option<&'static str> {
    if path == "/api" || path.starts_with("/api/") {
        return Some("no-store");
    }
    let last = path.rsplit('/').next().unwrap_or_default();
    let revalidate = last.is_empty()
        || !last.contains('.')
        || matches!(last, "index.html" | "sw.js" | "manifest.webmanifest");
    revalidate.then_some("no-cache")
}

async fn api_not_found() -> Response {
    error(StatusCode::NOT_FOUND, "not_found", "no such route")
}

async fn healthz() -> Json<Value> {
    Json(json!({"status": "ok", "version": VERSION}))
}

async fn session(State(online): State<Arc<Online>>, headers: HeaderMap) -> Json<Value> {
    let authenticated = online.is_authenticated(&headers);
    let username = if authenticated {
        Value::String(online.config.username.clone())
    } else {
        Value::Null
    };
    Json(json!({
        "authenticated": authenticated,
        "username": username,
        "version": VERSION,
    }))
}

#[derive(Deserialize)]
struct LoginBody {
    username: String,
    password: String,
}

async fn login(
    State(online): State<Arc<Online>>,
    ConnectInfo(peer): ConnectInfo<SocketAddr>,
    headers: HeaderMap,
    body: Bytes,
) -> Response {
    let now = commands::now_ms();
    let forwarded = header_str(&headers, "x-forwarded-for");
    let client = auth::client_key(peer, forwarded, online.config.trust_proxy);
    if let Err(retry_after) = online.limiter.check(&client, now) {
        let mut response = error(
            StatusCode::TOO_MANY_REQUESTS,
            "rate_limited",
            "too many failed logins; try again later",
        );
        response
            .headers_mut()
            .insert(header::RETRY_AFTER, HeaderValue::from(retry_after));
        return response;
    }
    let Ok(form) = serde_json::from_slice::<LoginBody>(&body) else {
        return error(
            StatusCode::BAD_REQUEST,
            "bad_request",
            "expected a username and password",
        );
    };
    if !online.credentials.verify(&form.username, &form.password) {
        online.limiter.fail(&client, now);
        return error(
            StatusCode::UNAUTHORIZED,
            "bad_credentials",
            "wrong username or password",
        );
    }
    online.limiter.succeed(&client);
    match online.sessions.create(now) {
        Ok(token) => {
            let cookie = auth::session_cookie(
                &token,
                online.config.session_days,
                online.config.secure_cookie,
            );
            (StatusCode::NO_CONTENT, [(header::SET_COOKIE, cookie)]).into_response()
        }
        Err(e) => error(
            StatusCode::INTERNAL_SERVER_ERROR,
            "storage_failed",
            &e.to_string(),
        ),
    }
}

async fn logout(State(online): State<Arc<Online>>, headers: HeaderMap) -> Response {
    if let Some(token) = cookie_token_of(&headers) {
        if let Err(e) = online.sessions.remove(token) {
            return error(
                StatusCode::INTERNAL_SERVER_ERROR,
                "storage_failed",
                &e.to_string(),
            );
        }
    }
    let cookie = auth::clear_cookie(online.config.secure_cookie);
    (StatusCode::NO_CONTENT, [(header::SET_COOKIE, cookie)]).into_response()
}

async fn invoke(
    State(online): State<Arc<Online>>,
    Path(command): Path<String>,
    headers: HeaderMap,
    body: Bytes,
) -> Response {
    let args = match parse_args(&body) {
        Ok(args) => args,
        Err(failure) => return dispatch_failure(&failure),
    };
    let sink = online.sink_for(&headers);
    match dispatch(&online.ctx, &command, args, sink).await {
        Ok(value) => Json(value).into_response(),
        Err(failure) => dispatch_failure(&failure),
    }
}

fn parse_args(body: &[u8]) -> Result<Value, DispatchError> {
    if body.iter().all(u8::is_ascii_whitespace) {
        return Ok(Value::Null);
    }
    serde_json::from_slice(body).map_err(|e| DispatchError::BadArgs(e.to_string()))
}

async fn ws_upgrade(State(online): State<Arc<Online>>, ws: WebSocketUpgrade) -> Response {
    ws.on_upgrade(move |socket| serve_socket(online, socket))
}

/// Runs one socket: hello, frames both ways, and cleanup when it ends.
async fn serve_socket(online: Arc<Online>, mut socket: WebSocket) {
    let (tx, mut outgoing) = mpsc::channel(OUTGOING_FRAMES);
    let conn = Arc::new(Conn::new(random_hex(), tx));
    online.hub.insert(Arc::clone(&conn));
    let hello = ServerMsg::Hello {
        connection: conn.id.clone(),
    };
    if send_frame(&mut socket, &hello).await {
        pump(&online, &conn, &mut socket, &mut outgoing).await;
    }
    online.hub.remove(&conn.id);
    for id in conn.take_terminals() {
        let _ = online.ctx.state.terminals.close(id);
    }
}

enum Step {
    Outgoing(ServerMsg),
    Frame(Option<Result<Message, axum::Error>>),
    Ping,
    Silent,
    Overflow,
}

async fn pump(
    online: &Online,
    conn: &Arc<Conn>,
    socket: &mut WebSocket,
    outgoing: &mut Receiver<ServerMsg>,
) {
    let mut ping = tokio::time::interval(PING_INTERVAL);
    let mut last_seen = Instant::now();
    loop {
        let step = tokio::select! {
            Some(msg) = outgoing.recv() => Step::Outgoing(msg),
            frame = socket.recv() => Step::Frame(frame),
            _ = conn.closing.notified() => Step::Overflow,
            _ = ping.tick() => Step::Ping,
            _ = tokio::time::sleep_until(last_seen + SILENT_LIMIT) => Step::Silent,
        };
        match step {
            Step::Outgoing(msg) => {
                if !send_frame(socket, &msg).await {
                    return;
                }
            }
            Step::Ping => {
                if socket
                    .send(Message::Ping(Default::default()))
                    .await
                    .is_err()
                {
                    return;
                }
            }
            Step::Silent | Step::Overflow | Step::Frame(None) | Step::Frame(Some(Err(_))) => return,
            Step::Frame(Some(Ok(Message::Close(_)))) => return,
            Step::Frame(Some(Ok(Message::Text(text)))) => {
                last_seen = Instant::now();
                if let Some(reply) = handle_text(online, conn, text.as_str()).await {
                    if !send_frame(socket, &reply).await {
                        return;
                    }
                }
            }
            Step::Frame(Some(Ok(_))) => last_seen = Instant::now(),
        }
    }
}

async fn handle_text(online: &Online, conn: &Arc<Conn>, text: &str) -> Option<ServerMsg> {
    match serde_json::from_str::<ClientMsg>(text) {
        Ok(ClientMsg::Invoke { id, command, args }) => {
            Some(handle_invoke(online, conn, id, command, args).await)
        }
        Ok(ClientMsg::Ping) | Err(_) => None,
    }
}

/// Runs an invoke frame through the same dispatch as `/api/invoke`, bound to `conn`.
pub(crate) async fn handle_invoke(
    online: &Online,
    conn: &Arc<Conn>,
    id: u64,
    command: String,
    args: Value,
) -> ServerMsg {
    let sink: Arc<dyn ChannelSink> = conn.clone();
    match dispatch(&online.ctx, &command, args, Some(sink)).await {
        Ok(value) => ServerMsg::Result {
            id,
            ok: true,
            value: Some(value),
            error: None,
        },
        Err(failure) => ServerMsg::Result {
            id,
            ok: false,
            value: None,
            error: Some(failure.to_app_error()),
        },
    }
}

async fn send_frame(socket: &mut WebSocket, msg: &ServerMsg) -> bool {
    let Ok(text) = serde_json::to_string(msg) else {
        return false;
    };
    socket.send(Message::Text(text.into())).await.is_ok()
}

fn random_hex() -> String {
    let mut bytes = [0u8; 16];
    getrandom::fill(&mut bytes).expect("system random source failed");
    bytes.iter().map(|byte| format!("{byte:02x}")).collect()
}

async fn report_file(State(online): State<Arc<Online>>, Path(file): Path<String>) -> Response {
    if !is_report_name(&file) {
        return error(StatusCode::NOT_FOUND, "not_found", "no such report");
    }
    match std::fs::read(report::report_dir(&online.ctx.reports_dir).join(&file)) {
        Ok(bytes) => ([(header::CONTENT_TYPE, "text/html; charset=utf-8")], bytes).into_response(),
        Err(_) => error(StatusCode::NOT_FOUND, "not_found", "no such report"),
    }
}

/// `^[A-Za-z0-9._-]+\.html$`, without a regex crate.
fn is_report_name(name: &str) -> bool {
    name.strip_suffix(".html").is_some_and(|stem| {
        !stem.is_empty()
            && stem
                .chars()
                .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '_' | '-'))
    })
}

async fn vapid(State(online): State<Arc<Online>>) -> Json<Value> {
    Json(json!({"publicKey": online.pusher.public_key()}))
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct SubscribeBody {
    subscription: Value,
    label: String,
}

async fn subscribe(State(online): State<Arc<Online>>, body: Bytes) -> Response {
    let Ok(form) = serde_json::from_slice::<SubscribeBody>(&body) else {
        return error(
            StatusCode::BAD_REQUEST,
            "bad_request",
            "expected a subscription and a label",
        );
    };
    match online
        .pusher
        .subscriptions()
        .add(form.subscription, &form.label, commands::now_ms())
    {
        Ok(id) => Json(json!({"id": id})).into_response(),
        Err(e) if e.code == "bad_subscription" => {
            (StatusCode::BAD_REQUEST, Json(e)).into_response()
        }
        Err(e) => (StatusCode::UNPROCESSABLE_ENTITY, Json(e)).into_response(),
    }
}

#[derive(Deserialize)]
struct UnsubscribeBody {
    endpoint: String,
}

async fn unsubscribe(State(online): State<Arc<Online>>, body: Bytes) -> Response {
    let Ok(form) = serde_json::from_slice::<UnsubscribeBody>(&body) else {
        return error(
            StatusCode::BAD_REQUEST,
            "bad_request",
            "expected an endpoint",
        );
    };
    match online.pusher.subscriptions().remove(&form.endpoint) {
        Ok(_) => StatusCode::NO_CONTENT.into_response(),
        Err(e) => error(
            StatusCode::INTERNAL_SERVER_ERROR,
            "storage_failed",
            &e.to_string(),
        ),
    }
}

async fn push_test(State(online): State<Arc<Online>>) -> Json<Value> {
    let payload = PushPayload {
        title: "Workspace Online".into(),
        body: "Notifications are working.".into(),
        tag: "test".into(),
        key: None,
        item: None,
        url: "/".into(),
    };
    let (sent, failed) = online.pusher.send_all(&payload).await;
    Json(json!({"sent": sent, "failed": failed}))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::online::config::Password;
    use std::path::Path;
    use tempfile::TempDir;

    fn test_config(dir: &Path) -> Config {
        let web_dir = dir.join("web");
        std::fs::create_dir_all(&web_dir).unwrap();
        std::fs::write(
            web_dir.join("index.html"),
            "<!doctype html><title>ws</title>",
        )
        .unwrap();
        Config {
            username: "me".into(),
            password: Password::Plain("pw".into()),
            addr: "127.0.0.1:0".parse().unwrap(),
            public_origin: None,
            secure_cookie: false,
            session_days: 30,
            trust_proxy: false,
            data_dir: dir.join("data"),
            web_dir,
            vapid_subject: "mailto:ws-online@localhost".into(),
        }
    }

    struct Test {
        base: String,
        client: reqwest::Client,
        _dir: TempDir,
    }

    fn walk(dir: &std::path::Path) -> Vec<std::path::PathBuf> {
        let mut found = Vec::new();
        for entry in std::fs::read_dir(dir).unwrap().flatten() {
            let path = entry.path();
            if path.is_dir() {
                found.extend(walk(&path));
            } else {
                found.push(path);
            }
        }
        found
    }

    impl Test {
        async fn start() -> Self {
            let dir = tempfile::tempdir().unwrap();
            let online = build(test_config(dir.path())).unwrap();
            Self::start_with(online, dir).await
        }

        async fn start_with(online: Arc<Online>, dir: TempDir) -> Self {
            let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
            let addr = listener.local_addr().unwrap();
            let app = router(online).into_make_service_with_connect_info::<SocketAddr>();
            tokio::spawn(async move {
                axum::serve(listener, app).await.unwrap();
            });
            Self {
                base: format!("http://{addr}"),
                client: reqwest::Client::builder()
                    .redirect(reqwest::redirect::Policy::none())
                    .build()
                    .unwrap(),
                _dir: dir,
            }
        }

        /// Counts the subscriptions persisted under the data dir.
        fn stored_subscriptions(&self) -> usize {
            let path = walk(self._dir.path())
                .into_iter()
                .find(|p| p.file_name().is_some_and(|n| n == "subscriptions.json"))
                .expect("subscriptions.json written");
            crate::online::push::Subscriptions::load(path).list().len()
        }

        fn get(&self, path: &str) -> reqwest::RequestBuilder {
            self.client.get(format!("{}{path}", self.base))
        }

        fn post(&self, path: &str, body: &str) -> reqwest::RequestBuilder {
            self.client
                .post(format!("{}{path}", self.base))
                .header("Origin", &self.base)
                .header("Content-Type", "application/json")
                .body(body.to_string())
        }

        async fn login(&self) -> String {
            let response = self
                .post("/api/login", r#"{"username":"me","password":"pw"}"#)
                .send()
                .await
                .unwrap();
            assert_eq!(response.status(), 204);
            cookie_pair(&response)
        }
    }

    trait JsonBody {
        fn json(self) -> impl std::future::Future<Output = Result<Value, String>>;
    }

    impl JsonBody for reqwest::Response {
        async fn json(self) -> Result<Value, String> {
            let text = self.text().await.map_err(|e| e.to_string())?;
            serde_json::from_str(&text).map_err(|e| e.to_string())
        }
    }

    fn cookie_pair(response: &reqwest::Response) -> String {
        response
            .headers()
            .get("set-cookie")
            .and_then(|value| value.to_str().ok())
            .and_then(|value| value.split(';').next())
            .unwrap_or_default()
            .to_string()
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn a_childs_late_question_gives_one_push() {
        let dir = tempfile::tempdir().unwrap();
        let online = build(test_config(dir.path())).unwrap();
        let question = r#"echo '{"version":"a","items":[{"id":"m-01JFA2C7XK3M9V0T8R4Q6W2B1D","workspace":"w1","workspace_name":"t1-impl","parent_name":"Fix login","type":"question","via":"child","title":"Merge now?","open":true}],"warnings":[]}'"#;
        let (_ws, runner) = crate::test_support::scripted_ws(&[question]);
        let notifier = Arc::new(Notifier {
            watcher: Arc::clone(&online.notifier.watcher),
            store: Arc::clone(&online.notifier.store),
            pusher: Arc::clone(&online.pusher),
            hub: Arc::clone(&online.hub),
            runner,
            jobs_dir: None,
            pr_links: Arc::clone(&online.notifier.pr_links),
        });
        let (tx, mut rx) = mpsc::channel(8);
        online.hub.insert(Arc::new(Conn::new("c".into(), tx)));
        // Not the first run ever.
        let seen_file = dir.path().join("feed-seen.json");
        std::fs::write(&seen_file, "[]").unwrap();
        let watching = tokio::spawn(notifier.watch_feed(seen_file));
        let msg = tokio::time::timeout(Duration::from_secs(10), rx.recv())
            .await
            .unwrap()
            .unwrap();
        let ServerMsg::Event { event, payload } = msg else {
            panic!("not an event: {msg:?}");
        };
        assert_eq!(event, "notify");
        assert_eq!(payload["title"], "Fix login's child asks");
        assert_eq!(payload["body"], "Merge now?");
        assert_eq!(payload["tag"], "item:m-01JFA2C7XK3M9V0T8R4Q6W2B1D");
        assert_eq!(payload["item"], "m-01JFA2C7XK3M9V0T8R4Q6W2B1D");
        assert_eq!(payload["url"], "/?item=m-01JFA2C7XK3M9V0T8R4Q6W2B1D");
        // The feed's change event follows the push; it is no second push.
        while let Ok(Some(msg)) = tokio::time::timeout(Duration::from_secs(2), rx.recv()).await {
            assert!(
                !matches!(&msg, ServerMsg::Event { event, .. } if event == "notify"),
                "one push: {msg:?}"
            );
        }
        watching.abort();
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn the_background_tasks_watch_the_feed() {
        let dir = tempfile::tempdir().unwrap();
        let ws = r#"case "$1" in message) echo '{"version":"a","items":[{"id":"m-1","workspace":"w1","type":"question","open":true}]}';; *) rc=1;; esac"#;
        let (_ws, runner) = crate::test_support::scripted_ws(&[ws]);
        let online = build_with(test_config(dir.path()), runner).unwrap();
        let (tx, mut rx) = mpsc::channel(8);
        online.hub.insert(Arc::new(Conn::new("c".into(), tx)));
        // Not the first run ever.
        std::fs::write(online.config.data_dir.join(feed::FILE_NAME), "[]").unwrap();
        start_background(&online);
        let msg = tokio::time::timeout(Duration::from_secs(10), rx.recv())
            .await
            .unwrap()
            .unwrap();
        let ServerMsg::Event { payload, .. } = msg else {
            panic!("not an event: {msg:?}");
        };
        assert_eq!(payload["tag"], "item:m-1");
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn healthz_and_session_are_public() {
        let test = Test::start().await;
        let health: Value = test
            .get("/healthz")
            .send()
            .await
            .unwrap()
            .json()
            .await
            .unwrap_or_default();
        assert_eq!(health["status"], "ok");
        let session: Value = test
            .get("/api/session")
            .send()
            .await
            .unwrap()
            .json()
            .await
            .unwrap();
        assert_eq!(session["authenticated"], false);
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn login_checks_origin_and_password() {
        let test = Test::start().await;
        let no_origin = test
            .client
            .post(format!("{}/api/login", test.base))
            .body(r#"{"username":"me","password":"pw"}"#)
            .send()
            .await
            .unwrap();
        assert_eq!(no_origin.status(), 403);
        let foreign = test
            .client
            .post(format!("{}/api/login", test.base))
            .header("Origin", "http://evil.example")
            .body(r#"{"username":"me","password":"pw"}"#)
            .send()
            .await
            .unwrap();
        assert_eq!(foreign.status(), 403);
        let wrong = test
            .post("/api/login", r#"{"username":"me","password":"nope"}"#)
            .send()
            .await
            .unwrap();
        assert_eq!(wrong.status(), 401);
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn login_sets_cookie_and_rate_limits_failures() {
        let test = Test::start().await;
        let ok = test
            .post("/api/login", r#"{"username":"me","password":"pw"}"#)
            .send()
            .await
            .unwrap();
        assert_eq!(ok.status(), 204);
        let cookie = ok
            .headers()
            .get("set-cookie")
            .unwrap()
            .to_str()
            .unwrap()
            .to_string();
        assert!(cookie.contains("HttpOnly"));
        assert!(cookie.contains("SameSite=Strict"));
        assert!(cookie.contains("Path=/"));
        assert!(cookie.contains("Max-Age=2592000"));
        for _ in 0..10 {
            let bad = test
                .post("/api/login", r#"{"username":"me","password":"nope"}"#)
                .send()
                .await
                .unwrap();
            assert_eq!(bad.status(), 401);
        }
        let limited = test
            .post("/api/login", r#"{"username":"me","password":"nope"}"#)
            .send()
            .await
            .unwrap();
        assert_eq!(limited.status(), 429);
        assert!(limited.headers().contains_key("retry-after"));
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn invoke_accepts_bodies_up_to_16_mib() {
        let test = Test::start().await;
        let cookie = test.login().await;
        let body = format!(r#"{{"pad":"{}"}}"#, "x".repeat(3 << 20));
        let response = test
            .post("/api/invoke/rename_workspace", &body)
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(
            response.status(),
            400,
            "a known command whose args are missing proves the body was read and parsed"
        );
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn invoke_refuses_a_body_over_16_mib() {
        let test = Test::start().await;
        let cookie = test.login().await;
        let body = "x".repeat((16 << 20) + 1);
        let response = test
            .post("/api/invoke/rename_workspace", &body)
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(response.status(), 413);
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn invoke_needs_session_and_maps_errors() {
        let test = Test::start().await;
        let unauthenticated = test
            .post("/api/invoke/open_defaults", "")
            .send()
            .await
            .unwrap();
        assert_eq!(unauthenticated.status(), 401);
        let cookie = test.login().await;
        let ok = test
            .post("/api/invoke/open_defaults", "")
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(ok.status(), 200);
        let unknown = test
            .post("/api/invoke/nope", "")
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(unknown.status(), 404);
        let body: Value = unknown.json().await.unwrap();
        assert_eq!(body["code"], "unknown_command");
        let unsupported = test
            .post("/api/invoke/open_external", "{}")
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(unsupported.status(), 422);
        let missing = test.get("/api/nope").send().await.unwrap();
        assert_eq!(missing.status(), 404);
        let json: Value = missing.json().await.unwrap();
        assert_eq!(json["code"], "not_found");
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn static_routes_serve_index_with_headers() {
        let test = Test::start().await;
        let response = test.get("/some/route").send().await.unwrap();
        assert_eq!(response.status(), 200);
        assert_eq!(response.headers()["x-content-type-options"], "nosniff");
        assert!(response.headers().contains_key("content-security-policy"));
        assert!(response.text().await.unwrap().contains("<title>ws</title>"));
        let cookie = test.login().await;
        let api = test
            .post("/api/invoke/open_defaults", "")
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(api.headers()["cache-control"], "no-store");
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn logout_invalidates_the_cookie() {
        let test = Test::start().await;
        let cookie = test.login().await;
        let out = test
            .post("/api/logout", "")
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(out.status(), 204);
        let after = test
            .post("/api/invoke/open_defaults", "")
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(after.status(), 401);
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn push_routes_round_trip_a_subscription() {
        let test = Test::start().await;
        let cookie = test.login().await;
        let vapid: Value = test
            .get("/api/push/vapid")
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap()
            .json()
            .await
            .unwrap();
        assert!(vapid["publicKey"]
            .as_str()
            .is_some_and(|key| !key.is_empty()));
        let subscription = r#"{"label":"phone","subscription":{"endpoint":"https://push.example.com/abc","expirationTime":null,"keys":{"p256dh":"BLn9b-VR0ca83knDNZ32dCHGyjJp-1riX9ZTN40MqV8K_LpQmLqxC_DoHvqvFXO_nGdAB4W9dogZb_sM-uV4JbY","auth":"_ordMnz7uTCmrpBTeUV4Bw"}}}"#;
        let added: Value = test
            .post("/api/push/subscribe", subscription)
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap()
            .json()
            .await
            .unwrap();
        assert!(added["id"].as_str().is_some_and(|id| !id.is_empty()));
        let removed = test
            .post(
                "/api/push/unsubscribe",
                r#"{"endpoint":"https://push.example.com/abc"}"#,
            )
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(removed.status(), 204);
        assert_eq!(test.stored_subscriptions(), 0);
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn subscribe_rejects_a_short_p256dh_key() {
        let test = Test::start().await;
        let cookie = test.login().await;
        let subscription = r#"{"label":"phone","subscription":{"endpoint":"https://push.example.com/abc","expirationTime":null,"keys":{"p256dh":"BLn9b","auth":"_ordMnz7uTCmrpBTeUV4Bw"}}}"#;
        let response = test
            .post("/api/push/subscribe", subscription)
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(response.status(), 400);
        let body: Value = response.json().await.unwrap();
        assert_eq!(body["code"], "bad_subscription");
        assert!(body["message"].is_string());
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn ws_upgrade_without_a_cookie_is_refused() {
        let test = Test::start().await;
        let response = test
            .get("/api/ws")
            .header("Origin", &test.base)
            .send()
            .await
            .unwrap();
        assert_eq!(response.status(), 401);
    }

    /// A client of `/api/ws` that sends invokes and reads frames.
    struct WsClient {
        socket: tokio_tungstenite::WebSocketStream<
            tokio_tungstenite::MaybeTlsStream<tokio::net::TcpStream>,
        >,
        /// The connection id the server's hello gave.
        connection: String,
    }

    impl WsClient {
        async fn connect(test: &Test, cookie: &str) -> Self {
            use tokio_tungstenite::tungstenite::client::IntoClientRequest;
            let mut request = test
                .base
                .replace("http", "ws")
                .into_client_request()
                .unwrap();
            *request.uri_mut() = format!("{}/api/ws", test.base.replace("http", "ws"))
                .parse()
                .unwrap();
            request
                .headers_mut()
                .insert("Cookie", cookie.parse().unwrap());
            request
                .headers_mut()
                .insert("Origin", test.base.parse().unwrap());
            let (socket, _) = tokio_tungstenite::connect_async(request).await.unwrap();
            let mut client = Self {
                socket,
                connection: String::new(),
            };
            let hello = client.next_frame(Duration::from_secs(5)).await;
            let hello = hello.expect("hello");
            assert_eq!(hello["type"], "hello");
            client.connection = hello["connection"].as_str().unwrap().to_string();
            client
        }

        async fn invoke(&mut self, id: u64, command: &str, args: Value) {
            use futures_util::SinkExt;
            let frame = json!({"type": "invoke", "id": id, "command": command, "args": args});
            self.socket
                .send(tokio_tungstenite::tungstenite::Message::text(
                    frame.to_string(),
                ))
                .await
                .unwrap();
        }

        /// Whether the server ends the socket within `wait`.
        async fn closed_within(&mut self, wait: Duration) -> bool {
            use futures_util::StreamExt;
            let deadline = tokio::time::Instant::now() + wait;
            loop {
                match tokio::time::timeout_at(deadline, self.socket.next()).await {
                    Err(_) => return false,
                    Ok(None | Some(Err(_))) => return true,
                    Ok(Some(Ok(tokio_tungstenite::tungstenite::Message::Close(_)))) => return true,
                    Ok(Some(Ok(_))) => {}
                }
            }
        }

        /// The next text frame within `wait`, or None.
        async fn next_frame(&mut self, wait: Duration) -> Option<Value> {
            use futures_util::StreamExt;
            let deadline = tokio::time::Instant::now() + wait;
            loop {
                let message = tokio::time::timeout_at(deadline, self.socket.next())
                    .await
                    .ok()??
                    .ok()?;
                if let tokio_tungstenite::tungstenite::Message::Text(text) = message {
                    return serde_json::from_str(text.as_str()).ok();
                }
            }
        }
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn pump_closes_the_socket_when_a_control_frame_overflowed() {
        let dir = tempfile::tempdir().unwrap();
        let online = build(test_config(dir.path())).unwrap();
        let test = Test::start_with(Arc::clone(&online), dir).await;
        let cookie = test.login().await;
        let mut client = WsClient::connect(&test, &cookie).await;
        let conn = online
            .hub
            .conns()
            .get(&client.connection)
            .cloned()
            .expect("the hub knows the connection");
        assert!(
            !client.closed_within(Duration::from_millis(300)).await,
            "the socket closed by itself"
        );
        conn.overflow.store(true, Ordering::SeqCst);
        conn.closing.notify_one();
        assert!(
            client.closed_within(Duration::from_secs(5)).await,
            "pump ignored the overflow flag"
        );
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn a_stuck_terminal_does_not_park_the_socket_for_other_terminals() {
        use std::os::unix::fs::PermissionsExt;
        let dir = tempfile::tempdir().unwrap();
        let bin = tempfile::tempdir().unwrap();
        let ws = bin.path().join("ws");
        std::fs::write(
            &ws,
            "#!/bin/sh\n[ \"$1\" = probe ] && exit 0\n[ \"$3\" = stuck ] && { stty raw -echo; touch \"$(dirname \"$0\")/ready\"; sleep 30; }\nexec cat\n",
        )
        .unwrap();
        std::fs::set_permissions(&ws, std::fs::Permissions::from_mode(0o755)).unwrap();
        crate::test_support::wait_until_executable(&ws);
        let mut online = build(test_config(dir.path())).unwrap();
        Arc::get_mut(&mut online).unwrap().ctx.state.runner =
            crate::runner::Runner::new(format!("{}:/bin:/usr/bin", bin.path().display()));
        let test = Test::start_with(online, dir).await;
        let cookie = test.login().await;
        let mut client = WsClient::connect(&test, &cookie).await;
        let open = |name: &str, channel: u64| {
            json!({
                "spec": {"kind": "shell", "name": name, "specs": []},
                "cols": 80, "rows": 24, "onEvent": {"__channel": channel},
            })
        };
        client.invoke(1, "terminal_open", open("stuck", 10)).await;
        client.invoke(2, "terminal_open", open("live", 11)).await;
        let mut ids = HashMap::new();
        for _ in 0..2 {
            let frame = loop {
                let frame = client
                    .next_frame(Duration::from_secs(10))
                    .await
                    .expect("open result");
                if frame["type"] == "result" {
                    break frame;
                }
            };
            ids.insert(
                frame["id"].as_u64().unwrap(),
                frame["value"].as_u64().unwrap(),
            );
        }
        let (a, b) = (ids[&1], ids[&2]);
        // Flood only once terminal a's program has stopped reading.
        let ready = bin.path().join("ready");
        for _ in 0..200 {
            if ready.exists() {
                break;
            }
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
        assert!(ready.exists(), "terminal a never started");
        // Whole lines: a canonical tty discards an over-long unterminated line.
        let chunk = "xxxxxxx\n".repeat(8 * 1024);
        // A parked socket stops reading, so the client's own sends stall.
        let flood = async {
            for n in 0..200u64 {
                client
                    .invoke(100 + n, "terminal_write", json!({"id": a, "data": chunk}))
                    .await;
            }
        };
        tokio::time::timeout(Duration::from_secs(10), flood)
            .await
            .expect("terminal a's full input queue parked the socket");
        client
            .invoke(
                1000,
                "terminal_write",
                json!({"id": b, "data": "hello-b\n"}),
            )
            .await;
        client
            .invoke(
                1001,
                "terminal_resize",
                json!({"id": b, "cols": 90, "rows": 30}),
            )
            .await;
        let mut answered = false;
        let mut output = false;
        let deadline = tokio::time::Instant::now() + Duration::from_secs(5);
        while !(answered && output) {
            let left = deadline.saturating_duration_since(tokio::time::Instant::now());
            let Some(frame) = client.next_frame(left).await else {
                break;
            };
            answered |= frame["type"] == "result" && frame["id"] == 1001;
            output |= frame["type"] == "channel"
                && frame["id"] == 11
                && frame["payload"]["data"]
                    .as_str()
                    .is_some_and(|d| d.contains("hello-b"));
        }
        assert!(answered, "an invoke for terminal b was never answered");
        assert!(output, "terminal b's output never arrived");
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn report_names_are_checked() {
        let test = Test::start().await;
        let cookie = test.login().await;
        for name in ["/api/reports/../x.html", "/api/reports/a.txt"] {
            let response = test
                .get(name)
                .header("Cookie", &cookie)
                .send()
                .await
                .unwrap();
            assert_eq!(response.status(), 404, "{name}");
        }
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn a_written_report_is_served_back() {
        use crate::reviews::report::{write_html, Origin};
        use std::os::unix::fs::PermissionsExt;
        let test = Test::start().await;
        let cookie = test.login().await;
        let bin = tempfile::tempdir().unwrap();
        let ws = bin.path().join("ws");
        std::fs::write(&ws, "#!/bin/sh\necho '<p>the report</p>'\n").unwrap();
        std::fs::set_permissions(&ws, std::fs::Permissions::from_mode(0o755)).unwrap();
        crate::test_support::wait_until_executable(&ws);
        let runner = crate::runner::Runner::new(bin.path().display().to_string());
        let reports_dir = test._dir.path().join("data").join("reports");
        let path = write_html(
            &runner,
            &reports_dir,
            "github.com/o/r",
            "abc123",
            Origin::LOCAL,
        )
        .await
        .unwrap();
        let name = path.file_name().unwrap().to_str().unwrap();
        let response = test
            .get(&format!("/api/reports/{name}"))
            .header("Cookie", &cookie)
            .send()
            .await
            .unwrap();
        assert_eq!(response.status(), 200);
        assert_eq!(response.text().await.unwrap().trim(), "<p>the report</p>");
    }

    fn terminal_frame(id: u64, event: &str) -> ServerMsg {
        ServerMsg::Channel {
            id,
            payload: json!({"event": event, "data": "x".repeat(8192)}),
        }
    }

    #[test]
    fn terminal_output_to_a_client_that_never_reads_leaves_the_reserve_free() {
        let (tx, mut rx) = mpsc::channel(OUTGOING_FRAMES);
        let conn = Conn::new("slow".into(), tx);
        for _ in 0..10_000 {
            assert!(conn.send(terminal_frame(7, "data")), "socket is still open");
        }
        assert_eq!(
            conn.tx.capacity(),
            conn.reserve,
            "output must stop at the reserve, not fill the queue"
        );
        // Every reserved slot is still there for a control frame.
        for n in 0..conn.reserve as u64 {
            assert!(conn.send(terminal_frame(n, "exit")), "reserve slot {n}");
        }
        assert!(!conn.is_overflowed());
        let mut queued = 0;
        while rx.try_recv().is_ok() {
            queued += 1;
        }
        assert_eq!(queued, OUTGOING_FRAMES);
    }

    #[test]
    fn the_exit_frame_still_arrives_after_output_was_dropped() {
        let (tx, mut rx) = mpsc::channel(OUTGOING_FRAMES);
        let conn = Conn::new("slow".into(), tx);
        for _ in 0..1_000 {
            conn.send(terminal_frame(7, "data"));
        }
        assert!(conn.send(terminal_frame(7, "exit")));
        let mut last = None;
        while let Ok(frame) = rx.try_recv() {
            last = Some(frame);
        }
        assert!(matches!(
            last,
            Some(ServerMsg::Channel { payload, .. }) if payload["event"] == "exit"
        ));
    }

    #[test]
    fn control_frames_to_a_stalled_client_are_never_dropped_silently() {
        let (tx, mut rx) = mpsc::channel(OUTGOING_FRAMES);
        let conn = Conn::new("slow".into(), tx);
        for _ in 0..1_000 {
            conn.send(terminal_frame(7, "data"));
        }
        let mut accepted = 0;
        for n in 0..(OUTGOING_FRAMES as u64) {
            let exit = conn.send(terminal_frame(n, "exit"));
            let event = conn.send(ServerMsg::Event {
                event: "notify".into(),
                payload: json!({}),
            });
            let result = conn.send(ServerMsg::Result {
                id: n,
                ok: true,
                value: None,
                error: None,
            });
            accepted += [exit, event, result].iter().filter(|sent| **sent).count();
        }
        let mut delivered = 0;
        while let Ok(frame) = rx.try_recv() {
            if !matches!(&frame, ServerMsg::Channel { payload, .. } if payload["event"] == "data") {
                delivered += 1;
            }
        }
        assert_eq!(
            delivered, accepted,
            "{accepted} control frames were reported sent, {delivered} arrived"
        );
        assert!(
            conn.is_overflowed(),
            "a full reserve must close the connection"
        );
        assert!(!conn.send(terminal_frame(7, "exit")));
    }

    #[test]
    fn dropped_markers_are_kept_per_channel_and_addressed_to_it() {
        let (tx, mut rx) = mpsc::channel(OUTGOING_FRAMES);
        let conn = Conn::new("slow".into(), tx);
        for _ in 0..1_000 {
            conn.send(terminal_frame(7, "data"));
            conn.send(terminal_frame(8, "data"));
        }
        while rx.try_recv().is_ok() {}
        assert!(conn.send(terminal_frame(8, "data")));
        let marker = rx.try_recv().expect("a marker for channel 8");
        assert!(
            matches!(&marker, ServerMsg::Channel { id: 8, payload }
                if payload["data"].as_str().is_some_and(|d| d.contains("output dropped"))),
            "{marker:?}"
        );
        assert!(matches!(
            rx.try_recv(),
            Ok(ServerMsg::Channel { id: 8, .. })
        ));
        assert!(rx.try_recv().is_err(), "channel 7 is still owed its marker");
        assert!(conn.send(terminal_frame(7, "data")));
        let marker = rx.try_recv().expect("a marker for channel 7");
        assert!(
            matches!(&marker, ServerMsg::Channel { id: 7, payload }
                if payload["data"].as_str().is_some_and(|d| d.contains("output dropped"))),
            "{marker:?}"
        );
        assert!(conn.send(terminal_frame(9, "data")));
        assert!(
            matches!(rx.try_recv(), Ok(ServerMsg::Channel { id: 7, .. })),
            "channel 7's output follows its marker"
        );
        let next = rx.try_recv().expect("channel 9's output");
        assert!(
            matches!(&next, ServerMsg::Channel { id: 9, payload } if payload["data"] != DROPPED_MARKER),
            "channel 9 lost nothing, so it gets no marker: {next:?}"
        );
    }

    #[test]
    fn dropped_output_is_followed_by_a_marker_once_there_is_room() {
        let (tx, mut rx) = mpsc::channel(OUTGOING_FRAMES);
        let conn = Conn::new("slow".into(), tx);
        for _ in 0..1_000 {
            conn.send(terminal_frame(7, "data"));
        }
        while rx.try_recv().is_ok() {}
        assert!(conn.send(terminal_frame(7, "data")));
        let marker = rx.try_recv().expect("marker queued first");
        let text = format!("{marker:?}");
        assert!(text.contains("output dropped"), "{text}");
        assert!(rx.try_recv().is_ok(), "the new output follows the marker");
        assert!(rx.try_recv().is_err());
    }

    #[test]
    fn sending_to_a_closed_socket_reports_it() {
        let (tx, rx) = mpsc::channel(OUTGOING_FRAMES);
        let conn = Conn::new("gone".into(), tx);
        drop(rx);
        assert!(!conn.send(terminal_frame(7, "data")));
        assert!(!conn.send(terminal_frame(7, "exit")));
    }

    #[tokio::test(flavor = "multi_thread")]
    async fn handle_invoke_returns_result_frames() {
        let dir = tempfile::tempdir().unwrap();
        let online = build(test_config(dir.path())).unwrap();
        let (tx, _rx) = mpsc::channel(OUTGOING_FRAMES);
        let conn = Arc::new(Conn::new("test".into(), tx));
        let ok = handle_invoke(&online, &conn, 1, "open_defaults".into(), Value::Null).await;
        assert!(matches!(
            ok,
            ServerMsg::Result {
                id: 1,
                ok: true,
                ..
            }
        ));
        let unknown = handle_invoke(&online, &conn, 2, "nope".into(), Value::Null).await;
        match unknown {
            ServerMsg::Result {
                ok: false,
                error: Some(error),
                ..
            } => assert_eq!(error.code, "unknown_command"),
            other => panic!("unexpected frame: {other:?}"),
        }
    }

    #[test]
    fn report_name_accepts_only_html_files() {
        assert!(is_report_name("review-1.html"));
        assert!(!is_report_name(".html"));
        assert!(!is_report_name("a.txt"));
        assert!(!is_report_name("a b.html"));
    }

    #[test]
    fn cache_policy_covers_api_and_shell_files() {
        assert_eq!(cache_policy("/api/session"), Some("no-store"));
        assert_eq!(cache_policy("/"), Some("no-cache"));
        assert_eq!(cache_policy("/sw.js"), Some("no-cache"));
        assert_eq!(cache_policy("/assets/app.js"), None);
    }

    #[test]
    fn parse_args_treats_empty_body_as_no_args() {
        assert_eq!(parse_args(b"  ").unwrap(), Value::Null);
        assert!(matches!(parse_args(b"{"), Err(DispatchError::BadArgs(_))));
    }

    #[test]
    fn client_messages_parse_by_type() {
        let parsed: ClientMsg = serde_json::from_str(r#"{"type":"ping"}"#).unwrap();
        assert_eq!(parsed, ClientMsg::Ping);
    }
}
