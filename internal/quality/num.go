package quality

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// Num is a number as Python holds it: a whole number (int) or a fraction (float). The two print differently in the
// text and the page ("3" and "3.0"), so the kind travels with the value. A nil *Num is Python's None.
type Num struct {
	F   float64
	Int bool
}

// IntNum is a whole number.
func IntNum(n int) *Num { return &Num{F: float64(n), Int: true} }

// FloatNum is a fraction.
func FloatNum(f float64) *Num { return &Num{F: f} }

// floatPtr is a *float64 as a *Num (a fraction), nil staying nil.
func floatPtr(f *float64) *Num {
	if f == nil {
		return nil
	}
	return FloatNum(*f)
}

// numOf reads a JSON number as written: no point and no exponent is a whole number. Anything else is nil.
func numOf(v any) *Num {
	n, ok := v.(linear.Number)
	if !ok {
		return nil
	}
	return &Num{F: n.Float(), Int: !strings.ContainsAny(string(n), ".eE")}
}

// raw is a value read from a record, for output as it came: a number keeps its kind.
func raw(v any) any {
	if n := numOf(v); n != nil {
		return n
	}
	return v
}

// JSON is the value for the JSON encoder.
func (n *Num) JSON() any {
	if n == nil {
		return nil
	}
	if n.Int {
		return linear.Number(strconv.FormatInt(int64(n.F), 10))
	}
	return linear.Number(strconv.FormatFloat(n.F, 'e', -1, 64))
}

// g is Python's format(value, "g"): six significant digits, no trailing zeros.
func (n *Num) g() string { return pyG(n.F) }

func pyG(f float64) string { return strconv.FormatFloat(f, 'g', 6, 64) }

// median is statistics.median: the middle value of an odd count keeps its kind, the mean of the middle two is a
// fraction. nil without values.
func median(values []*Num) *Num {
	if len(values) == 0 {
		return nil
	}
	sorted := append([]*Num(nil), values...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].F < sorted[j].F })
	if mid := len(sorted) / 2; len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return FloatNum((sorted[len(sorted)/2-1].F + sorted[len(sorted)/2].F) / 2)
}

// pySum is Python 3.12's sum() of floats: Neumaier's compensated sum, so the figures match the Python report's.
func pySum(xs []float64) float64 {
	var total, c float64
	for _, x := range xs {
		t := total + x
		if math.Abs(total) >= math.Abs(x) {
			c += (total - t) + x
		} else {
			c += (x - t) + total
		}
		total = t
	}
	if c != 0 && !math.IsInf(c, 0) && !math.IsNaN(c) {
		total += c
	}
	return total
}
