package modellogin

import (
	"context"
	"fmt"
	"time"
)

// The two routes of a run.
const (
	Subscription = "subscription"
	Paid         = "paid"
)

// AskTimeout is how long one ask waits for an answer: a PC that is off or rebooting must not hold a review up.
const AskTimeout = 10 * time.Second

// Route is how a run pays for the model, and the secret that route gives the pod: the access token (a subscription) or the
// paid key.
type Route struct{ Kind, Secret string }

// Source is where a run gets its model login: the Monitor's answer, the check of its token and the file that keeps the
// last switch value. Say is told of what is worth a line (optional).
type Source struct {
	AskRaw func(ctx context.Context) (Answer, error)
	Check  func(ctx context.Context, token string) (Verdict, error)
	Switch SwitchFile
	Say    func(string)
}

// Ask asks the Monitor with a short timeout and keeps the switch value of an answer.
func (s Source) Ask(ctx context.Context) (Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, AskTimeout)
	defer cancel()
	a, err := s.AskRaw(ctx)
	if err != nil {
		return Answer{}, err
	}
	if err := s.Switch.Save(a.UsePaidKey); err != nil && s.Say != nil {
		s.Say("review: the paid-key switch could not be kept for later runs (" + err.Error() + ")")
	}
	return a, nil
}

const (
	signIn    = "open the Monitor and sign in for ChatGPT"
	limitFix  = "wait for the limit to reset, or turn on the paid-key setting"
	noAnswer  = "open the Monitor"
	noTokenIs = "no ChatGPT login is available"
)

// Choose is the run's route, chosen once before anything is leased: the subscription when the Monitor's token passes the
// check; the paid key (the caller's, "" when it holds none) only when the subscription is unavailable (no token, a 401 or
// the plan's limit) and the switch is on. Any other end is a refusal: the string says why, in the Monitor's words, and
// never holds a token. With no answer the last switch value received on this machine counts (off when none was).
func (s Source) Choose(ctx context.Context, paidKey, paidKeyEnv string) (Route, string) {
	answer, err := s.Ask(ctx)
	switchOn, why, fix := s.Switch.Load(), "", ""
	if err != nil {
		why, fix = fmt.Sprintf("the Monitor did not answer (%v)", err), noAnswer
	} else {
		switchOn = answer.UsePaidKey
		why, fix = s.unavailable(ctx, answer)
		if why == "" {
			return Route{Subscription, answer.Token}, ""
		}
		if fix == "" { // OpenAI's own refusal, neither the login nor the limit: no key is tried
			return Route{}, why
		}
	}
	switch {
	case !switchOn:
		return Route{}, why + "; " + fix
	case paidKey == "":
		return Route{}, fmt.Sprintf("%s; the paid-key setting is on but no paid key (%s) is held on this machine", why, paidKeyEnv)
	}
	return Route{Paid, paidKey}, ""
}

// unavailable is why the answer's token cannot be used and what fixes it; both "" when it works. A fix of "" with a reason
// is a refusal OpenAI gave that no key can answer.
func (s Source) unavailable(ctx context.Context, a Answer) (why, fix string) {
	if a.Token == "" {
		why = a.Reason
		if why == "" {
			why = noTokenIs
		}
		return why, signIn
	}
	verdict, err := s.Check(ctx, a.Token)
	switch {
	case err != nil:
		return err.Error(), ""
	case verdict == Refused:
		return "OpenAI refuses the Monitor's ChatGPT login", signIn
	case verdict == Limit:
		return "the ChatGPT plan's limit is reached", limitFix
	}
	return "", ""
}
