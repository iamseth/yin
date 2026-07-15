# Contributing

Contributions that improve yin's current CRDT primitives, tests, examples, and documentation are welcome. Before proposing a larger feature or public API change, open an issue to discuss its scope. yin is experimental and pre-1.0, but changes should still be focused and preserve existing behavior unless a change is explicitly agreed upon.

## Development checks

Use Go 1.26. Production Go code must remain stdlib-only; do not add third-party module dependencies.

Before submitting a change, run from the repository root:

```sh
gofmt -w -- *.go examples/*/*.go
go test ./...
go vet ./...
```

Add or update tests for behavior changes. Keep examples executable and include documentation updates when user-visible behavior changes.

## Documentation ownership

Put information in the surface intended for its reader:

- `README.md` provides installation, a first success path, a feature summary, and links onward.
- `docs/usage-guide.md` explains workflow choices and operational tradeoffs.
- `docs/json-formats.md` is the canonical contract for encoded JSON artifacts.
- `DECISIONS.md` records the rationale for settled design choices.
- `BACKLOG.md` tracks prospective work and unresolved follow-ups.
- Go comments document exported API semantics and implementation constraints.

Link to the canonical document instead of copying detailed usage guidance or JSON field contracts elsewhere.

## Maintainer releases

Maintainers publishing a version should follow the [release procedure](docs/releasing.md).
