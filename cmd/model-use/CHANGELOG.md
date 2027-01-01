# model-use changelog

## 0.6.0

- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.

## 0.5.0

- A broker credentials file may hold a key in place of a password.

## 0.4.2

- Built with the module's new requirements (age and terminal input, for `ci-box computer`); nothing in what it does changes.

## 0.4.1

- Rebuilt with the changed sign-in code it shares; it works as before.

## 0.4.0

The built-in price list (read 2026-12-23) adds claude-opus-5-6, claude-sonnet-5-6 and gpt-6.3-astra, gives the OpenAI models their cache-write rates (30 minutes in cache_write_5m, 12 hours in cache_write_1h) and their long-prompt rates over 272,000 input tokens. An OpenAI message with cache-write tokens is now priced, not unpriced. A usage that adds up several requests (an OpenCode fork total or a session rest, a Claude Code total excess) is never priced at long-prompt rates.

## 0.3.2

Built with the dependency set that now includes golang.org/x/tools (the program-start check); no change in what the tool does.

## 0.3.1

The suite's shared dependency list changed (the Monitor's window libraries were added), which gives every tool a new version number. What this tool does has not changed.

## 0.3.0

New command `model-use pass --data DIR [--watch] [--prices F]`: one JSON line with the whole spend of an OpenCode data folder, its subagents' sessions included: `usd`, `input`, `output`, `cache_read`, `cache_written` and the models with no price (`unpriced`). Cache writes the price list has no price for count at the input price, as `review` counts them. `usd` is `null` when a model has no price. A folder with no database, or one that cannot be read in full, prints nothing and exits 1: it is never a line of zeros. With `--watch` it reads again every two seconds and prints, on a line of its own, only when the figure has changed, until it is stopped; it waits for a database not made yet. A relative `--data` folder works as well as an absolute one.

The figures rise; the form of what `model-use` prints is the same. The readers of Claude Code's and OpenCode's sessions are now in a package other tools can use, and they count what a session spent in full. OpenCode: a session counts its own total, split by model and day from its messages and summaries, with what is left over (the call that names the session) at the session's model on the day it began; a session forked from another counts its own total, not the messages copied into it. A database whose sessions have no token columns reads as unknown, never as its messages alone. Claude Code: a session adds what the total line it ends with holds beyond its messages (subagents' included), which is about 10% more on the machine measured; a session with messages copied from another adds nothing for it, and a missing or unreadable total line leaves the messages alone, as before. Nothing is counted twice, also through an account's cache.

## 0.2.1

The price list and its arithmetic moved to a package the review tool shares; `model-use` prints the same figures.

## 0.2.0

New command `model-use report --token-file F --cache C [--home DIR] [--paid-env-file F --paid-key NAME] [--prices F] [--every D] [--exit-within D]`: it reads an account's model use while a session runs and sends it to the broker with the session's report-only token file, with no `cistore` and no tailnet join. Every minute it reads the sessions changed since the last read, merges them into the account's one cache file (`C`, under `C.lock`, replaced atomically, so reporters of several sessions never lose or double a session), and sends two messages: the state (kind `account`, `working`) and the usage (kind `usage`), each within 8000 bytes (the oldest sessions are left out and `partial` says when one with use today was). When its standard input closes it sends one last pair, `idle` and `"final":true`, and exits within 60 seconds (`--exit-within`), from the cache as it stands when the read, the lock or the broker does not answer in time. It ignores interrupts, hang-ups and a closed console (on Windows it leaves its console), so only its launcher ends it. A failed read or send is one line on standard error at the first failure and one when it works again, never holding the token or the broker's words.

## 0.1.0

New tool `model-use`: reads the sessions Claude Code, PI and OpenCode keep under a home folder and reports their model use. `model-use status` prints one JSON line (the turn, whether a process runs, why the turn stopped, and the dollars by provider and day); `model-use sessions --since S` lists each top-level session changed after S for an account reader. The price list is built in; `--prices FILE` replaces it. The harness file, the file that names the paid key, the paid key's name and the process behind `tests` are flags; a flag left out means "not known". OpenCode's SQLite database is read-only through the pure-Go driver `modernc.org/sqlite`.

`model-use usage [--home DIR] [--prices F]` prints one JSON line of tokens and dollars by model, and by UTC day: `{"v":1,"kind":"usage","models":{M:{input,output,cache_read,cache_written,usd}},"days":{day:{M:...}},"unreadable":[harness]}`. `cache_written` is the 5-minute and 1-hour writes added together; a model's `usd` is null when any of its messages has no price; a harness that ran and cannot be read is named in `unreadable`. Each `sessions` entry gains `models` and `model_days` in the same form (null when the session cannot be read). `status` is unchanged.

A `usage` line is kept within 8000 bytes, as the dev pod's guard drops one over 8192 bytes: when longer, `days` is emptied and `"days_dropped":true` is added; if it is still too long, `models` is emptied too with `"models_dropped":true`.
