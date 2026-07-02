// Package schemas embeds the ECL v2.0 JSON schemas used for envelope
// validation. Schemas are vendored from eidolons-ecl at the ref
// recorded in VERSION (same pin as internal/contracts/.eclref).
//
// The embedded set intentionally includes only the schemas that Junction
// needs to validate envelopes at runtime (envelope.v2.json and its
// sub-schema references). envelope.v2.json accepts v1.0–v1.2 envelopes per
// the ECL §7.3 compatibility window, so a separate v1 schema is not needed.
// Per-Eidolon profile schemas are not embedded here — they belong to the
// individual Eidolon repos.
package schemas

import _ "embed"

// EnvelopeV2 is the raw JSON of envelope.v2.json (Draft 2020-12). It
// validates v1.0–v1.2 and v2.0 envelopes, including the optional ISE
// trust-hierarchy block (ECL v2.0 §6.5).
//
//go:embed envelope.v2.json
var EnvelopeV2 []byte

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
