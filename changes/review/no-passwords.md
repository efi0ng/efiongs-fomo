MINOR

- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.
- A computer signs in to its pods with its own `computer_ssh_key` beside the named key file.
