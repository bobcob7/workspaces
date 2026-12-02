// Types the Node modules a test reads files and runs scripts with; the project does not install @types/node.
declare module "node:fs" {
  export interface Dirent {
    readonly name: string;
    isDirectory(): boolean;
  }
  export function readFileSync(file: URL | string, encoding: "utf8"): string;
  export function readdirSync(dir: string, options: { readonly withFileTypes: true }): Dirent[];
}

declare module "node:path" {
  export function join(...segments: string[]): string;
  export function relative(from: string, to: string): string;
}

declare module "node:url" {
  export function fileURLToPath(url: URL | string): string;
}

declare module "node:child_process" {
  export function execFileSync(file: string, args: readonly string[], options: { readonly encoding: "utf8" }): string;
}
