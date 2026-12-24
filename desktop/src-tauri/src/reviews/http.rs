//! HTTPS GET for forge APIs, behind a trait tests replace (ADR 0060).

use crate::runner::AppError;
use std::future::Future;
use std::pin::Pin;
#[cfg(test)]
use std::sync::Mutex;
use std::time::Duration;

const TIMEOUT: Duration = Duration::from_secs(20);
const MAX_REDIRECTS: usize = 3;
/// The largest answer read from a forge: 16 MiB.
const MAX_BODY: usize = 16 * 1024 * 1024;

/// A boxed future that borrows from `'a`, as a trait method can return.
pub type BoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

/// The status and body of an HTTP answer, whatever its status.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HttpResponse {
    pub status: u16,
    pub body: Vec<u8>,
}

/// GETs a URL, so tests can answer without a network.
pub trait Http: Send + Sync {
    /// GET `url` with `Accept: application/json` and, given a token,
    /// `Authorization: token <token>`. A network or TLS failure is
    /// `AppError { code: "forge_failed", message: "<host>: <error>" }`.
    fn get<'a>(
        &'a self,
        url: &'a str,
        token: Option<&'a str>,
    ) -> BoxFuture<'a, Result<HttpResponse, AppError>>;
}

/// The production client: reqwest with rustls, a 20 s timeout per request,
/// redirects followed only up to three times and only to the first
/// request's host, and answers larger than 16 MiB refused.
pub struct ReqwestHttp {
    client: reqwest::Client,
}

impl ReqwestHttp {
    /// A client with the timeout and redirect policy above.
    pub fn new() -> Self {
        let client = reqwest::Client::builder()
            .timeout(TIMEOUT)
            .redirect(reqwest::redirect::Policy::custom(|attempt| {
                let same_host = attempt.previous().first().and_then(|u| u.host_str())
                    == attempt.url().host_str();
                if attempt.previous().len() > MAX_REDIRECTS || !same_host {
                    attempt.stop()
                } else {
                    attempt.follow()
                }
            }))
            .build()
            .unwrap_or_else(|_| reqwest::Client::new());
        Self { client }
    }
}

impl Default for ReqwestHttp {
    fn default() -> Self {
        Self::new()
    }
}

impl Http for ReqwestHttp {
    fn get<'a>(
        &'a self,
        url: &'a str,
        token: Option<&'a str>,
    ) -> BoxFuture<'a, Result<HttpResponse, AppError>> {
        Box::pin(async move {
            let mut request = self
                .client
                .get(url)
                .header(reqwest::header::ACCEPT, "application/json");
            if let Some(token) = token {
                request = request.header(reqwest::header::AUTHORIZATION, format!("token {token}"));
            }
            let mut response = request.send().await.map_err(|e| transport_error(url, e))?;
            let status = response.status().as_u16();
            let host = host_and_port(url);
            let mut body = Vec::new();
            while let Some(chunk) = response
                .chunk()
                .await
                .map_err(|e| transport_error(url, e))?
            {
                push_chunk(&host, &mut body, &chunk)?;
            }
            Ok(HttpResponse { status, body })
        })
    }
}

/// The error for a request that got no answer. The URL is left out so its
/// query never shows.
fn transport_error(url: &str, error: reqwest::Error) -> AppError {
    AppError::new(
        "forge_failed",
        format!("{}: {}", host_and_port(url), error.without_url()),
    )
}

/// Appends `chunk` to `body`, or fails with `forge_failed` once the answer
/// would pass `MAX_BODY`. Reading stops there, so a huge answer never fills
/// memory.
fn push_chunk(host: &str, body: &mut Vec<u8>, chunk: &[u8]) -> Result<(), AppError> {
    if body.len().saturating_add(chunk.len()) > MAX_BODY {
        return Err(AppError::new(
            "forge_failed",
            format!("{host}: the answer is too large"),
        ));
    }
    body.extend_from_slice(chunk);
    Ok(())
}

/// The URL's host, with its port when it has one.
fn host_and_port(url: &str) -> String {
    let Ok(parsed) = reqwest::Url::parse(url) else {
        return String::new();
    };
    let host = parsed.host_str().unwrap_or_default();
    match parsed.port() {
        Some(port) => format!("{host}:{port}"),
        None => host.to_string(),
    }
}

/// Tests: canned answers by exact URL. An unknown URL answers 404 `{}`.
/// A canned answer for a URL; `Err` is a dead host.
#[cfg(test)]
type Route = (String, Result<(u16, String), ()>);

#[cfg(test)]
#[derive(Default)]
pub struct FakeHttp {
    routes: Mutex<Vec<Route>>,
    calls: Mutex<Vec<(String, Option<String>)>>,
}

#[cfg(test)]
impl FakeHttp {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn route(self, url: &str, status: u16, body: &str) -> Self {
        self.routes
            .lock()
            .unwrap()
            .push((url.to_string(), Ok((status, body.to_string()))));
        self
    }

    /// `url` fails as a dead host would: Err(forge_failed "<host>: connection refused").
    pub fn fail(self, url: &str) -> Self {
        self.routes.lock().unwrap().push((url.to_string(), Err(())));
        self
    }

    /// Every (url, token) requested, in order.
    pub fn calls(&self) -> Vec<(String, Option<String>)> {
        self.calls.lock().unwrap().clone()
    }
}

#[cfg(test)]
impl Http for FakeHttp {
    fn get<'a>(
        &'a self,
        url: &'a str,
        token: Option<&'a str>,
    ) -> BoxFuture<'a, Result<HttpResponse, AppError>> {
        self.calls
            .lock()
            .unwrap()
            .push((url.to_string(), token.map(str::to_string)));
        let route = self
            .routes
            .lock()
            .unwrap()
            .iter()
            .find(|(route_url, _)| route_url == url)
            .map(|(_, answer)| answer.clone());
        let answer = match route {
            None => Ok(HttpResponse {
                status: 404,
                body: b"{}".to_vec(),
            }),
            Some(Ok((status, body))) => Ok(HttpResponse {
                status,
                body: body.into_bytes(),
            }),
            Some(Err(())) => Err(AppError::new(
                "forge_failed",
                format!("{}: connection refused", host_and_port(url)),
            )),
        };
        Box::pin(std::future::ready(answer))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn get_refuses_an_answer_over_max_body() {
        use std::io::{Read, Write};
        let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let address = listener.local_addr().unwrap();
        let server = std::thread::spawn(move || {
            let (mut stream, _) = listener.accept().unwrap();
            let mut request = [0u8; 4096];
            let _ = stream.read(&mut request).unwrap();
            let head = format!(
                "HTTP/1.1 200 OK\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
                MAX_BODY + 1
            );
            // The client hangs up once it has seen too much.
            let _ = stream
                .write_all(head.as_bytes())
                .and_then(|()| stream.write_all(&vec![b'x'; MAX_BODY + 1]));
        });
        let error = ReqwestHttp::new()
            .get(&format!("http://{address}/"), None)
            .await
            .unwrap_err();
        server.join().unwrap();
        assert_eq!(error.code, "forge_failed");
        assert_eq!(error.message, format!("{address}: the answer is too large"));
    }

    #[test]
    fn push_chunk_appends_within_the_limit() {
        let mut body = Vec::new();
        push_chunk("git.example.com", &mut body, b"abc").unwrap();
        push_chunk("git.example.com", &mut body, b"def").unwrap();
        assert_eq!(body, b"abcdef");
    }

    #[test]
    fn push_chunk_accepts_an_answer_of_exactly_max_body() {
        let mut body = vec![0u8; MAX_BODY - 1];
        push_chunk("git.example.com", &mut body, b"x").unwrap();
        assert_eq!(body.len(), MAX_BODY);
    }

    #[test]
    fn push_chunk_refuses_an_answer_over_max_body() {
        let mut body = vec![0u8; MAX_BODY];
        let error = push_chunk("git.example.com", &mut body, b"x").unwrap_err();
        assert_eq!(error.code, "forge_failed");
        assert_eq!(error.message, "git.example.com: the answer is too large");
        assert_eq!(body.len(), MAX_BODY);
    }
}
