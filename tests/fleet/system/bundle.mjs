// Bundles the page's own gateway client (web/src/api/gateway.ts) for Node.
import { createRequire } from "node:module";
import path from "node:path";
import fs from "node:fs";
const W = process.argv[3],
  P = fs.readdirSync(`${W}/node_modules/.pnpm`).find((d) => d.startsWith("rolldown@"));
const { rolldown } = await import(`${W}/node_modules/.pnpm/${P}/node_modules/rolldown/dist/index.mjs`);
const b = await rolldown({ input: `${W}/src/api/gateway.ts`, platform: "node", transform: { define: { "import.meta.env.VITE_PLAIN_API": "undefined" } } });
await b.write({ file: process.argv[2], format: "esm" });
console.log("written", fs.statSync(process.argv[2]).size);
