# model-use changelog

## 0.1.0

New tool `model-use`: reads the sessions Claude Code, PI and OpenCode keep under a home folder and reports their model use. `model-use status` prints one JSON line (the turn, whether a process runs, why the turn stopped, and the dollars by provider and day); `model-use sessions --since S` lists each top-level session changed after S for an account reader. The price list is built in; `--prices FILE` replaces it. The harness file, the file that names the paid key, the paid key's name and the process behind `tests` are flags; a flag left out means "not known". OpenCode's SQLite database is read-only through the pure-Go driver `modernc.org/sqlite`.

`model-use usage [--home DIR] [--prices F]` prints one JSON line of tokens and dollars by model, and by UTC day: `{"v":1,"kind":"usage","models":{M:{input,output,cache_read,cache_written,usd}},"days":{day:{M:...}},"unreadable":[harness]}`. `cache_written` is the 5-minute and 1-hour writes added together; a model's `usd` is null when any of its messages has no price; a harness that ran and cannot be read is named in `unreadable`. Each `sessions` entry gains `models` and `model_days` in the same form (null when the session cannot be read). `status` is unchanged.

A `usage` line is kept within 8000 bytes, as the dev pod's guard drops one over 8192 bytes: when longer, `days` is emptied and `"days_dropped":true` is added; if it is still too long, `models` is emptied too with `"models_dropped":true`.
