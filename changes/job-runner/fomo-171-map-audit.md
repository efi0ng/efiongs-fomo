MINOR
A kind in the job file may list `args_match`: regular expressions, each matched against a whole argument of a start. An argument that matches only in part is refused, and a pattern that does not compile is refused when the file loads. `args` still lists exact arguments.
