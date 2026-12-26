package daemon

import "strings"

// A project of a product box takes its suite and its checks from its own factory.toml when the daemon wires it, so the
// daemon's file, which root writes without reading a product's file, holds their periods alone: the Droplet's
// SWEEP_..._DAYS settings, by name. A schedule with no setting there is off, as at 0: a run costs money, and only one that
// was chosen is made.
const (
	SuiteSetting = "SWEEP_SUITE_DAYS"
	// SuiteSchedule is the name of the suite's schedule: the folder of its records.
	SuiteSchedule = "full-suite"
)

// CheckSetting is the setting that holds the period of the check of that name.
func CheckSetting(check string) string {
	return "SWEEP_" + strings.ToUpper(strings.ReplaceAll(check, "-", "_")) + "_DAYS"
}

// PeriodSetting is the setting that holds the period of the schedule of that task, "" for a task whose period no
// setting of this file's kind holds.
func PeriodSetting(task string) string {
	if task == TaskSuite {
		return SuiteSetting
	}
	if check, ok := CheckName(task); ok {
		return CheckSetting(check)
	}
	return ""
}

// IsPeriodSetting is whether a setting's name is a schedule's period.
func IsPeriodSetting(name string) bool {
	return strings.HasPrefix(name, "SWEEP_") && strings.HasSuffix(name, "_DAYS")
}

// SchedulesNote is the file in a box project's job folder that lists the schedules the daemon took for it, with their
// periods, for those who report them without reading the product's files.
const SchedulesNote = "schedules.json"
