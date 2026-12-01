//! M3.1-5: `POST /sources/upload` (multipart file import) + per-source interval PATCH.
//!
//! Requires DATABASE_URL + PHLOGO_TEST_JOBS_DSN (disposable queue); skipped otherwise.
use std::time::Duration;

use sqlx::PgPool;
use uuid::Uuid;

async fn setup() -> Option<PgPool> {
    let dsn = std::env::var("DATABASE_URL").ok()?;
    let pool = database::connect(&dsn).await.expect("connect");
    database::migrate(&pool).await.expect("migrate");
    Some(pool)
}

fn admin_jwt() -> String {
    use jsonwebtoken::{encode, EncodingKey, Header};
    #[derive(serde::Serialize)]
    struct Claims {
        token_type: &'static str,
        exp: usize,
    }
    let secret = std::env::var("PHLOGO_AUTH_JWT_SECRET").unwrap_or_default();
    encode(
        &Header::default(),
        &Claims {
            token_type: "access",
            exp: (std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .unwrap()
                .as_secs()
                + 600) as usize,
        },
        &EncodingKey::from_secret(secret.as_bytes()),
    )
    .expect("jwt")
}

/// Raw POST with a caller-supplied content-type and byte body; returns (status, body).
async fn post_raw(
    addr: std::net::SocketAddr,
    method: &str,
    path: &str,
    bearer: Option<&str>,
    content_type: &str,
    body: &[u8],
) -> (u16, String) {
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    let mut stream = tokio::net::TcpStream::connect(addr).await.unwrap();
    let auth = bearer
        .map(|t| format!("Authorization: Bearer {t}\r\n"))
        .unwrap_or_default();
    let head = format!(
        "{method} {path} HTTP/1.1\r\nHost: {addr}\r\n{auth}content-type: {content_type}\r\ncontent-length: {}\r\nconnection: close\r\n\r\n",
        body.len()
    );
    stream.write_all(head.as_bytes()).await.unwrap();
    stream.write_all(body).await.unwrap();
    stream.flush().await.unwrap();
    let mut buf = vec![0u8; 65536];
    let n = tokio::time::timeout(Duration::from_secs(10), stream.read(&mut buf))
        .await
        .unwrap()
        .unwrap_or(0);
    let text = String::from_utf8_lossy(&buf[..n]).to_string();
    let status = text
        .split_whitespace()
        .nth(1)
        .and_then(|s| s.parse().ok())
        .unwrap_or(0);
    let body = text
        .split_once("\r\n\r\n")
        .map(|(_, b)| b.to_string())
        .unwrap_or_default();
    (status, body)
}

const BOUNDARY: &str = "----phlogoTestBoundary7MA4YWxk";

/// Build a multipart/form-data body with one file field.
fn multipart_body(filename: &str, file_bytes: &[u8]) -> Vec<u8> {
    let mut v = Vec::new();
    v.extend_from_slice(format!("--{BOUNDARY}\r\n").as_bytes());
    v.extend_from_slice(
        format!(
            "Content-Disposition: form-data; name=\"file\"; filename=\"{filename}\"\r\n\
             Content-Type: application/octet-stream\r\n\r\n"
        )
        .as_bytes(),
    );
    v.extend_from_slice(file_bytes);
    v.extend_from_slice(format!("\r\n--{BOUNDARY}--\r\n").as_bytes());
    v
}

fn multipart_ct() -> String {
    format!("multipart/form-data; boundary={BOUNDARY}")
}

async fn serve(pool: &PgPool) -> std::net::SocketAddr {
    std::env::set_var("PHLOGO_AUTH_JWT_SECRET", "test-jwt-secret-m3");
    std::env::set_var("PHLOGO_DATABASE_JOBS_DSN", "postgres://x/x"); // unused by these routes
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let mut cfg = app_config::Config::default();
    cfg.auth.jwt_secret = "test-jwt-secret-m3".into();
    // Wire the test DB: Config::default() hard-codes a DSN that only matches the dev DB.
    if let Ok(dsn) = std::env::var("DATABASE_URL") {
        cfg.database.dsn = dsn;
    }
    let app = curse::router::build(cfg);
    tokio::spawn(async move {
        let _ = axum::serve(
            listener,
            app.into_make_service_with_connect_info::<std::net::SocketAddr>(),
        )
        .await;
    });
    let _ = pool;
    addr
}

#[tokio::test]
async fn upload_imports_file_and_dedups() {
    let Some(pool) = setup().await else {
        return;
    };
    let addr = serve(&pool).await;
    let token = admin_jwt();
    // A Clash-style YAML body (the parser detects it downstream; the upload endpoint
    // does not care about format, it just stores the text as type=content).
    let unique = Uuid::new_v4().simple().to_string();
    let yaml =
        format!("proxies:\n  - {{name: n-{unique}, type: ss, server: 1.2.3.4, port: 8388}}\n");

    // No token -> 401.
    let body = multipart_body("sub.yaml", yaml.as_bytes());
    let (status, _) = post_raw(
        addr,
        "POST",
        "/api/v1/sources/upload",
        None,
        &multipart_ct(),
        &body,
    )
    .await;
    assert_eq!(status, 401, "upload without auth must be 401");

    // AdminJWT -> 201 created, type=content, content == uploaded text.
    let body = multipart_body("sub.yaml", yaml.as_bytes());
    let (status, resp) = post_raw(
        addr,
        "POST",
        "/api/v1/sources/upload",
        Some(&token),
        &multipart_ct(),
        &body,
    )
    .await;
    assert_eq!(status, 201, "upload must create: {resp}");
    let v: serde_json::Value = serde_json::from_str(&resp).expect("json");
    assert_eq!(v["alreadyExisted"], false);
    assert_eq!(v["source"]["type"], "content");
    assert_eq!(v["source"]["content"], yaml.as_str());
    let src_id = v["id"].as_str().unwrap().to_string();

    // Same file again -> 200 dedup (already_existed true).
    let body = multipart_body("sub.yaml", yaml.as_bytes());
    let (status, resp2) = post_raw(
        addr,
        "POST",
        "/api/v1/sources/upload",
        Some(&token),
        &multipart_ct(),
        &body,
    )
    .await;
    assert_eq!(
        status, 200,
        "re-upload of identical content must dedup: {resp2}"
    );
    let v2: serde_json::Value = serde_json::from_str(&resp2).expect("json");
    assert_eq!(v2["alreadyExisted"], true);

    // Empty file -> 422.
    let body = multipart_body("empty.yaml", b"   \n");
    let (status, _) = post_raw(
        addr,
        "POST",
        "/api/v1/sources/upload",
        Some(&token),
        &multipart_ct(),
        &body,
    )
    .await;
    assert_eq!(status, 422, "empty upload must be rejected");

    // Non-UTF-8 -> 422.
    let body = multipart_body("bin.dat", &[0xff, 0xfe, 0x00, 0x01]);
    let (status, _) = post_raw(
        addr,
        "POST",
        "/api/v1/sources/upload",
        Some(&token),
        &multipart_ct(),
        &body,
    )
    .await;
    assert_eq!(status, 422, "non-UTF-8 upload must be rejected");

    // No file field at all -> 400.
    let body = multipart_body("", b""); // filename empty, but body still has a part
    let (status, _) = post_raw(
        addr,
        "POST",
        "/api/v1/sources/upload",
        Some(&token),
        &multipart_ct(),
        &body,
    )
    .await;
    // Either 422 (empty) is acceptable here; assert it is a client error, not a crash.
    assert!(
        (400..500).contains(&status),
        "a file-less/empty part must be a 4xx, got {status}"
    );

    // Cleanup.
    sqlx::query("DELETE FROM sources WHERE id=$1")
        .bind(Uuid::parse_str(&src_id).unwrap())
        .execute(&pool)
        .await
        .ok();
    sqlx::query("DELETE FROM sources WHERE content=$1 AND \"type\"='content'")
        .bind(&yaml)
        .execute(&pool)
        .await
        .ok();
}

#[tokio::test]
async fn patch_sets_and_clears_per_source_interval() {
    let Some(pool) = setup().await else {
        return;
    };
    let addr = serve(&pool).await;
    let token = admin_jwt();

    // Create via the JSON API with a unique content.
    let unique = Uuid::new_v4().simple().to_string();
    let content = format!("patch-src-{unique}");
    let json = format!(r#"{{"type":"content","identifier":"p","content":"{content}"}}"#);
    let (status, resp) = post_raw(
        addr,
        "POST",
        "/api/v1/sources",
        Some(&token),
        "application/json",
        json.as_bytes(),
    )
    .await;
    assert_eq!(status, 201, "create source: {resp}");
    let id = serde_json::from_str::<serde_json::Value>(&resp).unwrap()["id"]
        .as_str()
        .unwrap()
        .to_string();

    // PATCH interval_minutes=2 -> set.
    let (status, resp) = post_raw(
        addr,
        "PATCH",
        &format!("/api/v1/sources/{id}"),
        Some(&token),
        "application/json",
        br#"{"interval_minutes":2}"#,
    )
    .await;
    assert_eq!(status, 200, "patch set interval: {resp}");
    let v: serde_json::Value = serde_json::from_str(&resp).unwrap();
    assert_eq!(v["interval_minutes"], 2);

    // PATCH interval_minutes=0 -> clear (back to global/NULL).
    let (status, resp) = post_raw(
        addr,
        "PATCH",
        &format!("/api/v1/sources/{id}"),
        Some(&token),
        "application/json",
        br#"{"interval_minutes":0}"#,
    )
    .await;
    assert_eq!(status, 200, "patch clear interval: {resp}");
    let v: serde_json::Value = serde_json::from_str(&resp).unwrap();
    assert!(v["interval_minutes"].is_null(), "0 must clear to NULL: {v}");

    sqlx::query("DELETE FROM sources WHERE id=$1")
        .bind(Uuid::parse_str(&id).unwrap())
        .execute(&pool)
        .await
        .ok();
}
