// Package contract loads directed-edge hand-off contracts from the ECL
// contracts directory (Eidolon→Eidolon and the F-HUMAN-EDGE human→Eidolon
// YAMLs) and validates that each envelope's (from, to, performative) matches
// an allowed entry per spec story S2.
//
// Contracts are vendored via go:embed in the embedded sub-package. A caller
// may also supply an override directory via NewRegistry(dir) to point at a
// local or newer contract set.
package contract

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sync"

	"github.com/Rynaro/Junction/internal/identity"
	"gopkg.in/yaml.v3"
)

// Sentinel errors for contract violations (spec §5.5).
var (
	// ErrEdgeNotDeclared is returned when no contract file exists for the
	// directed edge (from → to). Exit code 67.
	ErrEdgeNotDeclared = errors.New("ecl: edge not declared — no contract found")

	// ErrPerformativeNotAllowed is returned when the performative is not in
	// the contract's allowed list for this edge. Exit code 68.
	ErrPerformativeNotAllowed = errors.New("ecl: performative not allowed for this edge")

	// ErrPerformativeUnknown is returned when the performative is not in the
	// global ECL closed set of 10 (spec §2). Used by CheckWithOrigin for
	// implicit edges where per-edge whitelist is bypassed.
	ErrPerformativeUnknown = errors.New("ecl: performative not in global closed set")
)

// globalPerformatives is the closed set of 10 ECL performatives (spec §2,
// performative.v1.json). This mirrors the validPerformatives map in
// internal/envelope/envelope.go — that package is not imported here to avoid
// a circular dependency (envelope → schemas; contract is schema-agnostic).
// If the ECL spec revision adds/removes performatives, update both maps.
var globalPerformatives = map[string]bool{
	"REQUEST":     true,
	"INFORM":      true,
	"PROPOSE":     true,
	"CRITIQUE":    true,
	"DECIDE":      true,
	"DELEGATE":    true,
	"ACKNOWLEDGE": true,
	"ESCALATE":    true,
	"RESUME":      true,
	"REFUSE":      true,
}

// Contract is the parsed representation of a single directed-edge YAML file.
// Field names mirror the handoff-contract.v1.json schema.
type Contract struct {
	ContractVersion      string        `yaml:"contract_version"`
	From                 string        `yaml:"from"`
	To                   string        `yaml:"to"`
	EdgeOrigin           string        `yaml:"edge_origin"`
	PerformativesAllowed []string      `yaml:"performatives_allowed"`
	Artifacts            []ArtifactDef `yaml:"artifacts"`
	ContextDelta         *ContextDelta `yaml:"context_delta,omitempty"`
	TrustLevel           string        `yaml:"trust_level,omitempty"`
	Notes                string        `yaml:"notes,omitempty"`
}

// ArtifactDef describes one artifact shape allowed on the edge.
type ArtifactDef struct {
	Kind                   string   `yaml:"kind"`
	SchemaRef              string   `yaml:"schema_ref"`
	RequiredSections       []string `yaml:"required_sections,omitempty"`
	EvidenceAnchorRequired bool     `yaml:"evidence_anchor_required,omitempty"`
}

// ContextDelta mirrors the context_delta block in the contract YAML.
type ContextDelta struct {
	TokenBudgetMax  int      `yaml:"token_budget_max,omitempty"`
	RequiredHandles []string `yaml:"required_handles,omitempty"`
}

// edgeKey is the canonical lookup key: "<from>-to-<to>".
func edgeKey(from, to string) string {
	return identity.Canonical(from) + "-to-" + identity.Canonical(to)
}

// Registry holds a parsed set of directed-edge contracts. It is the
// canonical object for performing L3 (edge present) and L4 (performative
// allowed) checks.
//
// The zero value is an empty registry; use NewRegistry or NewEmbeddedRegistry
// to populate it.
type Registry struct {
	mu        sync.RWMutex
	contracts map[string]*Contract // key: edgeKey(from, to)
	sourceDir string               // the directory contracts were loaded from
}

// NewRegistry loads all *.yaml files from dir into a new Registry.
// Files that fail YAML parsing are skipped with a warning appended to
// loadErrs (the returned []error), so partial loads succeed.
func NewRegistry(dir string) (*Registry, []error) {
	r := &Registry{
		contracts: make(map[string]*Contract),
		sourceDir: dir,
	}
	var errs []error

	entries, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return r, []error{fmt.Errorf("contract.NewRegistry: glob: %w", err)}
	}

	for _, path := range entries {
		data, err := os.ReadFile(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("contract: reading %s: %w", filepath.Base(path), err))
			continue
		}
		c, err := parseContractBytes(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("contract: skipping %s: %w", filepath.Base(path), err))
			continue
		}
		if err := r.add(c); err != nil {
			errs = append(errs, err)
		}
	}
	return r, errs
}

// NewRegistryFromFS loads all *.yaml files from an fs.FS (used for the
// embedded contracts). It follows the same partial-load semantics as
// NewRegistry.
func NewRegistryFromFS(fsys fs.FS, dir string) (*Registry, []error) {
	r := &Registry{
		contracts: make(map[string]*Contract),
		sourceDir: dir,
	}
	var errs []error

	pattern := dir + "/*.yaml"
	if dir == "." || dir == "" {
		pattern = "*.yaml"
	}
	entries, err := fs.Glob(fsys, pattern)
	if err != nil {
		return r, []error{fmt.Errorf("contract.NewRegistryFromFS: glob: %w", err)}
	}

	for _, path := range entries {
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			errs = append(errs, fmt.Errorf("contract: reading %s: %w", path, err))
			continue
		}
		c, err := parseContractBytes(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("contract: parsing %s: %w", path, err))
			continue
		}
		if err := r.add(c); err != nil {
			errs = append(errs, err)
		}
	}
	return r, errs
}

// Duplicate spellings must never contribute additional authority. A conflict
// poisons the edge even for callers that accept a partially loaded registry.
func (r *Registry) add(c *Contract) error {
	key := edgeKey(c.From, c.To)
	if prev, ok := r.contracts[key]; ok {
		if prev != nil {
			a, b := *prev, *c
			a.From, a.To, a.Notes = b.From, b.To, b.Notes
			if reflect.DeepEqual(a, b) {
				return nil
			}
		}
		r.contracts[key] = nil
		return fmt.Errorf("conflicting contracts for %s", key)
	}
	r.contracts[key] = c
	return nil
}

// parseContractBytes decodes contract YAML into a Contract struct.
func parseContractBytes(data []byte) (*Contract, error) {
	var c Contract
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("yaml unmarshal: %w", err)
	}
	if c.From == "" || c.To == "" {
		return nil, fmt.Errorf("contract missing from or to field")
	}
	if len(c.PerformativesAllowed) == 0 {
		return nil, fmt.Errorf("contract %s->%s: no performatives_allowed", c.From, c.To)
	}
	return &c, nil
}

// Lookup returns the contract for the edge (from → to), or
// ErrEdgeNotDeclared if no contract is loaded for that edge.
func (r *Registry) Lookup(from, to string) (*Contract, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key := edgeKey(from, to)
	c, ok := r.contracts[key]
	if !ok || c == nil {
		searched := key + ".yaml"
		if r.sourceDir != "" {
			searched = filepath.Join(r.sourceDir, searched)
		}
		return nil, fmt.Errorf("%w: searched %q", ErrEdgeNotDeclared, searched)
	}
	return c, nil
}

// CheckEdge runs the L3 (edge exists) check only.
// For edge_origin-aware behaviour use CheckWithOrigin.
func (r *Registry) CheckEdge(from, to string) error {
	return r.CheckWithOrigin(from, to, "", "")
}

// CheckPerformative runs the L4 (performative allowed) check on an already-
// looked-up contract. Separated so callers can reuse a Lookup result.
func CheckPerformative(c *Contract, performative string) error {
	for _, p := range c.PerformativesAllowed {
		if p == performative {
			return nil
		}
	}
	return fmt.Errorf("%w: %q not in allowed set %v for edge %s->%s",
		ErrPerformativeNotAllowed, performative, c.PerformativesAllowed, c.From, c.To)
}

// Check performs both L3 and L4 checks for the given (from, to, performative)
// triple. It is the primary entry point for contract validation.
//
// Check delegates to CheckWithOrigin with edgeOrigin="" (roster behaviour).
// For edge_origin-aware handling (e.g. implicit edges), call CheckWithOrigin
// directly.
func (r *Registry) Check(from, to, performative string) error {
	return r.CheckWithOrigin(from, to, performative, "")
}

// CheckWithOrigin runs L3 + L4 checks with edge_origin awareness.
//
// edgeOrigin controls L3 behaviour:
//
//   - "" (empty), "roster", or "composition": standard roster lookup (current
//     Check behaviour). L3 requires a contract YAML for the (from, to) edge.
//     L4 validates the performative against the per-edge whitelist.
//
//   - "implicit": L3 is skipped — no roster contract YAML is required for the
//     (from, to) edge. L4 still validates the performative against the global
//     ECL closed set of 10 (spec §2). This is the correct behaviour for
//     terminal Eidolon→human envelopes and any future implicit edges.
//
// "composition" is accepted as an alias for roster behaviour for now;
// full composition semantics are a future follow-up per spec issue #23.
func (r *Registry) CheckWithOrigin(from, to, performative, edgeOrigin string) error {
	switch edgeOrigin {
	case "implicit":
		// L3: skip — no contract required for implicit edges.
		// L4: validate against the global closed set only.
		if performative == "" {
			// Edge-only check (no performative supplied); always passes for implicit.
			return nil
		}
		if !globalPerformatives[performative] {
			return fmt.Errorf("%w: %q", ErrPerformativeUnknown, performative)
		}
		return nil

	default:
		// roster / composition / "" — standard L3 + L4 via contract lookup.
		c, err := r.Lookup(from, to)
		if err != nil {
			return err
		}
		if performative == "" {
			// Edge-only check (CheckEdge path); stop after L3.
			return nil
		}
		return CheckPerformative(c, performative)
	}
}

// Size returns the number of contracts currently loaded in the registry.
func (r *Registry) Size() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	n := 0
	for _, c := range r.contracts {
		if c != nil {
			n++
		}
	}
	return n
}
