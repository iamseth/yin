// Package yin provides dependency-free CRDT primitives and replicated data types.
// Yin documents are not safe for concurrent use; callers must serialize access.
// Generic CRDT values should be treated as immutable unless a concrete API
// explicitly documents copy semantics.
package yin
