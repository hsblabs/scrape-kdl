import type { PrimitiveTypeName, TypeRef } from "./ir.js";

const PRIMITIVE_TYPES = new Set<string>([
  "string",
  "bool",
  "int",
  "u8",
  "u16",
  "u32",
  "u64",
  "i8",
  "i16",
  "i32",
  "i64",
  "float",
  "f32",
  "f64",
  "object",
  "unknown",
]);

const INTEGER_TYPES = new Set<string>(["int", "u8", "u16", "u32", "u64", "i8", "i16", "i32", "i64"]);
const NUMERIC_TYPES = new Set<string>([...INTEGER_TYPES, "float", "f32", "f64"]);

export function parseType(input: string): TypeRef | Error {
  let index = 0;
  const skip = (): void => {
    while (input[index] === " " || input[index] === "\t") index++;
  };
  const parse = (): TypeRef | Error => {
    skip();
    let type: TypeRef;
    if (input[index] === "(") {
      index++;
      const inner = parse();
      if (inner instanceof Error) return inner;
      skip();
      if (input[index] !== ")") return new Error("missing closing parenthesis");
      index++;
      type = inner;
    } else {
      const start = index;
      while (/[a-z0-9]/u.test(input[index] ?? "")) index++;
      const name = input.slice(start, index);
      if (!PRIMITIVE_TYPES.has(name)) return new Error(`unknown primitive type ${JSON.stringify(name)}`);
      type = primitive(name as PrimitiveTypeName);
    }
    for (;;) {
      skip();
      if (input.slice(index, index + 2) === "[]") {
        index += 2;
        type = { kind: "array", element: type };
      } else if (input[index] === "?") {
        if (type.kind === "nullable") return new Error("nested nullable type is invalid");
        index++;
        type = nullable(type);
      } else break;
    }
    return type;
  };
  const result = parse();
  if (result instanceof Error) return result;
  skip();
  return index === input.length ? result : new Error(`unexpected type syntax at byte ${index}`);
}

export function primitive(name: PrimitiveTypeName): Extract<TypeRef, { kind: "primitive" }> {
  return { kind: "primitive", name };
}

export function nullable(inner: TypeRef): TypeRef {
  return inner.kind === "nullable" ? inner : { kind: "nullable", inner };
}

export function typeString(type: TypeRef): string {
  return type.kind === "primitive"
    ? type.name
    : type.kind === "array"
      ? `${typeString(type.element)}[]`
      : `${typeString(type.inner)}?`;
}

export function typeEqual(left: TypeRef, right: TypeRef): boolean {
  return typeString(left) === typeString(right);
}

export function isAssignable(from: TypeRef, to: TypeRef): boolean {
  if (typeEqual(from, to) || (to.kind === "primitive" && to.name === "unknown")) return true;
  if (to.kind === "nullable")
    return from.kind === "nullable" ? isAssignable(from.inner, to.inner) : isAssignable(from, to.inner);
  return from.kind === "array" && to.kind === "array" && isAssignable(from.element, to.element);
}

export function isString(type: TypeRef): boolean {
  return type.kind === "primitive" && type.name === "string";
}

export function isIntegerType(type: TypeRef): boolean {
  return type.kind === "primitive" && INTEGER_TYPES.has(type.name);
}

export function isNumericType(type: TypeRef): boolean {
  return type.kind === "primitive" && NUMERIC_TYPES.has(type.name);
}

export function isScalarType(type: TypeRef): boolean {
  return type.kind === "nullable"
    ? isScalarType(type.inner)
    : type.kind === "primitive" && type.name !== "object" && type.name !== "unknown";
}
