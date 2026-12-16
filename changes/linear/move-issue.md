MINOR

`move ISSUE TEAM` moves an issue and its sub-issues to another team and prints their new keys. Team labels the new team has by name are kept, the others are dropped and named; the status keeps its name where the new team has it, else takes the first of the same type and says so. Everything is mapped before the first write, so a status with no match moves nothing.
