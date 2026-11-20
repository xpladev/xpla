/// <reference types="node" />
/**
 * Wagmi CLI: generates one .ts file per precompile from Hardhat artifacts.
 * Scans source (solidity/precompiles) for targets so config is never empty even before compile.
 * Run: pnpm run build:precompiles
 */
import { execFileSync } from "node:child_process";
import { readdirSync, statSync, existsSync } from "fs";
import { join } from "path";
import { defineConfig } from "@wagmi/cli";
import { hardhat } from "@wagmi/cli/plugins";

const root = process.cwd();
const PRECOMPILES_SRC = join(root, "solidity", "precompiles");
const EXCLUDED_DIRS = ["testdata", "testutil"];

function* walkPrecompileSources(
  dir: string,
  prefix = ""
): Generator<{ module: string; contract: string }> {
  if (!existsSync(dir)) return;
  for (const name of readdirSync(dir)) {
    const full = join(dir, name);
    if (statSync(full).isDirectory()) {
      if (EXCLUDED_DIRS.includes(name)) continue;
      yield* walkPrecompileSources(full, join(prefix, name));
    } else if (name.endsWith(".sol")) {
      yield { module: prefix, contract: name.replace(".sol", "") };
    }
  }
}

execFileSync("python3", [
  join(root, "../scripts/compile_smart_contracts/compile_smart_contracts.py"),
  "--stage-evm-bank",
  PRECOMPILES_SRC,
], { stdio: "inherit" });

const precompiles = [...walkPrecompileSources(PRECOMPILES_SRC)];

const hardhatBase = {
  project: ".",
  artifacts: "artifacts",
  exclude: ["**/testdata/**", "**/testutil/**", "**/build-info/**", "**/*.dbg.json"],
};

export default defineConfig(
  precompiles.map(({ module, contract }) => ({
    out: join("dist", "abi", "precompiles", module, `${contract}.ts`).replace(/\\/g, "/"),
    plugins: [
      {
        // Hardhat 3 does not export package.json for the plugin's v2-era check.
        // Use its compile and artifact hook without the package check.
        name: "Hardhat artifacts",
        contracts: hardhat({
          ...hardhatBase,
          include: [join("solidity", "precompiles", module, `${contract}.sol`, "*.json").replace(/\\/g, "/")],
        }).contracts,
      },
    ],
  }))
);
