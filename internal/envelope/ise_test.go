package envelope_test

// Tests for ECL v2.0 §6.5 ISE trust-hierarchy block handling.
//
// Before the switch to the vendored envelope.v2.json, an envelope carrying
// an ise block failed L1 (the patched v1 schema had additionalProperties:
// false and no ise definition) and the block was silently dropped on struct
// round-trip (no Ise field). Both regressions are pinned here.

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Rynaro/Junction/internal/envelope"
)

// validIse is a minimal §6.5-conformant ISE block.
const validIse = `{
	"assertion_grade": "self-attested",
	"provenance": {
		"methodology_version": "atlas-1.8.0",
		"tool_surface": ["read", "grep"]
	},
	"receiver_authorization": {
		"auto_route": true,
		"auto_merge": false,
		"auto_deploy": false
	}
}`

// iseFixture loads a known-good v1 fixture and upgrades it to a v2.0
// envelope carrying the given ise block.
func iseFixture(t *testing.T, ise string) *envelope.Envelope {
	t.Helper()
	env, err := envelope.Read(filepath.Join(fixturesDir(t), "scout-report.md.envelope.json"))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	env.EnvelopeVersion = "2.0"
	if ise != "" {
		env.Ise = json.RawMessage(ise)
	}
	return env
}

// GIVEN a v2.0 envelope with a §6.5-conformant ise block
// WHEN Envelope.Validate runs
// THEN it returns nil (L1 accepts ECL v2.0's trust hierarchy).
func TestValidate_IseBlock_Valid(t *testing.T) {
	t.Parallel()
	env := iseFixture(t, validIse)
	if err := env.Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}

// GIVEN a v2.0 envelope whose ise block violates the schema
// WHEN Envelope.Validate runs
// THEN it returns a wrapped ErrSchemaValidation — proving the ise block is
// actually validated rather than dropped during re-serialisation.
func TestValidate_IseBlock_Invalid(t *testing.T) {
	t.Parallel()
	env := iseFixture(t, `{"assertion_grade": "bogus-grade"}`)
	err := env.Validate()
	if err == nil {
		t.Fatal("Validate() = nil, want schema error for ise.assertion_grade")
	}
	if !errors.Is(err, envelope.ErrSchemaValidation) {
		t.Errorf("Validate() = %v, want wrapped ErrSchemaValidation", err)
	}
}

// GIVEN a v2.0 envelope with an ise block
// WHEN it is marshalled and unmarshalled
// THEN the ise block survives the round-trip byte-compatibly.
func TestIse_RoundTrip(t *testing.T) {
	t.Parallel()
	env := iseFixture(t, validIse)
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var back envelope.Envelope
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(back.Ise) == 0 {
		t.Fatal("ise block dropped on round-trip")
	}
	var want, got interface{}
	if err := json.Unmarshal([]byte(validIse), &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(back.Ise, &got); err != nil {
		t.Fatalf("round-tripped ise is not valid JSON: %v", err)
	}
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(got)
	if string(wantJSON) != string(gotJSON) {
		t.Errorf("ise round-trip mismatch:\n got %s\nwant %s", gotJSON, wantJSON)
	}
}

// GIVEN a v1.0 envelope with no ise block
// WHEN Envelope.Validate runs
// THEN it still passes — the v2 schema keeps the §7.3 compat window open.
func TestValidate_V1CompatWindowStillOpen(t *testing.T) {
	t.Parallel()
	env, err := envelope.Read(filepath.Join(fixturesDir(t), "scout-report.md.envelope.json"))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if env.EnvelopeVersion != "1.0" {
		t.Fatalf("fixture envelope_version = %q, want 1.0", env.EnvelopeVersion)
	}
	if err := env.Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}
