PATCH
`ci-box start` with no `--target` reads the default branch through the project checkout's own `origin`, with the login that checkout already uses, so a computer with no ssh key GitHub accepts can start the box. The Droplet still clones from the settings' address. A refusal names the `origin` address that failed.
