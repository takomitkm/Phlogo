# CI baseline at archive/main baseline

## Run 48331461278 — commit 24dcf507 (last pre-trim commit, archive baseline)
docker build + compose config                           completed  success
real subscription loop (api + worker + postgres + apalis) completed  success
cargo deny                                              completed  failure
admin UI build (vite)                                   completed  success
workspace tests (postgres)                              completed  success
two-db backup -> isolated restore proof                 completed  failure
fmt + clippy                                            completed  success
password-auth failure log redaction                     completed  success
clean-room stack up + API smoke                         completed  success

## Run 48507655933 — commit cd3d542 (Phase 0 docs)
fmt + clippy                                            completed  success
cargo deny                                              completed  failure
real subscription loop (api + worker + postgres + apalis) completed  success
docker build + compose config                           completed  success
admin UI build (vite)                                   completed  success
password-auth failure log redaction                     completed  success
two-db backup -> isolated restore proof                 completed  success
workspace tests (postgres)                              completed  success
clean-room stack up + API smoke                         completed  success

## cargo deny failure (both runs): advisories in serde_json
RUSTSEC-2026-0649 / RUSTSEC-2026-0650 / RUSTSEC-2026-0659
