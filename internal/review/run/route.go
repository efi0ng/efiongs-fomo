package run

import (
	"cmp"
	"context"
	"fmt"

	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

// chooseRoute is how the run pays for the model, decided once before anything is leased. Without [model_login] it is the
// paid key, as it always was. The reason of a refusal never holds a token.
func chooseRoute(ctx context.Context, d Deps, j Job, say func(string), keys *keySet) (modellogin.Route, string) {
	if !j.Config.ModelLogin.Set() {
		return modellogin.Route{Kind: modellogin.Paid, Secret: j.ModelKey}, ""
	}
	if d.Model == nil {
		return modellogin.Route{}, "the config asks for the model login (model_login) and no source of it was given"
	}
	route, why := d.Model.Choose(ctx, j.ModelKey, cmp.Or(j.ModelKeyName, j.Config.ModelKeyEnv))
	if why != "" {
		return modellogin.Route{}, scrub.Text(why, keys.all()...)
	}
	route.Secret = scrub.Clean(route.Secret)
	keys.add(route.Secret)
	say(fmt.Sprintf("review: the model route is the %s", routeWords(route.Kind)))
	return route, ""
}

func routeWords(kind string) string {
	if kind == modellogin.Subscription {
		return "ChatGPT subscription"
	}
	return "paid key"
}

// freshLogin asks the Monitor again before a pass on the subscription, so the one-hour token never lapses mid-run, and
// puts the new token where the pass reads it. With no new token the pass uses the one the pod holds. The paid key needs no
// asking.
func (s *session) freshLogin(ctx context.Context, pass string) string {
	if s.route.Kind != modellogin.Subscription {
		return ""
	}
	answer, err := s.d.Model.Ask(ctx)
	if err != nil || answer.Token == "" {
		s.say("review: the Monitor gave no new login before the " + pass + " pass; it uses the one it holds")
		return ""
	}
	token := scrub.Clean(answer.Token)
	s.keys.add(token)
	s.route.Secret = token
	return s.handOver(ctx, s.dir("keys/model_key"), []byte(token))
}

// limitStop is why a pass stopped on the plan's limit: the run never moves to the paid key midway.
func (s *session) limitStop(pass string) string {
	return fmt.Sprintf("the ChatGPT plan's limit was reached at the %s pass; the run does not move to the paid key", pass)
}
