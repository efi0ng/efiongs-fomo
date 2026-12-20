PATCH
`secrets push` to a trial writes the pool's keys file with every provider's key, as the trial's `start` writes it. Since 0.2.0 it kept only the names in `[secrets] trial`, so a trial's pool stopped on its next restart for want of another provider's key.
