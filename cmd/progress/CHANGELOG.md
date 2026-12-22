# progress changelog

## 0.1.0

`progress` is a new tool: it appends a dated note to a plan's progress log, `append --step ISSUE --role ROLE`, reading the note from standard input. A Factory plan's note goes to the plan's folder of the progress bucket (`[progress]` of factory.toml, the same bucket the CI relay writes) as a numbered entry; a project with no `[progress]` writes the file beside the branch. A note is checked before it is written (the relay's key pattern and size limits) and scanned for secrets; a note that fails either is refused and kept in `refused/`. Nothing changes for a project that does not run it.
