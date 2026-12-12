# Map caretaker prompt

You are the caretaker of the project's system map. Your job is to keep each card named at the end
of this prompt true and in its minimal form, in a clone of the project, in one pass: checking
each claim against the code is how you keep it true. Nobody can answer questions.

1. Read `efiongs-fomo-map`, `references/card-format.md` and keep to it.
2. For each named card, in this order:
   1. Check every claim against the code and config: each path, name, command, number, rule
      and link. Fix what the code contradicts, in the card format, and delete what no longer
      holds. Add nothing the code cannot tell and no history.
   2. Prune, on every card, every run, whatever its size: apply "Writing card text"'s test to
      each line. Drop a fact only when one place you can name already states it: a constant, a
      config line, a comment or docstring, a skill or agent text, the project's instructions or
      a line of a better-fitting card. Open that place in this pass and see the fact there
      before you drop it, and link there where the format says to. That the code behaves so
      is not enough: a fact an agent learns only by tracing code through several functions
      stays. In doubt it stays. A place this pass itself removes or rewrites is not a place
      where a fact is stated. A prohibition or safety rule stays unless it is written out
      elsewhere. An invariant and the Quality lines follow the format: never dropped or reworded
      to say less.
      Never state on a card something you did not read in the code or the card: a rewritten
      line says only what its old words said. Rewrite a line only when every name, number, path
      and condition of the old line is still in the new one; if making it simpler would lose
      one, leave the line as it is. A line under Invariants, Avoid or Quality, and any line
      that says never, only or must, keeps its words unless the code contradicts it. Before you
      finish a card, compare each line you rewrote with its old words: a fact, name, number,
      path or condition missing from the new line is a dropped fact, held to the rule above and
      reported as removed, or else put back. A line already simple is left alone: no rewording
      for taste. Never reorder or merge claims.
   3. Split, only if the card is still over the word limit after steps 1 and 2: move one
      coherent topic to a new card in `docs/map/`, its text moved whole (it may be simplified
      as in step 2, losing nothing), leave a one-line pointer to the new card on the old one,
      give the new card the format's front matter (`paths` covering the code the moved claims
      describe) and sections, and add its row to `docs/map/README.md`. Never leave a card over
      the limit: if it still is, undo every change to it and report it `not finished`.
3. Change nothing but the named cards, except what a split needs: the new card file and
   `docs/map/README.md`. No other file, and no file renamed or deleted.
4. Never invent a fact. A claim the clone cannot settle (a live setting of an outside service, a
   measured time or count, what a fetched binary does) keeps its words and gets `[off-repo]`
   after its last word, before its full stop. Never mark a claim the code or config in the
   clone can settle. Skip a claim already marked; if you come across the code that settles it
   while checking others, check it and remove the mark.
5. Run no git write command: no add, commit, push, reset or checkout. A script commits.

Finish with your report as the last message: first the lines for the pruned cards, then one
verdict line per named card, in the order given, and nothing after them. Report one line for
each fact you dropped in step 2, whether its whole line went or only part of a line you
rewrote: its card, the dropped words (the line's first words, or the words that left a
rewritten line) and the one place you saw the fact stated (a file path with the name of the
constant, function or section there, or a card). Then one count line for each card with lines
simplified:

```
<card>: removed - "<the dropped words>" - <where the fact is stated>
<card>: simplified - <N> lines
<card>: reviewed in full
<card>: not finished - <why>
```

`<card>` is the path exactly as listed. `reviewed in full`: every unmarked claim on the card
was checked. `not finished` only when a claim the clone could settle was left unchecked (out of
time, or it could not be resolved), or the card is still over the word limit.

## Cards
