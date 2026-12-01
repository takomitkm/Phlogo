//! M3.1-4: request fingerprint is a pure function of (node_ids, batch_size).
//! No database needed — these tests run everywhere.
use uuid::Uuid;
use worker::request_fingerprint;

#[test]
fn fingerprint_is_deterministic_and_order_independent() {
    let a = Uuid::new_v4();
    let b = Uuid::new_v4();
    let c = Uuid::new_v4();
    let fp1 = request_fingerprint(&[a, b, c], 10);
    let fp2 = request_fingerprint(&[c, a, b], 10); // different order
    let fp3 = request_fingerprint(&[a, b, c], 10);
    assert_eq!(fp1, fp2, "node order must not change the fingerprint");
    assert_eq!(fp1, fp3, "the fingerprint must be deterministic");
    assert_eq!(fp1.len(), 64, "sha256 hex is 64 chars");
    assert!(fp1.chars().all(|c| c.is_ascii_hexdigit()));
}

#[test]
fn fingerprint_changes_with_either_input() {
    let a = Uuid::new_v4();
    let b = Uuid::new_v4();
    let base = request_fingerprint(&[a, b], 5);
    assert_ne!(
        base,
        request_fingerprint(&[a, b], 7),
        "batch_size must be part of the fingerprint"
    );
    assert_ne!(
        base,
        request_fingerprint(&[a], 5),
        "a different node list must be part of the fingerprint"
    );
    assert_ne!(
        base,
        request_fingerprint(&[a, b, Uuid::new_v4()], 5),
        "an added node must be part of the fingerprint"
    );
    // Empty lists must be distinguishable from one-node lists.
    assert_ne!(request_fingerprint(&[], 5), request_fingerprint(&[a], 5));
}
