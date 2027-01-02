PATCH

A test that runs pytest inside itself no longer hides the review's own failed tests: the failed tests and the failures' text are read up to the last short test summary of the output, not the first. Before, such a review could report 0 confirmed when every test had failed.
