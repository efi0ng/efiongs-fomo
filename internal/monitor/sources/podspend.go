package sources

// A pod's report marks each provider's model cost as plan use (a subscription's, not money) or money. The Monitor counts the
// money part as money and the plan part as an estimate (ModelRun.Subscription); a report that does not mark its providers reads as it always did, by the top-level plan.

// PlanOf is whether the provider entry is plan use: its own mark, else the report's top-level plan (a report from before the marks).
func (b *PodBody) PlanOf(p ModelSpend) bool {
	if p.Plan != nil {
		return *p.Plan
	}
	return b.OnPlan
}

// PodSpend is a pod's model cost split by the marks.
type PodSpend struct {
	USD     float64 // the money entries' sum
	Partial bool    // a money entry has a model with no price, or (an old report) the cost is not known: USD is only part of it
	Money   bool    // some of the cost is money
	Plan    bool    // some of it is plan use
	// PlanUSD is the plan entries' estimate; PlanUnpriced says a model of them has no price, so it is only part of it.
	PlanUSD      float64
	PlanUnpriced bool
}

// CostKnown is whether the report says anything of the cost: providers, or (one from before them) a single figure. model-use status
// leaves both out for a harness it could not read, so its top-level plan mark then says only how the primary harness runs.
func (b *PodBody) CostKnown() bool {
	return len(b.Providers) > 0 || b.ModelUSD != nil
}

// LegacyAllPlan is a report from before the marks that says the whole pod is plan use: the top-level plan with a cost, and no provider marked. It has no money on any day.
func (b *PodBody) LegacyAllPlan() bool {
	if !b.OnPlan || !b.CostKnown() {
		return false
	}
	for _, p := range b.Providers {
		if p.Plan != nil {
			return false
		}
	}
	return true
}

// CanSpendMoney is whether the pod's route can bill money: the report is not on the plan, or some provider entry is money. Only a pod on the plan with every entry plan use cannot,
// however long ago it reported.
func (b *PodBody) CanSpendMoney() bool {
	if !b.OnPlan {
		return true
	}
	for _, p := range b.Providers {
		if !b.PlanOf(p) {
			return true
		}
	}
	return false
}

// Spend is the pod's whole cost over its session. A report with no providers (one from before them) is all plan use when its top-level
// plan says so and it has a figure, else money by its single figure; with neither it is unknown.
func (b *PodBody) Spend() PodSpend {
	var s PodSpend
	if len(b.Providers) == 0 {
		if b.OnPlan && b.CostKnown() {
			return PodSpend{Plan: true, PlanUSD: *b.ModelUSD}
		}
		if b.ModelUSD != nil {
			return PodSpend{USD: *b.ModelUSD, Money: true}
		}
		return PodSpend{Partial: true, Money: true}
	}
	for _, p := range b.Providers {
		if b.PlanOf(p) {
			s.Plan, s.PlanUSD, s.PlanUnpriced = true, s.PlanUSD+p.USD, s.PlanUnpriced || p.Unpriced
			continue
		}
		s.Money, s.USD, s.Partial = true, s.USD+p.USD, s.Partial || p.Unpriced
	}
	return s
}
