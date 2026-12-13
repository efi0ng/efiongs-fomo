// Placed by fomo-agents: adds the Factory's agents to OpenCode 2 from ../agents.json, which fomo-agents wrote in
// OpenCode's own form (system prompt, model as provider and id, a permission list). Do not edit; the next
// `fomo-agents install --project` replaces it. An agent id the project already defines is left to the project.
import { existsSync, readFileSync } from "fs";
import path from "path";
import { fileURLToPath } from "url";

const here = path.dirname(fileURLToPath(import.meta.url));
const agentFolders = [".opencode/agents", ".opencode/agent", ".claude/agents"];
const configFiles = ["opencode.json", "opencode.jsonc", ".opencode/opencode.json"];

function projectDefines(dir, id) {
  if (agentFolders.some((f) => existsSync(path.join(dir, f, id + ".md")))) return true;
  for (const file of configFiles) {
    try {
      const config = JSON.parse(readFileSync(path.join(dir, file), "utf8"));
      if ([config.agents, config.agent].some((table) => table && typeof table === "object" && id in table)) return true;
    } catch {
      // no such file, or not plain JSON: it names no agent we can read
    }
  }
  return false;
}

export default {
  id: "fomo-agents",
  setup: async (api) => {
    const dir = api.location.directory;
    const agents = JSON.parse(readFileSync(path.join(here, "..", "agents.json"), "utf8")).agents;
    await api.agent.transform((draft) => {
      for (const a of agents) {
        if (projectDefines(dir, a.id)) continue;
        draft.update(a.id, (w) => {
          w.system = a.system;
          if (a.description) w.description = a.description;
          if (a.mode) w.mode = a.mode;
          if (a.model) w.model = { providerID: a.model.providerID, id: a.model.id };
          for (const p of a.permissions ?? []) w.permissions.push({ action: p.action, resource: p.resource, effect: p.effect });
        });
      }
    });
  },
};
