MINOR

`map-check invariants verify|apply --card CARD --decisions FILE --principles CARD` checks the decision blocks of the invariant audit against the repository (COVERED, BEHAVIOUR, RECORDED, NO-IMPACT, KEEP) and applies the lines whose decisions hold; a line with a failed decision stays as written and is named, and a file that is unreadable or leaves a rule out changes nothing. `invariants pending CARD` says whether a card's list changed since the newest commit with a `Card-invariants-judged:` line. `message` allows that line only where it allows `Card-reviewed:`.
