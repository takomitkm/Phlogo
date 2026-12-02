//! M1b acceptance: `/sub/{token}.{fmt}` renders REAL nodes from sealed payloads.
//!
//! Requires DATABASE_URL (same gate as the other DB integration tests). The payload key
//! is the process-wide key, so seeding and rendering share it without any env setup.
use std::net::SocketAddr;
use std::time::Duration;

use app_config::Config;
use distribution::token::hash_token;
use sqlx::PgPool;
use uuid::Uuid;

async fn setup() -> Option<PgPool> {
    let dsn = std::env::var("DATABASE_URL").ok()?;
    let pool = database::connect(&dsn).await.expect("connect");
    database::migrate(&pool).await.expect("migrate");
    Some(pool)
}

async fn insert_node(pool: &PgPool, server: &str, secret: &str) {
    let node_id = Uuid::new_v4();
    // identity_hash is varchar(64): two 32-char simple uuids concatenated.
    let hash_part = Uuid::new_v4().simple().to_string();
    sqlx::query(
        "INSERT INTO nodes (id,identity_hash,fingerprint_version,protocol,server,port,\
         first_seen_at,last_seen_at,created_at,updated_at,membership,raw_config_reference) \
         VALUES ($1,$2,1,'trojan',$3,443,now(),now(),now(),now(),'Linked','')",
    )
    .bind(node_id)
    .bind(format!("{hash_part}{hash_part}"))
    .bind(server)
    .execute(pool)
    .await
    .expect("insert node");

    let payload =
        format!(r#"{{"type":"trojan","server":"{server}","port":443,"password":"{secret}"}}"#);
    let sealed = payload_crypto::global()
        .seal(
            &payload_crypto::aad_for(&node_id.to_string()),
            payload.as_bytes(),
        )
        .expect("seal");
    sqlx::query(
        "INSERT INTO node_payloads (node_id,key_version,nonce,ciphertext,updated_at) \
         VALUES ($1,$2,$3,$4,now())",
    )
    .bind(node_id)
    .bind(sealed.key_version)
    .bind(sealed.nonce.to_vec())
    .bind(sealed.ciphertext)
    .execute(pool)
    .await
    .expect("insert payload");

    sqlx::query(
        "INSERT INTO node_scores (node_id,checker_tag,score,components,version,calculated_at) \
         VALUES ($1,'default',0.95,'{}','ewma-v1',now())",
    )
    .bind(node_id)
    .execute(pool)
    .await
    .expect("insert score");

    // The profile's health bar gates on the node's ACTUAL health (node_status); seed
    // one alive row so the seeded node passes the default 'alive' bar.
    sqlx::query(
        "INSERT INTO node_status (node_id,checker_tag,health,last_checked_at) \
         VALUES ($1,'default','alive',now())",
    )
    .bind(node_id)
    .execute(pool)
    .await
    .expect("insert status");
}

async fn insert_profile_and_token(pool: &PgPool, filter_ast: &str) -> String {
    insert_profile_and_token_named(pool, "m1b-test", filter_ast).await
}

/// Same, but with a caller-chosen profile name. Tests that run in parallel must not
/// share a name: the cleanup statements delete by name and would drop a sibling's
/// profile (and, by cascade, its token) mid-run.
async fn insert_profile_and_token_named(pool: &PgPool, name: &str, filter_ast: &str) -> String {
    let profile_id = Uuid::new_v4();
    sqlx::query(
        "INSERT INTO subscription_profiles \
         (id,name,filter_ast,region,health,min_score,limit_count,order_strategy,preset,\
          output_format,naming_rule,enabled,version) \
         VALUES ($1,$2,$3::jsonb,NULL,'alive',0,200,'score_desc','all','yaml',NULL,true,1)",
    )
    .bind(profile_id)
    .bind(name)
    .bind(filter_ast)
    .execute(pool)
    .await
    .expect("insert profile");

    let token = format!("tok-{}", Uuid::new_v4());
    sqlx::query(
        "INSERT INTO subscription_tokens (id,profile_id,token_hash,status) \
         VALUES ($1,$2,$3,'active')",
    )
    .bind(Uuid::new_v4())
    .bind(profile_id)
    .bind(hash_token(&token, ""))
    .execute(pool)
    .await
    .expect("insert token");
    token
}

async fn spawn() -> SocketAddr {
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    // Point the server at the test's DB. Config::default() hard-codes a DSN that only
    // matches the dev database; on a fresh DB (CI) the server would otherwise read an
    // empty database and the render finds no nodes.
    let mut cfg = Config::default();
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
    addr
}

async fn get(addr: SocketAddr, path: &str) -> (u16, String) {
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    let mut stream = tokio::net::TcpStream::connect(addr).await.unwrap();
    let req = format!("GET {path} HTTP/1.1\r\nHost: {addr}\r\nconnection: close\r\n\r\n");
    stream.write_all(req.as_bytes()).await.unwrap();
    stream.flush().await.unwrap();
    let mut buf = vec![0u8; 262144];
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

/// Raw GET that returns the whole response, headers included (for header assertions).
async fn get_raw(addr: SocketAddr, path: &str) -> (u16, String) {
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    let mut stream = tokio::net::TcpStream::connect(addr).await.unwrap();
    let req = format!("GET {path} HTTP/1.1\r\nHost: {addr}\r\nconnection: close\r\n\r\n");
    stream.write_all(req.as_bytes()).await.unwrap();
    stream.flush().await.unwrap();
    let mut buf = vec![0u8; 262144];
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
    (status, text.to_lowercase())
}

/// Admin JWT for the management API (the same mint the other curse tests use).
fn admin_jwt(secret: &str) -> String {
    use jsonwebtoken::{encode, EncodingKey, Header};
    #[derive(serde::Serialize)]
    struct Claims {
        token_type: &'static str,
        exp: usize,
    }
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

/// PUT a format config through the ADMIN API (the real write path).
async fn put_format_config(addr: SocketAddr, jwt: &str, format: &str, body: &str) -> (u16, String) {
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    let mut stream = tokio::net::TcpStream::connect(addr).await.unwrap();
    let head = format!(
        "PUT /api/v1/format-configs/{format} HTTP/1.1\r\nHost: {addr}\r\n\
         Authorization: Bearer {jwt}\r\ncontent-type: application/json\r\n\
         content-length: {}\r\nconnection: close\r\n\r\n",
        body.len()
    );
    stream.write_all(head.as_bytes()).await.unwrap();
    stream.write_all(body.as_bytes()).await.unwrap();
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

/// Server with an admin JWT secret, so the management API is reachable.
async fn spawn_admin() -> (SocketAddr, String) {
    const JWT_SECRET: &str = "test-jwt-secret-card03";
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let mut cfg = Config::default();
    cfg.auth.jwt_secret = JWT_SECRET.into();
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
    (addr, admin_jwt(JWT_SECRET))
}

/// Every /sub response — success AND failure — must carry `Cache-Control: no-store`
/// (S64 review finding #1; real-header assertion demanded by the S68 ruling).
#[tokio::test]
async fn every_sub_response_is_no_store() {
    let Some(pool) = setup().await else {
        return;
    };
    insert_node(&pool, "nocache.example", "pw").await;
    let token = insert_profile_and_token(&pool, r#"{"operator":"and","conditions":[]}"#).await;
    let addr = spawn().await;

    for path in [
        format!("/sub/{token}.yaml"),
        format!("/sub/{token}.json"),
        format!("/sub/{token}.base64"),
        // failure shapes: bad format, unknown token
        "/sub/not-a-token.bogus".to_string(),
        "/sub/definitely-unknown-token.yaml".to_string(),
    ] {
        let (status, raw) = get_raw(addr, &path).await;
        assert!(
            raw.contains("cache-control: no-store"),
            "{path} (status {status}) must carry Cache-Control: no-store; got:\n{raw}"
        );
    }

    sqlx::query("DELETE FROM nodes WHERE server='nocache.example'")
        .execute(&pool)
        .await
        .ok();
    sqlx::query("DELETE FROM subscription_profiles WHERE name='m1b-test'")
        .execute(&pool)
        .await
        .ok();
}

/// YAML and sing-box output must carry the real node, and the profile's AST must filter.
#[tokio::test]
async fn renders_real_nodes_and_applies_the_profile_filter() {
    const SECRET: &str = "TOP-SECRET-PW";
    let Some(pool) = setup().await else {
        return;
    };
    insert_node(&pool, "jp.example", SECRET).await;
    insert_node(&pool, "us.example", SECRET).await;
    let ast = r#"{"operator":"and","conditions":[{"field":"server","operator":"eq","value":"jp.example"}]}"#;
    let token = insert_profile_and_token(&pool, ast).await;

    let addr = spawn().await;

    let (status, yaml) = get(addr, &format!("/sub/{token}.yaml")).await;
    assert_eq!(status, 200, "yaml: {yaml}");
    assert!(yaml.contains("jp.example"), "real server missing: {yaml}");
    assert!(yaml.contains(SECRET), "real credential missing: {yaml}");
    assert!(
        !yaml.contains("us.example"),
        "profile AST not applied: {yaml}"
    );

    let (status, json) = get(addr, &format!("/sub/{token}.json")).await;
    assert_eq!(status, 200, "json: {json}");
    let v: serde_json::Value = serde_json::from_str(&json).expect("sing-box json");
    let outbounds = v["outbounds"].as_array().expect("outbounds");
    assert!(
        outbounds.iter().any(|o| o["server"] == "jp.example"),
        "sing-box outbound missing: {json}"
    );
    assert!(
        !outbounds.iter().any(|o| o["server"] == "us.example"),
        "profile AST not applied to json: {json}"
    );

    // base64 now carries a real share link (M1c).
    let (status, body) = get(addr, &format!("/sub/{token}.base64")).await;
    assert_eq!(status, 200, "base64: {body}");
    let decoded = {
        use base64::Engine;
        let raw = base64::engine::general_purpose::STANDARD
            .decode(body.trim())
            .expect("base64 body");
        String::from_utf8(raw).expect("utf8")
    };
    assert!(
        decoded.contains("trojan://") && decoded.contains("jp.example:443"),
        "real URI missing: {decoded}"
    );
    assert!(
        !decoded.contains("us.example"),
        "profile AST not applied: {decoded}"
    );
    assert!(
        decoded.contains(SECRET),
        "credential missing from URI: {decoded}"
    );

    // Revoked token -> 401.
    sqlx::query(
        "UPDATE subscription_tokens SET status='revoked', revoked_at=now() WHERE token_hash=$1",
    )
    .bind(hash_token(&token, ""))
    .execute(&pool)
    .await
    .expect("revoke");
    let (status, _) = get(addr, &format!("/sub/{token}.yaml")).await;
    assert_eq!(status, 401, "revoked token must be rejected");

    // Clean up the fixtures so they never leak into other subscriptions on the dev DB.
    sqlx::query("DELETE FROM nodes WHERE server IN ('jp.example','us.example')")
        .execute(&pool)
        .await
        .ok();
    sqlx::query("DELETE FROM subscription_profiles WHERE name='m1b-test'")
        .execute(&pool)
        .await
        .ok();
}

/// A node whose health is below the profile bar must be excluded even though its
/// payload, score and AST conditions all match.
#[tokio::test]
async fn profile_health_bar_excludes_unhealthy_nodes() {
    let Some(pool) = setup().await else {
        return;
    };
    insert_node(&pool, "healthy.example", "pw").await;
    let dead_id = Uuid::new_v4();
    let hash_part = Uuid::new_v4().simple().to_string();
    sqlx::query(
        "INSERT INTO nodes (id,identity_hash,fingerprint_version,protocol,server,port,\
         first_seen_at,last_seen_at,created_at,updated_at,membership,raw_config_reference) \
         VALUES ($1,$2,1,'trojan','dead.example',443,now(),now(),now(),now(),'Linked','')",
    )
    .bind(dead_id)
    .bind(format!("{hash_part}{hash_part}"))
    .execute(&pool)
    .await
    .expect("insert dead node");
    let payload = r#"{"type":"trojan","server":"dead.example","port":443,"password":"pw"}"#;
    let sealed = payload_crypto::global()
        .seal(
            &payload_crypto::aad_for(&dead_id.to_string()),
            payload.as_bytes(),
        )
        .expect("seal");
    sqlx::query(
        "INSERT INTO node_payloads (node_id,key_version,nonce,ciphertext,updated_at) \
         VALUES ($1,$2,$3,$4,now())",
    )
    .bind(dead_id)
    .bind(sealed.key_version)
    .bind(sealed.nonce.to_vec())
    .bind(sealed.ciphertext)
    .execute(&pool)
    .await
    .expect("insert payload");
    sqlx::query(
        "INSERT INTO node_scores (node_id,checker_tag,score,components,version,calculated_at) \
         VALUES ($1,'default',0.95,'{}','ewma-v1',now())",
    )
    .bind(dead_id)
    .execute(&pool)
    .await
    .expect("insert score");
    sqlx::query(
        "INSERT INTO node_status (node_id,checker_tag,health,last_checked_at) \
         VALUES ($1,'default','dead',now())",
    )
    .bind(dead_id)
    .execute(&pool)
    .await
    .expect("insert dead status");

    let token = insert_profile_and_token(&pool, r#"{"operator":"and","conditions":[]}"#).await; // empty AST: only the bar filters
    let addr = spawn().await;
    let (status, yaml) = get(addr, &format!("/sub/{token}.yaml")).await;
    assert_eq!(status, 200, "yaml: {yaml}");
    assert!(yaml.contains("healthy.example"), "healthy node in: {yaml}");
    assert!(
        !yaml.contains("dead.example"),
        "dead node must be excluded: {yaml}"
    );

    sqlx::query("DELETE FROM nodes WHERE server IN ('healthy.example','dead.example')")
        .execute(&pool)
        .await
        .ok();
    sqlx::query("DELETE FROM subscription_profiles WHERE name='m1b-test'")
        .execute(&pool)
        .await
        .ok();
}

/// Task card 03: the SAVED per-format templates / separator must reach the
/// subscription output, and an invalid admin update must not overwrite anything.
#[tokio::test]
async fn saved_format_configs_reach_the_subscription_output() {
    let Some(pool) = setup().await else {
        return;
    };
    insert_node(&pool, "cfg.example", "pw").await;
    // A second node so the base64 separator is observable between two share links.
    insert_node(&pool, "cfg2.example", "pw").await;
    let token = insert_profile_and_token_named(
        &pool,
        "card03-test",
        r#"{"operator":"and","conditions":[]}"#,
    )
    .await;
    let (addr, jwt) = spawn_admin().await;

    // ---- 1) Unconfigured: the built-in defaults are used. ----
    sqlx::query("DELETE FROM format_configs WHERE format IN ('clash','singbox','base64')")
        .execute(&pool)
        .await
        .expect("clear format configs");

    let (status, yaml) = get(addr, &format!("/sub/{token}.yaml")).await;
    assert_eq!(status, 200, "yaml: {yaml}");
    assert!(
        yaml.contains("AUTO") && yaml.contains("FALLBACK"),
        "default clash template expected: {yaml}"
    );
    assert!(yaml.contains("cfg.example"), "node missing: {yaml}");

    let (status, json) = get(addr, &format!("/sub/{token}.json")).await;
    assert_eq!(status, 200, "json: {json}");
    let v: serde_json::Value = serde_json::from_str(&json).expect("sing-box json");
    assert!(
        v["outbounds"]
            .as_array()
            .expect("outbounds")
            .iter()
            .any(|o| o["tag"] == "SELECT"),
        "default sing-box template expected: {json}"
    );

    let (status, body) = get(addr, &format!("/sub/{token}.base64")).await;
    assert_eq!(status, 200, "base64: {body}");
    let decoded = decode_base64(&body);
    assert!(
        decoded.contains("cfg.example:443"),
        "default base64 output expected: {decoded}"
    );
    assert!(
        !decoded.contains(" ;; "),
        "no custom separator when unconfigured: {decoded}"
    );

    // ---- 2) Write the custom configs through the ADMIN API. ----
    let clash_template = r#"mixed-port: 7890
mode: rule
proxies: []
proxy-groups:
  - name: CUSTOM-GROUP
    type: select
    proxies: []
rules:
  - MATCH,CUSTOM-GROUP
"#;
    let clash_body = serde_json::json!({ "config": { "template": clash_template } }).to_string();
    let (status, body) = put_format_config(addr, &jwt, "clash", &clash_body).await;
    assert_eq!(status, 200, "clash config rejected: {body}");

    let singbox_template = r#"{
  "log": {"level": "info"},
  "outbounds": [
    {"type": "selector", "tag": "CUSTOM-SELECTOR", "outbounds": []},
    {"type": "direct", "tag": "direct"}
  ],
  "route": {"final": "CUSTOM-SELECTOR"}
}"#;
    let singbox_body =
        serde_json::json!({ "config": { "template": singbox_template } }).to_string();
    let (status, body) = put_format_config(addr, &jwt, "singbox", &singbox_body).await;
    assert_eq!(status, 200, "singbox config rejected: {body}");

    let base64_body = serde_json::json!({ "config": { "separator": " ;; " } }).to_string();
    let (status, body) = put_format_config(addr, &jwt, "base64", &base64_body).await;
    assert_eq!(status, 200, "base64 config rejected: {body}");

    // ---- 3) The saved templates must be used by /sub. ----
    let (status, yaml) = get(addr, &format!("/sub/{token}.yaml")).await;
    assert_eq!(status, 200, "yaml: {yaml}");
    let doc: serde_yaml::Value = serde_yaml::from_str(&yaml).expect("yaml doc");
    let groups = doc["proxy-groups"].as_sequence().expect("proxy-groups");
    assert_eq!(groups.len(), 1, "custom group only: {yaml}");
    assert_eq!(
        groups[0]["name"].as_str(),
        Some("CUSTOM-GROUP"),
        "custom clash group must survive: {yaml}"
    );
    let members = groups[0]["proxies"].as_sequence().expect("group members");
    assert!(
        !members.is_empty(),
        "custom group must contain the selected node: {yaml}"
    );
    let servers: Vec<&str> = doc["proxies"]
        .as_sequence()
        .expect("proxies")
        .iter()
        .filter_map(|p| p["server"].as_str())
        .collect();
    assert!(
        servers.contains(&"cfg.example"),
        "selected node missing from custom template output: {yaml}"
    );
    assert!(
        !yaml.contains("FALLBACK") && !yaml.contains("AUTO"),
        "default groups must be replaced: {yaml}"
    );

    let (status, json) = get(addr, &format!("/sub/{token}.json")).await;
    assert_eq!(status, 200, "json: {json}");
    let v: serde_json::Value = serde_json::from_str(&json).expect("sing-box json");
    let outbounds = v["outbounds"].as_array().expect("outbounds");
    let selectors = outbounds
        .iter()
        .filter(|o| o["type"] == "selector")
        .collect::<Vec<_>>();
    assert_eq!(selectors.len(), 1, "custom selector only: {json}");
    assert_eq!(
        selectors[0]["tag"].as_str(),
        Some("CUSTOM-SELECTOR"),
        "custom sing-box selector must survive: {json}"
    );
    let tags = selectors[0]["outbounds"].as_array().expect("selector tags");
    assert!(
        !tags.is_empty(),
        "custom selector must contain the selected node: {json}"
    );
    assert!(
        outbounds.iter().any(|o| o["server"] == "cfg.example"),
        "selected node missing from custom sing-box output: {json}"
    );

    let (status, body) = get(addr, &format!("/sub/{token}.base64")).await;
    assert_eq!(status, 200, "base64: {body}");
    let decoded = decode_base64(&body);
    assert!(
        decoded.contains(" ;; "),
        "custom separator must be used: {decoded}"
    );
    assert!(
        decoded.contains("cfg.example:443"),
        "selected node missing from base64: {decoded}"
    );

    // ---- 4) An invalid update is rejected with 400 and changes nothing. ----
    let bad_body = serde_json::json!({ "config": { "template": "not: [valid" } }).to_string();
    let (status, body) = put_format_config(addr, &jwt, "clash", &bad_body).await;
    assert_eq!(
        status, 400,
        "invalid clash template must be rejected: {body}"
    );
    let bad_body =
        serde_json::json!({ "config": { "template": "{\"no\":\"outbounds\"}" } }).to_string();
    let (status, body) = put_format_config(addr, &jwt, "singbox", &bad_body).await;
    assert_eq!(
        status, 400,
        "invalid singbox template must be rejected: {body}"
    );
    let bad_body = serde_json::json!({ "config": { "separator": 42 } }).to_string();
    let (status, body) = put_format_config(addr, &jwt, "base64", &bad_body).await;
    assert_eq!(status, 400, "invalid separator must be rejected: {body}");

    // The previous (valid) configs must still be in effect.
    let (status, yaml) = get(addr, &format!("/sub/{token}.yaml")).await;
    assert_eq!(status, 200, "yaml: {yaml}");
    assert!(
        yaml.contains("CUSTOM-GROUP"),
        "invalid update must not overwrite the stored template: {yaml}"
    );
    let (status, body) = get(addr, &format!("/sub/{token}.base64")).await;
    assert_eq!(status, 200, "base64: {body}");
    let decoded = decode_base64(&body);
    assert!(
        decoded.contains(" ;; "),
        "invalid update must not overwrite the stored separator: {decoded}"
    );

    // ---- 5) Clean up: drop the stored overrides and the fixtures. ----
    sqlx::query("DELETE FROM format_configs WHERE format IN ('clash','singbox','base64')")
        .execute(&pool)
        .await
        .ok();
    sqlx::query("DELETE FROM nodes WHERE server IN ('cfg.example','cfg2.example')")
        .execute(&pool)
        .await
        .ok();
    sqlx::query("DELETE FROM subscription_profiles WHERE name='card03-test'")
        .execute(&pool)
        .await
        .ok();
}

/// Decode a base64 subscription body into its plain text.
fn decode_base64(body: &str) -> String {
    use base64::Engine;
    let raw = base64::engine::general_purpose::STANDARD
        .decode(body.trim())
        .expect("base64 body");
    String::from_utf8(raw).expect("utf8")
}

/// Task card 11: a DB error in the format-config lookup must surface as HTTP 500,
/// never as "no override" with the embedded default template.
///
/// The failure is induced with a committed `ALTER TABLE ... RENAME`, which every
/// connection in the server's pool sees. `HiddenFormatConfigs` restores the name
/// in Drop even when an assertion unwinds. The test runner for this card starts
/// a throwaway PostgreSQL cluster and points DATABASE_URL at it, so the DDL can
/// never touch a shared deployment.
struct HiddenFormatConfigs<'a> {
    pool: &'a PgPool,
    hidden: bool,
}

const HIDDEN_TABLE: &str = "format_configs_card11_hidden";

impl<'a> HiddenFormatConfigs<'a> {
    async fn hide(pool: &'a PgPool) -> Self {
        sqlx::query("ALTER TABLE format_configs RENAME TO format_configs_card11_hidden")
            .execute(pool)
            .await
            .expect("hide format_configs");
        Self { pool, hidden: true }
    }

    async fn restore(&mut self) {
        if self.hidden {
            let sql = format!("ALTER TABLE {HIDDEN_TABLE} RENAME TO format_configs");
            sqlx::query(&sql)
                .execute(self.pool)
                .await
                .expect("restore format_configs");
            self.hidden = false;
        }
    }
}

impl Drop for HiddenFormatConfigs<'_> {
    fn drop(&mut self) {
        if !self.hidden {
            return;
        }
        let pool = self.pool.clone();
        // Drop cannot await. The multi_thread runtime lets block_in_place drive
        // the restore to completion here, including while the test unwinds.
        tokio::task::block_in_place(|| {
            tokio::runtime::Handle::current().block_on(async move {
                let sql = format!("ALTER TABLE {HIDDEN_TABLE} RENAME TO format_configs");
                sqlx::query(&sql)
                    .execute(&pool)
                    .await
                    .expect("restore format_configs in Drop");
            })
        });
        self.hidden = false;
    }
}

/// Proves a database failure on the format-config path is NOT swallowed as
/// "no override": the response is a 500 error, and restoring the table brings
/// the very same request back to 200.
#[tokio::test(flavor = "multi_thread")]
async fn db_failure_in_format_config_is_500_not_no_override() {
    const SECRET: &str = "CARD11-PW";
    let Some(pool) = setup().await else {
        return;
    };
    insert_node(&pool, "card11.example", SECRET).await;
    let token = insert_profile_and_token_named(
        &pool,
        "card11-test",
        r#"{"operator":"and","conditions":[]}"#,
    )
    .await;
    let addr = spawn().await;
    let url = format!("/sub/{token}.yaml");

    // 1) Baseline: the fixture really does render with the embedded default.
    let (status, baseline) = get(addr, &url).await;
    assert_eq!(status, 200, "baseline: {baseline}");
    assert!(
        baseline.contains("FALLBACK"),
        "baseline must use the default clash template: {baseline}"
    );
    assert!(
        baseline.contains("card11.example"),
        "baseline must contain the seeded node: {baseline}"
    );

    // 2) Hide the table: the next SELECT on format_configs fails in the DB
    // (PostgreSQL invalidates cached plans after DDL), so render_config -> Err.
    {
        let mut hidden = HiddenFormatConfigs::hide(&pool).await;
        let (status, body) = get(addr, &url).await;
        assert_eq!(status, 500, "DB failure must be HTTP 500: {body}");
        assert!(
            body.contains("format config"),
            "the 500 must come from the format-config lookup: {body}"
        );
        assert!(
            !body.contains("FALLBACK")
                && !body.contains("AUTO")
                && !body.contains("card11.example"),
            "DB failure must not fall back to the default template: {body}"
        );

        let (raw_status, raw) = get_raw(addr, &url).await;
        assert_eq!(raw_status, 500, "failure must stay a 500: {raw}");
        assert!(
            raw.contains("cache-control: no-store"),
            "failure must carry Cache-Control: no-store: {raw}"
        );

        // 3) Restore inline (the guard becomes a no-op) before asserting the
        // post-restore behaviour; the guard is the panic/unwind safety net.
        hidden.restore().await;
    }

    let (status, restored) = get(addr, &url).await;
    assert_eq!(status, 200, "after restore: {restored}");
    assert!(
        restored.contains("card11.example"),
        "seeded node must render again: {restored}"
    );

    // 4) Clean up fixtures, same style as the other tests in this file.
    sqlx::query("DELETE FROM nodes WHERE server='card11.example'")
        .execute(&pool)
        .await
        .ok();
    sqlx::query("DELETE FROM subscription_profiles WHERE name='card11-test'")
        .execute(&pool)
        .await
        .ok();
}

/// The guard must restore the table from Drop alone: that is the safety net if
/// an assertion in the failure test panics before its inline restore.
#[tokio::test(flavor = "multi_thread")]
async fn hidden_format_configs_guard_restores_from_drop() {
    let Some(pool) = setup().await else {
        return;
    };
    {
        let _hidden = HiddenFormatConfigs::hide(&pool).await;
        let present: Option<String> =
            sqlx::query_scalar("SELECT to_regclass('format_configs')::text")
                .fetch_one(&pool)
                .await
                .expect("regclass while hidden");
        assert!(
            present.is_none(),
            "format_configs must be hidden while the guard is alive"
        );
    }
    let present: Option<String> = sqlx::query_scalar("SELECT to_regclass('format_configs')::text")
        .fetch_one(&pool)
        .await
        .expect("regclass after drop");
    assert!(
        present.is_some(),
        "HiddenFormatConfigs::drop must put format_configs back"
    );
}
