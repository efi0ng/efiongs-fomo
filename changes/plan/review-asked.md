PATCH
`plan submit` no longer fails after marking a draft ready in a repository with code owners: GitHub asks the owner itself and refuses the second request (422), and submit now goes on to turn on auto-merge when the owner is already asked.
