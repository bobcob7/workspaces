import { describe, expect, it } from "vitest";
import { GENERIC_ERROR, asError, errorCode, errorMessage } from "./errors";

describe("errorMessage", () => {
  it("reads the message of an Error", () => {
    expect(errorMessage(new Error("boom"))).toBe("boom");
  });

  it("falls back when an Error has no message", () => {
    expect(errorMessage(new Error(""), "Couldn't save.")).toBe("Couldn't save.");
  });

  it("reads the message of an app error", () => {
    expect(errorMessage({ code: "memory_conflict", message: "seen changed (rev 3)" })).toBe("seen changed (rev 3)");
  });

  it("reads the message of a SerializedError", () => {
    expect(errorMessage({ name: "TypeError", message: "x is undefined", stack: "…" })).toBe("x is undefined");
  });

  it("uses a bare string as the message", () => {
    expect(errorMessage("disk full")).toBe("disk full");
  });

  it("falls back for an empty string, an empty message, undefined and null", () => {
    expect(errorMessage("", "fb")).toBe("fb");
    expect(errorMessage({ message: "" }, "fb")).toBe("fb");
    expect(errorMessage(undefined, "fb")).toBe("fb");
    expect(errorMessage(null, "fb")).toBe("fb");
  });

  it("ignores a message that is not a string instead of printing [object Object]", () => {
    expect(errorMessage({ message: { nested: true } }, "fb")).toBe("fb");
    expect(errorMessage({ message: 42 })).toBe(GENERIC_ERROR);
    expect(errorMessage({ code: "x" })).toBe(GENERIC_ERROR);
  });

  it("uses the generic text when no fallback is given", () => {
    expect(errorMessage(7)).toBe(GENERIC_ERROR);
  });
});

describe("errorCode", () => {
  it("reads an app error's code", () => {
    expect(errorCode({ code: "memory_conflict", message: "changed" })).toBe("memory_conflict");
  });

  it("is undefined for an Error, a string, a non-string code and nothing", () => {
    expect(errorCode(new Error("x"))).toBeUndefined();
    expect(errorCode("memory_conflict")).toBeUndefined();
    expect(errorCode({ code: 5 })).toBeUndefined();
    expect(errorCode(undefined)).toBeUndefined();
  });
});

describe("asError", () => {
  it("returns an Error with a message unchanged", () => {
    const error = new Error("boom");
    expect(asError(error, "fb")).toBe(error);
  });

  it("wraps an app error's message", () => {
    const error = asError({ code: "x", message: "changed" }, "fb");
    expect(error).toBeInstanceOf(Error);
    expect(error.message).toBe("changed");
  });

  it("wraps a string and a SerializedError", () => {
    expect(asError("nope", "fb").message).toBe("nope");
    expect(asError({ name: "Error", message: "serialized" }, "fb").message).toBe("serialized");
  });

  it("uses the fallback for an Error with no message and for unusable input", () => {
    expect(asError(new Error(""), "fb").message).toBe("fb");
    expect(asError({ message: {} }, "fb").message).toBe("fb");
    expect(asError(undefined).message).toBe(GENERIC_ERROR);
  });
});
