/** The text shown when a failure carries no message of its own. */
export const GENERIC_ERROR = "Something went wrong. Try again.";

const nonEmpty = (value: unknown): string | undefined => (typeof value === "string" && value !== "" ? value : undefined);

/**
 * The user-facing message of whatever a failure carried: an Error, an app error `{ code, message }`,
 * a RTK SerializedError, a bare string, or nothing usable. A non-string `message` is ignored, never
 * stringified, so the result is never "[object Object]".
 */
export const errorMessage = (caught: unknown, fallback: string = GENERIC_ERROR): string => {
  if (caught instanceof Error) {
    return nonEmpty(caught.message) ?? fallback;
  }
  if (typeof caught === "string") {
    return nonEmpty(caught) ?? fallback;
  }
  if (typeof caught === "object" && caught !== null && "message" in caught) {
    return nonEmpty(caught.message) ?? fallback;
  }
  return fallback;
};

/** The code of a failure that has one (an app error's `code`), else undefined. */
export const errorCode = (caught: unknown): string | undefined =>
  typeof caught === "object" && caught !== null && "code" in caught ? nonEmpty(caught.code) : undefined;

/** A failure as an Error, so a confirm dialog or a save can throw it; an Error passes through unchanged. */
export const asError = (caught: unknown, fallback: string = GENERIC_ERROR): Error =>
  caught instanceof Error && caught.message !== "" ? caught : new Error(errorMessage(caught, fallback));
