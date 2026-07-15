# Backlog

Last updated: 2026-07-13

This is the active planning and resume surface for `yin`. Current user behavior belongs in the [README](README.md), workflow guidance in the [usage guide](docs/usage-guide.md), encoded artifact contracts in the [JSON format reference](docs/json-formats.md), and settled rationale in [DECISIONS.md](DECISIONS.md).

## Product direction

The near-term consumer is a separate p2p repository/package named `qi`, initially for kanban-shaped JSON documents and later for chat and other p2p applications. These are validation workloads, not domains to embed in yin.

Keep libp2p, discovery, peer sessions, file watching, persistence loops, storage engines, and transport identity mapping outside yin. Use feedback from real consumers to decide whether yin needs additional CRDTs or synchronization helpers.

## Resume here

1. Exercise current APIs and JSON artifacts in the external `qi` smoke test. Record concrete friction before adding helper APIs or changing formats.
2. Define a safe tombstone retention or compaction design for long-lived maps before offering deletion-heavy storage guidance.
3. Revisit recursive JSON/container semantics and ordered collections only after application feedback demonstrates that top-level entity keys and application-defined ordering are insufficient.

## Near-term investigations

### Consumer feedback

- [ ] Test catch-up, durable restore, and whole-state fallback in `qi` using stable yin `ReplicaID` values distinct from transport peer identities.
- [ ] Determine whether consumers need yin-owned synchronization helpers; do not add transport or session behavior to yin.
- [ ] Determine whether delta batching is needed because measured exchanges are too small or too chatty.
- [ ] Check whether any exported constructors or accessors are missing for real codec integration without exposing CRDT internals unnecessarily.

### Data modeling

- [ ] Evaluate recursive JSON object/container semantics after real use of top-level and entity-map modeling.
- [ ] Evaluate whether a small position/rank helper belongs in yin or ordering should remain application policy.
- [ ] Consider an ordered-list or sequence CRDT only if sortable positions or timestamp/message-ID ordering prove insufficient.

### Lifecycle and hardening

- [ ] Define tombstone retention/compaction without allowing stale peers to resurrect deleted values.
- [ ] Add benchmarks for demonstrated hot paths once APIs are sufficiently stable.
- [ ] Reassess the single root package after consumer integrations or additional codec families create a concrete boundary.
- [ ] Consider HLC support only behind the existing timestamp abstraction and only with a demonstrated need.

## Candidate CRDTs

Add these only in response to application evidence; the ordering is provisional.

- [ ] Grow-only set for append-only IDs or membership without removals.
- [ ] Observed-remove set for labels, assignees, room membership, or reactions.
- [ ] Counter CRDT for metrics, voting, reactions, or unread counts.

Every new CRDT must implement `Document`, provide reconstructable deltas, have deterministic and randomized convergence coverage, test stale and duplicate no-ops, and record new rationale in `DECISIONS.md`.

## Constraints on planned work

- Keep the module stdlib-only unless `DECISIONS.md` explicitly revisits that choice.
- Keep core documents and deltas transport-agnostic.
- Do not add audit/history semantics to `LWWRegister` without a new design decision.
- Do not add libp2p, discovery, file watching, persistence loops, storage engines, or application-specific kanban/chat logic.
- Treat all APIs and encoded formats as experimental and pre-1.0.
