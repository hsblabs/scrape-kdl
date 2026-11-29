import { compareCodePoints } from "./internal-utils.js";
import type { ExtractorIR, JsonScalar, TransformIR, TypeRef } from "./ir.js";
import type { Node, Property, Span, Value } from "./parser.js";
import { parseSelector } from "./selector.js";
import type { LoadedDocument } from "./source-loader.js";
import { isAssignable, nullable, primitive } from "./typesys.js";

export const MAX_MILLISECONDS = 9_223_372_036_854n;
export const USER_NAME = /^[a-z][a-z0-9_]*$/u;
export const ROOT_NAME = /^[a-z][a-z0-9-]*$/u;

export interface Diagnostic {
  readonly code: string;
  readonly severity: "error" | "warning";
  readonly message: string;
  readonly span: Span;
  readonly path?: string;
}

export interface CompilerResult {
  readonly ir?: ExtractorIR;
  readonly diagnostics: readonly Diagnostic[];
}

export type Expectation = "string" | "bool" | "int" | "non-negative-int" | "number" | "scalar";
export type Origin = "local" | "imported";

export interface DocumentState {
  readonly loaded: LoadedDocument;
  readonly imports: ReadonlyMap<string, DocumentState | undefined>;
  readonly transforms: Map<string, TransformDeclaration>;
  moduleName?: string;
  moduleVersion?: string;
}

export interface TransformDeclaration {
  readonly document: DocumentState;
  readonly node: Node;
  readonly name: string;
  readonly symbolId: string;
  readonly input: TypeRef;
  readonly output: TypeRef;
  compiled?: TransformIR;
  compiling: boolean;
}

export interface CompilerContext {
  readonly diagnostics: Diagnostic[];
  readonly capabilities: Set<string>;
  jsPresent: boolean;
}

export function addDiagnostic(
  context: CompilerContext,
  code: string,
  severity: Diagnostic["severity"],
  message: string,
  span: Span,
  path: string,
): void {
  context.diagnostics.push(path === "" ? { code, severity, message, span } : { code, severity, message, span, path });
}

export function checkSelector(context: CompilerContext, selector: string, node: Node, path: string): void {
  try {
    parseSelector(selector);
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    addDiagnostic(
      context,
      message.includes("unsupported") ? "E_SELECTOR_UNSUPPORTED" : "E_SELECTOR_INVALID",
      "error",
      message,
      node.span,
      path,
    );
  }
}

export function compileDuration(context: CompilerContext, node: Node, name: string, path: string): number | undefined {
  const property = nodeProperty(node, name);
  if (property?.value.kind !== "int") return undefined;
  const exact = property.value.integerValue ?? BigInt(Number(property.value.value));
  if (exact < 1n) {
    addDiagnostic(context, "E_TYPE_MISMATCH", "error", `${name} must be positive`, node.span, path);
    return undefined;
  }
  if (exact > MAX_MILLISECONDS) {
    addDiagnostic(context, "E_TYPE_MISMATCH", "error", `${name} must not exceed ${MAX_MILLISECONDS}`, node.span, path);
    return undefined;
  }
  return Number(exact);
}

export function sourceMode(state: DocumentState): string {
  const source = state.loaded.root?.children.find((node) => node.name === "source");
  const fetch = source?.children.find((node) => node.name === "fetch");
  return fetch === undefined ? "" : (stringProperty(fetch, "mode") ?? "");
}

export function addReadCapability(context: CompilerContext, owner: DocumentState, kind: string): void {
  if (sourceMode(owner) !== "browser") return;
  context.capabilities.add("browser.query");
  context.capabilities.add(`browser.read-${kind}`);
}

export function validateNode(
  diagnostics: Diagnostic[],
  node: Node,
  minArguments: number,
  maxArguments: number,
  allowed: Readonly<Record<string, Expectation>>,
  path: string,
): void {
  if (node.arguments.length < minArguments || (maxArguments >= 0 && node.arguments.length > maxArguments))
    diagnostics.push(
      diagnostic(
        "E_ARGUMENT_COUNT",
        `node ${JSON.stringify(node.name)} expects ${minArguments}..${maxArguments} positional arguments, got ${node.arguments.length}`,
        node.span,
        path,
      ),
    );
  const seen = new Set<string>();
  for (const property of node.properties) {
    if (seen.has(property.name))
      diagnostics.push(
        diagnostic("E_DUPLICATE_PROPERTY", `duplicate property ${JSON.stringify(property.name)}`, property.span, path),
      );
    seen.add(property.name);
    const expectation = allowed[property.name];
    if (expectation === undefined)
      diagnostics.push(
        diagnostic(
          "E_UNKNOWN_PROPERTY",
          `property ${JSON.stringify(property.name)} is not allowed on ${JSON.stringify(node.name)}`,
          property.span,
          path,
        ),
      );
    else if (!matchesExpectation(property.value, expectation))
      diagnostics.push(
        diagnostic(
          "E_TYPE_MISMATCH",
          `property ${JSON.stringify(property.name)} has incompatible value kind ${property.value.kind}`,
          property.value.span,
          path,
        ),
      );
  }
}

function matchesExpectation(value: Value, expectation: Expectation): boolean {
  if (expectation === "string") return value.kind === "string";
  if (expectation === "bool") return value.kind === "bool";
  if (expectation === "int") return value.kind === "int";
  if (expectation === "non-negative-int")
    return value.kind === "int" && (value.integerValue ?? BigInt(Number(value.value))) >= 0n;
  if (expectation === "number") return value.kind === "int" || value.kind === "float";
  return true;
}

export function valueType(value: Value): TypeRef {
  return value.kind === "null"
    ? nullable(primitive("unknown"))
    : primitive(value.kind === "bool" ? "bool" : value.kind);
}

export function valueAssignable(value: Value, target: TypeRef): boolean {
  return value.kind === "null"
    ? target.kind === "nullable" || (target.kind === "primitive" && target.name === "unknown")
    : isAssignable(valueType(value), target);
}

export function inputDefaultCompatible(value: Value, type: string): boolean {
  return value.kind === type || (type === "float" && value.kind === "int");
}

export function scalar(value: Value): JsonScalar {
  return value.value;
}

export function nodeProperty(node: Node, name: string): Property | undefined {
  return [...node.properties].reverse().find((property) => property.name === name);
}

export function stringArgument(node: Node, index: number): string | undefined {
  const value = node.arguments[index];
  return value?.kind === "string" ? String(value.value) : undefined;
}

export function numberArgument(node: Node, index: number): number | undefined {
  const value = node.arguments[index];
  return value?.kind === "int" || value?.kind === "float" ? Number(value.value) : undefined;
}

export function stringProperty(node: Node, name: string): string | undefined {
  const value = nodeProperty(node, name)?.value;
  return value?.kind === "string" ? String(value.value) : undefined;
}

export function booleanProperty(node: Node, name: string, fallback: boolean): boolean {
  const value = nodeProperty(node, name)?.value;
  return value?.kind === "bool" ? Boolean(value.value) : fallback;
}

export function integerProperty(node: Node, name: string): number | undefined {
  const value = nodeProperty(node, name)?.value;
  return value?.kind === "int" ? Number(value.value) : undefined;
}

export function validateIdentifier(
  diagnostics: Diagnostic[],
  name: string,
  span: Span,
  root: boolean,
  path: string,
): void {
  if (!(root ? ROOT_NAME : USER_NAME).test(name))
    diagnostics.push(diagnostic("E_IDENTIFIER_INVALID", `invalid identifier ${JSON.stringify(name)}`, span, path));
}

export function withOptional<T extends object, K extends string, V>(
  base: T,
  key: K,
  value: V | undefined,
): T & { readonly [P in K]?: V } {
  return value === undefined ? base : ({ ...base, [key]: value } as T & { readonly [P in K]?: V });
}

export function diagnostic(code: string, message: string, span: Span, path: string): Diagnostic {
  return path === "" ? { code, severity: "error", message, span } : { code, severity: "error", message, span, path };
}

export function sortedDiagnostics(diagnostics: readonly Diagnostic[]): readonly Diagnostic[] {
  return [...diagnostics].sort(
    (left, right) =>
      compareCodePoints(left.span.file, right.span.file) ||
      left.span.start.offset - right.span.start.offset ||
      compareCodePoints(left.code, right.code),
  );
}

export function isDateIdentifier(value: string): boolean {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/u.exec(value);
  if (match === null) return false;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const date = new Date(0);
  date.setUTCHours(0, 0, 0, 0);
  date.setUTCFullYear(year, month - 1, day);
  return date.getUTCFullYear() === year && date.getUTCMonth() === month - 1 && date.getUTCDate() === day;
}
