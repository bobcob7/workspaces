// Types the Node modules a test reads files and runs scripts with; the project does not install @types/node.
declare module "node:fs" {
  export function readFileSync(file: URL, encoding: "utf8"): string;
}

declare module "node:child_process" {
  export function execFileSync(file: string, args: readonly string[], options: { readonly encoding: "utf8" }): string;
}
