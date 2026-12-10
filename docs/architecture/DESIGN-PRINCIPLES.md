# Design Principles

1. **Phlogo is the architecture center.** Domain names, errors, lifecycle and
   measurement semantics are Phlogo's; they are not copies of an engine's API.
2. **Small interfaces over one broad Engine interface.** `engine.CatalogSource`,
   `engine.StreamDialer`, `engine.PacketDialer`, `engine.ConfigRevision`,
   `engine.OptimizationSink` are independent. An adapter may implement a subset;
   unsupported capabilities return `engine.ErrCapabilityUnsupported`.
3. **No proxy engine dependency in Core.** Core imports the standard library and
   its own packages only. No `mihomo`, `xray`, or `sing-box` import exists.
4. **Credentials never enter Core.** Adapters supply non-sensitive identity keys;
   Core's `domain.NodeDescriptor.IdentityKey` is stable identity material, not a
   credential.
5. **Missing measurement is not zero.** `scoring.ComputeMulti` keeps missing and
   invalid metrics out of the weighted denominator and reports them explicitly.
6. **No placeholder metrics.** Every Matrix in `measurement/defaults` is backed
   by an executor that either performs a real operation or returns an explicit
   error/unavailable result. Script execution is intentionally restricted.
7. **Generations make stale work visible.** Catalog generations, target
   generations and selection decisions must agree before a decision is applied.
8. **Do not over-abstract.** There is no planned future adapter abstraction in
   Core; only the minimal contract needed to exercise the Core with fakes.

## Deliberate trade-offs

- The local store is a JSON file, not a database, to keep Core dependency-free.
- The script macro is a restricted arithmetic DSL, not an arbitrary scripting
  runtime; it cannot access files, processes or the network. This is a safety
  choice and a documented capability limit.
- The measurement catalog maps MiaoSpeed-style metric names to Phlogo-defined
  semantics; it does not reproduce the MiaoSpeed WebSocket protocol.
