MINOR

The central daemon, when its file has an `[update]` table, asks each product box to update itself each time it starts, and again whenever a test waits because the box runs another or an older Factory release; such a wait also makes it look for a newer release at once. A waiting test is asked again after at most 4 minutes, and the looks for a newer release or project tip run every 20 minutes instead of every hour.
