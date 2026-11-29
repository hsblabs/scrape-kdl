# TypeScript runtime and parity

TypeScript runtime and parity let a user compile and execute Scraping KDL extractors in Node.js or Bun through `@hsblabs/scrape-kdl` and prove that Go and TypeScript produce identical IR, diagnostics, and extraction output.

## Sub-features

- `ts-compile-and-extract` compiles a KDL document and runs offline HTML extraction from `packages/scrape-kdl/dist/index.js`.
- `ts-node-helpers` loads KDL files with relative imports through `@hsblabs/scrape-kdl/node`.
- `ts-authoring` exposes bounded semantic authoring helpers through `@hsblabs/scrape-kdl/authoring`.
- `ts-package-gate` passes typechecking, formatting, linting, unit tests, coverage thresholds, and clean-consumer `npm pack` install.
- `cross-runtime-conformance` produces identical manifest observations across Go and TypeScript with zero unapproved divergences.

## How to get to it (user POV)

- Import `compile`, `validate`, or `ExecutionError` from `@hsblabs/scrape-kdl` (built locally at `packages/scrape-kdl/dist/index.js`) and call `program.extractSnapshot(html)` or `program.extract(inputs)`.
- Run `bun run verify:typescript` or `./scripts/check-conformance.sh`.

## Driving it with verify-env.sh

Preconditions:

- An active run was started with `verify-env.sh launch` (without `--no-ts`) and passed `verify-env.sh doctor --run-id "$RUN_ID"`.
- `packages/scrape-kdl/dist/index.js` exists.

- **Compile and extract via ESM API.** Run Node against the built `@hsblabs/scrape-kdl` package using the repository fixture. Run:

```bash
.agents/skills/verify/scripts/verify-env.sh capture \
  --run-id "$RUN_ID" \
  --feature typescript-runtime-and-parity \
  --step esm-extract \
  -- node --input-type=module -e '
    import { readFile } from "node:fs/promises";
    import { compile } from "./packages/scrape-kdl/dist/index.js";
    const source = await readFile("./fixtures/valid/basic-http.kdl", "utf8");
    const html = await readFile("./fixtures/html/basic-http.html", "utf8");
    const compiled = await compile({ path: "fixtures/valid/basic-http.kdl", data: source });
    if (!compiled.program) { console.error(compiled.diagnostics); process.exit(1); }
    const result = await compiled.program.extractSnapshot(html);
    console.log(JSON.stringify(result, null, 2));
  '
```

Exit code is `0` and `stdout.txt` matches `fixtures/expected-output/basic-http.json`.

- **Run TypeScript unit tests.** Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature typescript-runtime-and-parity --step ts-tests -- .agents/skills/verify/scripts/verify-env.sh scope ts`. Exit code is `0` and all Node test suites pass.
- **Run Go and TypeScript conformance comparison.** Run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature typescript-runtime-and-parity --step conformance -- .agents/skills/verify/scripts/verify-env.sh scope conformance`. Exit code is `0` and the comparator reports zero mismatches between Go and TypeScript.
- **Run full TypeScript package gate.** When package exports, build output, or dependencies changed, run `.agents/skills/verify/scripts/verify-env.sh capture --run-id "$RUN_ID" --feature typescript-runtime-and-parity --step ts-package -- bun run verify:typescript`. Exit code is `0`, proving typecheck, Prettier check, lint, tests, coverage thresholds, and clean-consumer tarball installation.

## Gotchas

- `packages/scrape-kdl/dist/` is gitignored and only updates when `bun run build:typescript` runs. After editing `packages/*/src/*.ts`, rebuild before running Node scripts or conformance checks.
- The packages are ESM-only. Pass `--input-type=module` when running inline `node -e` probes.
- `bun run test:typescript` runs the unit tests under the Bun runtime and `bun run coverage:typescript` runs them under Node.js. Record each runtime as a separate step; results on one runtime do not prove the other.
