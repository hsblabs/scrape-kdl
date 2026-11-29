import { BUILTIN_NAMES } from "./builtin-contract.js";
import {
  applyBuiltin,
  builtinAllowedProperties,
  builtinRequiredProperties,
  validateBuiltinArguments,
} from "./compiler-builtins.js";
import {
  addDiagnostic,
  nodeProperty,
  scalar,
  stringArgument,
  stringProperty,
  validateNode,
  valueAssignable,
  type CompilerContext,
  type DocumentState,
  type Origin,
  type TransformDeclaration,
} from "./compiler-helpers.js";
import { compareCodePoints } from "./internal-utils.js";
import type { JsonScalar, NamedArgumentIR, ResolvedTransformCallIR, TransformIR, TypeRef } from "./ir.js";
import type { Node, Span } from "./parser.js";
import { isAssignable, isScalarType, typeString } from "./typesys.js";

export function compileReachableTransforms(context: CompilerContext, root: DocumentState): TransformIR[] {
  const seen = new Set<string>();
  const visitedDocuments = new Set<DocumentState>();
  const output: TransformIR[] = [];
  const visit = (state: DocumentState | undefined, origin: Origin): void => {
    if (state === undefined) return;
    if (visitedDocuments.has(state)) return;
    visitedDocuments.add(state);
    for (const imported of state.imports.values()) visit(imported, "imported");
    for (const name of [...state.transforms.keys()].sort(compareCodePoints)) {
      const declaration = state.transforms.get(name)!;
      if (seen.has(declaration.symbolId)) continue;
      seen.add(declaration.symbolId);
      const transform = compileTransform(context, declaration, origin);
      if (transform !== undefined) output.push(transform);
    }
  };
  for (const imported of root.imports.values()) visit(imported, "imported");
  for (const child of root.loaded.root!.children) {
    if (child.name !== "transform") continue;
    const declaration = root.transforms.get(stringArgument(child, 0) ?? "");
    if (declaration === undefined || seen.has(declaration.symbolId)) continue;
    seen.add(declaration.symbolId);
    const transform = compileTransform(context, declaration, "local");
    if (transform !== undefined) output.push(transform);
  }
  return output;
}

function compileTransform(
  context: CompilerContext,
  declaration: TransformDeclaration,
  origin: Origin,
): TransformIR | undefined {
  if (declaration.compiled !== undefined) return { ...declaration.compiled, origin };
  if (declaration.compiling) return undefined;
  declaration.compiling = true;
  try {
    const bodies: Node[] = [];
    for (const child of declaration.node.children) {
      if (["pipeline", "match", "external"].includes(child.name)) bodies.push(child);
      else
        addDiagnostic(
          context,
          "E_UNKNOWN_NODE",
          "error",
          `node ${JSON.stringify(child.name)} is not allowed in transform`,
          child.span,
          `transforms.${declaration.name}`,
        );
    }
    if (bodies.length !== 1) {
      addDiagnostic(
        context,
        "E_DOCUMENT_ROOT",
        "error",
        `transform requires exactly one body; found ${bodies.length}`,
        declaration.node.span,
        `transforms.${declaration.name}`,
      );
      return undefined;
    }
    const body = bodies[0]!;
    const base = {
      symbolId: declaration.symbolId,
      name: declaration.name,
      origin,
      input: declaration.input,
      output: declaration.output,
      span: declaration.node.span,
    };
    if (body.name === "pipeline") {
      validateNode(context.diagnostics, body, 0, 0, {}, `transforms.${declaration.name}.pipeline`);
      let current = declaration.input;
      const calls: ResolvedTransformCallIR[] = [];
      body.children.forEach((child, index) => {
        if (child.name !== "apply") {
          addDiagnostic(
            context,
            "E_UNKNOWN_NODE",
            "error",
            "pipeline only allows apply nodes",
            child.span,
            `transforms.${declaration.name}.pipeline[${index}]`,
          );
          return;
        }
        const [call, next] = compileTransformCall(
          context,
          declaration.document,
          child,
          current,
          `transforms.${declaration.name}.pipeline.calls[${index}]`,
        );
        calls.push(call);
        current = next;
      });
      if (calls.length === 0)
        addDiagnostic(
          context,
          "E_ARGUMENT_COUNT",
          "error",
          "pipeline requires at least one apply",
          body.span,
          `transforms.${declaration.name}.pipeline`,
        );
      if (!isAssignable(current, declaration.output))
        addDiagnostic(
          context,
          "E_TRANSFORM_TYPE_MISMATCH",
          "error",
          `pipeline output ${typeString(current)} is not assignable to declared output ${typeString(declaration.output)}`,
          body.span,
          `transforms.${declaration.name}`,
        );
      const transform: TransformIR = { kind: "pipeline", ...base, calls };
      declaration.compiled = transform;
      return transform;
    }
    if (body.name === "match") {
      validateNode(context.diagnostics, body, 0, 0, {}, `transforms.${declaration.name}.match`);
      if (!isScalarType(declaration.input) || !isScalarType(declaration.output))
        addDiagnostic(
          context,
          "E_TRANSFORM_TYPE_MISMATCH",
          "error",
          "match input and output must be scalar or nullable scalar",
          body.span,
          `transforms.${declaration.name}`,
        );
      const cases: { when: JsonScalar; then: JsonScalar; span: Span }[] = [];
      let defaultValue: JsonScalar = null;
      let defaults = 0;
      const seen = new Set<string>();
      for (const child of body.children) {
        if (child.name === "case") {
          validateNode(context.diagnostics, child, 2, 2, {}, `transforms.${declaration.name}.match`);
          if (child.arguments.length < 2) continue;
          const when = scalar(child.arguments[0]!);
          const then = scalar(child.arguments[1]!);
          const key = JSON.stringify(when);
          if (seen.has(key))
            addDiagnostic(
              context,
              "E_MATCH_DUPLICATE_CASE",
              "error",
              "duplicate match case",
              child.span,
              `transforms.${declaration.name}.match`,
            );
          seen.add(key);
          if (!valueAssignable(child.arguments[0]!, declaration.input))
            addDiagnostic(
              context,
              "E_TYPE_MISMATCH",
              "error",
              "case input incompatible with transform input",
              child.span,
              `transforms.${declaration.name}.match`,
            );
          if (!valueAssignable(child.arguments[1]!, declaration.output))
            addDiagnostic(
              context,
              "E_TYPE_MISMATCH",
              "error",
              "case result incompatible with transform output",
              child.span,
              `transforms.${declaration.name}.match`,
            );
          cases.push({ when, then, span: child.span });
        } else if (child.name === "default") {
          validateNode(context.diagnostics, child, 1, 1, {}, `transforms.${declaration.name}.match`);
          defaults++;
          if (child.arguments[0] !== undefined) {
            defaultValue = scalar(child.arguments[0]);
            if (!valueAssignable(child.arguments[0], declaration.output))
              addDiagnostic(
                context,
                "E_TYPE_MISMATCH",
                "error",
                "default result incompatible with transform output",
                child.span,
                `transforms.${declaration.name}.match`,
              );
          }
        } else
          addDiagnostic(
            context,
            "E_UNKNOWN_NODE",
            "error",
            `node ${JSON.stringify(child.name)} is not allowed in match`,
            child.span,
            `transforms.${declaration.name}.match`,
          );
      }
      if (defaults !== 1)
        addDiagnostic(
          context,
          "E_MATCH_DEFAULT",
          "error",
          `match requires exactly one default; found ${defaults}`,
          body.span,
          `transforms.${declaration.name}.match`,
        );
      const transform: TransformIR = { kind: "match", ...base, cases, default: defaultValue };
      declaration.compiled = transform;
      return transform;
    }
    validateNode(context.diagnostics, body, 0, 0, { symbol: "string" }, `transforms.${declaration.name}.external`);
    const symbol = stringProperty(body, "symbol") ?? "";
    if (symbol === "")
      addDiagnostic(
        context,
        "E_EXTERNAL_TRANSFORM_MISSING",
        "error",
        "external transform requires non-empty symbol",
        body.span,
        `transforms.${declaration.name}.external`,
      );
    context.capabilities.add(`transform.external:${symbol}`);
    const transform: TransformIR = { kind: "external", ...base, symbol };
    declaration.compiled = transform;
    return transform;
  } finally {
    declaration.compiling = false;
  }
}

export function compileTransformCall(
  context: CompilerContext,
  state: DocumentState,
  node: Node,
  input: TypeRef,
  path: string,
): [ResolvedTransformCallIR, TypeRef] {
  if (node.arguments.length < 1)
    addDiagnostic(context, "E_ARGUMENT_COUNT", "error", "apply requires a transform name", node.span, path);
  let name = stringArgument(node, 0);
  if (name === undefined) {
    name = "";
    addDiagnostic(context, "E_TRANSFORM_UNKNOWN", "error", "apply target must be a string", node.span, path);
  }
  const positionalArguments = node.arguments.slice(1).map(scalar);
  const namedArguments: NamedArgumentIR[] = node.properties.map((property) => ({
    name: property.name,
    value: scalar(property.value),
  }));
  if (BUILTIN_NAMES.has(name)) {
    validateNode(context.diagnostics, node, 1, -1, builtinAllowedProperties(name), path);
    for (const property of builtinRequiredProperties(name))
      if (nodeProperty(node, property) === undefined)
        addDiagnostic(
          context,
          "E_TRANSFORM_ARGUMENT",
          "error",
          `built-in ${JSON.stringify(name)} requires property ${JSON.stringify(property)}`,
          node.span,
          path,
        );
    validateBuiltinArguments(context, name, input, node, path);
    if (name !== "assert-enum" && node.arguments.length > 1)
      addDiagnostic(
        context,
        "E_TRANSFORM_ARGUMENT",
        "error",
        `built-in ${JSON.stringify(name)} does not accept positional arguments`,
        node.span,
        path,
      );
    if (name === "assert-enum" && node.arguments.length < 2)
      addDiagnostic(
        context,
        "E_TRANSFORM_ARGUMENT",
        "error",
        "assert-enum requires at least one allowed value",
        node.span,
        path,
      );
    const applied = applyBuiltin(name, input, node);
    let output = input;
    if (applied instanceof Error)
      addDiagnostic(context, "E_TRANSFORM_TYPE_MISMATCH", "error", `${name}: ${applied.message}`, node.span, path);
    else output = applied;
    return [
      { target: { kind: "builtin", name }, positionalArguments, namedArguments, input, output, span: node.span },
      output,
    ];
  }
  const declaration = resolveTransform(state, name);
  if (declaration === undefined) {
    addDiagnostic(
      context,
      "E_TRANSFORM_UNKNOWN",
      "error",
      `unknown transform ${JSON.stringify(name)}`,
      node.span,
      path,
    );
    return [
      {
        target: { kind: "declared", symbolId: `unresolved:${name}` },
        positionalArguments,
        namedArguments,
        input,
        output: input,
        span: node.span,
      },
      input,
    ];
  }
  if (node.arguments.length > 1 || node.properties.length > 0)
    addDiagnostic(
      context,
      "E_TRANSFORM_ARGUMENT",
      "error",
      "declared transforms accept no call arguments or properties",
      node.span,
      path,
    );
  if (!isAssignable(input, declaration.input))
    addDiagnostic(
      context,
      "E_TRANSFORM_TYPE_MISMATCH",
      "error",
      `transform ${JSON.stringify(name)} requires ${typeString(declaration.input)}, got ${typeString(input)}`,
      node.span,
      path,
    );
  return [
    {
      target: { kind: "declared", symbolId: declaration.symbolId },
      positionalArguments,
      namedArguments,
      input,
      output: declaration.output,
      span: node.span,
    },
    declaration.output,
  ];
}

function resolveTransform(state: DocumentState, name: string): TransformDeclaration | undefined {
  if (!name.includes(".")) return state.transforms.get(name);
  const parts = name.split(".");
  return parts.length === 2 ? state.imports.get(parts[0]!)?.transforms.get(parts[1]!) : undefined;
}
