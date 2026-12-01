//! SSRF guard: block loopback/private/link-local/ULA/metadata targets.
//! Mirrors plan §16.9. Hostnames are resolved ONCE and EVERY resolved IP must pass;
//! the validated IP set is returned so the HTTP client can PIN the connection to it
//! (otherwise reqwest re-resolves the host and a rebinding DNS answer bypasses the guard).
use ipnetwork::IpNetwork;
use std::future::Future;
use std::net::IpAddr;
use std::sync::OnceLock;
use thiserror::Error;

#[derive(Debug, Error, PartialEq, Eq)]
pub enum SsrfError {
    #[error("blocked address: {0}")]
    BlockedAddress(IpAddr),
    #[error("invalid url: {0}")]
    InvalidUrl(String),
    #[error("dns resolution failed: {0}")]
    DnsResolution(String),
}

/// IANA special-purpose IPv4 ranges + IPv6 loopback/link-local/ULA/documentation/
/// discard/NAT64. IPv4-mapped IPv6 (`::ffff:a.b.c.d`) is normalised to its IPv4 form in
/// `check_ip`, so both representations are judged by the same IPv4 rules.
const BLOCKED: &[&str] = &[
    "0.0.0.0/8",      // "this network"
    "127.0.0.0/8",    // loopback
    "10.0.0.0/8",     // private
    "172.16.0.0/12",  // private
    "192.168.0.0/16", // private
    "100.64.0.0/10",  // CGNAT
    "169.254.0.0/16", // link-local / cloud metadata
    "192.0.0.0/24",   // IETF protocol assignments (incl 192.0.0.170)
    "198.18.0.0/15",  // benchmarking
    "224.0.0.0/4",    // multicast
    "240.0.0.0/4",    // reserved (incl 255.255.255.255)
    "::/128",         // unspecified
    "::1/128",        // loopback
    "fe80::/10",      // link-local
    "fc00::/7",       // unique local
    "::ffff:0:0/96",  // IPv4-mapped (defence in depth; normalised below)
    "2001:db8::/32",  // documentation
    "100::/64",       // discard-only
    "64:ff9b:1::/48", // NAT64 local-use
];

fn blocked() -> &'static Vec<IpNetwork> {
    static B: OnceLock<Vec<IpNetwork>> = OnceLock::new();
    B.get_or_init(|| {
        BLOCKED
            .iter()
            .map(|s| s.parse::<IpNetwork>().expect("valid CIDR"))
            .collect()
    })
}

/// Allowlist check (e.g. tests pinning a loopback mock server here).
pub fn is_allowed_by(ip: IpAddr, allow: &[IpNetwork]) -> bool {
    allow.iter().any(|n| n.contains(ip))
}

/// Check a single IP against the blocklist, normalising IPv4-mapped IPv6 to IPv4 so
/// `::ffff:127.0.0.1` is judged exactly like `127.0.0.1`.
pub fn check_ip(ip: IpAddr) -> Result<(), SsrfError> {
    let ip = match ip {
        IpAddr::V6(v6) => match v6.to_ipv4_mapped() {
            Some(v4) => IpAddr::V4(v4),
            None => IpAddr::V6(v6),
        },
        other => other,
    };
    for net in blocked() {
        if net.contains(ip) {
            return Err(SsrfError::BlockedAddress(ip));
        }
    }
    Ok(())
}

/// Resolve a hostname to ALL its addresses (each kept for connection pinning).
/// Takes an owned `String` so it composes with the `Fn(String,u16)->Fut` resolver bound.
pub async fn default_resolver(host: String, port: u16) -> std::io::Result<Vec<IpAddr>> {
    let mut out = Vec::new();
    for a in tokio::net::lookup_host((host.as_str(), port)).await? {
        out.push(a.ip());
    }
    Ok(out)
}

/// Resolve the URL host with the supplied resolver, verify EVERY address (literal IPs
/// are checked directly), and return `(host, port, validated_ips)` so the caller can pin
/// the connection to exactly those IPs. A private/metadata address ANYWHERE in a mixed
/// DNS answer fails the whole request (fail-closed).
pub async fn resolve_and_guard_with<F, Fut>(
    url: &str,
    allow: &[IpNetwork],
    resolver: F,
) -> Result<(String, u16, Vec<IpAddr>), SsrfError>
where
    F: Fn(String, u16) -> Fut,
    Fut: Future<Output = std::io::Result<Vec<IpAddr>>>,
{
    let parsed = reqwest::Url::parse(url).map_err(|e| SsrfError::InvalidUrl(e.to_string()))?;
    let host = parsed
        .host_str()
        .ok_or_else(|| SsrfError::InvalidUrl("missing host".into()))?
        .to_string();
    let port = parsed
        .port_or_known_default()
        .ok_or_else(|| SsrfError::InvalidUrl("missing port".into()))?;

    if let Ok(ip) = host.parse::<IpAddr>() {
        if !is_allowed_by(ip, allow) {
            check_ip(ip)?;
        }
        return Ok((host, port, vec![ip]));
    }

    let ips = resolver(host.clone(), port)
        .await
        .map_err(|e| SsrfError::DnsResolution(e.to_string()))?;
    if ips.is_empty() {
        return Err(SsrfError::DnsResolution("no addresses".into()));
    }
    for ip in &ips {
        if !is_allowed_by(*ip, allow) {
            check_ip(*ip)?;
        }
    }
    Ok((host, port, ips))
}

/// Backwards-compatible guard (no pinned set needed by the caller).
pub async fn guard(url: &str, allow: &[IpNetwork]) -> Result<(), SsrfError> {
    resolve_and_guard_with(url, allow, default_resolver)
        .await
        .map(|_| ())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ip(s: &str) -> IpAddr {
        s.parse().unwrap()
    }

    #[tokio::test]
    async fn blocks_dangerous_and_allows_public() {
        for bad in [
            "127.0.0.1",
            "10.0.0.5",
            "172.16.3.4",
            "192.168.1.1",
            "169.254.169.254",
            "100.64.0.1",
            "fe80::1",
            "192.0.0.170",
            "198.18.0.1",
            "224.0.0.1",
            "240.0.0.1",
            "2001:db8::1",
            "100::1",
        ] {
            assert!(
                matches!(check_ip(ip(bad)), Err(SsrfError::BlockedAddress(_))),
                "expected {bad} blocked"
            );
        }
        for good in ["8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"] {
            assert!(check_ip(ip(good)).is_ok(), "expected {good} allowed");
        }
    }

    #[test]
    fn ipv4_mapped_ipv6_is_judged_as_ipv4() {
        // Mapped loopback/metadata must be blocked exactly like their v4 forms.
        for bad in [
            "::ffff:127.0.0.1",
            "::ffff:169.254.169.254",
            "::ffff:10.0.0.1",
        ] {
            assert!(
                matches!(check_ip(ip(bad)), Err(SsrfError::BlockedAddress(_))),
                "mapped {bad} must be blocked"
            );
        }
        // A mapped PUBLIC address stays allowed (no blanket ::ffff:0:0/96 refusal).
        assert!(check_ip(ip("::ffff:8.8.8.8")).is_ok());
    }

    #[tokio::test]
    async fn mixed_dns_answer_with_one_private_ip_fails_closed() {
        // Mixed answer: one public + one loopback -> whole request rejected.
        let resolver = |_h: String, _p: u16| async {
            Ok::<_, std::io::Error>(vec![ip("8.8.8.8"), ip("127.0.0.1")])
        };
        let err = resolve_and_guard_with("http://mixed.example/", &[], resolver)
            .await
            .unwrap_err();
        assert!(matches!(err, SsrfError::BlockedAddress(_)), "got {err:?}");
    }

    #[tokio::test]
    async fn dns_failure_surfaces() {
        let resolver = |_h: String, _p: u16| async {
            Err::<Vec<IpAddr>, _>(std::io::Error::other("resolver down"))
        };
        let err = resolve_and_guard_with("http://down.example/", &[], resolver)
            .await
            .unwrap_err();
        assert!(matches!(err, SsrfError::DnsResolution(_)), "got {err:?}");
    }

    #[tokio::test]
    async fn validated_ips_are_returned_for_pinning() {
        let resolver = |_h: String, _p: u16| async { Ok::<_, std::io::Error>(vec![ip("8.8.8.8")]) };
        let (host, port, ips) =
            resolve_and_guard_with("http://public.example:8443/x", &[], resolver)
                .await
                .unwrap();
        assert_eq!(host, "public.example");
        assert_eq!(port, 8443);
        assert_eq!(ips, vec![ip("8.8.8.8")]);
    }
}
