MINOR

- `broker-config` always makes each login as a key. The `--keys` flag is gone, and a config made with passwords cannot be rewritten for a changed list of computers.
- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.
