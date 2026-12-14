MINOR

`cistore report FILE --token-file F` sends the report straight to the broker named in F with that token (a report-only `report_kinds` token will do), as `progress --token-file` does: no session and no tailnet join, for a machine where the session's socket cannot be used. The file is checked before any connection (one JSON object, `"v":1`, a `kind`, at most 8 KB). `report` now exits as `progress` does: 0 sent, 1 not delivered (try again), 3 refused for good; a file that is not a report was exit 1 and is now exit 3, through the session too. The token is never printed.
