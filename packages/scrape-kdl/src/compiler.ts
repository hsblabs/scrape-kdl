import { BUILTIN_NAMES } from "./builtin-contract.js";
import {
  addDiagnostic,
  isDateIdentifier,
  nodeProperty,
  sortedDiagnostics,
  stringArgument,
  stringProperty,
  validateIdentifier,
  validateNode,
  type CompilerContext,
  type CompilerResult,
  type Diagnostic,
  type DocumentState,
} from "./compiler-helpers.js";
import { compileOutputObject } from "./compiler-output.js";
import { compileInputs, compileSourceNode } from "./compiler-source.js";
import { compileReachableTransforms } from "./compiler-transforms.js";
import { compareCodePoints } from "./internal-utils.js";
import type { ExtractorIR, SourceFileIR } from "./ir.js";
import type { Node } from "./parser.js";
import type { CompileOptions, Source } from "./public-api.js";
import { loadSourceGraph, type LoadedDocument } from "./source-loader.js";
import { parseType } from "./typesys.js";

export type { CompilerResult, Diagnostic } from "./compiler-helpers.js";

const LANGUAGE_VERSION = "2026-07-15";
const IR_VERSION = "2026-07-15";

class SemanticCompiler implements CompilerContext {
  readonly diagnostics: Diagnostic[];
  readonly capabilities = new Set<string>();
  readonly states = new Map<string, DocumentState>();
  jsPresent = false;

  constructor(
    readonly entry: LoadedDocument,
    graphDiagnostics: readonly Diagnostic[],
  ) {
    this.diagnostics = [...graphDiagnostics];
    this.buildStates(entry);
  }

  async compile(): Promise<CompilerResult> {
    const entry = this.states.get(this.entry.path);
    if (entry === undefined || this.hasErrors()) return { diagnostics: sortedDiagnostics(this.diagnostics) };
    for (const state of this.states.values()) this.compileRootHeader(state);
    for (const state of this.states.values()) this.collectTransformDeclarations(state);
    if (this.hasErrors()) return { diagnostics: sortedDiagnostics(this.diagnostics) };

    const ir = await this.compileExtractor(entry);
    if (this.jsPresent)
      addDiagnostic(
        this,
        "W_JAVASCRIPT_PRESENT",
        "warning",
        "specification contains trusted JavaScript execution",
        this.entry.root!.span,
        "source",
      );
    if (this.hasErrors()) return { diagnostics: sortedDiagnostics(this.diagnostics) };
    return { ir, diagnostics: sortedDiagnostics(this.diagnostics) };
  }

  private buildStates(document: LoadedDocument): DocumentState {
    const cached = this.states.get(document.path);
    if (cached !== undefined) return cached;
    const state: DocumentState = { loaded: document, imports: new Map(), transforms: new Map() };
    this.states.set(document.path, state);
    const imports = state.imports as Map<string, DocumentState | undefined>;
    for (const [alias, imported] of document.imports)
      imports.set(alias, imported === undefined ? undefined : this.buildStates(imported));
    return state;
  }

  private compileRootHeader(state: DocumentState): void {
    const root = state.loaded.root;
    if (root === undefined) return;
    validateNode(this.diagnostics, root, 1, 1, { version: "scalar", "language-version": "scalar" }, root.name);
    const name = stringArgument(root, 0);
    if (name === undefined) {
      addDiagnostic(this, "E_TYPE_MISMATCH", "error", `${root.name} name must be a string`, root.span, root.name);
      return;
    }
    validateIdentifier(this.diagnostics, name, root.span, true, root.name);
    const version = this.documentVersion(root);
    this.languageVersion(root);
    if (state.loaded.kind === "module") {
      for (const child of root.children) {
        if (child.name !== "transform")
          addDiagnostic(
            this,
            "E_UNKNOWN_NODE",
            "error",
            `node ${JSON.stringify(child.name)} is not allowed in module`,
            child.span,
            "module",
          );
      }
      state.moduleName = name;
      state.moduleVersion = version;
    }
  }

  private documentVersion(root: Node): string {
    const property = nodeProperty(root, "version");
    if (property === undefined) {
      addDiagnostic(
        this,
        "E_DOCUMENT_VERSION_REQUIRED",
        "error",
        "document requires version",
        root.span,
        `${root.name}.version`,
      );
      return "";
    }
    const version = property.value.kind === "string" ? String(property.value.value) : "";
    if (!isDateIdentifier(version)) {
      addDiagnostic(
        this,
        "E_DOCUMENT_VERSION_INVALID",
        "error",
        "version must be a real calendar date in YYYY-MM-DD form",
        property.value.span,
        `${root.name}.version`,
      );
      return "";
    }
    return version;
  }

  private languageVersion(root: Node): string {
    const property = nodeProperty(root, "language-version");
    if (property === undefined) {
      addDiagnostic(
        this,
        "E_LANGUAGE_VERSION_REQUIRED",
        "error",
        "document requires language-version",
        root.span,
        `${root.name}.language-version`,
      );
      return "";
    }
    const version = property.value.kind === "string" ? String(property.value.value) : "";
    if (!isDateIdentifier(version)) {
      addDiagnostic(
        this,
        "E_LANGUAGE_VERSION_INVALID",
        "error",
        "language-version must be a real calendar date in YYYY-MM-DD form",
        property.value.span,
        `${root.name}.language-version`,
      );
      return "";
    }
    if (version !== LANGUAGE_VERSION) {
      addDiagnostic(
        this,
        "E_LANGUAGE_VERSION_UNSUPPORTED",
        "error",
        `unsupported language-version ${JSON.stringify(version)}`,
        property.value.span,
        `${root.name}.language-version`,
      );
      return "";
    }
    return version;
  }

  private collectTransformDeclarations(state: DocumentState): void {
    const root = state.loaded.root;
    if (root === undefined || state.transforms.size > 0) return;
    for (const child of root.children) {
      if (child.name !== "transform") continue;
      validateNode(this.diagnostics, child, 1, 1, { input: "string", output: "string" }, "transforms");
      const name = stringArgument(child, 0);
      if (name === undefined) {
        addDiagnostic(this, "E_TYPE_MISMATCH", "error", "transform name must be a string", child.span, "transforms");
        continue;
      }
      validateIdentifier(this.diagnostics, name, child.span, false, `transforms.${name}`);
      if (BUILTIN_NAMES.has(name))
        addDiagnostic(
          this,
          "E_TRANSFORM_SHADOWS_BUILTIN",
          "error",
          `transform ${JSON.stringify(name)} shadows built-in`,
          child.span,
          `transforms.${name}`,
        );
      if (state.transforms.has(name)) {
        addDiagnostic(
          this,
          "E_DUPLICATE_SYMBOL",
          "error",
          `duplicate transform ${JSON.stringify(name)}`,
          child.span,
          `transforms.${name}`,
        );
        continue;
      }
      const inputRaw = stringProperty(child, "input");
      const outputRaw = stringProperty(child, "output");
      if (inputRaw === undefined || outputRaw === undefined) {
        addDiagnostic(
          this,
          "E_TYPE_UNKNOWN",
          "error",
          "transform requires string input and output properties",
          child.span,
          `transforms.${name}`,
        );
        continue;
      }
      const input = parseType(inputRaw);
      const output = parseType(outputRaw);
      if (input instanceof Error) {
        addDiagnostic(this, "E_TYPE_UNKNOWN", "error", input.message, child.span, `transforms.${name}.input`);
        continue;
      }
      if (output instanceof Error) {
        addDiagnostic(this, "E_TYPE_UNKNOWN", "error", output.message, child.span, `transforms.${name}.output`);
        continue;
      }
      state.transforms.set(name, {
        document: state,
        node: child,
        name,
        symbolId: `${state.loaded.displayPath}#transform:${name}`,
        input,
        output,
        compiling: false,
      });
    }
  }

  private async compileExtractor(state: DocumentState): Promise<ExtractorIR> {
    const root = state.loaded.root!;
    const [inputs, inputMap] = compileInputs(this, state);
    const source = compileSourceNode(this, state, inputMap);
    const transforms = compileReachableTransforms(this, state);
    const output = compileOutputObject(this, state, root.children, "output", state);
    const files: SourceFileIR[] = [];
    for (const document of this.states.values()) {
      const digest = await crypto.subtle.digest("SHA-256", document.loaded.bytes);
      const file: SourceFileIR = {
        path: document.loaded.displayPath,
        sha256: Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join(""),
      };
      files.push(
        document.moduleName === undefined
          ? file
          : { ...file, moduleName: document.moduleName, moduleVersion: document.moduleVersion! },
      );
    }
    files.sort((left, right) => compareCodePoints(left.path, right.path));
    return {
      kind: "extractor",
      irVersion: IR_VERSION,
      languageVersion: stringProperty(root, "language-version") as typeof LANGUAGE_VERSION,
      name: stringArgument(root, 0)!,
      version: stringProperty(root, "version")!,
      files,
      source,
      inputs,
      transforms,
      output,
      capabilities: [...this.capabilities].sort(compareCodePoints),
      span: root.span,
    };
  }

  private hasErrors(): boolean {
    return this.diagnostics.some((item) => item.severity === "error");
  }
}

export async function compileSource(source: Source, options: CompileOptions = {}): Promise<CompilerResult> {
  const graph = await loadSourceGraph(source, options);
  if (graph.entry === undefined) return { diagnostics: sortedDiagnostics(graph.diagnostics) };
  return new SemanticCompiler(graph.entry, graph.diagnostics).compile();
}

export async function validateSource(source: Source, options: CompileOptions = {}): Promise<readonly Diagnostic[]> {
  return (await compileSource(source, options)).diagnostics;
}

export function supportedLanguageVersions(): readonly string[] {
  return [LANGUAGE_VERSION];
}

export function supportedIRVersions(): readonly string[] {
  return [IR_VERSION];
}
