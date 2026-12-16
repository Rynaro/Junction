# Changelog

All notable changes to Junction are documented in this file. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the
project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Compatibility is tracked separately for the ECL spec version Junction
targets — see `README.md` and the spec at
`Rynaro/eidolons/.spectra/plans/2026-05-13-ecl-harness.md` §8.6.

## [Unreleased]

## [0.4.1] - 2026-12-16

### Changed
- Junction recognizes Locke, Orran, Ignis and Nashu alongside ATLAS, IDG, FORGE and VIGIL. Dispatch keeps existing contracts, pinned images and original evidence.

## [0.4.0] - 2026-07-03

### Added
- **`harness.inject` implemented** — human/orchestrator-in-the-loop typed-envelope
  injection into a running Junction thread (Junction spec §5.7 F-HUMAN-EDGE;
  ECL §6.5 ISE trust hierarchy). Previously a v0.1 stub returning `ok:false`
  unconditionally. New pipeline in `internal/mcp/inject.go`:
  - Runs the exact same L1 (schema) / L2 (integrity) / L3 (edge) / L4
    (performative) checks as `harness.verify`, via a new shared
    `verifyEnvelope` helper in `internal/mcp/tools.go` — no duplicated
    verification logic between the two tools.
  - **ISE enforcement (ECL §6.5).** Gate S-1 (shape): a present `ise` block
    must carry `assertion_grade` from the closed set `{unverified,
    self-attested, validated, human-reviewed}` (§6.5.2). Gate S-2
    (authorization, MUST): a `DECIDE`/`DELEGATE` envelope is refused when
    `ise.receiver_authorization.auto_route=false` (§6.5.6) — injecting a
    routing/delegating decision is itself an act of automatic routing, which
    that flag explicitly withholds authorization for. Gate S-3 (trust floor):
    `constraints.trust_level=high` without an `ise` block is refused.
    `harness.inject` always enforces the **ECL 2.1-promoted MUST** posture for
    S-3 (§6.5.5) rather than 2.0's SHOULD-level warning, regardless of the
    envelope's own declared `envelope_version` — injection is a
    human-in-the-loop trust boundary and adopts the strictest available
    posture.
  - Input: `thread_id` (required) plus exactly one of `envelope_path` or
    inline `envelope`, plus optional `payload_path` (required when `envelope`
    is inline, since there is no envelope file to resolve `artifact.path`
    relative to).
  - On accept: the envelope is recorded to
    `<trace_root>/<thread_id>/inject/<message_id>.envelope.json`, a
    `human_inject` trace event carrying the L1-L4 verdicts and an ISE summary
    is appended, and the tool returns `{ok:true, thread_id, message_id,
    event_seq, recorded_path}`.
  - On refuse: a `refuse` trace event carrying the joined refusal reasons is
    appended, and the tool returns `{ok:false, errors:[...]}`.
  - Also refuses on a `thread_id` mismatch between the request and the
    envelope's own `thread_id` field.
- `internal/envelope`: `Envelope` gains an optional `ISE` field (`ISE`,
  `ISEProvenance`, `ISELateralConsult`, `ISEReceiverAuthorization` types)
  mirroring ECL v2.0 §6.5's `ise` block, plus `AutoRouteAllowed` /
  `AutoMergeAllowed` / `AutoDeployAllowed` default-aware accessors (§6.5.3
  defaults: `auto_route` true, `auto_merge`/`auto_deploy` false when absent).
- `internal/trace`: `AppendHumanInject` and `AppendRefuse` journal methods;
  `ResolveTraceRoot` (explicit override → `JUNCTION_TRACE_ROOT` env →
  `DefaultTraceRoot`) — `JUNCTION_TRACE_ROOT` is now actually read; previously
  it was documented but never consulted by any code path. `ReadAllForThread`
  reads a thread's trace with automatic fallback to the legacy layout (see
  Changed below). `CountEvents` on `Journal` for a stable 1-indexed event
  sequence number (backs `harness.inject`'s `event_seq`).

### Changed
- **BREAKING: trace-root reconciliation to ECL §5.1.1.** Default trace root
  moves from `.junction/threads/` (nested `<root>/<thread_id>/trace.jsonl`
  per thread) to `.eidolons/.trace/` with a **flat** `<thread_id>.jsonl` file
  per thread — the exact path ECL §5.1.1 mandates. `JUNCTION_TRACE_ROOT` still
  overrides (now via `trace.ResolveTraceRoot`, wired into both `cmd/junction`
  and `internal/mcp`). Threads created before 0.4.0 remain readable:
  `trace.ReadAllForThread` tries the new flat path first and falls back to
  the legacy nested path (`LegacyTraceRoot`/`LegacyTracePath`) — read-side
  compatibility only, nothing writes the legacy layout anymore.
- `internal/schemas/envelope.v1.json` (the vendored L1 schema) gains an
  optional `ise` property + `$defs.ise`, mirroring ECL v2.0 §6.5's shape
  (`assertion_grade` + `provenance` + `receiver_authorization` — the v2.1
  `verification` sub-object, §6.5.8, is intentionally not vendored) so
  `harness.inject` can enforce the ISE gates. Additive and
  backward-compatible, in the same tolerant-reader spirit as 0.2.0's
  `envelope_version` compat-window relaxation — `internal/schemas/VERSION`
  stays pinned at `eidolons-ecl v1.0.0`, this is not a v2-native schema
  upgrade.
- Tool descriptions no longer say "v0.1": `harness.inject`'s description now
  reflects its real behavior; `harness.plan_from_prompt`'s stub language is
  reworded to "stub by design" (it has no roadmap to gain an implementation —
  the host LLM is the planner) rather than reading like a temporary
  placeholder. Updated in the tool registry (`internal/mcp/tools.go`,
  `internal/mcp/inject.go`), the generated skill card
  (`internal/mcp/install.go`), and `README.md`'s tools table.
- Version bumped 0.3.0 → 0.4.0 (`cmd/junction/main.go`'s `Version` dev
  default; `README.md`'s quickstart examples).

### Notes
- `harness.plan_from_prompt` remains an intentional, permanent stub — the
  host LLM is the planner in the two-phase model; this Wave did not touch it.
- The CLI-level `junction inject` subcommand (terminal, not MCP) remains an
  unimplemented Phase 2+ stub — a distinct surface from the `harness.inject`
  **MCP tool** implemented here. See `README.md`'s subcommand reference.
- No crystalium/memory calls were added (deferred to 0.5 per the campaign
  plan).

## [0.3.0] - 2026-06-10

### Changed
- **Re-vendor ECL contracts at v2.0.2** — updates `internal/contracts/` from
  eidolons-ecl commit `5d0aaff` (24 YAMLs, ECL #8) to commit
  `1ba6073` (45 YAMLs, ECL v2.0.2 tag). Closes the L3 "edge not declared"
  rejection for all Kupo executor and Vivi succession envelopes:
  - 11 Kupo executor edges (ECL #9): `apivr→kupo`, `atlas→kupo`, `forge→kupo`,
    `human→kupo`, `kupo→apivr`, `kupo→atlas`, `kupo→forge`, `kupo→spectra`,
    `kupo→vigil`, `kupo→vivi`, `spectra→kupo`, `vigil→kupo`.
  - 10 Vivi succession edges (ECL #10): `atlas→vivi`, `forge→vivi`,
    `human→vivi`, `kupo→vivi`, `spectra→vivi`, `vigil→vivi`, `vivi→forge`,
    `vivi→idg`, `vivi→kupo`, `vivi→vigil`.
  - `.eclref` updated to `1ba60738df4631e75220c38e1921abfe5ec88a1d`.
  - `ECLVersion` constant bumped to `2.0.2`.
  - Schema-ref paths in the new contracts point to per-eidolon schemas
    (`vivi-completion-report.v1.json`, `vivi-repair-failed-report.v1.json`);
    Junction does not resolve schema_ref at runtime (registry reads only
    from/to/performatives_allowed), so no schema files need to be vendored.

## [0.2.0] - 2026-05-19

### Added
- **ReasoningStep provider (v0.2)** — new `internal/reasoning/` package wires
  the host-LLM reasoning step between the assemble and package container phases.
  Four providers selectable via `JUNCTION_REASONING_PROVIDER`: `mcp-sampling`
  (issues `sampling/createMessage` to the MCP host), `canned` (fixture file,
  test-mode), `shellout` (OQ-22 headless-CI; JSON-in/JSON-out CLI contract),
  and `none` (default; preserves v0.1 single-phase behaviour). Config via
  `JUNCTION_REASONING_PROVIDER`, `JUNCTION_REASONING_CANNED_PATH`,
  `JUNCTION_REASONING_SHELLOUT_CMD`, `JUNCTION_REASONING_TIMEOUT` env vars;
  typed config struct forward-compatible with F9-S1. Capability probe runs
  per-call in the MCP server; fail-fast error when `sampling` capability absent.
  Atomic `reasoning.json` write (temp-file + rename). `internal/mcp/server.go`
  gains server-initiated request support (`SendRequest`, capability cache,
  read-loop demuxer). `internal/dispatch.NoopReasoningStep` exported.

### Fixed
- Plan dispatch (`junction run --plan`) now correctly threads each step's
  `to.version` through to the container resolver. Previously the version
  was dropped on the floor in `plan.ToChainSteps()` and `ChainExecutor`,
  causing every plan step to fail with "to.version is empty" after the
  `:latest` GHCR fallback was removed in v0.1.1 (WS-V1-E). `dispatch.ChainStep`
  gains a `ToVersion` field; `plan.ToChainSteps()` populates it; `ChainExecutor`
  threads it to `Request.EidolonVersion`; `ContainerExecutor` prefers
  `req.EidolonVersion` over `c.EidolonVersion` for per-step overrides (WS-V2-B).

### Changed
- Example fixtures bumped to current published Eidolon versions
  (atlas 1.5.3, spectra 4.3.3, apivr 3.1.3) so `junction run --plan`
  resolves to GHCR images that actually exist. Resolves Friction-4 from
  the v0.1.0 README walk.
- New `fixture-version-drift` CI gate prevents future drift by asserting
  every version literal under `examples/**` appears in the upstream
  nexus `roster/index.yaml`'s `versions.latest` set.
- L1 schema accepts ECL v1.0 and v2.0 envelopes per ECL §7.3 compat window;
  L3/L4 remain the semantic gate. Resolves OQ-23 Friction-5 from the v0.1.0
  README walk. `.eclref` stays pinned to v1.0; this is a v1.0-and-v2.0-tolerant
  reader posture, not a v2.0-native upgrade.
- Container resolver no longer falls back to `:latest` for missing GHCR images;
  failures name the pinned `to.version`, the full image ref, and the
  `JUNCTION_EIDOLON_IMAGE_<NAME>` override env-var. Resolves Friction-4 from
  the v0.1.0 README walk.

### Fixed

### Security

### Notes

## [0.1.0] - 2026-05-15

### Added
- `junction run` and `junction verify` CLI commands with four-level envelope validation (L1 schema, L2 integrity, L3 edge, L4 performative).
- ECL v1.0 envelope read/decode/validate/emit surface in `internal/envelope/`:
  - Typed Go structs for `ecl-envelope.v1.json` (Draft 2020-12).
  - JSON Schema validation via jsonschema/v5 against the vendored schema.
  - SHA-256 integrity verification (in-document consistency + artifact digest).
- Hand-off contract registry in `internal/contract/`:
  - Directed-edge contract lookup (sender/receiver + performative).
  - Required-payload field validation per spec.
  - Closed-set performative gate.
- Sequential TRANCE-chain dispatch (`ChainExecutor` in `internal/dispatch/chain.go`):
  - Multi-step Eidolon pipelines with per-step contract validation.
- Concurrent fan-out dispatch (`FanoutExecutor` in `internal/dispatch/fanout.go`):
  - Worker pool with configurable concurrency cap (default `runtime.NumCPU()`, hard limit 5).
  - Isolated output directories per branch.
  - `JUNCTION_MAX_CONCURRENCY` env override.
- Container-per-Eidolon executor (`ContainerExecutor` in `internal/dispatch/container.go`):
  - Docker-based dispatch with image resolution: `JUNCTION_EIDOLON_IMAGE_<EIDOLON>` override, then `ghcr.io/rynaro/<eidolon>:<version>` fallback.
- Append-only JSONL trace journal in `internal/trace/`:
  - Thread-per-invocation at `.junction/threads/<thread_id>.jsonl`.
  - Per-step trace events (envelope, verify, dispatch, exit).
- Pinned upstream contract sync mechanism in `internal/contracts/`:
  - `.eclref` pins the `eidolons-ecl` upstream commit.
  - `make sync-contracts` — idempotent blobless clone and wholesale contract copy.
  - All 24 contracts (6 human + 18 Eidolon) vendored with provenance tracking.
- Example stacks: `examples/single-eidolon-happy-path/` and `examples/trance-chain/` with stub Eidolon containers, fixture envelopes, and end-to-end test scripts.
- Static lint gate for examples: `make lint-examples` validates YAML, Docker Compose interpolation, and shell syntax across all scenarios (aggregates all failures before exit).
- `.githooks/pre-push` hook runs `make check` (go vet + go test -race + golangci-lint + lint-examples) before allowing push.
- Exit codes per spec §5.5:
  - 65 (L1 schema validation failed), 66 (L2 integrity mismatch), 67 (L3 edge not declared), 68 (L4 performative not allowed).
  - 71 (image pull failed), 72 (Docker daemon unreachable).

### Changed
- `--version` flag now reports ECL spec version alongside binary version (e.g., `junction 0.1.0-dev (ECL 1.0.0)`).
- `make check` now depends on `lint-examples` — static gate runs ahead of Go toolchain.
- Dockerfile dev stage adds `shellcheck` and `yq` (pinned versions).

### Fixed
- `JUNCTION_CONTRACTS_DIR` environment variable — previously advertised in help text but unimplemented — now wired as `--contracts-dir` fallback and honored by contract registry loader.

### Security
- SHA-256 integrity verification (artifact digest validation against envelope payload).
- Contract drift-check in `.github/workflows/ci.yml` (`contracts-drift` job) — fails if vendored contracts diverge from the pinned upstream ref.

### Notes
- F1 + F2 together constitute the bulk of the 0.1.0 release; Phase 2/3 stub commands (resume, trace, inject, stop, doctor, mcp) exit 1 with "not yet implemented" to surface the roadmap early.
- 44+ unit tests covering envelope I/O, integrity, contract validation, chain/fanout dispatch, and container integration.

## [0.0.0] - 2026-05-13 — Bootstrap

### Added
- Initial repository scaffold (Phase 0 per spec §9.1):
  - Go module `github.com/Rynaro/Junction` on Go 1.23.
  - `cmd/junction/main.go` stub printing version.
  - Empty internal packages (`envelope`, `dispatch`, `trace`, `contract`)
    each with a one-line `doc.go`.
  - Placeholder test in `internal/envelope/` so `go test ./...` exits 0.
  - Multi-stage `Dockerfile` (dev + builder + distroless release).
  - `docker-compose.yml` for the dev loop with host-UID bind mounts and
    `HOME=/tmp` to avoid the baked-`$HOME` EACCES trap.
  - `Makefile` wrapping all Go invocations inside the dev container.
  - `.github/workflows/ci.yml` running `make test` and `make lint`
    containerized, plus a release-image build job.
  - Apache-2.0 `LICENSE`, `.gitignore`, `.dockerignore`, this changelog.

### Notes
- This release is **bootstrap only**: the binary prints a banner and
  exits. F1 (envelope I/O + sequential dispatch) lands in 0.1.0 per
  spec §9.2.
- Junction targets ECL spec v1.0.x for the 0.x series per spec §8.6.
