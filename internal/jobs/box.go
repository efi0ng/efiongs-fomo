package jobs

import (
	"regexp"
	"strings"
)

// Each product box's job service has its own subjects and bucket, named from the box, so one broker never lets the
// central Droplet's jobs and a box's, or two boxes', answer each other. The box "" is the central Droplet, whose
// names are the plain ones. Who may publish and subscribe each is internal/brokerconf's to say.

// boxName is a host name: one subject token, and part of a bucket's and an account's name.
var boxName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// ValidBox is whether name can name a product box's subjects and bucket.
func ValidBox(name string) bool { return boxName.MatchString(name) }

// SubjectOn is where box's job service answers the service subject (one of Services).
func SubjectOn(box, subject string) string {
	if box == "" {
		return subject
	}
	return "jobs." + box + "." + strings.TrimPrefix(subject, "jobs.")
}

// ServicesOn are all the subjects box's job service answers.
func ServicesOn(box string) []string {
	out := make([]string, len(Services))
	for i, s := range Services {
		out[i] = SubjectOn(box, s)
	}
	return out
}

// BucketOf is the key-value bucket box's job service owns.
func BucketOf(box string) string {
	if box == "" {
		return Bucket
	}
	return Bucket + "-" + box
}

// StageSubject is where a product box's job says each stage it reaches to the central daemon; the id is the job's.
func StageSubject(box, id string) string { return "jobs." + box + ".stage." + id }

// EndSubject is where a product box says that the job of that id has ended. A message is heard only by who listens
// then: `get` on the box's job service is what a job's state is read from.
func EndSubject(box, id string) string { return "jobs." + box + ".end." + id }

// EventSubjects are every stage and end subject of a product box.
func EventSubjects(box string) []string {
	return []string{StageSubject(box, "*"), EndSubject(box, "*")}
}
