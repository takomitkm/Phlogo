# Measurement Architecture

## Matrix

A Matrix is a metric definition in `measurement.Matrix`:

- ID, version, unit, value kind (float/bytes/bool/string/series);
- optional min/max range;
- owning Macro ID and output key;
- descriptions/failure semantics.

Matrix definitions live in `measurement/defaults/registry.go`. A Matrix never
contains networking or scheduling logic.

## Macro

A Macro is a reusable execution unit implementing `measurement.MacroExecutor`.
One Macro can produce multiple Matrix values; many Matrices can share one Macro
execution. `measurement.Executor.Run` groups requested matrices by
`(macro, node, generation, params)` and caches shared output within one run.

## Registry

`measurement.NewRegistry`:

- `RegisterMacro` — add an executor (unique ID);
- `RegisterMatrix` — add a Matrix referencing a registered Macro;
- `Matrix`/`Matrices` — lookup and catalog enumeration;
- `NewExecutor(registry).Run` — execute a matrix set with per-matrix error
  isolation and shared macro execution.

## Macro inputs

`measurement.MacroInput` contains only non-sensitive data: node ID, endpoint,
params, and `DialStream`/`DialPacket` closures provided by the scheduler from the
Engine Contract. No credential field exists.

## Implemented macros

`measurement/netmacro`: `http_stream`, `http_speed`, `udp_packet`, `geoip`,
`ip_stack`. `measurement/scriptmacro`: `script_measure` (restricted arithmetic
DSL, see [MACRO-EXECUTION.md](MACRO-EXECUTION.md)).

## Error isolation

A macro error becomes a per-matrix `Err`; unrelated matrices continue. The
executor never treats a missing output as a successful zero.
