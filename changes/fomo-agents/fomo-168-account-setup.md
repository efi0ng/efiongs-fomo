MINOR
`hook setup` prints the product's `[account.setup]` command for this system. `[account]` takes `folders = { linux = [...], windows = [...] }`, the product's extra allowed folders (absolute plain paths, refused by name otherwise).
`settings --clone DIR... [--home DIR] [--temp DIR]` writes Claude Code's and OpenCode's user settings on the machine itself: the same allowed folders in both (each clone's parent, `efiongs-fomo` in the temp folder, each product's `[account] folders`), the home folder refused. Keys it does not own stay.
The OpenCode model check runs `opencode models --standalone`: without it OpenCode 2 starts its managed service on a fixed port and the listing fails where another OpenCode runs.
