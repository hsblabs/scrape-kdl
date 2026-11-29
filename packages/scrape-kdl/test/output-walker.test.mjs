import assert from "node:assert/strict";
import test from "node:test";
import { ExecutionError } from "../dist/execution-error.js";
import { executeOutputObject } from "../dist/output-walker.js";

const span = {
  file: "fixture.kdl",
  start: { offset: 0, line: 1, column: 1 },
  end: { offset: 0, line: 1, column: 1 },
};
const stringType = { kind: "primitive", name: "string" };

function field(onError) {
  return {
    kind: "field",
    id: "field:value",
    name: "value",
    successfulType: stringType,
    effectiveType: stringType,
    required: false,
    default: "fallback",
    valueSource: { kind: "text", rawType: stringType, span },
    transforms: [],
    onError,
    span,
  };
}

function operations(state, readField, applyTransforms) {
  return {
    state,
    check() {},
    readField,
    queryRows() {
      return [];
    },
    applyTransforms,
    validateField() {},
  };
}

for (const source of ["readField", "applyTransforms"]) {
  for (const onError of ["null", "warn", "default"]) {
    test(`${source} cancellation with on-error ${onError} propagates E_EXECUTION_CANCELED`, async () => {
      const state = { warnings: [], partial: false };
      const cancellation = new ExecutionError("E_EXECUTION_CANCELED", "stop");
      await assert.rejects(
        executeOutputObject(
          operations(
            state,
            () => {
              if (source === "readField") throw cancellation;
              return "value";
            },
            async (value) => {
              if (source === "applyTransforms") throw cancellation;
              return value;
            },
          ),
          {},
          { kind: "object", members: [field(onError)] },
          "output",
        ),
        (error) => error instanceof ExecutionError && error.code === "E_EXECUTION_CANCELED",
      );
      assert.equal(state.partial, false);
      assert.deepEqual(state.warnings, []);
    });
  }
}

test("on-error null recovers a non-cancellation field error", async () => {
  const state = { warnings: [], partial: false };
  const result = await executeOutputObject(
    operations(
      state,
      () => {
        throw new ExecutionError("E_TRANSFORM", "bad");
      },
      async (value) => value,
    ),
    {},
    { kind: "object", members: [field("null")] },
    "output",
  );
  assert.deepEqual(result, { value: null });
  assert.equal(state.partial, true);
  assert.deepEqual(state.warnings, []);
});
