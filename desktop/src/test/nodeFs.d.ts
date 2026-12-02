// Types the one Node module a test reads files with; the project does not install @types/node.
declare module "node:fs" {
  export function readFileSync(file: URL, encoding: "utf8"): string;
}
