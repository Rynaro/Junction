package trace_test

// Tests for the trace package (story S3 — append-only JSONL trace journal;
// 0.4.0 — ECL §5.1.1 trace-root reconciliation).

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Rynaro/Junction/internal/trace"
)

const testThreadID = "4042b976-63b7-4bc8-bbcf-15205a8e0ffd"

// ─── Open ────────────────────────────────────────────────────────────────────

// GIVEN a fresh trace root
// WHEN Open is called
// THEN it creates the root (not a per-thread subdirectory) and the journal
// file is the flat <root>/<threadID>.jsonl — the exact ECL §5.1.1 shape.
func TestOpen_NewDefaultPathShape(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	j, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer j.Close()

	wantPath := filepath.Join(root, testThreadID+".jsonl")
	if j.Path() != wantPath {
		t.Errorf("Path() = %q, want %q", j.Path(), wantPath)
	}
	if _, err := os.Stat(wantPath); err != nil {
		t.Errorf("Open did not create flat journal file %s: %v", wantPath, err)
	}

	// No per-thread subdirectory should be created (that was the pre-0.4.0
	// nested layout).
	threadDir := filepath.Join(root, testThreadID)
	if info, err := os.Stat(threadDir); err == nil && info.IsDir() {
		t.Errorf("Open created a per-thread subdirectory %s — 0.4.0 uses a flat file", threadDir)
	}
}

// GIVEN the trace package constants
// WHEN DefaultTraceRoot is inspected
// THEN it matches ECL §5.1.1 exactly: .eidolons/.trace/<thread_id>.jsonl.
func TestDefaultTraceRoot_MatchesECL511(t *testing.T) {
	t.Parallel()
	if trace.DefaultTraceRoot != ".eidolons/.trace" {
		t.Errorf("DefaultTraceRoot = %q, want %q", trace.DefaultTraceRoot, ".eidolons/.trace")
	}
	got := trace.TracePath(trace.DefaultTraceRoot, testThreadID)
	want := ".eidolons/.trace/" + testThreadID + ".jsonl"
	if filepath.ToSlash(got) != want {
		t.Errorf("TracePath = %q, want %q", got, want)
	}
}

func TestOpen_Idempotent(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	j1, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatalf("Open #1: %v", err)
	}
	j1.Close()

	j2, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatalf("Open #2 (idempotent): %v", err)
	}
	j2.Close()
}

// ─── Append ──────────────────────────────────────────────────────────────────

func TestAppend_RequiresKind(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	j, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()

	err = j.Append(trace.Event{}) // no Kind
	if err == nil {
		t.Fatal("Append with empty Kind = nil, want error")
	}
}

// ─── AppendEnvelope + ReadAll round-trip ─────────────────────────────────────

func TestAppendEnvelope_RoundTrip(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	j, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatal(err)
	}

	err = j.AppendEnvelope(
		"msg-001", "msg-000",
		"atlas@1.4.2", "spectra@4.2.11",
		"PROPOSE", "sha256", "claude-test", "standard",
		380,
	)
	if err != nil {
		t.Fatalf("AppendEnvelope: %v", err)
	}
	j.Close()

	events, err := trace.ReadAll(j.Path())
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("ReadAll: got %d events, want 1", len(events))
	}
	e := events[0]
	if e.Kind != trace.KindEnvelope {
		t.Errorf("kind = %q, want %q", e.Kind, trace.KindEnvelope)
	}
	if e.MessageID != "msg-001" {
		t.Errorf("message_id = %q, want msg-001", e.MessageID)
	}
	if e.Performative != "PROPOSE" {
		t.Errorf("performative = %q, want PROPOSE", e.Performative)
	}
	if e.ThreadID != testThreadID {
		t.Errorf("thread_id = %q, want %q", e.ThreadID, testThreadID)
	}
}

// ─── AppendVerify ─────────────────────────────────────────────────────────────

func TestAppendVerify_AllPass(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	j, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.AppendVerify("msg-001", true, true, true, true, ""); err != nil {
		t.Fatalf("AppendVerify failed: %v", err)
	}
	j.Close()

	events, _ := trace.ReadAll(j.Path())
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	e := events[0]
	if e.Kind != trace.KindVerify {
		t.Errorf("kind = %q, want verify", e.Kind)
	}
	if e.SchemaOK == nil || !*e.SchemaOK {
		t.Error("schema_ok should be true")
	}
	if e.IntegrityOK == nil || !*e.IntegrityOK {
		t.Error("integrity_ok should be true")
	}
	if e.EdgeOK == nil || !*e.EdgeOK {
		t.Error("edge_ok should be true")
	}
	if e.PerformOK == nil || !*e.PerformOK {
		t.Error("perform_ok should be true")
	}
}

// ─── Multiple events append-only ────────────────────────────────────────────

func TestJournal_MultipleAppends(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	j, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatal(err)
	}

	if err := j.AppendEnvelope("m1", "", "atlas@1.4.2", "spectra@4.2.11", "PROPOSE", "sha256", "m", "standard", 100); err != nil {
		t.Fatalf("AppendEnvelope failed: %v", err)
	}
	if err := j.AppendVerify("m1", true, true, true, true, ""); err != nil {
		t.Fatalf("AppendVerify failed: %v", err)
	}
	if err := j.AppendDispatch("S0", "m1", "atlas@1.4.2", "spectra@4.2.11", "shell", ""); err != nil {
		t.Fatalf("AppendDispatch failed: %v", err)
	}
	if err := j.AppendExit("S0", 0, ""); err != nil {
		t.Fatalf("AppendExit failed: %v", err)
	}
	j.Close()

	events, err := trace.ReadAll(j.Path())
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if len(events) != 4 {
		t.Fatalf("got %d events, want 4", len(events))
	}
	kinds := []trace.EventKind{
		trace.KindEnvelope, trace.KindVerify, trace.KindDispatch, trace.KindExit,
	}
	for i, want := range kinds {
		if events[i].Kind != want {
			t.Errorf("events[%d].kind = %q, want %q", i, events[i].Kind, want)
		}
	}
}

// ─── AppendError ─────────────────────────────────────────────────────────────

func TestAppendError(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	j, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.AppendError("S1", "something went wrong"); err != nil {
		t.Fatalf("AppendError failed: %v", err)
	}
	j.Close()

	events, _ := trace.ReadAll(j.Path())
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if events[0].Kind != trace.KindError {
		t.Errorf("kind = %q, want error", events[0].Kind)
	}
	if events[0].Error != "something went wrong" {
		t.Errorf("error = %q, unexpected", events[0].Error)
	}
}

// ─── ReadAll on existing ECL example trace ───────────────────────────────────

func TestReadAll_ExistingECLTrace(t *testing.T) {
	t.Parallel()
	// Use the known-good trace from ECL examples via testdata.
	path := filepath.Join("..", "..", "testdata", "trace",
		"4042b976-63b7-4bc8-bbcf-15205a8e0ffd.jsonl")
	events, err := trace.ReadAll(path)
	if err != nil {
		t.Skipf("ECL example trace not in testdata (skipping): %v", err)
	}
	if len(events) == 0 {
		t.Error("ReadAll returned 0 events for the ECL example trace")
	}
}

// ─── ResolveTraceRoot ─────────────────────────────────────────────────────────

// GIVEN an explicit override
// WHEN ResolveTraceRoot is called
// THEN the override wins regardless of the environment.
func TestResolveTraceRoot_OverrideWins(t *testing.T) {
	t.Setenv(trace.TraceRootEnvVar, "/env/root")
	got := trace.ResolveTraceRoot("/explicit/root")
	if got != "/explicit/root" {
		t.Errorf("ResolveTraceRoot(explicit) = %q, want /explicit/root", got)
	}
}

// GIVEN no override but JUNCTION_TRACE_ROOT set
// WHEN ResolveTraceRoot is called
// THEN the environment variable wins.
func TestResolveTraceRoot_EnvOverridesDefault(t *testing.T) {
	t.Setenv(trace.TraceRootEnvVar, "/env/root")
	got := trace.ResolveTraceRoot("")
	if got != "/env/root" {
		t.Errorf("ResolveTraceRoot(\"\") = %q, want /env/root", got)
	}
}

// GIVEN neither an override nor JUNCTION_TRACE_ROOT
// WHEN ResolveTraceRoot is called
// THEN DefaultTraceRoot (.eidolons/.trace) is returned.
func TestResolveTraceRoot_FallsBackToDefault(t *testing.T) {
	t.Setenv(trace.TraceRootEnvVar, "")
	got := trace.ResolveTraceRoot("")
	if got != trace.DefaultTraceRoot {
		t.Errorf("ResolveTraceRoot(\"\") = %q, want %q", got, trace.DefaultTraceRoot)
	}
}

// ─── ReadAllForThread — legacy trace-root read fallback ───────────────────────

// GIVEN a thread trace written in the pre-0.4.0 nested layout only
// WHEN ReadAllForThread is called
// THEN it falls back to the legacy path and returns the events — old traces
// stay readable even though Open/Append now only write the flat layout.
func TestReadAllForThread_LegacyFallback(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	legacyPath := trace.LegacyTracePath(root, testThreadID)
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatalf("mkdir legacy dir: %v", err)
	}
	line := `{"kind":"envelope","ts":"2026-05-12T00:12:14Z","thread_id":"` + testThreadID + `","message_id":"legacy-msg-1"}` + "\n"
	if err := os.WriteFile(legacyPath, []byte(line), 0o644); err != nil {
		t.Fatalf("writing legacy trace: %v", err)
	}

	events, err := trace.ReadAllForThread(root, testThreadID)
	if err != nil {
		t.Fatalf("ReadAllForThread: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if events[0].MessageID != "legacy-msg-1" {
		t.Errorf("message_id = %q, want legacy-msg-1", events[0].MessageID)
	}
}

// GIVEN a thread with both a current flat-file trace and a legacy nested
// trace present
// WHEN ReadAllForThread is called
// THEN the current flat-file layout takes precedence (Open/Append never
// write the legacy layout again once a thread has been touched at 0.4.0+).
func TestReadAllForThread_PrefersCurrentLayout(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	// Legacy trace with one event.
	legacyPath := trace.LegacyTracePath(root, testThreadID)
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatalf("mkdir legacy dir: %v", err)
	}
	legacyLine := `{"kind":"envelope","ts":"2026-05-12T00:12:14Z","thread_id":"` + testThreadID + `","message_id":"legacy-msg"}` + "\n"
	if err := os.WriteFile(legacyPath, []byte(legacyLine), 0o644); err != nil {
		t.Fatalf("writing legacy trace: %v", err)
	}

	// Current-layout trace with a different event, via the real Open/Append path.
	j, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := j.AppendError("S0", "current-layout event"); err != nil {
		t.Fatalf("AppendError: %v", err)
	}
	j.Close()

	events, err := trace.ReadAllForThread(root, testThreadID)
	if err != nil {
		t.Fatalf("ReadAllForThread: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1 (current layout only)", len(events))
	}
	if events[0].Error != "current-layout event" {
		t.Errorf("event = %+v, want the current-layout event", events[0])
	}
}

// ─── CountEvents ────────────────────────────────────────────────────────────

// GIVEN a journal with N appended events
// WHEN CountEvents is called
// THEN it returns N, giving a stable 1-indexed sequence number for the most
// recently appended event.
func TestCountEvents(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	j, err := trace.Open(root, testThreadID)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()

	if n, err := j.CountEvents(); err != nil || n != 0 {
		t.Fatalf("CountEvents (empty) = %d, %v; want 0, nil", n, err)
	}
	if err := j.AppendError("S0", "one"); err != nil {
		t.Fatal(err)
	}
	if n, err := j.CountEvents(); err != nil || n != 1 {
		t.Fatalf("CountEvents (after 1 append) = %d, %v; want 1, nil", n, err)
	}
	if err := j.AppendError("S1", "two"); err != nil {
		t.Fatal(err)
	}
	if n, err := j.CountEvents(); err != nil || n != 2 {
		t.Fatalf("CountEvents (after 2 appends) = %d, %v; want 2, nil", n, err)
	}
}
