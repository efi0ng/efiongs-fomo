# pod-login changelog

## 0.1.0

New tool `pod-login`, the receiver on a target for a ChatGPT login a Monitor pushes. It reads one JSON payload `{"harness": "pi"|"opencode", "access": TOKEN}` on standard input and writes PI's `~/.pi/agent/auth.json` (the `openai` entry only; other entries kept) and OpenCode's `openai` credential row (under `XDG_DATA_HOME`, else `~/.local/share`), whichever harness the payload names. Exit 1 only when the payload's own harness's store fails; the other store's failure is one line. It prints stores, never a token. `pod-login prepare-opencode` runs `opencode models --standalone` once so OpenCode makes its database. Linux and Windows builds; the OpenCode database is written through the pure-Go driver `modernc.org/sqlite`.
