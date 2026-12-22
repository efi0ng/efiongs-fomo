PATCH
The relay's check of a progress entry (the key pattern, the 16 KB text and 32 KB message limits) moved to a package the `progress` tool shares, so a note the tool writes passes the relay's check by construction. The relay and `cistore progress` behave as before.
