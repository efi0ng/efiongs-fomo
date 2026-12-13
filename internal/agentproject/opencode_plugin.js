// Placed by fomo-agents: adds the Factory's agents to OpenCode 2 from ../agents.json, which fomo-agents wrote in
// OpenCode's own form (system prompt, model as provider and id, a permission list). Do not edit; the next
// `fomo-agents install --project` replaces it. An agent id the project already defines is left to the project. The orchestrator model
// (primary_model) goes on OpenCode's build and plan agents.
import { existsSync, readFileSync } from "fs";
import path from "path";
import { fileURLToPath } from "url";

const here = path.dirname(fileURLToPath(import.meta.url));
const agentFolders = [".opencode/agents", ".opencode/agent", ".claude/agents"];
const configFiles = ["opencode.json", "opencode.jsonc", ".opencode/opencode.json"];

// Plain JSON from JSON with comments, as OpenCode reads its config: no // or /* */ comments (outside strings), no
// comma before } or ].
function stripJsonc(text) {
  let out = "";
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (c === '"') {
      let j = i + 1;
      while (j < text.length && text[j] !== '"') j += text[j] === "\\" ? 2 : 1;
      out += text.slice(i, j + 1);
      i = j;
    } else if (c === "/" && text[i + 1] === "/") {
      while (i < text.length && text[i] !== "\n") i++;
      out += "\n";
    } else if (c === "/" && text[i + 1] === "*") {
      const end = text.indexOf("*/", i + 2);
      i = end < 0 ? text.length : end + 1;
      out += " ";
    } else if (c === "}" || c === "]") {
      out = out.replace(/,\s*$/, "") + c;
    } else {
      out += c;
    }
  }
  return out;
}

// Whether the project's own OpenCode config sets a top-level model.
function projectSetsModel(dir) {
  for (const file of configFiles) {
    try {
      if (JSON.parse(stripJsonc(readFileSync(path.join(dir, file), "utf8"))).model) return true;
    } catch {
      // no such file, or not JSON
    }
  }
  return false;
}

function projectDefines(dir, id) {
  if (agentFolders.some((f) => existsSync(path.join(dir, f, id + ".md")))) return true;
  for (const file of configFiles) {
    try {
      const config = JSON.parse(stripJsonc(readFileSync(path.join(dir, file), "utf8")));
      if ([config.agents, config.agent].some((table) => table && typeof table === "object" && id in table)) return true;
    } catch {
      // no such file, or not JSON: it names no agent we can read
    }
  }
  return false;
}

export default {
  id: "fomo-agents",
  setup: async (api) => {
    const dir = api.location.directory;
    const { agents, primary_model: primary, builtin_agents: builtin = [] } = JSON.parse(readFileSync(path.join(here, "..", "agents.json"), "utf8"));
    await api.agent.transform((draft) => {
      // The orchestrator model goes on OpenCode's two primary agents only: its default model is left alone, so a
      // subagent with no model of its own is not moved onto it. A model the project's config sets wins.
      if (primary && !projectSetsModel(dir)) {
        for (const id of ["build", "plan"]) {
          if (projectDefines(dir, id)) continue;
          draft.update(id, (w) => {
            w.model = { providerID: primary.providerID, id: primary.id, variant: primary.variant };
          });
        }
      }
      // Models the factory.toml gives OpenCode's own subagents (explore, general): the project's definition wins.
      for (const b of builtin) {
        if (projectDefines(dir, b.id)) continue;
        draft.update(b.id, (w) => {
          w.model = { providerID: b.model.providerID, id: b.model.id, variant: b.model.variant };
        });
      }
      for (const a of agents) {
        if (projectDefines(dir, a.id)) continue;
        draft.update(a.id, (w) => {
          w.system = a.system;
          if (a.description) w.description = a.description;
          if (a.mode) w.mode = a.mode;
          if (a.model) w.model = { providerID: a.model.providerID, id: a.model.id, variant: a.model.variant };
          for (const p of a.permissions ?? []) w.permissions.push({ action: p.action, resource: p.resource, effect: p.effect });
        });
      }
    });
  },
};
