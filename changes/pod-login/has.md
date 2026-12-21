MINOR
`pod-login has pi|opencode` prints `present` or `missing`: whether the harness's own store holds an `openai` login (PI's `auth.json` entry, OpenCode's active credential row), never a value. `dev-pod target session` asks it. An older `pod-login` without the command counts as missing.
