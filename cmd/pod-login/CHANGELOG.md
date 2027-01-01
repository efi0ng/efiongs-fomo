# pod-login changelog

## 0.3.2

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.3.1

- `pod-login prepare-opencode` starts OpenCode again when a start hangs, 30 seconds a try and three in all, in place of one wait of 3 minutes.

## 0.3.0

`pod-login` writes only OpenCode's login store, whatever `harness` the payload names (the value is ignored); PI's `auth.json` is no longer written. `pod-login has pi` is a usage error; `has opencode` answers as before. A machine whose OpenCode database does not exist yet prints `opencode: no database yet` and exits 0; any other store failure exits 1. A payload with an unknown or empty `harness` is no longer refused.

## 0.2.2

Starts its programs through the Factory's command starter, so a program started by one with no console window opens none. Nothing else changes.

## 0.2.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.2.0

`pod-login has pi|opencode` prints `present` or `missing`: whether the harness's own store holds an `openai` login (PI's `auth.json` entry, OpenCode's active credential row), never a value. `dev-pod target session` asks it. An older `pod-login` without the command counts as missing.

## 0.1.0

New tool `pod-login`, the receiver on a target for a ChatGPT login a Monitor pushes. It reads one JSON payload `{"harness": "pi"|"opencode", "access": TOKEN}` on standard input and writes PI's `~/.pi/agent/auth.json` (the `openai` entry only; other entries kept) and OpenCode's `openai` credential row (under `XDG_DATA_HOME`, else `~/.local/share`), whichever harness the payload names. Exit 1 only when the payload's own harness's store fails; the other store's failure is one line. It prints stores, never a token. `pod-login prepare-opencode` runs `opencode models --standalone` once so OpenCode makes its database. Linux and Windows builds; the OpenCode database is written through the pure-Go driver `modernc.org/sqlite`.
