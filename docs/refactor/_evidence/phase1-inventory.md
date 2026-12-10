| crate | path | kind | rs files | rust lines | internal deps | direct ext deps |
|---|---|---|---:|---:|---|---:|
| curse | apps/curse | app | 22 | 3155 | api-contract, app-config, database, distribution, domain, filter, observability, payload-crypto, registry, worker | 23 |
| worker | apps/worker | app | 6 | 2015 | app-config, checker-miaospeed, database, domain, fetch, lifecycle, observability, payload-crypto, registry, vproxy-adapter | 16 |
| api-contract | crates/api-contract | lib | 3 | 560 | - | 3 |
| checker-miaospeed | crates/checker-miaospeed | lib | 9 | 1039 | - | 11 |
| app-config | crates/config | lib | 1 | 126 | - | 2 |
| database | crates/database | lib | 8 | 731 | domain, payload-crypto | 7 |
| distribution | crates/distribution | lib | 7 | 3080 | domain, filter, vproxy-adapter | 10 |
| domain | crates/domain | lib | 3 | 531 | - | 7 |
| fetch | crates/fetch | lib | 2 | 480 | - | 9 |
| filter | crates/filter | lib | 6 | 794 | - | 4 |
| lifecycle | crates/lifecycle | lib | 4 | 361 | database | 7 |
| observability | crates/observability | lib | 2 | 449 | - | 3 |
| payload-crypto | crates/payload-crypto | lib | 1 | 271 | - | 4 |
| registry | crates/registry | lib | 5 | 506 | database, domain, filter, payload-crypto | 8 |
| scoring | crates/scoring | lib | 5 | 541 | database | 5 |
| vproxy-adapter | crates/vproxy-adapter | lib | 3 | 1702 | distribution, domain | 6 |

## Internal dependency edges
- curse -> api-contract
- curse -> app-config
- curse -> database
- curse -> distribution
- curse -> domain
- curse -> filter
- curse -> observability
- curse -> payload-crypto
- curse -> registry
- curse -> worker
- database -> domain
- database -> payload-crypto
- distribution -> domain
- distribution -> filter
- distribution -> vproxy-adapter
- lifecycle -> database
- registry -> database
- registry -> domain
- registry -> filter
- registry -> payload-crypto
- scoring -> database
- vproxy-adapter -> distribution
- vproxy-adapter -> domain
- worker -> app-config
- worker -> checker-miaospeed
- worker -> database
- worker -> domain
- worker -> fetch
- worker -> lifecycle
- worker -> observability
- worker -> payload-crypto
- worker -> registry
- worker -> vproxy-adapter

## Leaves (no internal dependencies)
- api-contract
- app-config
- checker-miaospeed
- domain
- fetch
- filter
- observability
- payload-crypto

## Most depended upon (incoming edges)
- domain: 6
- database: 5
- payload-crypto: 4
- filter: 3
- app-config: 2
- distribution: 2
- observability: 2
- registry: 2
- vproxy-adapter: 2
- api-contract: 1
- checker-miaospeed: 1
- fetch: 1
- lifecycle: 1
- worker: 1

Total packages: 16; internal edges: 33
