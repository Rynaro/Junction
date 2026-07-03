package mcp_test

// Tests for harness.inject (0.4.0 — Junction spec §5.7 F-HUMAN-EDGE / ECL
// §6.5 ISE trust hierarchy). Fixtures live under testdata/inject/.
//
// Every test here isolates its own trace root via JUNCTION_TRACE_ROOT (a
// t.TempDir()), so none of them use t.Parallel() — t.Setenv forbids it, and
// isolating cwd-relative trace state per test is exactly the point: without
// it, every test in this package would read/write the same
// .eidolons/.trace/ directory relative to the package's working directory.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rynaro/Junction/internal/mcp"
	"github.com/Rynaro/Junction/internal/trace"
)

const (
	injectFixtureDir = "testdata/inject"
)

// injectRoundtrip isolates JUNCTION_TRACE_ROOT to a fresh t.TempDir(), sends
// one harness.inject tools/call, and returns the decoded tools/call result
// map plus the resolved trace root (for assertions against the trace file).
func injectRoundtrip(t *testing.T, args map[string]interface{}) (result map[string]interface{}, traceRoot string) {
	t.Helper()
	traceRoot = t.TempDir()
	t.Setenv(trace.TraceRootEnvVar, traceRoot)

	reg, err := mcp.NewRegistryDefault()
	if err != nil {
		t.Fatalf("NewRegistryDefault: %v", err)
	}
	srv := mcp.NewServer("0.4.0-test", reg)

	reqObj := map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]interface{}{
			"name":      "harness.inject",
			"arguments": args,
		},
	}
	reqBytes, err := json.Marshal(reqObj)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}

	got := roundtrip(t, srv, string(reqBytes))
	result, ok := got["result"].(map[string]interface{})
	if !ok {
		t.Fatalf("result not a map: %T (full response: %v)", got["result"], got)
	}
	return result, traceRoot
}

// injectPayload decodes the tools/call content[0].text as the harness.inject
// JSON payload.
func injectPayload(t *testing.T, result map[string]interface{}) map[string]interface{} {
	t.Helper()
	content, ok := result["content"].([]interface{})
	if !ok || len(content) == 0 {
		t.Fatalf("content missing or empty: %v", result)
	}
	item, ok := content[0].(map[string]interface{})
	if !ok {
		t.Fatalf("content[0] not a map: %T", content[0])
	}
	text, _ := item["text"].(string)
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatalf("payload text not JSON: %v\ntext: %s", err, text)
	}
	return payload
}

// errorsContain reports whether any string in the errors payload field
// contains substr.
func errorsContain(t *testing.T, payload map[string]interface{}, substr string) bool {
	t.Helper()
	raw, ok := payload["errors"].([]interface{})
	if !ok {
		t.Fatalf("payload.errors not a []interface{}: %T (%v)", payload["errors"], payload)
	}
	for _, e := range raw {
		s, _ := e.(string)
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

func fixture(name string) string {
	return filepath.Join(injectFixtureDir, name)
}

// ─── Happy path ─────────────────────────────────────────────────────────────

// GIVEN a schema/integrity/edge/performative/ISE-valid envelope on disk
// WHEN harness.inject is called with envelope_path
// THEN it accepts: ok:true, a message_id/event_seq are returned, the
// envelope is recorded under <trace_root>/<thread_id>/inject/, and a
// human_inject trace event is appended to the flat <trace_root>/<thread_id>.jsonl
// file (the new ECL §5.1.1 default path shape).
func TestInject_HappyPath_AcceptsAndTraces(t *testing.T) {
	result, traceRoot := injectRoundtrip(t, map[string]interface{}{
		"thread_id":     "a6e90c74-341f-4dd0-a255-ef89811682a2",
		"envelope_path": fixture("happy.envelope.json"),
	})
	if result["isError"] != false {
		t.Fatalf("isError = %v, want false; result: %v", result["isError"], result)
	}
	payload := injectPayload(t, result)
	if payload["ok"] != true {
		t.Fatalf("ok = %v, want true; payload: %v", payload["ok"], payload)
	}
	if payload["thread_id"] != "a6e90c74-341f-4dd0-a255-ef89811682a2" {
		t.Errorf("thread_id = %v, unexpected", payload["thread_id"])
	}
	if payload["message_id"] != "fc6143c4-f1d2-45d4-b1f8-1468ae2d77f6" {
		t.Errorf("message_id = %v, unexpected", payload["message_id"])
	}
	seq, ok := payload["event_seq"].(float64)
	if !ok || seq != 1 {
		t.Errorf("event_seq = %v, want 1 (first event in a fresh trace)", payload["event_seq"])
	}
	recordedPath, _ := payload["recorded_path"].(string)
	if recordedPath == "" {
		t.Fatal("recorded_path missing from accept payload")
	}
	if _, err := os.Stat(recordedPath); err != nil {
		t.Errorf("recorded_path %q does not exist: %v", recordedPath, err)
	}

	// Trace file shape: <traceRoot>/<threadID>.jsonl, flat (ECL §5.1.1).
	tracePath := trace.TracePath(traceRoot, "a6e90c74-341f-4dd0-a255-ef89811682a2")
	events, err := trace.ReadAll(tracePath)
	if err != nil {
		t.Fatalf("reading trace file %s: %v", tracePath, err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d trace events, want 1", len(events))
	}
	e := events[0]
	if e.Kind != trace.KindHumanInject {
		t.Errorf("event kind = %q, want %q", e.Kind, trace.KindHumanInject)
	}
	if e.SchemaOK == nil || !*e.SchemaOK || e.IntegrityOK == nil || !*e.IntegrityOK ||
		e.EdgeOK == nil || !*e.EdgeOK || e.PerformOK == nil || !*e.PerformOK {
		t.Errorf("verify verdicts not all true: %+v", e)
	}
	if !strings.Contains(e.Detail, "assertion_grade=validated") {
		t.Errorf("Detail = %q, want an ISE summary mentioning assertion_grade=validated", e.Detail)
	}
}

// GIVEN the same happy-path envelope passed inline (not on disk) with an
// explicit payload_path
// WHEN harness.inject is called
// THEN it still accepts — exercising the "envelope" (inline JSON) input path
// as an alternative to envelope_path.
func TestInject_InlineEnvelope_HappyPath(t *testing.T) {
	raw, err := os.ReadFile(fixture("happy.envelope.json"))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	var inline map[string]interface{}
	if err := json.Unmarshal(raw, &inline); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}

	result, _ := injectRoundtrip(t, map[string]interface{}{
		"thread_id":    "a6e90c74-341f-4dd0-a255-ef89811682a2",
		"envelope":     inline,
		"payload_path": fixture("payload.md"),
	})
	if result["isError"] != false {
		t.Fatalf("isError = %v, want false; result: %v", result["isError"], result)
	}
	payload := injectPayload(t, result)
	if payload["ok"] != true {
		t.Fatalf("ok = %v, want true (inline envelope + payload_path); payload: %v", payload["ok"], payload)
	}
}

// ─── Argument validation ───────────────────────────────────────────────────

func TestInject_BothEnvelopeFormsGiven_Errors(t *testing.T) {
	result, _ := injectRoundtrip(t, map[string]interface{}{
		"thread_id":     "a6e90c74-341f-4dd0-a255-ef89811682a2",
		"envelope_path": fixture("happy.envelope.json"),
		"envelope":      map[string]interface{}{"foo": "bar"},
	})
	if result["isError"] != true {
		t.Errorf("isError = %v, want true when both envelope_path and envelope are given", result["isError"])
	}
}

func TestInject_NeitherEnvelopeFormGiven_Errors(t *testing.T) {
	result, _ := injectRoundtrip(t, map[string]interface{}{
		"thread_id": "a6e90c74-341f-4dd0-a255-ef89811682a2",
	})
	if result["isError"] != true {
		t.Errorf("isError = %v, want true when neither envelope_path nor envelope is given", result["isError"])
	}
}

// ─── L1-L4 refusals (shared verifyEnvelope path) ───────────────────────────

// GIVEN an envelope whose integrity.value/artifact.sha256 agree with each
// other but not with the real artifact bytes
// WHEN harness.inject is called
// THEN it refuses with an L2 integrity error, and a refuse trace event is
// appended.
func TestInject_TamperedArtifact_Refuses(t *testing.T) {
	result, traceRoot := injectRoundtrip(t, map[string]interface{}{
		"thread_id":     "be772673-7986-4f08-9e91-53b8eb3c021a",
		"envelope_path": fixture("tamper.envelope.json"),
	})
	if result["isError"] != false {
		t.Fatalf("isError = %v, want false (refuse is a valid response, not a protocol error)", result["isError"])
	}
	payload := injectPayload(t, result)
	if payload["ok"] != false {
		t.Fatalf("ok = %v, want false (tampered artifact)", payload["ok"])
	}
	if !errorsContain(t, payload, "L2") {
		t.Errorf("errors = %v, want an L2 integrity error", payload["errors"])
	}
	assertRefuseTraceEvent(t, traceRoot, "be772673-7986-4f08-9e91-53b8eb3c021a")
}

// GIVEN an envelope on an edge with no vendored contract
// WHEN harness.inject is called
// THEN it refuses with an L3 edge error.
func TestInject_UndeclaredEdge_Refuses(t *testing.T) {
	result, traceRoot := injectRoundtrip(t, map[string]interface{}{
		"thread_id":     "a8c1db38-6896-4b6d-bbc3-12b63a4cd500",
		"envelope_path": fixture("undeclared-edge.envelope.json"),
	})
	payload := injectPayload(t, result)
	if payload["ok"] != false {
		t.Fatalf("ok = %v, want false (undeclared edge)", payload["ok"])
	}
	if !errorsContain(t, payload, "L3/L4") {
		t.Errorf("errors = %v, want an L3/L4 edge error", payload["errors"])
	}
	assertRefuseTraceEvent(t, traceRoot, "a8c1db38-6896-4b6d-bbc3-12b63a4cd500")
}

// ─── ISE gates ──────────────────────────────────────────────────────────────

// GIVEN an envelope whose ise.assertion_grade is not in the closed set
// WHEN harness.inject is called
// THEN it refuses citing the ISE S-1 shape gate (ECL §6.5.2).
func TestInject_ISEShapeRefuse(t *testing.T) {
	result, traceRoot := injectRoundtrip(t, map[string]interface{}{
		"thread_id":     "0f549a8d-85a8-4e43-b522-26d2dc7bb45e",
		"envelope_path": fixture("ise-shape-refuse.envelope.json"),
	})
	payload := injectPayload(t, result)
	if payload["ok"] != false {
		t.Fatalf("ok = %v, want false (malformed ise.assertion_grade)", payload["ok"])
	}
	if !errorsContain(t, payload, "ISE S-1") {
		t.Errorf("errors = %v, want an ISE S-1 shape error", payload["errors"])
	}
	assertRefuseTraceEvent(t, traceRoot, "0f549a8d-85a8-4e43-b522-26d2dc7bb45e")
}

// GIVEN a DELEGATE envelope with ise.receiver_authorization.auto_route=false,
// otherwise fully valid (schema/integrity/edge/performative all pass)
// WHEN harness.inject is called
// THEN it refuses citing the ISE S-2 authorization gate (ECL §6.5.6) in
// isolation — no other error should be present.
//
// DECIDE is the performative named in the design brief, but no vendored
// contract currently allows DECIDE at all (see
// TestInject_AuthorizationGate_Decide_MultiReasonRefuse below for that
// combination); DELEGATE is allowed on atlas->kupo, so it is used here to
// exercise the S-2 gate in isolation from any L3/L4 refusal.
func TestInject_AuthorizationGate_Delegate_IsolatedRefuse(t *testing.T) {
	result, traceRoot := injectRoundtrip(t, map[string]interface{}{
		"thread_id":     "adbd7d2e-964a-4d42-9904-601899d3bf54",
		"envelope_path": fixture("auth-gate-refuse.envelope.json"),
	})
	payload := injectPayload(t, result)
	if payload["ok"] != false {
		t.Fatalf("ok = %v, want false (DELEGATE with auto_route:false)", payload["ok"])
	}
	errs, _ := payload["errors"].([]interface{})
	if len(errs) != 1 {
		t.Fatalf("errors = %v, want exactly 1 (isolated ISE S-2 refusal)", errs)
	}
	if !errorsContain(t, payload, "ISE S-2") {
		t.Errorf("errors = %v, want an ISE S-2 authorization error", payload["errors"])
	}
	assertRefuseTraceEvent(t, traceRoot, "adbd7d2e-964a-4d42-9904-601899d3bf54")
}

// GIVEN a DECIDE envelope with ise.receiver_authorization.auto_route=false
// (the exact performative named in the design brief)
// WHEN harness.inject is called
// THEN it refuses citing BOTH the ISE S-2 authorization gate and an L3/L4
// edge error — no vendored contract allows DECIDE at all, so this
// performative can never reach an "isolated" S-2-only refusal today.
func TestInject_AuthorizationGate_Decide_MultiReasonRefuse(t *testing.T) {
	result, _ := injectRoundtrip(t, map[string]interface{}{
		"thread_id":     "107ee4c0-f6de-4fe9-9f48-af41f8208a25",
		"envelope_path": fixture("decide-auth-gate.envelope.json"),
	})
	payload := injectPayload(t, result)
	if payload["ok"] != false {
		t.Fatalf("ok = %v, want false (DECIDE with auto_route:false)", payload["ok"])
	}
	if !errorsContain(t, payload, "ISE S-2") {
		t.Errorf("errors = %v, want an ISE S-2 authorization error", payload["errors"])
	}
	if !errorsContain(t, payload, "L3/L4") {
		t.Errorf("errors = %v, want an L3/L4 error (no contract allows DECIDE)", payload["errors"])
	}
}

// GIVEN an envelope with constraints.trust_level=high and no ise block
// WHEN harness.inject is called
// THEN it refuses citing the ISE S-3 trust-floor gate at the ECL 2.1
// promoted MUST posture (ECL §6.5.5) — harness.inject enforces this
// regardless of the envelope's own declared envelope_version.
func TestInject_HighTrustNoISE_Refuses(t *testing.T) {
	result, traceRoot := injectRoundtrip(t, map[string]interface{}{
		"thread_id":     "2d345015-5983-4f78-b85b-d1bc490d59ec",
		"envelope_path": fixture("high-trust-no-ise.envelope.json"),
	})
	payload := injectPayload(t, result)
	if payload["ok"] != false {
		t.Fatalf("ok = %v, want false (trust_level:high, no ise)", payload["ok"])
	}
	errs, _ := payload["errors"].([]interface{})
	if len(errs) != 1 {
		t.Fatalf("errors = %v, want exactly 1 (isolated ISE S-3 refusal)", errs)
	}
	if !errorsContain(t, payload, "ISE S-3") {
		t.Errorf("errors = %v, want an ISE S-3 trust-floor error", payload["errors"])
	}
	assertRefuseTraceEvent(t, traceRoot, "2d345015-5983-4f78-b85b-d1bc490d59ec")
}

// ─── thread_id consistency ──────────────────────────────────────────────────

// GIVEN an envelope whose own thread_id disagrees with the requested
// thread_id
// WHEN harness.inject is called
// THEN it refuses with a thread_id mismatch error.
func TestInject_ThreadIDMismatch_Refuses(t *testing.T) {
	result, _ := injectRoundtrip(t, map[string]interface{}{
		"thread_id":     "00000000-0000-0000-0000-000000000000",
		"envelope_path": fixture("happy.envelope.json"),
	})
	payload := injectPayload(t, result)
	if payload["ok"] != false {
		t.Fatalf("ok = %v, want false (thread_id mismatch)", payload["ok"])
	}
	if !errorsContain(t, payload, "thread_id mismatch") {
		t.Errorf("errors = %v, want a thread_id mismatch error", payload["errors"])
	}
}

// ─── helpers ────────────────────────────────────────────────────────────────

// assertRefuseTraceEvent asserts that the thread's trace file (new flat-file
// layout) contains exactly one refuse event.
func assertRefuseTraceEvent(t *testing.T, traceRoot, threadID string) {
	t.Helper()
	tracePath := trace.TracePath(traceRoot, threadID)
	events, err := trace.ReadAll(tracePath)
	if err != nil {
		t.Fatalf("reading trace file %s: %v", tracePath, err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d trace events, want 1 refuse event", len(events))
	}
	if events[0].Kind != trace.KindRefuse {
		t.Errorf("event kind = %q, want %q", events[0].Kind, trace.KindRefuse)
	}
	if events[0].Detail == "" {
		t.Errorf("refuse event Detail is empty, want the joined refusal reasons")
	}
}
