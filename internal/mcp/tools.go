package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Rynaro/Junction/internal/contract"
	"github.com/Rynaro/Junction/internal/contracts"
	"github.com/Rynaro/Junction/internal/dispatch"
	"github.com/Rynaro/Junction/internal/envelope"
	"github.com/Rynaro/Junction/internal/plan"
	"github.com/Rynaro/Junction/internal/trace"
)

// HandlerFunc is the signature for a tool handler.
// args is the raw JSON object from the tools/call "arguments" field.
// The return value is a JSON-encodable payload that will be text-encoded
// in the tools/call response content list.
type HandlerFunc func(ctx context.Context, args json.RawMessage) (json.RawMessage, error)

// Registry holds the tool definitions and their handlers.
type Registry struct {
	defs     []ToolDef
	handlers map[string]HandlerFunc
}

// NewRegistry constructs a Registry pre-populated with the four harness.*
// tools wired to their handlers.
func NewRegistry(reg *contract.Registry) *Registry {
	return NewRegistryWithServer(reg, nil)
}

// NewRegistryWithServer constructs a Registry with a reference to the MCP
// server (used by harness.run to inject the reasoning step). srv may be nil
// for tests that do not need the reasoning integration.
func NewRegistryWithServer(reg *contract.Registry, srv *Server) *Registry {
	r := &Registry{handlers: make(map[string]HandlerFunc)}
	r.register(planFromPromptDef(), handlePlanFromPrompt)
	r.register(runDef(), makeRunHandler(srv))
	r.register(verifyDef(), handleVerify)
	r.register(injectDef(), handleInject)
	_ = reg // unused: verifyEnvelope (shared by harness.verify/harness.inject) builds its
	// own fresh contract.Registry per call rather than reusing the one passed in here.
	return r
}

// NewRegistryDefault constructs a Registry using the embedded contract set.
// Use NewRegistryDefaultWithServer to also wire the MCP server reference for
// v0.2 reasoning integration.
func NewRegistryDefault() (*Registry, error) {
	return NewRegistryDefaultWithServer(nil)
}

// NewRegistryDefaultWithServer constructs a Registry using the embedded
// contract set and a reference to the MCP server (used by harness.run to
// inject the reasoning step in v0.2).
func NewRegistryDefaultWithServer(srv *Server) (*Registry, error) {
	reg, errs := contract.NewRegistryFromFS(contracts.Contracts, ".")
	if len(errs) > 0 {
		// Log warnings but continue — soft load errors should not block the
		// MCP server from starting.
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "mcp: contract load warning: %s\n", e)
		}
	}
	return NewRegistryWithServer(reg, srv), nil
}

// register adds one tool to the registry.
func (r *Registry) register(def ToolDef, h HandlerFunc) {
	r.defs = append(r.defs, def)
	r.handlers[def.Name] = h
}

// Definitions returns the tool catalog for tools/list responses.
func (r *Registry) Definitions() []ToolDef {
	return r.defs
}

// Handler returns the handler for the named tool, or false if not found.
func (r *Registry) Handler(name string) (HandlerFunc, bool) {
	h, ok := r.handlers[name]
	return h, ok
}

// ─── Tool 1: harness.plan_from_prompt ────────────────────────────────────────

// planFromPromptInput is the input schema for harness.plan_from_prompt.
type planFromPromptInput struct {
	Prompt string `json:"prompt"`
}

func planFromPromptDef() ToolDef {
	schema := mustMarshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"prompt": map[string]interface{}{
				"type":        "string",
				"description": "A natural-language description of the Eidolon team task to plan.",
			},
		},
		"required": []string{"prompt"},
	})
	return ToolDef{
		Name: "harness.plan_from_prompt",
		Description: "STUB (by design, not a v0.1 placeholder) — In the two-phase Junction model the host LLM " +
			"(Claude Code) is the planner; Junction executes the plan. This tool intentionally has no " +
			"plan-generation implementation and is not on a roadmap to gain one. Construct a plan.json " +
			"manually (see §7.5 of the Junction spec) and call harness.run with its path.",
		InputSchema: schema,
	}
}

// handlePlanFromPrompt is a permanent stub by design — not a "not yet
// implemented" placeholder. The host LLM (Claude Code) is the planner in the
// two-phase model (round-6 §0, §5.2). Junction executes plans authored by the
// LLM — it does not generate them, and this tool has no roadmap item to add
// that. The stub is clearly flagged in the inputSchema description so
// callers understand the limitation is intentional.
func handlePlanFromPrompt(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in planFromPromptInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("harness.plan_from_prompt: invalid arguments: %w", err)
	}
	result := map[string]interface{}{
		"stub":        true,
		"message":     "harness.plan_from_prompt has no plan-generation implementation by design — the host LLM is the planner. Construct a plan.json per §7.5 and call harness.run with its path.",
		"prompt_echo": in.Prompt,
	}
	return mustMarshal(result), nil
}

// ─── Tool 2: harness.run ─────────────────────────────────────────────────────

// runInput is the input schema for harness.run.
type runInput struct {
	PlanPath string `json:"plan_path"`
}

func runDef() ToolDef {
	schema := mustMarshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"plan_path": map[string]interface{}{
				"type":        "string",
				"description": "Absolute or relative path to the plan.json file (§7.5 shape).",
			},
		},
		"required": []string{"plan_path"},
	})
	return ToolDef{
		Name:        "harness.run",
		Description: "Execute a Junction plan. Reads plan.json at plan_path, dispatches each step via the appropriate executor, and returns the thread_id and trace_root so the host LLM can later call harness.verify.",
		InputSchema: schema,
	}
}

// makeRunHandler returns a handler that executes a Junction plan or single
// envelope. It uses shape detection: if the file at plan_path can be parsed
// as a plan.json (§7.5), it dispatches in-process via plan.Parse +
// dispatch.ChainExecutor; otherwise it falls back to invoking the junction
// binary with --envelope for single-envelope back-compat.
//
// thread_id and trace_root are derived from the actual dispatch result — not
// scraped from subprocess stdout.
//
// v0.2: srv is passed so that runPlanInProcess can inject the server's
// reasoning step into any ContainerExecutor. srv may be nil (backward compat).
func makeRunHandler(srv *Server) HandlerFunc {
	return func(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
		var in runInput
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("harness.run: invalid arguments: %w", err)
		}
		if in.PlanPath == "" {
			return nil, fmt.Errorf("harness.run: plan_path is required")
		}

		// Fast-fail: verify the file exists before any further processing.
		if _, statErr := os.Stat(in.PlanPath); statErr != nil {
			return nil, fmt.Errorf("harness.run: plan_path %q: %w", in.PlanPath, statErr)
		}

		// Shape detection: try to parse as plan.json; on success dispatch in-process.
		raw, err := os.ReadFile(in.PlanPath)
		if err != nil {
			return nil, fmt.Errorf("harness.run: reading file: %w", err)
		}
		p, planErr := plan.Parse(bytes.NewReader(raw))
		if planErr == nil {
			return runPlanInProcess(ctx, p, in.PlanPath, srv)
		}

		// Fall back to single-envelope shell-out (backward-compat).
		return runEnvelopeShellOut(ctx, in.PlanPath)
	}
}

// runPlanInProcess executes a parsed plan.json in-process using
// plan.SelectExecutor + dispatch.ChainExecutor. Returns thread_id and
// trace_root from the actual dispatch result.
//
// v0.2: srv is used to inject the reasoning step into ContainerExecutor.
// srv may be nil (backward compat / non-MCP callers).
func runPlanInProcess(ctx context.Context, p plan.Plan, planPath string, srv *Server) (json.RawMessage, error) {
	traceRoot := trace.ResolveTraceRoot("")

	reg, _ := contract.NewRegistryFromFS(contracts.Contracts, ".")
	opts := plan.ExecutorOptions{
		ProjectDir: cwd(),
		CacheDir:   eidolonsCacheDirMCP(),
	}
	mode := plan.ModeFromString(p.Executor)
	// MCP server always runs with --no-container=false; ShellExecutor is
	// chosen if plan.executor == "shell", otherwise ContainerExecutor.
	innerExec := plan.SelectExecutor(mode, false, opts)

	// v0.2: inject the server's reasoning step into any ContainerExecutor.
	if srv != nil {
		if ce, ok := innerExec.(*dispatch.ContainerExecutor); ok {
			if fn := srv.ReasoningStep(); fn != nil {
				ce.ReasoningStep = fn
			}
		}
	}

	chain := &dispatch.ChainExecutor{
		Executor:      innerExec,
		Registry:      reg,
		ThreadID:      p.ThreadID,
		BaseOutputDir: filepath.Join(traceRoot, p.ThreadID),
	}

	steps := p.ToChainSteps()
	_, chainErr := chain.Execute(ctx, steps)

	actualTraceRoot := filepath.Join(traceRoot, p.ThreadID)
	result := map[string]interface{}{
		"plan_path":  planPath,
		"thread_id":  p.ThreadID,
		"trace_root": actualTraceRoot,
		"step_count": len(steps),
	}
	if chainErr != nil {
		return nil, fmt.Errorf("harness.run: plan chain: %w", chainErr)
	}
	return mustMarshal(result), nil
}

// runEnvelopeShellOut invokes the junction binary with --envelope for the
// single-envelope back-compat path.
func runEnvelopeShellOut(ctx context.Context, envelopePath string) (json.RawMessage, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("harness.run: cannot resolve binary path: %w", err)
	}

	cmd := exec.CommandContext(ctx, self, "run", "--envelope", envelopePath)
	cmd.Env = os.Environ()
	out, runErr := cmd.CombinedOutput()

	exitCode := 0
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return nil, fmt.Errorf("harness.run: exec: %w", runErr)
		}
	}
	if exitCode != 0 {
		return nil, fmt.Errorf("harness.run: junction run exited %d: %s", exitCode, strings.TrimSpace(string(out)))
	}

	// For single-envelope mode, thread_id and trace_root are not available
	// in-process (we don't parse the envelope here to avoid duplication with
	// the subprocess). Return the defaults.
	result := map[string]interface{}{
		"exit_code":  exitCode,
		"plan_path":  envelopePath,
		"thread_id":  "",
		"trace_root": trace.ResolveTraceRoot(""),
	}
	return mustMarshal(result), nil
}

// cwd returns the current working directory for executor construction.
func cwd() string {
	d, err := os.Getwd()
	if err != nil {
		return "."
	}
	return d
}

// eidolonsCacheDirMCP returns the default ~/.eidolons/cache directory.
func eidolonsCacheDirMCP() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".eidolons", "cache")
}

// ─── Tool 3: harness.verify ──────────────────────────────────────────────────

// verifyInput is the input schema for harness.verify.
type verifyInput struct {
	EnvelopePath string `json:"envelope_path"`
}

func verifyDef() ToolDef {
	schema := mustMarshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"envelope_path": map[string]interface{}{
				"type":        "string",
				"description": "Path to the ECL envelope file to verify (L1–L4 checks).",
			},
		},
		"required": []string{"envelope_path"},
	})
	return ToolDef{
		Name:        "harness.verify",
		Description: "Verify an ECL envelope against the L1 (schema), L2 (integrity), L3 (edge), and L4 (performative) checks. Returns ok:true when all checks pass, or ok:false with an errors list.",
		InputSchema: schema,
	}
}

// handleVerify runs L1–L4 verification on an envelope file using the
// internal/envelope package — the same path that `junction verify` uses.
func handleVerify(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in verifyInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("harness.verify: invalid arguments: %w", err)
	}
	if in.EnvelopePath == "" {
		return nil, fmt.Errorf("harness.verify: envelope_path is required")
	}

	raw, err := os.ReadFile(in.EnvelopePath)
	if err != nil {
		return nil, fmt.Errorf("harness.verify: reading envelope: %w", err)
	}

	_, errs := verifyEnvelope(raw, func(e *envelope.Envelope) string {
		return resolveArtifactPath(in.EnvelopePath, e.Artifact.Path)
	})

	result := map[string]interface{}{
		"ok":            len(errs) == 0,
		"errors":        errs,
		"envelope_path": in.EnvelopePath,
	}
	return mustMarshal(result), nil
}

// verifyEnvelope runs L1 (schema), L2 (integrity), L3 (edge), and L4
// (performative) checks against raw envelope bytes. It is shared by
// harness.verify and harness.inject (internal/mcp/inject.go) so the two
// tools' contract enforcement never diverges — harness.inject's ISE gates
// (ECL §6.5) layer on top of this, they do not replace it.
//
// resolveArtifact receives the parsed envelope and returns the file path to
// hash for the L2 integrity check — callers resolve this differently
// depending on whether the envelope came from a file on disk or was passed
// inline (see harness.inject's payload_path handling).
//
// Returns the parsed envelope (nil only when the bytes could not be
// unmarshalled as JSON at all — callers should treat a nil envelope as an
// unrecoverable parse failure already reflected in errs) and the
// accumulated error strings from every check that ran.
func verifyEnvelope(raw []byte, resolveArtifact func(*envelope.Envelope) string) (*envelope.Envelope, []string) {
	var errs []string

	// L1 — schema validation.
	if err := envelope.ValidateBytes(raw); err != nil {
		errs = append(errs, "L1: "+err.Error())
	}

	// Parse envelope for L2+.
	env := &envelope.Envelope{}
	if parseErr := json.Unmarshal(raw, env); parseErr != nil {
		errs = append(errs, "parse: "+parseErr.Error())
		return nil, errs
	}

	// L2 — integrity.
	artPath := resolveArtifact(env)
	if intErr := env.VerifyIntegrity(artPath); intErr != nil {
		errs = append(errs, "L2: "+intErr.Error())
	}

	// L3+L4 — contract registry (edge_origin aware).
	reg, loadErrs := contract.NewRegistryFromFS(contracts.Contracts, ".")
	for _, le := range loadErrs {
		errs = append(errs, "contract-load: "+le.Error())
	}
	if checkErr := reg.CheckWithOrigin(env.From.Eidolon, env.To.Eidolon, env.Performative, env.EdgeOrigin); checkErr != nil {
		errs = append(errs, "L3/L4: "+checkErr.Error())
	}

	return env, errs
}

// resolveArtifactPath resolves artifactRelPath relative to the directory
// containing envelopePath — the sidecar-next-to-artifact convention every
// envelope on disk follows. If envelopePath has no directory component,
// artifactRelPath is returned unchanged (resolved relative to cwd).
func resolveArtifactPath(envelopePath, artifactRelPath string) string {
	idx := strings.LastIndex(envelopePath, "/")
	if idx < 0 {
		return artifactRelPath
	}
	return envelopePath[:idx+1] + artifactRelPath
}

// ─── helpers ─────────────────────────────────────────────────────────────────

// mustMarshal marshals v to JSON and panics if it fails. Only use with
// static/known-good values (literals, maps with string keys).
func mustMarshal(v interface{}) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic("mcp: mustMarshal: " + err.Error())
	}
	return b
}
