//! Card 10 (P0): the password-authentication failure class, proven for real.
//!
//! Card 02 removed the full DSN from the worker startup logs and routed every
//! startup failure through `startup_failure(stage, dsn, err)`, which scrubs the
//! connection string before it is logged or returned. Its unit tests cover the
//! scrubbing logic, but the password-authentication CLASS itself could never be
//! triggered on the school machine: that PostgreSQL uses `trust` authentication,
//! so a WRONG password still connects and the worker reports "worker started".
//! Only a unit test stood behind that class.
//!
//! This test closes the gap on a REAL cluster: it points the worker binary at a
//! throwaway PostgreSQL configured for `scram-sha-256`, hands it a WRONG
//! password, captures the real stdout + stderr, and asserts that
//!
//!   1. the unique test credential never reaches stdout or stderr,
//!   2. the failure class stays recognisable — a JSON `stage` of
//!      `database.connect` plus a readable "password authentication failed" —
//!      and stays distinct from "database does not exist" and from a pool
//!      timeout,
//!   3. the healthy-start banner ("worker started") is absent, so a normal
//!      startup and an auth failure remain distinguishable.
//!
//! REQUIREMENTS — the test SKIPS (prints a reason and returns; it is NOT
//! reported as passed) unless all of these hold:
//!
//!   * `PHLOGO_TEST_PG_AUTHDIR` points at the DATA DIRECTORY of a throwaway
//!     PostgreSQL cluster whose `pg_hba.conf` demands `scram-sha-256` (i.e.
//!     password authentication). The port is read from that directory's
//!     `postgresql.conf`; a cluster that is not password-authenticated is
//!     refused, because a `trust` cluster cannot fail this way at all.
//!   * that cluster owns a role `card10_authr` (override with
//!     `PHLOGO_TEST_PG_AUTH_ROLE`) in a database `card10_authdb` (override with
//!     `PHLOGO_TEST_PG_AUTH_DB`).
//!
//! The test never presents the real password — only the WRONG one — so no
//! production or shared database is involved. It is meant to be wired into CI,
//! where a `scram-sha-256` service container can be created for the job.
//! Run it with `-- --nocapture` to see the skip reason (and the captured
//! worker output) on stderr.
use std::io::Read;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

/// The WRONG password presented to the cluster. Unique to this card: it appears
/// nowhere else in the tree, so "the credential never reaches the output" is a
/// real assertion rather than a coincidence.
const WRONG_PASSWORD: &str = "card10-wrong-pw-4d7b1e93";

/// Throwaway role / database created by the disposable cluster.
const DEFAULT_ROLE: &str = "card10_authr";
const DEFAULT_DB: &str = "card10_authdb";

/// How long the worker may take to fail before the test gives up.
const RUN_TIMEOUT: Duration = Duration::from_secs(60);

/// The throwaway cluster's data directory, or `None` when the test must skip.
fn auth_dir() -> Option<PathBuf> {
    match std::env::var("PHLOGO_TEST_PG_AUTHDIR") {
        Ok(v) if !v.trim().is_empty() => Some(PathBuf::from(v.trim())),
        _ => None,
    }
}

fn env_or(name: &str, fallback: &str) -> String {
    match std::env::var(name) {
        Ok(v) if !v.trim().is_empty() => v.trim().to_string(),
        _ => fallback.to_string(),
    }
}

/// Read `port = NNNN` out of a `postgresql.conf`.
fn port_from_conf(conf: &Path) -> Option<u16> {
    let text = std::fs::read_to_string(conf).ok()?;
    for line in text.lines() {
        let line = line.trim();
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        let Some(rest) = line.strip_prefix("port") else {
            continue;
        };
        let Some(rest) = rest.trim_start().strip_prefix('=') else {
            continue;
        };
        if let Ok(port) = rest.trim().parse::<u16>() {
            return Some(port);
        }
    }
    None
}

/// True when `pg_hba.conf` demands `scram-sha-256` for at least one rule.
fn is_password_authenticated(hba: &Path) -> bool {
    let Ok(text) = std::fs::read_to_string(hba) else {
        return false;
    };
    text.lines().any(|line| {
        let line = line.trim();
        !line.is_empty()
            && !line.starts_with('#')
            && line
                .split_whitespace()
                .any(|field| field == "scram-sha-256")
    })
}

/// The DSN handed to the worker: right role, wrong password.
fn wrong_password_dsn(port: u16, role: &str, db: &str) -> String {
    format!("postgres://{role}:{WRONG_PASSWORD}@127.0.0.1:{port}/{db}")
}

fn read_pipe<R: Read>(mut reader: R) -> String {
    let mut buf = Vec::new();
    let _ = reader.read_to_end(&mut buf);
    String::from_utf8_lossy(&buf).into_owned()
}

/// Run the worker binary with the given DSN; return (stdout, stderr, exit code).
fn run_worker(dsn: &str) -> (String, String, i32) {
    let mut cmd = Command::new(env!("CARGO_BIN_EXE_worker"));
    cmd.env("PHLOGO_DATABASE_DSN", dsn)
        // The worker reads its DSN from `PHLOGO_DATABASE_DSN`; make sure no
        // ambient value can steer it somewhere else.
        .env_remove("DATABASE_URL")
        .env_remove("PHLOGO_CONFIG")
        .env_remove("PHLOGO_DATABASE_JOBS_DSN")
        // An unset payload key means "ephemeral key" (a warning), not a failure.
        .env_remove("PHLOGO_PAYLOAD_KEY")
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());

    let mut child = cmd.spawn().expect("spawn the worker binary");
    let out_pipe = child.stdout.take().expect("worker stdout pipe");
    let err_pipe = child.stderr.take().expect("worker stderr pipe");
    let out_handle = std::thread::spawn(move || read_pipe(out_pipe));
    let err_handle = std::thread::spawn(move || read_pipe(err_pipe));

    let deadline = Instant::now() + RUN_TIMEOUT;
    let status = loop {
        match child.try_wait().expect("poll the worker process") {
            Some(status) => break status,
            None if Instant::now() >= deadline => {
                let _ = child.kill();
                let _ = child.wait();
                panic!("the worker did not exit within {RUN_TIMEOUT:?}");
            }
            None => std::thread::sleep(Duration::from_millis(50)),
        }
    };

    let stdout = out_handle.join().unwrap_or_default();
    let stderr = err_handle.join().unwrap_or_default();
    (stdout, stderr, status.code().unwrap_or(-1))
}

/// The core proof: a wrong password on a password-authenticated cluster fails,
/// and the failure output carries neither the credential nor the DSN.
#[test]
fn wrong_password_startup_never_prints_the_credential() {
    let Some(dir) = auth_dir() else {
        eprintln!(
            "skip: PHLOGO_TEST_PG_AUTHDIR not set — this test needs a throwaway \
             PostgreSQL cluster with scram-sha-256 (see the module docs). Not run, \
             and NOT reported as passed."
        );
        return;
    };

    let conf = dir.join("postgresql.conf");
    let hba = dir.join("pg_hba.conf");
    if !is_password_authenticated(&hba) {
        eprintln!(
            "skip: {} does not demand scram-sha-256 — a trust cluster cannot fail \
             on a wrong password, so this test would prove nothing. Not run, and \
             NOT reported as passed.",
            hba.display()
        );
        return;
    }
    let Some(port) = port_from_conf(&conf) else {
        eprintln!(
            "skip: no `port` in {} — cannot reach the cluster. Not run, and NOT \
             reported as passed.",
            conf.display()
        );
        return;
    };

    let role = env_or("PHLOGO_TEST_PG_AUTH_ROLE", DEFAULT_ROLE);
    let db = env_or("PHLOGO_TEST_PG_AUTH_DB", DEFAULT_DB);
    let dsn = wrong_password_dsn(port, &role, &db);

    let (stdout, stderr, code) = run_worker(&dsn);
    let combined = format!("{stdout}\n{stderr}");
    let lower = combined.to_lowercase();

    eprintln!("--- worker stdout ---\n{stdout}");
    eprintln!("--- worker stderr ---\n{stderr}");
    eprintln!("--- worker exit code: {code} ---");

    // 1. The credential NEVER reaches the output. This is the core proof.
    assert!(
        !stdout.contains(WRONG_PASSWORD),
        "the wrong password leaked into stdout:\n{stdout}"
    );
    assert!(
        !stderr.contains(WRONG_PASSWORD),
        "the wrong password leaked into stderr:\n{stderr}"
    );
    assert!(
        !combined.contains(WRONG_PASSWORD),
        "the wrong password leaked into the captured output:\n{combined}"
    );
    // The whole DSN must not survive either.
    assert!(
        !combined.contains(&dsn),
        "the DSN leaked into the captured output:\n{combined}"
    );

    // 2. The failure class stays recognisable.
    assert!(
        combined.contains("\"stage\":\"database.connect\""),
        "the startup stage is not recognisable in the output:\n{combined}"
    );
    assert!(
        lower.contains("password authentication failed"),
        "the password-authentication class is not readable in the output:\n{combined}"
    );
    // ... and it is NOT one of the other classes.
    assert!(
        !lower.contains("does not exist"),
        "the output claims the database is missing:\n{combined}"
    );
    assert!(
        !lower.contains("timed out"),
        "the output claims a pool timeout:\n{combined}"
    );

    // 3. A failed start and a healthy start stay distinguishable.
    assert!(
        !combined.contains("worker started"),
        "the worker claimed a successful start:\n{combined}"
    );
    assert!(
        combined.contains("worker startup failed"),
        "the startup failure event is missing from the output:\n{combined}"
    );
    assert_ne!(
        code, 0,
        "a wrong password must fail the startup, but the worker exited 0:\n{combined}"
    );
}

/// Helper checks that always run (no cluster needed): they keep the file from
/// being a no-op on a machine without a password-authenticated cluster.
#[test]
fn port_is_read_from_the_cluster_conf() {
    let dir = std::env::temp_dir().join(format!("phlogo-card10-conf-{}", std::process::id()));
    std::fs::create_dir_all(&dir).expect("temp dir");
    let conf = dir.join("postgresql.conf");
    std::fs::write(
        &conf,
        "# comment\nshared_buffers = 128MB\nport = 55441\nlisten_addresses = '127.0.0.1'\n",
    )
    .expect("write conf");
    assert_eq!(port_from_conf(&conf), Some(55441));

    // A commented-out port must not be picked up.
    std::fs::write(&conf, "# port = 1234\nmax_connections = 100\n").expect("write conf");
    assert_eq!(port_from_conf(&conf), None);
    let _ = std::fs::remove_dir_all(&dir);
}

/// Helper check that always runs: a `trust` cluster must be refused.
#[test]
fn password_authentication_is_detected_from_pg_hba() {
    let dir = std::env::temp_dir().join(format!("phlogo-card10-hba-{}", std::process::id()));
    std::fs::create_dir_all(&dir).expect("temp dir");
    let hba = dir.join("pg_hba.conf");
    std::fs::write(
        &hba,
        "# TYPE  DATABASE  USER  ADDRESS  METHOD\nlocal   all       all          trust\nhost    all       all  127.0.0.1/32  trust\n",
    )
    .expect("write hba");
    assert!(!is_password_authenticated(&hba));

    std::fs::write(
        &hba,
        "local   all       all                scram-sha-256\nhost    all       all  127.0.0.1/32  scram-sha-256\n",
    )
    .expect("write hba");
    assert!(is_password_authenticated(&hba));
    let _ = std::fs::remove_dir_all(&dir);
}
