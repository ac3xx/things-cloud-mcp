import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const source = new URL("project-tasks.html", import.meta.url);
const output = new URL("../server/views/project-tasks.html", import.meta.url);
const css = execFileSync(
  process.execPath,
  ["node_modules/@tailwindcss/cli/dist/index.mjs", "-i", "project-tasks.css", "-o", "-", "--minify"],
  { cwd: fileURLToPath(new URL(".", import.meta.url)), encoding: "utf8" }
).trim();

if (!css || /(?:url\s*\(|@import\b|<\/style)/i.test(css)) {
  throw new Error("Project tasks CSS must be compiled and self-contained");
}

const marker = "<!-- COMPILED_CSS -->";
const html = readFileSync(source, "utf8");
if (html.split(marker).length !== 2) {
  throw new Error("Project tasks HTML must contain one compiled CSS marker");
}

const licenses = ["@openai/apps-sdk-ui", "tailwindcss"].map((name) => {
  const license = readFileSync(new URL(`node_modules/${name}/LICENSE`, import.meta.url), "utf8").trim();
  return `/*! ${name} license\n${license}\n*/`;
});
const generated = html.replace(marker, () => ["<style>", ...licenses, css, "  </style>"].join("\n"));
if (process.argv.includes("--check")) {
  if (readFileSync(output, "utf8") !== generated) {
    console.error("Run npm --prefix ui run build and commit the updated MCP resource.");
    process.exitCode = 1;
  }
} else {
  writeFileSync(output, generated);
}
