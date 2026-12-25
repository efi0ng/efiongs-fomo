MINOR
A settings file with only `team` now takes the pages repository and address from the machine's `settings.env` keys `PAGES_REPOSITORY` and `PAGES_BASE` (a value in the file still wins). A file that names no `credential_helper` signs in with the new built-in `pages credential` helper, so a worktree needs no `.fomo-bin`.
