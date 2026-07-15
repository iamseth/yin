# yin

[![CI](https://github.com/iamseth/yin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/iamseth/yin/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/iamseth/yin?display_name=tag&sort=semver)](https://github.com/iamseth/yin/releases)
<div align="center">
  <picture>
    <img src=".github/assets/logo.svg" width="400" alt="Yin logo">
  </picture>
</div>

`yin` is an experimental, pre-1.0 Go module for dependency-free CRDT primitives and replicated data types. It provides causal versions, deterministic last-writer-wins state, top-level JSON object field merge, and transport-agnostic delta catch-up seams.

The module path is `github.com/iamseth/yin`. The repository is stdlib-only and exposes one root package, `yin`.

## Install and try

`yin` requires Go 1.26. Add it to a Go module and run an included example:

```sh
go get github.com/iamseth/yin
go run github.com/iamseth/yin/examples/lww-basic
```

## Features today

- `ReplicaID`, Lamport `Timestamp`, and `VersionVector` causal cursors.
- Generic `LWWRegister[T]` for whole-value last-writer-wins state.
- String-keyed `LWWMap[V]` with per-key conflict resolution and tombstone deletes.
- Top-level JSON object parsing and projection through `LWWMap[json.RawMessage]`.
- Whole-state merge plus reconstructable, idempotent delta extraction and application.
- Typed JSON delta codecs for registers and maps.
- Durable JSON snapshots for `LWWMap[json.RawMessage]`.
- Deterministic and randomized convergence tests and runnable examples.

Concurrent writes are ordered by Lamport counter, then `ReplicaID`; this is not wall-clock ordering. Different map keys merge independently, while concurrent writes to one key replace that key's whole value. Nested JSON is opaque and does not merge recursively.

See the [usage guide](docs/usage-guide.md) for choosing a CRDT, modeling kanban or chat data, conflict boundaries, encoding selection, catch-up and snapshot fallback, concurrency, and value ownership.

## Quick `LWWRegister` example

```go
package main

import (
	"fmt"

	"github.com/iamseth/yin"
)

func main() {
	newRegister := yin.NewLWWRegister[string]
	register := newRegister(yin.ReplicaID("replica-a"))
	register.Set("ready")

	fmt.Println(register.Value())
	fmt.Println(register.Timestamp().Counter())
}
```

The register is one conflict boundary. Use `LWWMap` when independent string keys should merge independently.

## `LWWMap` and top-level JSON objects

`LWWMap[V]` gives each string key an independent conflict boundary. The top-level JSON helpers use `LWWMap[json.RawMessage]`, so different root fields merge independently while each nested value remains opaque.

`MarshalJSONObject` is a user-visible projection, not durable persistence: it omits tombstones, timestamps, version vectors, and local Lamport state. Use snapshot APIs for durable CRDT state and deltas for incremental catch-up. The [usage guide](docs/usage-guide.md) explains the distinction and fallback workflow; the [JSON format reference](docs/json-formats.md) specifies current encoded payloads.

## VersionVector and delta catch-up

A receiver supplies its `Version()` cursor to `ExtractDelta`, then applies a non-nil result with `ApplyDelta`. A nil delta means there is currently nothing missing. `ApplyDelta` returns `true` only when the receiver advances; duplicate and stale replay is a normal `false` no-op.

For complete, executable flows, see:

- [`examples/lww-basic`](examples/lww-basic/)
- [`examples/delta-catchup`](examples/delta-catchup/)
- [`examples/conflict-resolution`](examples/conflict-resolution/)
- [package examples, including snapshots and entity maps](example_test.go)

## Scope and caveats

- yin supplies CRDT and serialization seams, not transport, peer discovery, session protocols, persistence loops, storage engines, or application business rules.
- Keep logical `ReplicaID` values stable, unique, non-empty, and distinct from temporary transport identities; JSON encodings reject empty update writers.
- Generic mutable `LWWMap[V]` values require caller immutability; the `json.RawMessage` path clones bytes at API and synchronization boundaries.
- A document instance requires application-level synchronization if accessed by multiple goroutines.
- JSON projections, snapshots, and deltas have different purposes and are not interchangeable.
- Recursive JSON, ordered-list semantics, and additional CRDTs are not implemented.

Read the [usage guide](docs/usage-guide.md) for operational guidance, the [JSON format reference](docs/json-formats.md) for current payload contracts, [DECISIONS.md](DECISIONS.md) for design rationale, and [BACKLOG.md](BACKLOG.md) for planned work.

## Releases and compatibility

Tagged releases follow [Semantic Versioning](https://semver.org/). While yin remains on `v0.x`, minor releases may make breaking changes to public APIs or encoded formats, and compatibility is not guaranteed. Review release notes before upgrading. Patch releases are intended for backward-compatible fixes within their minor line.

Use the [CI workflow](https://github.com/iamseth/yin/actions/workflows/ci.yml) to view current build status and the [GitHub Releases page](https://github.com/iamseth/yin/releases) for published versions and release notes.

## Project guidance

See [CONTRIBUTING.md](CONTRIBUTING.md) before proposing a change. Report suspected vulnerabilities according to [SECURITY.md](SECURITY.md), not through a public issue.

## License

MIT. See [LICENSE](LICENSE).
