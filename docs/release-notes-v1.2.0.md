---
status: prepared; not published
version: v1.2.0
prepared-date: 2026-11-29
---

# scrape-kdl v1.2.0 release notes

`v1.2.0` adds offline HTML exploration, closed-world catalog export, three-stage
verification, and an official stdio Model Context Protocol (MCP) server to
`scrape-kdl`, alongside selector, runtime, and go-rod performance improvements.

## Highlights

- **Offline verification oracle (`scrape-kdl verify`):** Runs static validation,
  acquisition-free `ExecuteSnapshot` across one or more HTML fixtures, and
  optional property assertions (`disallow_partial`, `disallow_warnings`,
  `non_null`, `non_empty`, `min_items`, `equals`, `contains`) with compact
  previews and single-document `--json` output.
- **Closed-world catalog (`scrape-kdl catalog`):** Exports supported built-in
  transforms, argument rules, primitive types, and language keywords as
  deterministic JSON.
- **Portable HTML exploration (`scrape-kdl inspect` and `scrape-kdl probe`):**
  Extracts noise-stripped DOM skeletons and probes CSS selectors directly with
  `scrape-kdl`'s own portable selector engine, surfacing portability errors,
  match counts, and sample values.
- **Official MCP server (`scrape-kdl mcp`):** Exposes `get_catalog`,
  `inspect_html`, `probe_selector`, and `verify_extractor` over stdio JSON-RPC
  2.0 with zero external dependencies, zero network/browser/JavaScript activity,
  bounded file/message sizes, and optional `os.Root` confinement via `--root`.
- **Performance and maintainability:** Bounded `QueryLimit` in `adapters/rod`
  CDP JavaScript with separated lease and page-field locking, removed redundant
  DFS `seen` sets in Go and TypeScript DOM selectors, guarded TypeScript `class`
  splitting, cached TypeScript built-in argument maps per `RuntimePlan`, cached
  `authoring.BuiltinCatalog` with `sync.Once`, shared compiler/executor
  capability and portable RE2 regex helpers, and split the TypeScript compiler
  by phase.

All changes are backward compatible with `v1.1.x`; existing extractors and API
consumers require no modifications.

This release is prepared for review. Publication requires the protected public
release workflow after the preparation commits are pushed to `main`.
