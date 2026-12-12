/**
 * PI has no deny setting, so this extension blocks the file tools on paths a project lists: a backstop that catches
 * slips, not a wall (a shell command can still open the file). The list is the project's own, in
 * `deny-paths.json` in PI's project settings folder under the working directory: a JSON array of path patterns. `%VAR%` and a leading `~` are
 * expanded; `*` matches within one path segment; a pattern ending in `/` denies everything under that folder.
 * Load it from the `"extensions"` list of the project's PI `settings.json`.
 */
import { existsSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { join, resolve } from "node:path";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const TOOLS = new Set(["read", "edit", "write"]);

const normal = (path: string) => path.replace(/\\/g, "/").replace(/^\/([a-z]):/i, "$1:").toLowerCase();

function expand(pattern: string): string {
	const withVars = pattern.replace(/%([^%]+)%/g, (whole, name) => process.env[name] ?? whole);
	return withVars === "~" || /^~[\\/]/.test(withVars) ? join(homedir(), withVars.slice(1)) : withVars;
}

export function matcher(pattern: string, cwd: string): (path: string) => boolean {
	const folder = /[\\/]$/.test(pattern);
	const text = normal(resolve(cwd, expand(pattern)));
	const source = text.replace(/[.+?^${}()|[\]\\]/g, "\\$&").replace(/\*/g, "[^/]*");
	const regex = new RegExp(folder ? `^${source.replace(/\/$/, "")}/` : `^${source}$`);
	return (path) => regex.test(normal(resolve(cwd, path)));
}

export default function (pi: ExtensionAPI) {
	pi.on("tool_call", async (event, ctx) => {
		if (!TOOLS.has(event.toolName)) return undefined;
		const file = join(ctx.cwd, ".pi", "deny-paths.json");
		if (!existsSync(file)) return undefined;
		const path = (event.input as { path?: string }).path;
		if (typeof path !== "string") return undefined;
		const patterns: string[] = JSON.parse(readFileSync(file, "utf-8"));
		if (patterns.some((pattern) => matcher(pattern, ctx.cwd)(path))) {
			return { block: true, reason: `Reading or changing ${path} is refused: the project lists it as a secret.` };
		}
		return undefined;
	});
}
