MINOR
The Services Monitor says "Map caretaker" where it said "Map audit" (history rows, the pods list, the model-spend hover). It finds the caretaker's records by the task `map-caretaker` that the daemon now writes in each sweep record, not by the project's schedule name; records and leases made before (sweep and plan `map-audit`, no task) are still shown as the caretaker.

The day's spend now reads the caretaker's records whatever other sweeps came after them, and keeps the scheduled pass and its 3 reruns (it had read the newest 30 sweep records, then kept 3 caretaker ones, so a day with all four passes or many later sweeps lost some of its spend).

That read stops at the previous UTC day, so a project with no recent caretaker pass does not read its whole sweep history on every refresh.
