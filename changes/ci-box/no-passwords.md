MINOR

- The box file setting `[droplet] broker_keys` is gone, and the broker is always made with keys. A box file with `broker_keys` has to drop the line before this release: the file is read strictly and refuses it.
- Start no central server between dropping the line and this release: until then a start, given no line, makes the broker with passwords, which this release refuses. After it, a new box installs the newest release in the range, so an older `ci-box` on a computer makes keys too.
- Every broker sign-in is with a key. A credentials file that holds only a password is refused, saying to run `ci-box computer set-up` on a computer.
- `dev-pod-settings` names this computer's own `computer_ssh_key` as the pods' key and asks for it. The shared `agent_ssh_key` is the server's alone.
- `start` no longer asks whether the pinned release and the product boxes can read a key.
