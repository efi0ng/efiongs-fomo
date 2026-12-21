MINOR

A lease's `ran` (sent on `pods.release`) takes two optional fields: `issues`, at most 5 short lines (each one line, line breaks made spaces, cut to 200 characters; empty ones dropped) in the holder's own fixed words, and `spend_not_known`, a flag that the model spend was not read in full. The pool keeps them in the lease's listing and in the pod's record. The protocol version stays: an older holder leaves them out, and an older pool ignores them.
