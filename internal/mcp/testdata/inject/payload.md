# Inject Test Payload

Fixture artifact for harness.inject tests (0.4.0). Content is intentionally
static — every envelope fixture in this directory that references
`payload.md` was hashed against this exact file. If you edit this file,
regenerate every referencing fixture's `artifact.sha256` / `integrity.value`.
