MINOR

`fomo pin check --repo R --pr N --sha S` is the purity check of a pin pull request in `efiongs-fomo-agents`, ported from its `pincheck.py` with the same reasons and exit codes (0 `pincheck: pure pin`; 1 `pincheck: not pure: <reason>`, errors included). `fomo pin --change-dir DIR --message FILE` also writes the pin's change file (`DIR/pin-suite-<suite>.md`) and its commit message, the text the check accepts, from the same code; `fomo pin release-bot` prints the release bot's login. Plain `fomo pin <tag>|latest` is unchanged: it writes the pin alone and prints the same lines.
