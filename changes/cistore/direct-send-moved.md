PATCH
`cistore report --token-file` and `cistore progress --token-file` send through `internal/jobtoken` now, which `model-use report` shares. The wait for the broker's reply is still 120 seconds after the connection; what differs is that the message's bytes go as they are in the file, not re-encoded (a message with extra spaces or another key order reaches the broker as written).
