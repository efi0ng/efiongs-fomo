MINOR

New command `map-check words [--root DIR] [--limit N] PATH...`: prints `<path> <words> <limit>` for each card, counting the words after the front matter (limit 6000 unless `--limit` says otherwise). A card over the limit exits 0; a path it cannot read is named on stderr and exits 1. It can be a map caretaker settings file's `word_limit_command`.
