// Package schemas embeds the ECL v1.0 JSON schemas used for envelope
// validation. Schemas are vendored from eidolons-ecl at the version
// recorded in VERSION.
//
// The embedded set intentionally includes only the schemas that Junction
// needs to validate envelopes at runtime (envelope.v1.json and its
// sub-schema references). Per-Eidolon profile schemas are not embedded
// here — they belong to the individual Eidolon repos.
//
// Deviations from a pure vendored copy (tracked here rather than in VERSION,
// which stays pinned at eidolons-ecl v1.0.0 — a tolerant-reader posture, not
// a v2-native upgrade):
//   - envelope_version accepts v1.0 and v2.0 (0.2.0; ECL §7.3 compat window).
//   - envelope.v1.json's optional "ise" property + $defs.ise were added at
//     0.4.0, mirroring ECL v2.0 §6.5's ise shape (assertion_grade +
//     provenance + receiver_authorization only — the v2.1 verification
//     sub-object, §6.5.8, is not vendored) so harness.inject can enforce the
//     ISE gates (internal/mcp/inject.go) via the same L1-L4 path
//     harness.verify already runs.
package schemas

import _ "embed"

// EnvelopeV1 is the raw JSON of ecl-envelope.v1.json (Draft 2020-12).
//
//go:embed envelope.v1.json
var EnvelopeV1 []byte

// PerformativeV1 is the raw JSON of performative.v1.json, referenced by
// the envelope schema via a $ref.
//
//go:embed performative.v1.json
var PerformativeV1 []byte

// ContextDeltaV1 is the raw JSON of context-delta.v1.json, referenced by
// the envelope schema via $ref in the context_delta property.
//
//go:embed context-delta.v1.json
var ContextDeltaV1 []byte
