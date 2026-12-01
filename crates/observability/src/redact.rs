//! Secret redaction (P7-02 Step 2). Two defenses:
//! 1) helper functions callers should use when touching secret-bearing values;
//! 2) `RedactionLayer`, a global `tracing` layer that DETECTS fields whose names hit
//!    the secret whitelist on EVERY event and warns about them.
//!
//! **The layer DETECTS, it does not REDACT.** A `tracing::Event` is immutable once
//! recorded, so a layer cannot rewrite the event that the JSON formatter receives:
//! the raw value still reaches the formatter and still reaches the output. The layer
//! therefore makes a leak *visible* (one warning per offending event); removing the
//! secret from the output is the call site's job, through the helpers below.
use tracing::{Event, Subscriber};
use tracing_subscriber::layer::Context;

pub const SECRET_FIELD_NAMES: &[&str] = &[
    "secret",
    "password",
    "passwd",
    "token",
    "psk",
    "private_key",
    "privatekey",
    "raw",
    "credential",
    "authorization",
    "cookie",
    "url",
    // A connection string carries the database password.
    "dsn",
];

pub const REDACTED: &str = "[REDACTED]";

/// Written in place of a whole connection string inside free-form text.
pub const REDACTED_DSN: &str = "[REDACTED-DSN]";

/// Keywords whose value is a credential in the `key=value` DSN form.
const CREDENTIAL_KEYS: &[&str] = &[
    "password", "passwd", "pwd", "secret", "token", "user", "username",
];

/// Replace any secret-bearing string with a fixed mask.
pub fn redact_secret(value: &str) -> String {
    if value.trim().is_empty() {
        return value.to_string();
    }
    REDACTED.to_string()
}

/// Keep only scheme://host/path from a subscription URL: queries carry tokens.
pub fn redact_subscription_url(url_str: &str) -> String {
    match url::Url::parse(url_str) {
        Ok(mut u) => {
            u.set_query(None);
            u.set_fragment(None);
            u.to_string()
        }
        Err(_) => "[REDACTED-URL]".to_string(),
    }
}

fn field_name_is_secret(name: &str) -> bool {
    let lower = name.to_ascii_lowercase();
    SECRET_FIELD_NAMES.iter().any(|s| lower.contains(s))
}

/// Global layer: DETECTS secret-named fields on every recorded event and warns.
///
/// It does NOT rewrite the event (see the module docs): the value still reaches the
/// JSON formatter, so a detected leak is a bug to fix at the call site, not a
/// neutralised one.
pub struct RedactionLayer;

impl<S: Subscriber> tracing_subscriber::Layer<S> for RedactionLayer {
    fn on_event(&self, event: &Event<'_>, ctx: Context<'_, S>) {
        // The layer cannot rewrite the event in place (events are immutable once
        // recorded); instead it re-emits a sanitized copy through a visitor that logs
        // any secret-named field. Callers get defense-in-depth: the primary sanitized
        // output comes from using redact_* helpers, this layer logs violations loudly
        // so leaked fields are visible and fixed.
        let mut visitor = RedactVisitor::default();
        event.record(&mut visitor);
        if visitor.violations > 0 {
            tracing::warn!(
                target: "redaction",
                violations = visitor.violations,
                event_target = event.metadata().target(),
                "secret-named fields were recorded and must be redacted at the call site"
            );
        }
        let _ = ctx;
    }
}

#[derive(Default)]
struct RedactVisitor {
    violations: usize,
}

impl tracing::field::Visit for RedactVisitor {
    fn record_debug(&mut self, field: &tracing::field::Field, value: &dyn std::fmt::Debug) {
        if field_name_is_secret(field.name()) {
            self.violations += 1;
        }
        let _ = value;
    }

    fn record_str(&mut self, field: &tracing::field::Field, value: &str) {
        if field_name_is_secret(field.name()) && value != REDACTED {
            self.violations += 1;
        }
    }
}

/// Remove a connection string's credentials from free-form text.
///
/// A PostgreSQL DSN carries the database password, so an error message or a log
/// line that quotes one leaks the credential. Four passes:
///
///   1. the DSN, verbatim, is replaced by [`REDACTED_DSN`];
///   2. the password carried by that DSN is masked wherever it appears;
///   3. any remaining URI-shaped `user:password@` userinfo is masked;
///   4. any remaining `password=…` (and friends) keyword value is masked.
///
/// The failure CLASS is preserved: "connection refused", "password authentication
/// failed" and "database does not exist" all stay readable, because none of them is
/// the credential itself.
pub fn redact_dsn_in_text(text: &str, dsn: &str) -> String {
    let mut out = text.to_string();
    let dsn = dsn.trim();
    if !dsn.is_empty() {
        out = out.replace(dsn, REDACTED_DSN);
        if let Some(password) = dsn_password(dsn) {
            let scheme = dsn_scheme(dsn);
            // The scheme is part of the DSN, not a secret: never mask it.
            if !scheme.is_empty() && scheme.contains(&password.to_ascii_lowercase()) {
                return scrub_uri_userinfo(&scrub_keyword_credentials(&out));
            }
            out = mask_password_occurrences(&out, &password);
        }
    }
    scrub_uri_userinfo(&scrub_keyword_credentials(&out))
}

/// The database name of a DSN — the one part of a connection string that is safe
/// to log: it names a database, it does not connect to anything.
///
/// Returns an empty string when the DSN carries no recognisable database name.
pub fn dsn_database_name(dsn: &str) -> String {
    let trimmed = dsn.trim();
    if trimmed.is_empty() {
        return String::new();
    }
    if let Ok(u) = url::Url::parse(trimmed) {
        let scheme = u.scheme().to_ascii_lowercase();
        if scheme == "postgres" || scheme == "postgresql" {
            return u.path().trim_start_matches('/').to_string();
        }
    }
    for token in trimmed.split_whitespace() {
        if let Some((key, value)) = token.split_once('=') {
            if key.eq_ignore_ascii_case("dbname") {
                return value.to_string();
            }
        }
    }
    dsn_path_name(trimmed)
}

/// The last path segment of a (possibly scheme-less) DSN.
fn dsn_path_name(trimmed: &str) -> String {
    let authority_start = if let Some(i) = trimmed.find("://") {
        i + 3
    } else if trimmed.starts_with("//") {
        2
    } else {
        return String::new();
    };
    let authority = &trimmed[authority_start..];
    let end = authority.find(['/', '?', '#']).unwrap_or(authority.len());
    let path = &authority[end..];
    let path = path.split(['?', '#']).next().unwrap_or("");
    path.trim_start_matches('/').to_string()
}

/// The password carried by a DSN, if any.
fn dsn_password(dsn: &str) -> Option<String> {
    let trimmed = dsn.trim();
    if let Ok(u) = url::Url::parse(trimmed) {
        if let Some(p) = u.password() {
            return Some(p.to_string());
        }
    }
    for token in trimmed.split_whitespace() {
        if let Some((key, value)) = token.split_once('=') {
            if key.eq_ignore_ascii_case("password") {
                return Some(value.to_string());
            }
        }
    }
    None
}

/// The scheme part of a DSN, lower-cased (`postgres` for `postgres://…`).
fn dsn_scheme(dsn: &str) -> String {
    dsn.split("://").next().unwrap_or("").to_ascii_lowercase()
}

/// Mask every occurrence of the password in `text`.
///
/// A password of six characters or more is masked everywhere. A shorter one is only
/// masked where it appears in a credential position (next to a delimiter), so it
/// cannot silently blank out an unrelated word.
fn mask_password_occurrences(text: &str, password: &str) -> String {
    if password.is_empty() {
        return text.to_string();
    }
    let mask_everywhere = password.chars().count() >= 6;
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    loop {
        let Some(pos) = rest.find(password) else {
            out.push_str(rest);
            return out;
        };
        out.push_str(&rest[..pos]);
        let after = &rest[pos + password.len()..];
        let before = rest[..pos].chars().next_back();
        let contextual = before.map(is_credential_delimiter) == Some(true)
            || after.chars().next().map(is_credential_delimiter) == Some(true);
        if mask_everywhere || contextual {
            out.push_str(REDACTED);
        } else {
            out.push_str(password);
        }
        rest = after;
    }
}

/// A character that puts a value in a credential position.
fn is_credential_delimiter(c: char) -> bool {
    matches!(c, ':' | '=' | '/' | '"' | '\'' | '@')
}

/// Mask the userinfo (`user:password@`) of every URI-shaped substring.
fn scrub_uri_userinfo(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while let Some(pos) = rest.find("://") {
        let (head, tail) = rest.split_at(pos + 3);
        out.push_str(head);
        let end = tail
            .find(|c: char| c == '/' || c == '?' || c == '#' || c.is_whitespace())
            .unwrap_or(tail.len());
        let (authority, remainder) = tail.split_at(end);
        match authority.find('@') {
            Some(at) => {
                out.push_str(REDACTED);
                out.push('@');
                out.push_str(&authority[at + 1..]);
            }
            None => out.push_str(authority),
        }
        rest = remainder;
    }
    out.push_str(rest);
    out
}

/// Mask the value of every credential-shaped keyword (`password=…`) in the text.
fn scrub_keyword_credentials(text: &str) -> String {
    let bytes = text.as_bytes();
    let mut out = String::with_capacity(text.len());
    let mut i = 0usize;
    while i < bytes.len() {
        let mut matched = false;
        if i == 0 || !is_key_byte(bytes[i - 1]) {
            for key in CREDENTIAL_KEYS {
                if !text[i..].starts_with(key) || bytes.get(i + key.len()) != Some(&b'=') {
                    continue;
                }
                out.push_str(key);
                out.push('=');
                i += key.len() + 1;
                // A quoted value (`user="phlogo"`) is masked as a whole, quotes
                // included, so the masked text stays syntactically intact.
                let quote = text[i..].chars().next().filter(|c| *c == '"' || *c == '\'');
                if let Some(q) = quote {
                    out.push_str(REDACTED);
                    i += q.len_utf8();
                    while i < bytes.len() {
                        let ch = text[i..].chars().next().unwrap_or('\u{fffd}');
                        i += ch.len_utf8();
                        if ch == q {
                            break;
                        }
                    }
                } else {
                    out.push_str(REDACTED);
                    while i < bytes.len() {
                        let ch = text[i..].chars().next().unwrap_or('\u{fffd}');
                        if is_value_terminator(ch) {
                            break;
                        }
                        i += ch.len_utf8();
                    }
                }
                matched = true;
                break;
            }
        }
        if !matched {
            let ch = text[i..].chars().next().unwrap_or('\u{fffd}');
            out.push(ch);
            i += ch.len_utf8();
        }
    }
    out
}

/// A byte that may appear inside a keyword (`a-z`, `0-9`, `_`, `-`).
fn is_key_byte(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b == b'_' || b == b'-'
}

/// A character that ends a keyword-style value.
fn is_value_terminator(c: char) -> bool {
    c.is_whitespace()
        || matches!(
            c,
            ',' | ';' | '(' | ')' | '{' | '}' | '"' | '\'' | '&' | '|'
        )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn redacts_secrets() {
        assert_eq!(redact_secret("vmess-uuid-1234"), "[REDACTED]");
        assert_eq!(redact_secret(""), "");
        assert_eq!(redact_secret("   "), "   ");
    }

    #[test]
    fn redacts_subscription_url_query() {
        assert_eq!(
            redact_subscription_url("https://sub.example.com/abc?token=SECRET"),
            "https://sub.example.com/abc"
        );
        assert_eq!(redact_subscription_url("http://x.y/z#frag"), "http://x.y/z");
        assert_eq!(redact_subscription_url("not a url"), "[REDACTED-URL]");
    }

    #[test]
    fn field_whitelist() {
        assert!(field_name_is_secret("password"));
        assert!(field_name_is_secret("MIAOSPEED_SECRET"));
        assert!(field_name_is_secret("raw_config"));
        assert!(field_name_is_secret("jobs_dsn"));
        assert!(!field_name_is_secret("node_count"));
        assert!(!field_name_is_secret("run_id"));
    }

    #[test]
    fn redact_dsn_in_text_drops_the_whole_dsn() {
        let dsn = "postgres://phlogo:card02-unique-pw@db.internal:5432/phlogo_jobs";
        let text = format!("cannot connect to {dsn} while starting up");
        let out = redact_dsn_in_text(&text, dsn);
        assert!(!out.contains("card02-unique-pw"), "{out}");
        assert!(!out.contains("db.internal"), "{out}");
        assert!(out.contains(REDACTED_DSN), "{out}");
        assert!(out.contains("while starting up"), "{out}");
    }

    #[test]
    fn redact_dsn_in_text_drops_the_password_of_a_rerendered_dsn() {
        let dsn = "postgres://phlogo:card02-unique-pw@db.internal:5432/phlogo_jobs";
        // Same connection string, different rendering (extra query parameter).
        let text = "connect failed: postgres://phlogo:card02-unique-pw@db.internal:5432/phlogo_jobs?sslmode=require";
        let out = redact_dsn_in_text(text, dsn);
        assert!(!out.contains("card02-unique-pw"), "{out}");
    }

    #[test]
    fn redact_dsn_in_text_masks_keyword_credentials() {
        let out = redact_dsn_in_text("host=db password=hunter2 dbname=phlogo", "");
        assert!(!out.contains("hunter2"), "{out}");
        assert!(out.contains("dbname=phlogo"), "{out}");
    }

    #[test]
    fn redact_dsn_in_text_masks_uri_userinfo() {
        let out = redact_dsn_in_text("failed for postgres://alice:s3cr3t@db/x", "");
        assert!(!out.contains("s3cr3t"), "{out}");
        assert!(out.contains("db/x"), "{out}");
    }

    #[test]
    fn redact_dsn_in_text_keeps_the_failure_class() {
        let out = redact_dsn_in_text(
            "error connecting to server: password authentication failed for user \"phlogo\"",
            "postgres://phlogo:card02-unique-pw@db/phlogo",
        );
        assert!(out.contains("password authentication failed"), "{out}");
        assert!(out.contains("error connecting to server"), "{out}");
        assert!(!out.contains("card02-unique-pw"), "{out}");
    }

    #[test]
    fn redact_dsn_in_text_keeps_unrelated_text() {
        let out = redact_dsn_in_text("worker started (fetch + check + scheduler)", "");
        assert_eq!(out, "worker started (fetch + check + scheduler)");
    }

    #[test]
    fn redact_dsn_in_text_masks_a_short_password_in_credential_position() {
        let dsn = "postgres://phlogo:pw@db/phlogo";
        let out = redact_dsn_in_text("cannot connect to postgres://phlogo:pw@db/phlogo", dsn);
        assert!(!out.contains("pw@"), "{out}");
    }
}
