//! Source handlers (mirrors `internal/api/handler/source.go`). Dedup hit -> 200, new -> 201.
use axum::{
    extract::{Multipart, Path, State},
    http::StatusCode,
    response::{IntoResponse, Response},
    Json,
};
use database::SourceRow;
use serde::{Deserialize, Serialize};
use uuid::Uuid;

use crate::state::AppState;

/// Max accepted upload size for `POST /sources/upload` (10 MiB). A subscription file
/// (Clash YAML / sing-box JSON / base64 link list) is far smaller than this in practice.
pub const MAX_UPLOAD_BYTES: usize = 10 * 1024 * 1024;

#[derive(Debug, Deserialize)]
pub struct CreateSourceReq {
    #[serde(rename = "type")]
    pub source_type: String,
    #[serde(default)]
    pub identifier: String,
    #[serde(default)]
    pub info: String,
    pub content: String,
}

#[derive(Debug, Deserialize)]
pub struct PatchSourceReq {
    pub status: Option<String>,
    pub identifier: Option<String>,
    pub info: Option<String>,
    pub content: Option<String>,
    /// Per-source fetch cadence in minutes. Omit = unchanged; 0 = clear (use global).
    #[serde(default)]
    pub interval_minutes: Option<i32>,
}

#[derive(Debug, Serialize)]
pub struct SourceView {
    pub id: Uuid,
    #[serde(rename = "type")]
    pub source_type: String,
    pub identifier: String,
    pub info: String,
    pub content: String,
    pub status: String,
    pub ignore_dead: bool,
    pub fetch_policy: String,
    /// Effective per-source cadence override (NULL = use global fetch_interval_minutes).
    pub interval_minutes: Option<i32>,
    pub last_fetched_at: Option<chrono::DateTime<chrono::Utc>>,
}

impl From<SourceRow> for SourceView {
    fn from(r: SourceRow) -> Self {
        Self {
            id: r.id,
            source_type: r.source_type,
            identifier: r.identifier,
            info: r.info,
            content: r.content,
            status: r.status,
            ignore_dead: r.ignore_dead,
            fetch_policy: r.fetch_policy,
            interval_minutes: r.interval_minutes,
            last_fetched_at: r.last_fetched_at,
        }
    }
}

#[derive(Debug, Serialize)]
pub struct CreateSourceResp {
    pub id: Uuid,
    #[serde(rename = "alreadyExisted")]
    pub already_existed: bool,
    pub source: Option<SourceView>,
}

fn err500(e: impl std::fmt::Display) -> Response {
    (StatusCode::INTERNAL_SERVER_ERROR, format!("{e}")).into_response()
}

#[allow(clippy::result_large_err)]
fn parse_id(s: &str) -> Result<Uuid, Response> {
    Uuid::parse_str(s).map_err(|_| (StatusCode::BAD_REQUEST, "invalid uuid").into_response())
}

pub async fn create(State(st): State<AppState>, Json(req): Json<CreateSourceReq>) -> Response {
    match st
        .sources
        .create(&req.source_type, &req.identifier, &req.info, &req.content)
        .await
    {
        Ok(c) => {
            let view = st
                .sources
                .get(c.id)
                .await
                .ok()
                .flatten()
                .map(SourceView::from);
            let code = if c.already_existed {
                StatusCode::OK
            } else {
                StatusCode::CREATED
            };
            (
                code,
                Json(CreateSourceResp {
                    id: c.id,
                    already_existed: c.already_existed,
                    source: view,
                }),
            )
                .into_response()
        }
        Err(e) => err500(e),
    }
}

pub async fn list(State(st): State<AppState>) -> Response {
    match st.sources.list().await {
        Ok(rows) => {
            let v: Vec<SourceView> = rows.into_iter().map(SourceView::from).collect();
            Json(v).into_response()
        }
        Err(e) => err500(e),
    }
}

pub async fn get(State(st): State<AppState>, Path(id): Path<String>) -> Response {
    let id = match parse_id(&id) {
        Ok(id) => id,
        Err(r) => return r,
    };
    match st.sources.get(id).await {
        Ok(Some(row)) => Json(SourceView::from(row)).into_response(),
        Ok(None) => StatusCode::NOT_FOUND.into_response(),
        Err(e) => err500(e),
    }
}

pub async fn patch_source(
    State(st): State<AppState>,
    Path(id): Path<String>,
    Json(req): Json<PatchSourceReq>,
) -> Response {
    let id = match parse_id(&id) {
        Ok(id) => id,
        Err(r) => return r,
    };
    match st
        .sources
        .update(
            id,
            req.status.as_deref(),
            req.identifier.as_deref(),
            req.info.as_deref(),
            req.content.as_deref(),
            req.interval_minutes,
        )
        .await
    {
        Ok(Some(row)) => Json(SourceView::from(row)).into_response(),
        Ok(None) => StatusCode::NOT_FOUND.into_response(),
        Err(e) => err500(e),
    }
}

pub async fn delete(State(st): State<AppState>, Path(id): Path<String>) -> Response {
    let id = match parse_id(&id) {
        Ok(id) => id,
        Err(r) => return r,
    };
    match st.sources.delete(id).await {
        Ok(true) => StatusCode::NO_CONTENT.into_response(),
        Ok(false) => StatusCode::NOT_FOUND.into_response(),
        Err(e) => err500(e),
    }
}

pub async fn set_ignore_dead(State(st): State<AppState>, Path(id): Path<String>) -> Response {
    let id = match parse_id(&id) {
        Ok(id) => id,
        Err(r) => return r,
    };
    match st.sources.set_ignore_dead(id, true).await {
        Ok(true) => StatusCode::OK.into_response(),
        Ok(false) => StatusCode::NOT_FOUND.into_response(),
        Err(e) => err500(e),
    }
}

pub async fn nodes(State(st): State<AppState>, Path(id): Path<String>) -> Response {
    let id = match parse_id(&id) {
        Ok(id) => id,
        Err(r) => return r,
    };
    match st.sources.nodes_of_source(id).await {
        Ok(rows) => {
            let v: Vec<super::node::NodeView> =
                rows.into_iter().map(super::node::NodeView::from).collect();
            Json(v).into_response()
        }
        Err(e) => err500(e),
    }
}

/// `POST /sources/upload` — multipart file upload, equivalent to
/// `POST /sources` with `type="content"` and the file body as `content`.
///
/// Why a separate endpoint: the regular create API takes JSON, so a caller wanting to
/// import a Clash Verge / sing-box / base64 file had to read it and inline megabytes
/// into a JSON string. This accepts the file directly (`multipart/form-data`, field
/// name `file`, any filename). The format (Clash YAML / sing-box JSON / URI list /
/// base64) is auto-detected downstream by `parse_subscription`, so no type hint here.
///
/// Auth: AdminJWT only (it falls through the ServiceBearer whitelist — that list is
/// deliberately just `POST /sources` and `POST /fetch/trigger`).
pub async fn upload(State(st): State<AppState>, mut multipart: Multipart) -> Response {
    let mut filename = String::new();
    let mut data: Option<Vec<u8>> = None;
    loop {
        match multipart.next_field().await {
            Ok(Some(field)) => {
                // Capture filename/name BEFORE consuming the field with `bytes()`.
                let is_file = field.name() == Some("file");
                let has_filename = field.file_name().is_some();
                if let Some(fname) = field.file_name() {
                    if filename.is_empty() {
                        filename = fname.to_string();
                    }
                }
                // Take only the FIRST file-ish field (named "file", or carrying a
                // filename); ignore extra text fields and later duplicates.
                if data.is_none() && (is_file || has_filename) {
                    match field.bytes().await {
                        Ok(b) => data = Some(b.to_vec()),
                        Err(e) => {
                            return (StatusCode::BAD_REQUEST, format!("read field: {e}"))
                                .into_response()
                        }
                    }
                }
            }
            Ok(None) => break,
            Err(e) => {
                return (StatusCode::BAD_REQUEST, format!("malformed multipart: {e}"))
                    .into_response()
            }
        }
    }
    let Some(bytes) = data else {
        return (
            StatusCode::BAD_REQUEST,
            "no file field in the multipart body (expected field name 'file')",
        )
            .into_response();
    };
    if bytes.len() > MAX_UPLOAD_BYTES {
        return (
            StatusCode::PAYLOAD_TOO_LARGE,
            format!(
                "file exceeds the {MAX_UPLOAD_BYTES}-byte cap (got {})",
                bytes.len()
            ),
        )
            .into_response();
    }
    let text = match String::from_utf8(bytes) {
        Ok(s) => s,
        Err(_) => {
            return (
                StatusCode::UNPROCESSABLE_ENTITY,
                "uploaded file is not valid UTF-8 text",
            )
                .into_response()
        }
    };
    if text.trim().is_empty() {
        return (StatusCode::UNPROCESSABLE_ENTITY, "uploaded file is empty").into_response();
    }
    let identifier = if filename.is_empty() {
        "upload".to_string()
    } else {
        filename
    };
    match st
        .sources
        .create("content", &identifier, "upload", &text)
        .await
    {
        Ok(c) => {
            let view = st
                .sources
                .get(c.id)
                .await
                .ok()
                .flatten()
                .map(SourceView::from);
            let code = if c.already_existed {
                StatusCode::OK
            } else {
                StatusCode::CREATED
            };
            (
                code,
                Json(CreateSourceResp {
                    id: c.id,
                    already_existed: c.already_existed,
                    source: view,
                }),
            )
                .into_response()
        }
        Err(e) => err500(e),
    }
}
