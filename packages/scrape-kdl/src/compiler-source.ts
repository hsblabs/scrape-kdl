import {
  MAX_MILLISECONDS,
  USER_NAME,
  addDiagnostic,
  booleanProperty,
  checkSelector,
  compileDuration,
  inputDefaultCompatible,
  integerProperty,
  nodeProperty,
  numberArgument,
  scalar,
  stringArgument,
  stringProperty,
  validateIdentifier,
  validateNode,
  withOptional,
  type CompilerContext,
  type DocumentState,
} from "./compiler-helpers.js";
import type { InputIR, SourceIR, TemplateSegmentIR, WorkflowStepIR } from "./ir.js";
import type { Node } from "./parser.js";

export function compileInputs(context: CompilerContext, state: DocumentState): [InputIR[], Map<string, InputIR>] {
  const output: InputIR[] = [];
  const byName = new Map<string, InputIR>();
  for (const node of state.loaded.root!.children) {
    if (node.name !== "input") continue;
    validateNode(context.diagnostics, node, 1, 1, { type: "string", required: "bool", default: "scalar" }, "inputs");
    const name = stringArgument(node, 0);
    if (name === undefined) {
      addDiagnostic(context, "E_TYPE_MISMATCH", "error", "input name must be a string", node.span, "inputs");
      continue;
    }
    validateIdentifier(context.diagnostics, name, node.span, false, `inputs.${name}`);
    if (byName.has(name)) {
      addDiagnostic(
        context,
        "E_DUPLICATE_SYMBOL",
        "error",
        `duplicate input ${JSON.stringify(name)}`,
        node.span,
        `inputs.${name}`,
      );
      continue;
    }
    const type = stringProperty(node, "type");
    if (type === undefined || !["string", "bool", "int", "float"].includes(type)) {
      addDiagnostic(
        context,
        "E_TYPE_UNKNOWN",
        "error",
        "input type must be string, bool, int, or float",
        node.span,
        `inputs.${name}`,
      );
      continue;
    }
    const required = booleanProperty(node, "required", true);
    const base: InputIR = { name, type: type as InputIR["type"], required, span: node.span };
    const defaultProperty = nodeProperty(node, "default");
    let item = base;
    if (defaultProperty !== undefined) {
      if (required)
        addDiagnostic(
          context,
          "E_INPUT_REQUIRED_DEFAULT",
          "error",
          "required input must not declare default",
          defaultProperty.value.span,
          `inputs.${name}`,
        );
      if (!inputDefaultCompatible(defaultProperty.value, type))
        addDiagnostic(
          context,
          "E_DEFAULT_INVALID",
          "error",
          `default is incompatible with input type ${type}`,
          defaultProperty.value.span,
          `inputs.${name}`,
        );
      item = { ...base, default: scalar(defaultProperty.value) };
    }
    output.push(item);
    byName.set(name, item);
  }
  return [output, byName];
}

export function compileSourceNode(
  context: CompilerContext,
  state: DocumentState,
  inputs: ReadonlyMap<string, InputIR>,
): SourceIR {
  const root = state.loaded.root!;
  const sourceNodes = root.children.filter((node) => node.name === "source");
  if (sourceNodes.length !== 1) {
    addDiagnostic(
      context,
      "E_DOCUMENT_ROOT",
      "error",
      `extractor requires exactly one source; found ${sourceNodes.length}`,
      root.span,
      "source",
    );
    return {
      kind: "html",
      fetch: { mode: "http", urlTemplate: { raw: "", segments: [] }, span: root.span },
      sessionPolicy: "none",
      workflow: [],
      span: root.span,
    };
  }
  const node = sourceNodes[0]!;
  validateNode(context.diagnostics, node, 1, 1, {}, "source");
  const kind = stringArgument(node, 0);
  if (kind !== "html")
    addDiagnostic(context, "E_TYPE_MISMATCH", "error", 'source argument must be "html"', node.span, "source");
  const fetchNodes: Node[] = [];
  const sessionNodes: Node[] = [];
  const workflowNodes: Node[] = [];
  for (const child of node.children) {
    if (child.name === "fetch") fetchNodes.push(child);
    else if (child.name === "session") sessionNodes.push(child);
    else if (child.name === "workflow") workflowNodes.push(child);
    else
      addDiagnostic(
        context,
        "E_UNKNOWN_NODE",
        "error",
        `node ${JSON.stringify(child.name)} is not allowed in source`,
        child.span,
        "source",
      );
  }
  let fetch: SourceIR["fetch"] = { mode: "http", urlTemplate: { raw: "", segments: [] }, span: node.span };
  if (fetchNodes.length !== 1)
    addDiagnostic(
      context,
      "E_DOCUMENT_ROOT",
      "error",
      `source requires exactly one fetch; found ${fetchNodes.length}`,
      node.span,
      "source.fetch",
    );
  else fetch = compileFetch(context, fetchNodes[0]!, inputs);
  let sessionPolicy: SourceIR["sessionPolicy"] = "none";
  if (sessionNodes.length > 1)
    addDiagnostic(
      context,
      "E_DOCUMENT_ROOT",
      "error",
      "source allows at most one session",
      sessionNodes[1]!.span,
      "source.session",
    );
  if (sessionNodes[0] !== undefined) {
    const session = sessionNodes[0];
    validateNode(context.diagnostics, session, 0, 0, { policy: "string" }, "source.session");
    const policy = stringProperty(session, "policy");
    if (policy !== "none" && policy !== "optional" && policy !== "required")
      addDiagnostic(
        context,
        "E_TYPE_MISMATCH",
        "error",
        "session policy must be none, optional, or required",
        session.span,
        "source.session",
      );
    else sessionPolicy = policy;
  }
  let workflow: readonly WorkflowStepIR[] = [];
  if (workflowNodes.length > 1)
    addDiagnostic(
      context,
      "E_DOCUMENT_ROOT",
      "error",
      "source allows at most one workflow",
      workflowNodes[1]!.span,
      "source.workflow",
    );
  if (workflowNodes[0] !== undefined) {
    if (fetch.mode !== "browser")
      addDiagnostic(
        context,
        "E_BROWSER_CAPABILITY_REQUIRED",
        "error",
        "workflow requires browser fetch mode",
        workflowNodes[0].span,
        "source.workflow",
      );
    workflow = compileWorkflow(context, workflowNodes[0]);
  }
  context.capabilities.add(fetch.mode === "http" ? "http.fetch" : "browser.navigate");
  return { kind: "html", fetch, sessionPolicy, workflow, span: node.span };
}

function compileFetch(context: CompilerContext, node: Node, inputs: ReadonlyMap<string, InputIR>): SourceIR["fetch"] {
  validateNode(context.diagnostics, node, 0, 0, { mode: "string", url: "string" }, "source.fetch");
  let mode = stringProperty(node, "mode");
  if (mode !== "http" && mode !== "browser") {
    addDiagnostic(context, "E_TYPE_MISMATCH", "error", "fetch mode must be http or browser", node.span, "source.fetch");
    mode = "http";
  }
  let raw = stringProperty(node, "url");
  if (raw === undefined || raw === "") {
    addDiagnostic(
      context,
      "E_TEMPLATE_INVALID",
      "error",
      "fetch requires non-empty string url",
      node.span,
      "source.fetch",
    );
    raw = "";
  }
  return {
    mode: mode as "http" | "browser",
    urlTemplate: compileTemplate(context, raw, node, inputs),
    span: node.span,
  };
}

function compileTemplate(
  context: CompilerContext,
  raw: string,
  node: Node,
  inputs: ReadonlyMap<string, InputIR>,
): SourceIR["fetch"]["urlTemplate"] {
  const segments: TemplateSegmentIR[] = [];
  let literal = "";
  const flush = (): void => {
    if (literal !== "") {
      segments.push({ kind: "literal", value: literal });
      literal = "";
    }
  };
  for (let index = 0; index < raw.length;) {
    const character = raw[index]!;
    if (character === "{") {
      if (raw[index + 1] === "{") {
        literal += "{";
        index += 2;
        continue;
      }
      flush();
      const end = raw.indexOf("}", index + 1);
      if (end < 0) {
        addDiagnostic(
          context,
          "E_TEMPLATE_INVALID",
          "error",
          "unmatched { in URL template",
          node.span,
          "source.fetch.url",
        );
        literal += raw.slice(index);
        break;
      }
      const name = raw.slice(index + 1, end);
      if (!USER_NAME.test(name))
        addDiagnostic(
          context,
          "E_TEMPLATE_INVALID",
          "error",
          `invalid placeholder ${JSON.stringify(name)}`,
          node.span,
          "source.fetch.url",
        );
      else {
        const input = inputs.get(name);
        if (input === undefined)
          addDiagnostic(
            context,
            "E_INPUT_UNDECLARED",
            "error",
            `URL template references undeclared input ${JSON.stringify(name)}`,
            node.span,
            "source.fetch.url",
          );
        else if (!input.required && input.default === undefined)
          addDiagnostic(
            context,
            "E_TEMPLATE_OPTIONAL_INPUT",
            "error",
            `optional input ${JSON.stringify(name)} used by URL template requires default`,
            node.span,
            "source.fetch.url",
          );
      }
      segments.push({ kind: "input", name });
      index = end + 1;
    } else if (character === "}") {
      if (raw[index + 1] === "}") {
        literal += "}";
        index += 2;
        continue;
      }
      addDiagnostic(
        context,
        "E_TEMPLATE_INVALID",
        "error",
        "unmatched } in URL template",
        node.span,
        "source.fetch.url",
      );
      index++;
    } else {
      literal += character;
      index++;
    }
  }
  flush();
  const probe = segments.map((segment) => (segment.kind === "literal" ? segment.value : "x")).join("");
  try {
    const parsed = new URL(probe);
    if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || parsed.host === "") throw new Error();
  } catch {
    addDiagnostic(
      context,
      "E_TEMPLATE_INVALID",
      "error",
      "expanded URL template must be an absolute http or https URL",
      node.span,
      "source.fetch.url",
    );
  }
  return { raw, segments };
}

function compileWorkflow(context: CompilerContext, node: Node): readonly WorkflowStepIR[] {
  validateNode(context.diagnostics, node, 0, 0, {}, "source.workflow");
  const output: WorkflowStepIR[] = [];
  node.children.forEach((child, index) => {
    const path = `source.workflow[${index}]`;
    if (child.name === "wait-for") {
      validateNode(context.diagnostics, child, 1, 1, { state: "string", "timeout-ms": "non-negative-int" }, path);
      const selector = stringArgument(child, 0) ?? "";
      checkSelector(context, selector, child, path);
      let state = stringProperty(child, "state") ?? "visible";
      if (!new Set(["attached", "visible", "hidden", "detached"]).has(state)) {
        addDiagnostic(context, "E_TYPE_MISMATCH", "error", "invalid wait-for state", child.span, path);
        state = "visible";
      }
      output.push(
        withOptional(
          {
            kind: "wait-for",
            selector,
            state: state as "attached" | "visible" | "hidden" | "detached",
            span: child.span,
          },
          "timeoutMs",
          compileDuration(context, child, "timeout-ms", path),
        ),
      );
      context.capabilities.add("browser.wait");
    } else if (child.name === "click") {
      validateNode(context.diagnostics, child, 1, 1, { "timeout-ms": "non-negative-int" }, path);
      const selector = stringArgument(child, 0) ?? "";
      checkSelector(context, selector, child, path);
      output.push(
        withOptional(
          { kind: "click", selector, span: child.span },
          "timeoutMs",
          compileDuration(context, child, "timeout-ms", path),
        ),
      );
      context.capabilities.add("browser.input");
    } else if (child.name === "fill" || child.name === "press") {
      validateNode(context.diagnostics, child, 2, 2, { "timeout-ms": "non-negative-int" }, path);
      const selector = stringArgument(child, 0) ?? "";
      checkSelector(context, selector, child, path);
      const timeout = compileDuration(context, child, "timeout-ms", path);
      if (child.name === "fill")
        output.push(
          withOptional(
            { kind: "fill", selector, value: stringArgument(child, 1) ?? "", span: child.span },
            "timeoutMs",
            timeout,
          ),
        );
      else
        output.push(
          withOptional(
            { kind: "press", selector, key: stringArgument(child, 1) ?? "", span: child.span },
            "timeoutMs",
            timeout,
          ),
        );
      context.capabilities.add("browser.input");
    } else if (child.name === "scroll") {
      validateNode(context.diagnostics, child, 2, 2, {}, path);
      const x = numberArgument(child, 0);
      const y = numberArgument(child, 1);
      if (x === undefined || y === undefined)
        addDiagnostic(context, "E_TYPE_MISMATCH", "error", "scroll requires numeric x and y", child.span, path);
      output.push({ kind: "scroll", x: x ?? 0, y: y ?? 0, span: child.span });
      context.capabilities.add("browser.scroll");
    } else if (child.name === "wait-for-network-idle") {
      validateNode(
        context.diagnostics,
        child,
        0,
        0,
        { "idle-ms": "non-negative-int", "timeout-ms": "non-negative-int" },
        path,
      );
      const idleMs = integerProperty(child, "idle-ms") ?? 500;
      if (idleMs < 1) addDiagnostic(context, "E_TYPE_MISMATCH", "error", "idle-ms must be positive", child.span, path);
      else if ((nodeProperty(child, "idle-ms")?.value.integerValue ?? BigInt(idleMs)) > MAX_MILLISECONDS)
        addDiagnostic(
          context,
          "E_TYPE_MISMATCH",
          "error",
          `idle-ms must not exceed ${MAX_MILLISECONDS}`,
          child.span,
          path,
        );
      output.push(
        withOptional(
          { kind: "wait-for-network-idle", idleMs, span: child.span },
          "timeoutMs",
          compileDuration(context, child, "timeout-ms", path),
        ),
      );
      context.capabilities.add("browser.network-idle");
    } else if (child.name === "evaluate-js") {
      validateNode(context.diagnostics, child, 1, 1, { "timeout-ms": "non-negative-int" }, path);
      output.push(
        withOptional(
          { kind: "evaluate-js", source: stringArgument(child, 0) ?? "", span: child.span },
          "timeoutMs",
          compileDuration(context, child, "timeout-ms", path),
        ),
      );
      context.capabilities.add("browser.evaluate-js");
      context.jsPresent = true;
    } else
      addDiagnostic(
        context,
        "E_UNKNOWN_NODE",
        "error",
        `unknown workflow step ${JSON.stringify(child.name)}`,
        child.span,
        path,
      );
  });
  return output;
}
