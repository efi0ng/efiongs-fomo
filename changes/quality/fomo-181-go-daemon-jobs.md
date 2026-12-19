MINOR
Reading the known-flaky list at a commit can be given a limit (`KnownFlakyAtCtx`): a git call that outlives its context fails, and so does the read. `quality report` and the landing job read it as before, with no limit.
