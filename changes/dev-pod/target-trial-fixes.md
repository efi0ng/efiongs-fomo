PATCH
Trial fixes for `target`: the SSH client asks for the pinned host key's algorithm (a Windows OpenSSH service holds an ECDSA, an RSA and an ed25519 key and was refused as "changed"); a port-22 target is pinned in `known_hosts_file` by its bare name, as OpenSSH looks it up (`[host]:22` is never matched); a second upload to a Windows target replaces the file instead of failing on `Set-Acl` (SeSecurityPrivilege), and an upload that prints no longer panics.

Flags after a positional name now parse (`dev-pod drop NAME --json` was refused as "one pod name is needed"); the usage text and the README list every flag of `up` (`--quick-fix`, `--words`, `--no-session`), `drop` (`--json`) and `target login` (`--pod-tools`), kept in step by a test.
