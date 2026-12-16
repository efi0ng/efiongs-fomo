MINOR

`move ISSUE TEAM` moves an issue and its sub-issues, at any depth, to another team and prints their new keys. Team labels the new team has by name are kept, the others are dropped and named; the status keeps its name where the new team has it, else takes the first of the same type in workflow order and says so. Everything is mapped before the first write, so a status with no match moves nothing; once something has moved, an error names what moved. Sub-issues of a third team stay there and are named.
