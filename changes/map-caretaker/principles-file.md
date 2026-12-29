MINOR

The settings file takes an optional key `principles_file` (a path in the repository or absolute) for a repository with no principles card; `principles_card` may then be left out. The invariant pass is told to read it and its decisions are judged against it; a file that cannot be read leaves the invariant list unjudged, with the reason in the pull request, and the first pass's edit still lands. Settings without the key behave as before. Older releases refuse the key: install this one (and `landing` and `ci-box`) before adding it.
