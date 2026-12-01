const maxSlugLength = 64;
const maxPathLength = 200;
const maxPathSegments = 8;
export const maxTags = 32;

const segmentPattern = /^[a-z0-9][a-z0-9._-]{0,63}$/;
const tagPattern = /^[a-z0-9][a-z0-9_/-]{0,47}$/;
const separatorPattern = /[^a-z0-9]+/g;
const edgeDashes = /^-+|-+$/g;
const trailingDashes = /-+$/;

const asciiOnly = (text: string): string => Array.from(text, (char) => (char.charCodeAt(0) < 128 ? char : "")).join("");

const isValidSegment = (segment: string): boolean => segmentPattern.test(segment) && !segment.endsWith(".md");

/** The path segment a title becomes; the same rules as the Go `Slugify`. */
export const slugify = (title: string): string => {
  const words = asciiOnly(title.normalize("NFKD")).toLowerCase().replace(separatorPattern, "-").replace(edgeDashes, "");
  const slug = words.slice(0, maxSlugLength).replace(trailingDashes, "");
  return slug === "" ? "page" : slug;
};

/** Whether a page path meets the rules `ws` enforces: up to 8 segments of lower-case names, no `.md` suffix. */
export const validPagePath = (path: string): boolean => {
  const segments = path.split("/");
  return path.length <= maxPathLength && segments.length <= maxPathSegments && segments.every(isValidSegment);
};

export const validTag = (tag: string): boolean => tagPattern.test(tag);
