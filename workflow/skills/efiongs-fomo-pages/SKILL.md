---
name: efiongs-fomo-pages
description: "Use when you made an HTML or Markdown page the owner should open on any device: publish it to the project's pages repository and put its link on the issue."
---

# Pages client

`scripts/pages.py` (Python's standard library and `git`) publishes a page to `<team>/<issue or plan>/<filename>` in a private git repository and prints its full link as the last line. Run it from the project root, with `pages.py` at `scripts/pages.py` inside this skill's installed folder:

```
python <this skill's folder>/scripts/pages.py publish FILE --to ISSUE/NAME.html
python <this skill's folder>/scripts/pages.py list [ISSUE]
python <this skill's folder>/scripts/pages.py remove ISSUE/NAME.html
```

* Settings are in `efiongs-fomo-pages.toml` at the project's root (found from the current folder upward): `team`, `repository`, `base`, and optionally `credential_helper` (the command may hold `{checkout}`, the settings file's folder, and `{python}`, the running Python). The skill holds no address.
* Only `.html` and `.md`; a name that leaves its folder, ends in a dot, or is a Windows device name (`NUL`, `CON`, `COM1` ...), is refused (exit 1); a link in the repository is never followed (exit 3). Publishing a file unchanged succeeds with the same link. A push another agent made first is retried on the newer copy, up to 5 times; never forced.
* Exit 3: nothing was published (no settings file, or the push failed). It prints the reason and the file's absolute path, and no link: attach the file to the issue instead (`linear.py attach`).
* Put a published page's link on its issue with `linear.py link ISSUE URL --title T`; run again with the same address it stays one link; if `linear.py link` fails, attach the file instead.
* A page's scripts run in a sandbox that blocks requests but not every navigation: publish only pages you wrote yourself, with no third-party scripts.
