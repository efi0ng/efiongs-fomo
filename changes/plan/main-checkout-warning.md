MINOR
`plan new` and `plan submit` print a warning, last, when the project's main checkout has changed or untracked files, commits not on `origin/<base>`, or another branch checked out. It names the files and says what to do; it never changes the exit code or stops the command.
