MINOR

A project's map caretaker settings may name `principles_file` and leave `principles_card` out; the daemon reads such settings, and treats a principles file that is one of the cards as protected. Settings without the key behave as before. Install this release before a project adds the key: an older one refuses it.
