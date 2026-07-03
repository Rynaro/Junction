// Tool 4: harness.inject — human/orchestrator-in-the-loop typed-envelope
// injection into a running Junction thread (Junction spec §5.7 F-HUMAN-EDGE;
// ECL §6.5 ISE trust hierarchy).
//
// harness.inject runs the same L1 (schema) / L2 (integrity) / L3 (edge) /
// L4 (performative) checks as harness.verify — via the shared verifyEnvelope
// helper in tools.go, never duplicated — and layers ISE enforcement (ECL
// §6.5) on top. An envelope that passes L1-L4 and every ISE gate is recorded
// into the thread and a human_inject trace event is appended; anything else
// is refused and a refuse trace event is appended, so every inject attempt
// (accepted or not) leaves an audit trail.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Rynaro/Junction/internal/envelope"
	"github.com/Rynaro/Junction/internal/trace"
)

// injectInput is the input schema for harness.inject. Exactly one of
// EnvelopePath or Envelope must be provided.
type injectInput struct {
	ThreadID     string          `json:"thread_id"`
	EnvelopePath string          `json:"envelope_path,omitempty"`
	Envelope     json.RawMessage `json:"envelope,omitempty"`
	PayloadPath  string          `json:"payload_path,omitempty"`
}

func injectDef() ToolDef {
	schema := mustMarshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"thread_id": map[string]interface{}{
				"type":        "string",
				"description": "The Junction thread ID to inject the envelope into.",
			},
			"envelope_path": map[string]interface{}{
				"type":        "string",
				"description": "Path to a human/orchestrator-authored ECL envelope JSON file on disk. Provide exactly one of envelope_path or envelope.",
			},
			"envelope": map[string]interface{}{
				"type":        "object",
				"description": "Inline ECL envelope JSON, as an alternative to envelope_path. Provide exactly one of envelope_path or envelope.",
			},
			"payload_path": map[string]interface{}{
				"type": "string",
				"description": "Path to the artifact file that artifact.sha256/integrity.value were computed over. " +
					"Required when envelope is inline (there is no envelope file to resolve artifact.path relative " +
					"to). Optional when envelope_path is set — defaults to artifact.path resolved relative to " +
					"envelope_path's directory (the same resolution harness.verify uses).",
			},
		},
		"required": []string{"thread_id"},
	})
	return ToolDef{
		Name: "harness.inject",
		Description: "Inject a human/orchestrator-authored ECL envelope into a running Junction thread " +
			"(Junction spec §5.7 F-HUMAN-EDGE; ECL §6.5 ISE trust hierarchy). Runs the same L1 (schema) / " +
			"L2 (integrity) / L3 (edge) / L4 (performative) checks as harness.verify, plus ISE enforcement: " +
			"(1) shape — when the envelope carries an ise block, ise.assertion_grade must be one of the closed " +
			"set {unverified, self-attested, validated, human-reviewed} (ECL §6.5.2, gate S-1); a malformed " +
			"receiver_authorization (non-boolean fields) fails envelope parsing outright. (2) authorization gate " +
			"(ECL §6.5.6, gate S-2, MUST) — a DECIDE or DELEGATE envelope is refused when " +
			"ise.receiver_authorization.auto_route=false: injecting a routing/delegating decision is itself an " +
			"act of automatic routing, which that flag explicitly withholds authorization for. (3) trust floor " +
			"(ECL §6.5.5, gate S-3) — constraints.trust_level=high without an ise block is refused; " +
			"harness.inject always enforces the ECL 2.1 promoted MUST posture for this gate (not the v2.0 " +
			"SHOULD-level warning) regardless of the envelope's own declared envelope_version, because " +
			"injection is a human-in-the-loop trust boundary and adopts the strictest available posture. " +
			"On accept: the envelope is recorded into the thread and a human_inject trace event is appended; " +
			"returns {ok:true, thread_id, message_id, event_seq, recorded_path}. On refuse: a refuse trace " +
			"event is appended; returns {ok:false, errors:[...]}.",
		InputSchema: schema,
	}
}

// validISEAssertionGrades is the closed set of ise.assertion_grade values
// (ECL §6.5.2).
var validISEAssertionGrades = map[string]bool{
	"unverified":     true,
	"self-attested":  true,
	"validated":      true,
	"human-reviewed": true,
}

// checkISE runs harness.inject's ISE trust-hierarchy gates (ECL §6.5) on a
// parsed, L1-schema-valid envelope. It returns the list of refusal reasons;
// an empty slice means every ISE gate passed (including the vacuous case
// where ise is absent and trust_level is not high).
//
// Gates (see injectDef's tool description for the full narrative mapping):
//
//   - S-1 shape (ECL §6.5.2): when ise is present, ise.assertion_grade must
//     be one of the four closed values.
//   - S-2 authorization (ECL §6.5.6, MUST): a DECIDE/DELEGATE envelope is
//     refused when ise.receiver_authorization.auto_route=false.
//   - S-3 trust floor (ECL §6.5.5): constraints.trust_level=high requires an
//     ise block. ECL v2.0 makes this a SHOULD-level warning; v2.1 promotes
//     it to MUST. harness.inject always enforces the v2.1 MUST posture.
func checkISE(env *envelope.Envelope) []string {
	var errs []string

	if env.ISE != nil && !validISEAssertionGrades[env.ISE.AssertionGrade] {
		errs = append(errs, fmt.Sprintf(
			"ISE S-1 (ECL §6.5.2): ise.assertion_grade %q is not one of the closed set "+
				"{unverified, self-attested, validated, human-reviewed}",
			env.ISE.AssertionGrade))
	}

	if (env.Performative == "DECIDE" || env.Performative == "DELEGATE") && !env.AutoRouteAllowed() {
		errs = append(errs, fmt.Sprintf(
			"ISE S-2 (ECL §6.5.6, MUST): performative %s requires ise.receiver_authorization.auto_route=true "+
				"to inject — injecting a %s is itself an act of automatic routing, and this envelope's "+
				"receiver_authorization explicitly withholds that authorization",
			env.Performative, env.Performative))
	}

	if env.Constraints != nil && env.Constraints.TrustLevel == "high" && env.ISE == nil {
		errs = append(errs, "ISE S-3 (ECL §6.5.5, v2.1-promoted MUST posture): constraints.trust_level=high "+
			"requires an ise block — harness.inject enforces the strictest ECL posture for this gate "+
			"regardless of the envelope's declared envelope_version")
	}

	return errs
}

// summariseISE renders a short, human-readable ISE gate summary for the
// human_inject trace event's Detail field.
func summariseISE(env *envelope.Envelope) string {
	if env.ISE == nil {
		return "ise=absent"
	}
	return fmt.Sprintf("ise.assertion_grade=%s auto_route=%v auto_merge=%v auto_deploy=%v",
		env.ISE.AssertionGrade, env.AutoRouteAllowed(), env.AutoMergeAllowed(), env.AutoDeployAllowed())
}

// handleInject implements harness.inject. See the package doc comment and
// injectDef's Description for the full pipeline.
func handleInject(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in injectInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("harness.inject: invalid arguments: %w", err)
	}
	if in.ThreadID == "" {
		return nil, fmt.Errorf("harness.inject: thread_id is required")
	}
	hasPath := in.EnvelopePath != ""
	hasInline := len(in.Envelope) > 0
	if !hasPath && !hasInline {
		return nil, fmt.Errorf("harness.inject: one of envelope_path or envelope is required")
	}
	if hasPath && hasInline {
		return nil, fmt.Errorf("harness.inject: envelope_path and envelope are mutually exclusive — provide exactly one")
	}

	var raw []byte
	if hasPath {
		b, err := os.ReadFile(in.EnvelopePath)
		if err != nil {
			return nil, fmt.Errorf("harness.inject: reading envelope: %w", err)
		}
		raw = b
	} else {
		raw = in.Envelope
	}

	// L1-L4 — the exact same checks harness.verify runs, never duplicated.
	env, errs := verifyEnvelope(raw, func(e *envelope.Envelope) string {
		if in.PayloadPath != "" {
			return in.PayloadPath
		}
		if in.EnvelopePath != "" {
			return resolveArtifactPath(in.EnvelopePath, e.Artifact.Path)
		}
		return e.Artifact.Path
	})

	// ISE gates (§6.5) — only meaningful once the envelope parsed; a nil env
	// already means errs carries an unrecoverable parse failure.
	if env != nil {
		errs = append(errs, checkISE(env)...)
	}

	// thread_id consistency: an envelope that names a different thread than
	// the one the caller asked to inject into is refused too.
	if env != nil && env.ThreadID != "" && env.ThreadID != in.ThreadID {
		errs = append(errs, fmt.Sprintf(
			"thread_id mismatch: envelope.thread_id=%q, requested thread_id=%q", env.ThreadID, in.ThreadID))
	}

	traceRoot := trace.ResolveTraceRoot("")
	journal, jErr := trace.Open(traceRoot, in.ThreadID)
	if jErr != nil {
		return nil, fmt.Errorf("harness.inject: opening trace journal: %w", jErr)
	}
	defer journal.Close()

	messageID, from, to, performative := "", "", "", ""
	if env != nil {
		messageID = env.MessageID
		from = env.From.Eidolon + "@" + env.From.Version
		to = env.To.Eidolon + "@" + env.To.Version
		performative = env.Performative
	}

	if len(errs) > 0 {
		if aErr := journal.AppendRefuse(messageID, strings.Join(errs, "; ")); aErr != nil {
			return nil, fmt.Errorf("harness.inject: appending refuse trace event: %w", aErr)
		}
		result := map[string]interface{}{
			"ok":        false,
			"errors":    errs,
			"thread_id": in.ThreadID,
		}
		return mustMarshal(result), nil
	}

	// Accept: record the envelope into the thread's trace-root workspace so
	// post-hoc audit can find exactly what was injected, then append the
	// human_inject trace event.
	injectDir := filepath.Join(traceRoot, in.ThreadID, "inject")
	if err := os.MkdirAll(injectDir, 0o755); err != nil {
		return nil, fmt.Errorf("harness.inject: creating inject record directory: %w", err)
	}
	recordedPath := filepath.Join(injectDir, messageID+".envelope.json")
	if err := os.WriteFile(recordedPath, raw, 0o644); err != nil {
		return nil, fmt.Errorf("harness.inject: recording envelope: %w", err)
	}

	if aErr := journal.AppendHumanInject(messageID, from, to, performative, true, true, true, true, summariseISE(env)); aErr != nil {
		return nil, fmt.Errorf("harness.inject: appending human_inject trace event: %w", aErr)
	}

	eventSeq, cErr := journal.CountEvents()
	if cErr != nil {
		return nil, fmt.Errorf("harness.inject: counting trace events: %w", cErr)
	}

	result := map[string]interface{}{
		"ok":            true,
		"thread_id":     in.ThreadID,
		"message_id":    messageID,
		"event_seq":     eventSeq,
		"recorded_path": recordedPath,
	}
	return mustMarshal(result), nil
}
