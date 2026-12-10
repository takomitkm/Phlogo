# Dependency Boundaries

## Rules

1. `domain` imports no Phlogo package.
2. `engine` imports `domain` only.
3. `measurement` imports `domain` and `engine`; it imports no adapter package.
4. `scheduler` imports `domain`, `engine`, `measurement`, `storage`.
5. `scoring` imports only standard library (plus existing baseline code).
6. `selection` imports `domain` and `scoring`.
7. `config` is standalone configuration data.
8. `observability` is standalone.
9. No package imports `mihomo`, `xray`, `sing-box`, or a MiaoSpeed client.

## Verification commands

```bash
go list -deps ./... | sort -u
go mod graph
go mod why -m all
rg -n 'mihomo|xray|sing-box|miaospeed' --glob '*.go' .
```

The expected result is no proxy-engine import. Test-only fakes live in
`engine/contract_test.go`; they implement the contract shape and are not
production adapters.

## Removed packages

The old `checker-miaospeed`, `vproxy-adapter`, `payload-crypto`, `fetch`, and
`filter` packages were removed from Core. Their history remains on `rust-core`
and `archive`; they are not dependencies of the new Core.
