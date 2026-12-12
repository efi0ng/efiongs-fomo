# A sub-issue that is not a plan step

The weekly sweep files an issue when gitleaks finds a secret in the history, as the other scheduled checks do.

Done when:
* A planted fake secret in an older commit makes the sweep file one issue.
* A second sweep with the same finding files no second issue.
