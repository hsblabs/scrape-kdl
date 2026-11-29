import { BUILTIN_CONTRACT, type BuiltinExpectation } from "./builtin-contract.js";
import {
  addDiagnostic,
  integerProperty,
  nodeProperty,
  stringProperty,
  valueAssignable,
  type CompilerContext,
  type Expectation,
} from "./compiler-helpers.js";
import type { TypeRef } from "./ir.js";
import type { Node } from "./parser.js";
import { compilePortableRegex } from "./portable-regex.js";
import {
  isIntegerType,
  isNumericType,
  isScalarType,
  isString,
  nullable,
  parseType,
  primitive,
  typeString,
} from "./typesys.js";

const STRING_TO_STRING_BUILTINS = new Set<string>([
  "trim",
  "normalize-whitespace",
  "lowercase",
  "uppercase",
  "replace",
  "regex-replace",
  "substring",
  "prepend",
  "append",
  "url-resolve",
  "url-path",
  "assert-matches",
]);

const STRING_TO_NULLABLE_STRING_BUILTINS = new Set<string>([
  "regex-capture",
  "empty-to-null",
  "url-query",
  "path-segment",
]);

export function builtinAllowedProperties(name: string): Readonly<Record<string, Expectation>> {
  return (BUILTIN_CONTRACT[name]?.properties ?? {}) as Readonly<Record<string, BuiltinExpectation>>;
}

export function builtinRequiredProperties(name: string): readonly string[] {
  return BUILTIN_CONTRACT[name]?.required ?? [];
}

export function applyBuiltin(name: string, input: TypeRef, node: Node): TypeRef | Error {
  if (STRING_TO_STRING_BUILTINS.has(name))
    return isString(input) ? primitive("string") : new Error(`requires string input, got ${typeString(input)}`);
  if (STRING_TO_NULLABLE_STRING_BUILTINS.has(name))
    return isString(input)
      ? nullable(primitive("string"))
      : new Error(`requires string input, got ${typeString(input)}`);
  if (name === "split")
    return isString(input)
      ? { kind: "array", element: primitive("string") }
      : new Error(`requires string input, got ${typeString(input)}`);
  if (name === "join")
    return input.kind === "array" && isString(input.element)
      ? primitive("string")
      : new Error(`requires string[] input, got ${typeString(input)}`);
  if (name === "parse-int") {
    if (!isString(input)) return new Error(`requires string input, got ${typeString(input)}`);
    const parsed = parseType(stringProperty(node, "as") ?? "");
    return parsed instanceof Error || !isIntegerType(parsed)
      ? new Error("property as must be an integer type")
      : parsed;
  }
  if (name === "parse-float") {
    if (!isString(input)) return new Error(`requires string input, got ${typeString(input)}`);
    const as = stringProperty(node, "as");
    return as === "float" || as === "f32" || as === "f64"
      ? primitive(as)
      : new Error("property as must be float, f32, or f64");
  }
  if (name === "parse-bool")
    return isString(input) ? primitive("bool") : new Error(`requires string input, got ${typeString(input)}`);
  if (name === "to-string")
    return isScalarType(input) && input.kind !== "nullable"
      ? primitive("string")
      : new Error(`requires non-null scalar input, got ${typeString(input)}`);
  if (name === "coalesce")
    return input.kind === "nullable" ? input.inner : new Error(`requires nullable input, got ${typeString(input)}`);
  if (name === "assert-enum")
    return isScalarType(input) ? input : new Error(`requires scalar input, got ${typeString(input)}`);
  if (name === "assert-min" || name === "assert-max")
    return isNumericType(input) ? input : new Error(`requires numeric input, got ${typeString(input)}`);
  return new Error(`unknown built-in ${JSON.stringify(name)}`);
}

export function validateBuiltinArguments(
  context: CompilerContext,
  name: string,
  input: TypeRef,
  node: Node,
  path: string,
): void {
  const flags = stringProperty(node, "flags");
  if (flags !== undefined) {
    const seen = new Set<string>();
    for (const flag of flags) {
      if (!["i", "m", "s"].includes(flag))
        addDiagnostic(
          context,
          "E_REGEX_INVALID",
          "error",
          `unsupported regex flag ${JSON.stringify(flag)}`,
          node.span,
          path,
        );
      if (seen.has(flag))
        addDiagnostic(
          context,
          "E_REGEX_INVALID",
          "error",
          `duplicate regex flag ${JSON.stringify(flag)}`,
          node.span,
          path,
        );
      seen.add(flag);
    }
  }
  const pattern = stringProperty(node, "pattern");
  if (pattern !== undefined) {
    if (pattern.includes("(?P<") || pattern.includes("(?<"))
      addDiagnostic(
        context,
        "E_REGEX_INVALID",
        "error",
        "named capture groups are outside the portable RE2 profile",
        node.span,
        path,
      );
    else {
      const lookaround = /\(\?(?:[=!]|<[=!])/u.exec(pattern)?.[0];
      if (lookaround !== undefined)
        addDiagnostic(
          context,
          "E_REGEX_INVALID",
          "error",
          `error parsing regexp: invalid or unsupported Perl syntax: \`${lookaround}\``,
          node.span,
          path,
        );
      else {
        try {
          compilePortableRegex(pattern, flags ?? "");
        } catch (error) {
          addDiagnostic(
            context,
            "E_REGEX_INVALID",
            "error",
            error instanceof Error ? error.message : String(error),
            node.span,
            path,
          );
        }
      }
    }
  }
  if (name === "parse-int") {
    const radix = integerProperty(node, "radix");
    if (radix !== undefined && (radix < 2 || radix > 36))
      addDiagnostic(
        context,
        "E_TRANSFORM_ARGUMENT",
        "error",
        "parse-int radix must be between 2 and 36",
        node.span,
        path,
      );
  } else if (name === "parse-bool") {
    if ((stringProperty(node, "true") ?? "true") === (stringProperty(node, "false") ?? "false"))
      addDiagnostic(
        context,
        "E_TRANSFORM_ARGUMENT",
        "error",
        "parse-bool true and false values must differ",
        node.span,
        path,
      );
  } else if (name === "coalesce") {
    const value = nodeProperty(node, "value")?.value;
    if (value !== undefined && input.kind === "nullable" && !valueAssignable(value, input.inner))
      addDiagnostic(
        context,
        "E_TRANSFORM_ARGUMENT",
        "error",
        `coalesce value is not assignable to ${typeString(input.inner)}`,
        value.span,
        path,
      );
  } else if (name === "assert-enum") {
    for (const value of node.arguments.slice(1))
      if (!valueAssignable(value, input))
        addDiagnostic(
          context,
          "E_TRANSFORM_ARGUMENT",
          "error",
          `enum value is not assignable to ${typeString(input)}`,
          value.span,
          path,
        );
  } else if (name === "url-resolve") {
    const base = stringProperty(node, "base");
    if (base !== undefined) {
      try {
        new URL(base);
      } catch {
        addDiagnostic(
          context,
          "E_TRANSFORM_ARGUMENT",
          "error",
          "url-resolve base must be an absolute URL",
          node.span,
          path,
        );
      }
    }
  }
}
