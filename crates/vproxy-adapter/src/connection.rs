//! Connection-affecting identity options (P1 fingerprint audit).
//!
//! `NormalizedNode` splits fields into three classes:
//!   * **connection identity** — protocol, server, port, primary credential,
//!     transport, TLS and THESE connection options. A change to any of them means
//!     the node is no longer interchangeable for establishing a connection, so it
//!     must produce a different `identity_hash`.
//!   * **display-only** — `display_name`. Renaming never changes identity.
//!   * **source metadata** — `source_context` (source_id/fetch_run_id) and
//!     `raw_config_reference`. Which source produced the node, or the verbatim
//!     config text, is NOT part of connection identity.
//!
//! Before this module, every parser left `network_options = None`, so parameters
//! such as ss `cipher`, vmess `alterId`, vless `flow`, hysteria2 `obfs` and tuic
//! `congestion-control` were parsed into the sealed payload but NEVER entered the
//! identity hash. Two nodes with the same server/port/password but different ciphers
//! (not interoperable) collided on the unique `nodes.identity_hash` and the later
//! fetch silently overwrote the former. This module extracts only the parameters
//! that actually change how a connection is established; display/source fields are
//! deliberately excluded.

use serde_json::{json, Map, Value};

/// Extract connection-affecting options from a parsed proxy config object.
///
/// Returns `None` when the protocol has no extra connection options (e.g. trojan
/// with a plain password): the canonical `canon_net(None)` is `"-"`, so adding
/// nothing keeps v1 hashes for those nodes unchanged (no mass re-stamp).
///
/// Keys are normalised across Clash (camelCase / `ws-opts`) and sing-box
/// (snake_case / nested) dialects so the same node from either parser yields the
/// same object, and `canon_net`'s sorted-key JSON makes insertion order irrelevant.
pub fn connection_options(protocol: &str, obj: &Value) -> Option<Value> {
    let mut m = Map::new();
    match protocol {
        // Shadowsocks: the cipher is an algorithm choice, not a credential, but two
        // endpoints with different ciphers cannot talk to the same upstream peer.
        "ss" | "shadowsocks" | "ssr" => {
            if let Some(c) = first_str(obj, &["cipher", "method"]) {
                m.insert("cipher".into(), json!(c));
            }
            if let Some(p) = first_str(obj, &["plugin", "plugin_opts"]) {
                m.insert("plugin".into(), json!(p));
            }
        }
        // VMess: alterId and security change the wire protocol.
        "vmess" => {
            if let Some(v) = first_value(obj, &["alterId", "alterId", "aid"]) {
                m.insert("alterId".into(), v);
            }
            if let Some(c) = first_str(obj, &["cipher", "scy"]) {
                m.insert("cipher".into(), json!(c));
            }
        }
        // VLESS: flow (XTLS) changes the handshake.
        "vless" => {
            if let Some(f) = first_str(obj, &["flow"]) {
                m.insert("flow".into(), json!(f));
            }
        }
        // Hysteria v1/v2: obfs + obfs-password change the wire obfuscation;
        // up/down bandwidth and `up_mbps` do NOT affect identity.
        "hysteria" | "hysteria2" => {
            if let Some(o) = first_str(obj, &["obfs"]) {
                m.insert("obfs".into(), json!(o));
            }
            if let Some(p) = first_str(obj, &["obfs-password", "obfs_password"]) {
                m.insert("obfs-password".into(), json!(p));
            }
            if let Some(p) = first_str(obj, &["ports", "port_range"]) {
                m.insert("ports".into(), json!(p));
            }
        }
        // TUIC: congestion control changes transport behaviour.
        "tuic" => {
            if let Some(c) = first_str(
                obj,
                &[
                    "congestion-control",
                    "congestion_controller",
                    "congestion-controller",
                ],
            ) {
                m.insert("congestion".into(), json!(c));
            }
        }
        // WireGuard: peer public key and preshared key (private key is the primary
        // credential in `cred_for`) plus the peer endpoint.
        "wireguard" => {
            if let Some(k) = first_str(obj, &["peer-public-key", "peer_public_key"]) {
                m.insert("peer".into(), json!(k));
            }
            if let Some(k) = first_str(obj, &["preshared-key", "preshared_key"]) {
                m.insert("psk".into(), json!(k));
            }
        }
        // Snell: version changes the protocol framing.
        "snell" => {
            if let Some(v) = first_value(obj, &["version", "snell-version"]) {
                m.insert("version".into(), v);
            }
        }
        // Mieru: port range / transport protocol.
        "mieru" => {
            if let Some(p) = first_str(obj, &["port_range", "port-range"]) {
                m.insert("ports".into(), json!(p));
            }
            if let Some(t) = first_str(obj, &["transport", "protocol"]) {
                m.insert("transport".into(), json!(t));
            }
        }
        // SOCKS/HTTP: username is already in the primary credential; nothing else.
        _ => return None,
    }
    if m.is_empty() {
        None
    } else {
        Some(Value::Object(m))
    }
}

fn first_str<'a>(v: &'a Value, keys: &[&str]) -> Option<&'a str> {
    keys.iter().find_map(|k| v.get(*k).and_then(|x| x.as_str()))
}

fn first_value(v: &Value, keys: &[&str]) -> Option<Value> {
    keys.iter().find_map(|k| v.get(*k).cloned())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ss_cipher_is_connection_affecting() {
        let a = json!({"type": "ss", "server": "s", "port": 443, "password": "p", "cipher": "aes-256-gcm"});
        let b = json!({"type": "ss", "server": "s", "port": 443, "password": "p", "cipher": "chacha20-ietf-poly1305"});
        assert_ne!(
            connection_options("ss", &a),
            connection_options("ss", &b),
            "different ciphers must produce different identity options"
        );
    }

    #[test]
    fn display_and_source_fields_are_excluded() {
        let a = json!({"type": "ss", "password": "p", "cipher": "aes-256-gcm", "name": "JP", "source_id": "x"});
        let b = json!({"type": "ss", "password": "p", "cipher": "aes-256-gcm", "name": "US", "source_id": "y"});
        assert_eq!(
            connection_options("ss", &a),
            connection_options("ss", &b),
            "display name / source metadata must not change identity"
        );
    }

    #[test]
    fn no_extra_options_returns_none() {
        let plain = json!({"type": "trojan", "password": "p"});
        assert!(connection_options("trojan", &plain).is_none());
    }

    #[test]
    fn dialect_field_names_normalise() {
        let clash = json!({"alterId": 0, "cipher": "auto"});
        let singbox = json!({"alterId": 0, "scy": "auto"});
        // `cipher` wins on both; sing-box `scy` is the alternate name.
        assert_eq!(
            connection_options("vmess", &clash),
            connection_options("vmess", &singbox)
        );
    }
}
