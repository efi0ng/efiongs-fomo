package pages

import "fmt"

// RequestError is a bad request: the command line named something it must not (exit 1).
type RequestError string

func (e RequestError) Error() string { return string(e) }

// NotPublished means nothing was published or changed (exit 3). Path is the file a publish was given, in absolute
// form, so the caller can attach it instead.
type NotPublished struct {
	Reason string
	Path   string
}

func (e *NotPublished) Error() string { return e.Reason }

func notPublished(format string, args ...any) *NotPublished {
	return &NotPublished{Reason: fmt.Sprintf(format, args...)}
}
