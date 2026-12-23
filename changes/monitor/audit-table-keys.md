MINOR
The Services Monitor says "Map caretaker" where it said "Map audit" (history rows, the pods list, the model-spend hover). It finds the caretaker's records by the task `map-caretaker` that the daemon now writes in each sweep record, not by the project's schedule name; records and leases made before (sweep and plan `map-audit`, no task) are still shown as the caretaker.
