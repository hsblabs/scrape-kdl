import {
  addDiagnostic,
  addReadCapability,
  booleanProperty,
  checkSelector,
  compileDuration,
  integerProperty,
  nodeProperty,
  scalar,
  sourceMode,
  stringArgument,
  stringProperty,
  validateIdentifier,
  validateNode,
  valueAssignable,
  valueType,
  withOptional,
  type CompilerContext,
  type DocumentState,
} from "./compiler-helpers.js";
import { compileTransformCall } from "./compiler-transforms.js";
import type { CollectionIR, FieldIR, OutputObjectIR, ResolvedTransformCallIR, TypeRef, ValueSourceIR } from "./ir.js";
import type { Node } from "./parser.js";
import { isAssignable, nullable, parseType, primitive, typeString } from "./typesys.js";

export function compileOutputObject(
  context: CompilerContext,
  owner: DocumentState,
  nodes: readonly Node[],
  path: string,
  scope: DocumentState,
): OutputObjectIR {
  const members: (FieldIR | CollectionIR)[] = [];
  const seen = new Set<string>();
  for (const node of nodes) {
    if (node.name !== "field" && node.name !== "collection") {
      if (path === "output" && !["source", "input", "transform"].includes(node.name))
        addDiagnostic(
          context,
          "E_UNKNOWN_NODE",
          "error",
          `node ${JSON.stringify(node.name)} is not allowed in extractor`,
          node.span,
          path,
        );
      continue;
    }
    const name = stringArgument(node, 0) ?? "";
    const memberPath = `${path}.${name}`;
    if (seen.has(name))
      addDiagnostic(
        context,
        "E_DUPLICATE_SYMBOL",
        "error",
        `duplicate output member ${JSON.stringify(name)}`,
        node.span,
        memberPath,
      );
    seen.add(name);
    members.push(
      node.name === "field"
        ? compileField(context, owner, node, memberPath, scope)
        : compileCollection(context, owner, node, memberPath, scope),
    );
  }
  return { kind: "object", members };
}

function compileField(
  context: CompilerContext,
  owner: DocumentState,
  node: Node,
  path: string,
  scope: DocumentState,
): FieldIR {
  validateNode(context.diagnostics, node, 1, 1, { type: "string", required: "bool", default: "scalar" }, path);
  let name = stringArgument(node, 0);
  if (name === undefined) {
    name = "invalid";
    addDiagnostic(context, "E_TYPE_MISMATCH", "error", "field name must be a string", node.span, path);
  }
  validateIdentifier(context.diagnostics, name, node.span, false, path);
  const rawType = stringProperty(node, "type");
  let successfulType: TypeRef = primitive("unknown");
  if (rawType === undefined)
    addDiagnostic(context, "E_FIELD_TYPE_REQUIRED", "error", "field requires string property type", node.span, path);
  else {
    const parsed = parseType(rawType);
    if (parsed instanceof Error) addDiagnostic(context, "E_TYPE_UNKNOWN", "error", parsed.message, node.span, path);
    else successfulType = parsed;
  }
  const required = booleanProperty(node, "required", false);
  const defaultProperty = nodeProperty(node, "default");
  if (defaultProperty !== undefined && !valueAssignable(defaultProperty.value, successfulType))
    addDiagnostic(
      context,
      "E_DEFAULT_INVALID",
      "error",
      `default type ${typeString(valueType(defaultProperty.value))} is not assignable to ${typeString(successfulType)}`,
      defaultProperty.value.span,
      path,
    );
  if (required && defaultProperty !== undefined)
    addDiagnostic(context, "E_DEFAULT_INVALID", "error", "required field must not declare default", node.span, path);

  const selects = node.children.filter((child) => child.name === "select");
  const values = node.children.filter((child) => child.name === "value");
  const evaluations = node.children.filter((child) => child.name === "evaluate-js");
  const onErrors = node.children.filter((child) => child.name === "on-error");
  const applies = node.children.filter((child) => child.name === "apply");
  for (const child of node.children)
    if (!["select", "value", "evaluate-js", "on-error", "apply"].includes(child.name))
      addDiagnostic(
        context,
        "E_UNKNOWN_NODE",
        "error",
        `node ${JSON.stringify(child.name)} is not allowed in field`,
        child.span,
        path,
      );
  if (selects.length > 1)
    addDiagnostic(
      context,
      "E_ARGUMENT_COUNT",
      "error",
      "field allows at most one select",
      selects[1]!.span,
      `${path}.selection`,
    );
  if (values.length + evaluations.length === 0)
    addDiagnostic(context, "E_VALUE_SOURCE_MISSING", "error", "field requires value or evaluate-js", node.span, path);
  if (values.length + evaluations.length > 1)
    addDiagnostic(context, "E_VALUE_SOURCE_MULTIPLE", "error", "field has multiple value sources", node.span, path);
  if (onErrors.length > 1)
    addDiagnostic(
      context,
      "E_ARGUMENT_COUNT",
      "error",
      "field allows at most one on-error",
      onErrors[1]!.span,
      `${path}.onError`,
    );

  let selection: FieldIR["selection"];
  if (selects[0] !== undefined) {
    const select = selects[0];
    validateNode(context.diagnostics, select, 1, 1, { match: "string" }, `${path}.selection`);
    const selector = stringArgument(select, 0) ?? "";
    checkSelector(context, selector, select, `${path}.selection`);
    let match = stringProperty(select, "match") ?? "one";
    if (match !== "one" && match !== "first") {
      addDiagnostic(
        context,
        "E_TYPE_MISMATCH",
        "error",
        "select match must be one or first",
        select.span,
        `${path}.selection`,
      );
      match = "one";
    }
    selection = { selector, match: match as "one" | "first", span: select.span };
  }

  let current: TypeRef = primitive("string");
  let valueSource: ValueSourceIR = { kind: "text", rawType: primitive("string"), span: node.span };
  if (values[0] !== undefined) {
    const value = values[0];
    const kind = stringArgument(value, 0);
    validateNode(context.diagnostics, value, 1, 1, kind === "attr" ? { name: "string" } : {}, `${path}.valueSource`);
    if (selection === undefined && !path.includes("[]"))
      addDiagnostic(
        context,
        "E_SELECTOR_REQUIRED",
        "error",
        "top-level value source requires select",
        value.span,
        `${path}.selection`,
      );
    if (kind === "text" || kind === "html") valueSource = { kind, rawType: primitive("string"), span: value.span };
    else if (kind === "attr") {
      const attribute = stringProperty(value, "name") ?? "";
      if (attribute === "")
        addDiagnostic(
          context,
          "E_ATTRIBUTE_NAME_REQUIRED",
          "error",
          "attr value requires non-empty name",
          value.span,
          `${path}.valueSource`,
        );
      valueSource = { kind: "attribute", name: attribute, rawType: primitive("string"), span: value.span };
    } else {
      addDiagnostic(
        context,
        "E_TYPE_MISMATCH",
        "error",
        "value kind must be text, html, or attr",
        value.span,
        `${path}.valueSource`,
      );
    }
    addReadCapability(context, owner, kind ?? "");
  }
  if (evaluations[0] !== undefined) {
    const evaluation = evaluations[0];
    validateNode(
      context.diagnostics,
      evaluation,
      1,
      1,
      { scope: "string", returns: "string", "timeout-ms": "non-negative-int" },
      `${path}.valueSource`,
    );
    const source = stringArgument(evaluation, 0) ?? "";
    let jsScope = stringProperty(evaluation, "scope");
    if (jsScope !== "document" && jsScope !== "current") {
      addDiagnostic(
        context,
        "E_TYPE_MISMATCH",
        "error",
        "evaluate-js scope must be document or current",
        evaluation.span,
        `${path}.valueSource`,
      );
      jsScope = "document";
    }
    const returnsRaw = stringProperty(evaluation, "returns");
    let returns: TypeRef = primitive("unknown");
    if (returnsRaw === undefined)
      addDiagnostic(
        context,
        "E_TYPE_UNKNOWN",
        "error",
        "evaluate-js requires returns type",
        evaluation.span,
        `${path}.valueSource`,
      );
    else {
      const parsed = parseType(returnsRaw);
      if (parsed instanceof Error)
        addDiagnostic(context, "E_TYPE_UNKNOWN", "error", parsed.message, evaluation.span, `${path}.valueSource`);
      else returns = parsed;
    }
    if (jsScope === "document" && selection !== undefined)
      addDiagnostic(
        context,
        "E_SELECTOR_FORBIDDEN",
        "error",
        "document-scoped evaluate-js forbids select",
        evaluation.span,
        `${path}.selection`,
      );
    if (jsScope === "current" && selection === undefined && !path.includes("[]"))
      addDiagnostic(
        context,
        "E_CURRENT_SCOPE_UNAVAILABLE",
        "error",
        "top-level current scope requires select",
        evaluation.span,
        `${path}.valueSource`,
      );
    valueSource = withOptional(
      { kind: "javascript", scope: jsScope as "document" | "current", source, returns, span: evaluation.span },
      "timeoutMs",
      compileDuration(context, evaluation, "timeout-ms", `${path}.valueSource`),
    );
    current = returns;
    context.capabilities.add("browser.evaluate-js");
    context.jsPresent = true;
    if (selection !== undefined && sourceMode(owner) === "browser") context.capabilities.add("browser.query");
    if (sourceMode(owner) !== "browser")
      addDiagnostic(
        context,
        "E_BROWSER_CAPABILITY_REQUIRED",
        "error",
        "evaluate-js requires browser fetch mode",
        evaluation.span,
        `${path}.valueSource`,
      );
  }
  const transforms: ResolvedTransformCallIR[] = [];
  applies.forEach((apply, index) => {
    const [call, next] = compileTransformCall(context, scope, apply, current, `${path}.transforms[${index}]`);
    transforms.push(call);
    current = next;
  });
  if (!isAssignable(current, successfulType))
    addDiagnostic(
      context,
      "E_TYPE_MISMATCH",
      "error",
      `field pipeline output ${typeString(current)} is not assignable to declared type ${typeString(successfulType)}`,
      node.span,
      path,
    );
  const effectiveType = !required && defaultProperty === undefined ? nullable(successfulType) : successfulType;
  let onError: FieldIR["onError"] = required ? "fail" : "null";
  if (onErrors[0] !== undefined) {
    const errorNode = onErrors[0];
    validateNode(context.diagnostics, errorNode, 1, 1, {}, `${path}.onError`);
    const policy = stringArgument(errorNode, 0);
    if (policy !== "fail" && policy !== "null" && policy !== "warn" && policy !== "default")
      addDiagnostic(
        context,
        "E_ERROR_POLICY_INVALID",
        "error",
        "on-error must be fail, null, warn, or default",
        errorNode.span,
        `${path}.onError`,
      );
    else onError = policy;
  }
  if ((onError === "null" || onError === "warn") && effectiveType.kind !== "nullable")
    addDiagnostic(
      context,
      "E_ERROR_POLICY_INVALID",
      "error",
      `${onError} requires nullable effective type`,
      node.span,
      `${path}.onError`,
    );
  if (onError === "default" && defaultProperty === undefined)
    addDiagnostic(
      context,
      "E_ERROR_POLICY_INVALID",
      "error",
      "default policy requires field default",
      node.span,
      `${path}.onError`,
    );
  const field: FieldIR = {
    kind: "field",
    id: path,
    name,
    successfulType,
    effectiveType,
    required,
    valueSource,
    transforms,
    onError,
    span: node.span,
  };
  const withSelection = selection === undefined ? field : { ...field, selection };
  return defaultProperty === undefined ? withSelection : { ...withSelection, default: scalar(defaultProperty.value) };
}

function compileCollection(
  context: CompilerContext,
  owner: DocumentState,
  node: Node,
  path: string,
  scope: DocumentState,
): CollectionIR {
  validateNode(
    context.diagnostics,
    node,
    1,
    1,
    { required: "bool", "min-items": "non-negative-int", "max-items": "non-negative-int", "on-row-error": "string" },
    path,
  );
  let name = stringArgument(node, 0);
  if (name === undefined) {
    name = "invalid";
    addDiagnostic(context, "E_TYPE_MISMATCH", "error", "collection name must be a string", node.span, path);
  }
  validateIdentifier(context.diagnostics, name, node.span, false, path);
  const required = booleanProperty(node, "required", false);
  let minItems = integerProperty(node, "min-items") ?? 0;
  if (required && minItems < 1) minItems = 1;
  const maxItems = integerProperty(node, "max-items");
  if (maxItems !== undefined && maxItems < minItems)
    addDiagnostic(context, "E_COLLECTION_BOUNDS", "error", "max-items must be >= effective min-items", node.span, path);
  let onRowError = stringProperty(node, "on-row-error") ?? "fail";
  if (onRowError !== "fail" && onRowError !== "skip") {
    addDiagnostic(context, "E_TYPE_MISMATCH", "error", "on-row-error must be fail or skip", node.span, path);
    onRowError = "fail";
  }
  const selects = node.children.filter((child) => child.name === "select");
  const members = node.children.filter((child) => child.name === "field" || child.name === "collection");
  for (const child of node.children)
    if (child.name !== "select" && child.name !== "field" && child.name !== "collection")
      addDiagnostic(
        context,
        "E_UNKNOWN_NODE",
        "error",
        `node ${JSON.stringify(child.name)} is not allowed in collection`,
        child.span,
        path,
      );
  let selector = "";
  if (selects.length !== 1)
    addDiagnostic(
      context,
      "E_SELECTOR_REQUIRED",
      "error",
      `collection requires exactly one select; found ${selects.length}`,
      node.span,
      `${path}.selection`,
    );
  else {
    validateNode(context.diagnostics, selects[0]!, 1, 1, {}, `${path}.selection`);
    selector = stringArgument(selects[0]!, 0) ?? "";
    checkSelector(context, selector, selects[0]!, `${path}.selection`);
  }
  if (members.length === 0)
    addDiagnostic(
      context,
      "E_COLLECTION_EMPTY_SCHEMA",
      "error",
      "collection requires at least one output member",
      node.span,
      path,
    );
  if (sourceMode(owner) === "browser") context.capabilities.add("browser.query");
  const base: CollectionIR = {
    kind: "collection",
    id: path,
    name,
    selector,
    required,
    minItems,
    onRowError: onRowError as "fail" | "skip",
    row: compileOutputObject(context, owner, members, `${path}[]`, scope),
    span: node.span,
  };
  return maxItems === undefined ? base : { ...base, maxItems };
}
