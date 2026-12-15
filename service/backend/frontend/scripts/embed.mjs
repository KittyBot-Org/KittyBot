// Copies the generated website into dist/, which the Go backend embeds (see embed.go).
// dist/.gitkeep stays, so the Go code builds before anyone ran this.
import { cpSync, existsSync, readdirSync, rmSync } from "node:fs";
import { join } from "node:path";

const source = ".output/public";
const target = "dist";

if (!existsSync(source)) {
  console.error(`${source} doesn't exist, run nuxt generate first`);
  process.exit(1);
}
for (const entry of readdirSync(target)) {
  if (entry !== ".gitkeep") {
    rmSync(join(target, entry), { recursive: true, force: true });
  }
}
cpSync(source, target, { recursive: true });
console.log(`copied ${source} to ${target}`);
