# Asking the owner: one format

When you need an answer from the owner, end your message with this block and put nothing after it. A program outside you reads it and lists it for the owner; you do nothing else to ask. Never use the question box (`AskUserQuestion`, `question`), and never wait, poll or run a program to ask.

```
---
**Needs you**

**Question:** Keep the upload rules?
**Key:** ABC-989-rules
**Why:** They also let sessions upload without asking.
1. **Drop them (recommended):** the tab removes both rules.
2. **Keep them:** PR #239 stays as it is.

---
```

* Title first, as a question the owner can answer alone. The answers are numbered from 1, the recommended one first and marked.
* `**Key:**` is the question's name, set when you first ask, and it names its issue: the issue, then one or two words of at most 5 characters each (`ABC-1036-key-form`). The words need not come from the question; they must differ from the keys of your other open questions. Keep the key when you ask the same question again on purpose (its answers changed); the new text replaces the line.
* Several questions: letter them (`**Question A:**`, `**Question B:**`), each with its own `Key`, `Why` and answers, numbered from 1 again under each.
* Optional, one line each, before the answers: `**Later:** after PR #242 lands` (it can wait for that).
* Never ask an open question again. Only an answer, a dismissal or `**Settled:** <key>` clears it: what the owner types to you does not. An answer sent from the Needs you tab reaches you as `<key>: <text>` and is already cleared: it needs no `Settled:` (writing one is harmless). When the owner answers in your own tab without a key, write `**Settled:** <key>` on a line of its own in your next message, anywhere in it (first, last or between), outside a code fence, with or without the block, and do not acknowledge the answer. Do the same when a question no longer needs an answer (answered on GitHub or Linear, or dropped). Several keys: one line, separated by spaces or commas.
* Not for a status report: only for what needs the owner.
