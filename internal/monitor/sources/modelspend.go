package sources

import (
	"regexp"
	"strings"
)

// The day's model spend: what the models of pod runs cost, by provider. A run's figure is one provider's dollars on one
// side of the line between a subscription's estimate and billed money.

// ModelRun is one run's model cost with one provider.
type ModelRun struct {
	Provider     string  // "anthropic", "openai" or "other"; "" when the cost is not known
	USD          float64 // 0 when not known
	Partial      bool    // USD is not the whole cost: a model has no price, or the cost is not known at all
	Subscription bool    // an estimate of a subscription's use, not billed money
}

// MoneyPartial is whether the run leaves its provider's billed money not fully known. A subscription's run cannot bill money, so a
// figure of it that is not known (no price, no cost) never makes the money partial: the one rule for pod reports, leases and sessions.
func (r ModelRun) MoneyPartial() bool { return r.Partial && !r.Subscription }

// EntryRun is one provider entry of a pod report as a run: plan use is a subscription's estimate, else billed money.
func EntryRun(provider string, p ModelSpend, plan bool) ModelRun {
	return ModelRun{Provider: provider, USD: p.USD, Partial: p.Unpriced, Subscription: plan}
}

var openAIModel = regexp.MustCompile(`^o\d`)

// ProviderOfModel is the model's provider by its name, as the Factory's model-use says it (its providerOf); "" when there is no name.
func ProviderOfModel(model string) string {
	switch {
	case model == "":
		return ""
	case strings.HasPrefix(model, "claude-"):
		return "anthropic"
	case strings.HasPrefix(model, "gpt-") || openAIModel.MatchString(model):
		return "openai"
	}
	return "other"
}

var (
	harnessNamed = regexp.MustCompile(`\b(pi|claude|opencode)\b`)
	versionOnly  = regexp.MustCompile(`^v?\d+(\.\d+)+\S*$`)
)

// HarnessOf is the harness's short id ("pi", "claude", "opencode") from what a review reported: the first line of its report command,
// which for the review run is `pi --version` ("1.4.2", or "pi 1.4.2"). A short id stays; a line that names none of them is kept as it is.
func HarnessOf(reported string) string {
	line := strings.ToLower(strings.TrimSpace(strings.SplitN(reported, "\n", 2)[0]))
	if id := harnessNamed.FindString(line); id != "" {
		return id
	}
	if versionOnly.MatchString(line) {
		return "pi"
	}
	return line
}

// OnSubscription is whether a run's model use is on a subscription: Claude Code always is (review and audit pods never run it on a paid
// key), and any harness whose route says so (a review's ChatGPT login); otherwise PI and OpenCode are billed.
func OnSubscription(harness, route string) bool {
	return harness == "claude" || route == "subscription"
}

// ModelRunOf is a run's model dollars (nil: not known) under the model's provider.
func ModelRunOf(usd *float64, harness, route, model string) ModelRun {
	if usd == nil {
		return ModelRun{Partial: true}
	}
	provider := ProviderOfModel(model)
	if provider == "" {
		provider = "other"
	}
	return ModelRun{Provider: provider, USD: *usd, Subscription: OnSubscription(harness, route)}
}
