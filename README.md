# Junction

**ECL v2.0.2 production harness — dispatch Eidolons with contract-checked hand-offs.**

Junction is a single-binary Go runtime that dispatches Eidolons (Locke, SPECTRA, APIVR-Δ, Orran, Ignis, Nashu, Kupo, Vivi) over their installed entry points, treats every hand-off as an ECL envelope on disk, and verifies envelopes against the directed-edge contracts in `Rynaro/eidolons-ecl`. It is not a planner — the host LLM (Claude Code) is the planner in the two-phase model. Junction's role: invoke deterministic work, then hand control back to the host for reasoning.

## Quickstart

Follow these 5 steps to dispatch your first TRANCE plan through Junction. The full loop takes ~5 minutes from clean checkout.

### 1. Install Junction

The canonical path is via the Eidolons nexus:

```bash
eidolons harness install
```

This installs Junction into `~/.eidolons/cache/junction@<version>/junction` and resolves the version from GitHub Releases (or from `$JUNCTION_VERSION` if set). To pin a specific version:

```bash
eidolons harness install 0.4.0
```

Verify the install with:

```bash
eidolons harness up
```

This prints the binary path and confirms Docker is reachable. A successful output looks like:

```
junction 0.4.0 (ECL 2.0.2)
commit: <sha>
built:  2026-06-10T00:00:00Z
```

### 2. Wire the Eidolons nexus

From your project root, run:

```bash
eidolons harness up
```

This soft-confirms that Junction is installed and Docker is reachable. The binary is already in `$PATH` from step 1 — no further setup is needed for envelope I/O.

### 3. Install the MCP server in your project

```bash
junction mcp install --with-skill
```

This writes two files to your project:
- `.mcp.json`: registers `junction mcp serve` as a stdio MCP server under `mcpServers.junction`
- `.claude/skills/junction/SKILL.md`: the skill card describing the four MCP tools

The entry in `.mcp.json` looks like:

```json
{
  "mcpServers": {
    "junction": {
      "args": ["mcp", "serve"],
      "command": "junction",
      "type": "stdio"
    }
  }
}
```

Run it twice — the second run is a no-op and produces byte-identical output (idempotent).

### 3.5 Obtain the example envelopes and plans

Step 4 references files under `examples/` — these ship with the Junction repository and aren't seeded into your project by `junction mcp install`. Get a copy:

```bash
git clone --depth 1 --branch v0.4.0 https://github.com/Rynaro/Junction.git junction-repo
cd junction-repo
```

Run the Step 4 commands below from inside `junction-repo`. (Preview: v0.2 will add `junction init` to scaffold a project directly, so this clone step goes away.)

### 4. Dispatch a TRANCE plan from Claude Code

Start a Claude Code session in your project. The MCP server launches automatically. You now have access to four tools:

| Tool | Status | Purpose |
|---|---|---|
| `harness.plan_from_prompt` | Stub by design | The host LLM is the planner, not Junction — this tool has no plan-generation implementation and none is planned. Construct a `plan.json` manually (see §7.5 of the Junction spec). |
| `harness.run` | Implemented | Execute a Junction plan. Input: `plan_path` (string). Returns: `thread_id` and `trace_root`. |
| `harness.verify` | Implemented | Verify an ECL envelope against L1–L4 (schema, integrity, edge, performative). Input: `envelope_path`. Returns: `ok` (bool) + `errors` (list). |
| `harness.inject` | Implemented (0.4.0) | Inject a human/orchestrator-authored ECL envelope into a running thread (Junction spec §5.7; ECL §6.5 ISE gates). Input: `thread_id` + one of `envelope_path`/`envelope` (+ optional `payload_path`). Returns: `ok:true` + `thread_id`/`message_id`/`event_seq`/`recorded_path` on accept, or `ok:false` + `errors` (list) on refuse. |

**From Claude Code:** paste this canonical prompt to dispatch the quickstart example:

> Use `harness.run` with `plan_path` set to `examples/plan-trance/plan.json`.

This runs a three-step TRANCE chain (ATLAS → SPECTRA → APIVR-Δ) with performatives `REQUEST / INFORM / DELEGATE`.

**Alternative (terminal-only, no Claude Code required):**

```bash
junction run --plan examples/plan-trance/plan.json
```

On success, you see:

```
dispatched to atlas (thread <id>) — trace at <root>
```

### 5. Verify the trace

```bash
junction verify --thread-id <id>
```

Exit code `0` means all four verification levels passed (L1 schema, L2 integrity, L3 edge, L4 performative). Exit codes 65–68 are classified failures:

| Exit code | Meaning |
|---|---|
| `0` | PASS (L1–L4 all pass) |
| `65` | L1 schema validation failed |
| `66` | L2 integrity mismatch |
| `67` | L3 edge not declared in contracts |
| `68` | L4 performative not allowed on declared edge |

On success, the output is:

```
junction verify: PASS — <path>
```

## Subcommand reference

**Built-in commands:**

- `junction run --envelope <path>` — dispatch a single envelope; optionally `--plan <path>` for plan.json-driven chains
  - Flags: `--contracts-dir`, `--trace-dir`, `--enforce {fail-fast|warn|off}`, `--no-container`
- `junction verify --envelope <path>` — verify an ECL envelope against L1–L4 checks
  - Flags: `--contracts-dir`, `--enforce {fail-fast|warn|off}`
- `junction mcp serve` — start the MCP server (stdio subprocess, launched automatically by `.mcp.json`)
- `junction mcp install [--with-skill]` — wire `.mcp.json` and optionally `.claude/skills/junction/SKILL.md`
- `junction mcp uninstall` — remove MCP wiring from the project
- `junction --version` — print version and ECL version

**Phase 2+ stubs (not yet implemented):**

- `junction resume` — resume a paused trace
- `junction trace` — inspect a trace journal
- `junction inject` — CLI-level envelope injection into a running trace. Not
  yet implemented — this is a *different* surface from the `harness.inject`
  **MCP tool**, which is implemented as of 0.4.0 (see the tools table above).
- `junction stop` — stop a running harness
- `junction doctor` — diagnose the environment

## Examples in this repo

- `examples/single-eidolon-happy-path/` — simplest envelope round-trip (ATLAS REQUEST, empty artifact)
  - File: `examples/single-eidolon-happy-path/envelopes/input.envelope.json`
  - Run: `junction run --envelope examples/single-eidolon-happy-path/envelopes/input.envelope.json`

- `examples/trance-chain/` — multi-step SPECTRA → APIVR-Δ chain
  - File: `examples/trance-chain/envelopes/human-request.envelope.json`
  - Run: `junction run --envelope examples/trance-chain/envelopes/human-request.envelope.json`

- `examples/plan-trance/` — plan.json-driven TRANCE (three-step chain)
  - File: `examples/plan-trance/plan.json`
  - Run: `junction run --plan examples/plan-trance/plan.json`

## Architecture

Junction is a host runtime; Eidolons are methodologies. The runtime itself executes only deterministic work (envelope I/O, contract checking, Eidolon invocation). The host LLM (Claude Code) is the planner — it decides what step comes next based on the prior step's output.

The two-phase execution model: invoke(assemble) → host LLM reasons → invoke(package). In the first phase, Junction calls the Eidolon's `commands/<verb>.sh` entry point with the input envelope. The Eidolon runs deterministically (typically inside a container) and emits an output envelope. In the second phase, the host LLM reads the output, reasons about the next step, and either dispatches another envelope or terminates the chain. Every emitted artefact carries a SHA-256 integrity tag in its sidecar envelope.

### Trace journal

Every thread's append-only JSONL trace journal lives at `.eidolons/.trace/<thread_id>.jsonl` — a flat file per thread, matching ECL §5.1.1 exactly. Set `JUNCTION_TRACE_ROOT` to override the root, or pass `--trace-dir` to `junction run`. **0.4.0 breaking change:** prior versions wrote `.junction/threads/<thread_id>/trace.jsonl` (a nested directory per thread); that path is still read as a fallback for threads created before 0.4.0, but nothing writes to it anymore.

## Specifications

- **EIIS** — Eidolons Install Interface Specification at https://github.com/Rynaro/eidolons-eiis
- **ECL** — Eidolons Communication Layer (envelopes, performatives, contracts) at https://github.com/Rynaro/eidolons-ecl
- **Eidolons nexus** — roster, harness CLI, and methodology cortex at https://github.com/Rynaro/eidolons

Junction vendors the ECL v2.0.2 directed-edge contract set (commit
`1ba60738df4631e75220c38e1921abfe5ec88a1d`). The L1 schema accepts `envelope_version`
values matching `^[12]\.0(\.\d+)?$` (ECL §7.3 compatibility window through 2027-05-13);
L3/L4 remain the semantic gate for edge and performative enforcement. The vendored set
covers 45 directed edges: the original 24 (18 Eidolon-to-Eidolon + 6 human-origin),
11 Kupo executor edges (ECL #9), and 10 Vivi succession edges (ECL #10). The
performative set remains closed at 10 per ECL §2.

## License

Apache-2.0. See `LICENSE`.

### Renamed agents

`locke`, `orran`, `ignis` and `nashu` are the current IDs for `atlas`, `idg`,
`forge` and `vigil`. Both spellings select the same contract and the installed
entrypoint. Historical plans, traces and the pinned embedded graph keep their
original names. An image override may use either spelling, for example
`JUNCTION_EIDOLON_IMAGE_LOCKE` or `JUNCTION_EIDOLON_IMAGE_ATLAS`. Setting
both to different values fails before the pull. Pre-rename image versions
continue to use their original repository name.
