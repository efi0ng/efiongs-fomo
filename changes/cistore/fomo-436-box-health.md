MINOR
`serve` takes each box's health reading, keeps the last 60 minutes of each and gives them in the `cistore.reports` answer, in the new field `boxes`. It reads at most 10 such messages a minute from each box.
