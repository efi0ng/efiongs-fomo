package status

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// reasonChars is how much of a provider's error one line holds.
const reasonChars = 120

// poolLines are the broker and the pool of the box at ip, each on its own line. Without a pool login here the broker is
// still probed and the pool says so; one line naming the other box when the logins belong to a different box, so the
// answer is never the other's.
func (d Deps) poolLines(ctx context.Context, tail tailnet.Status, ip string) []string {
	host, has := d.Pool.Login()
	if has && host != "" && !tail.Same(host, ip) {
		return []string{fmt.Sprintf("pool: this PC's logins are for the box at %s; ask with --name for that box", host)}
	}
	broker := "broker: can't tell (no answer on the tailnet)"
	if d.TCP(ctx, ip, d.Box.Pool.BrokerPort) {
		broker = "broker: answers"
	}
	if !has {
		return []string{broker, "pool: no login on this PC"}
	}
	reply, err := d.Pool.List(ctx)
	if err != nil {
		return []string{broker, "pool: can't tell (no answer)"}
	}
	return []string{broker, PoolText(reply)}
}

// PoolText is `pool: answers, N pods`, with the dev pods counted apart and a provider that is down named.
func PoolText(reply pool.ListReply) string {
	dev := 0
	for _, p := range reply.Pods {
		if p.Kind == pool.KindDev {
			dev++
		}
	}
	other := len(reply.Pods) - dev
	text := fmt.Sprintf("pool: answers, %d pod%s", other, plural(other))
	if dev > 0 {
		text += fmt.Sprintf(", %d dev pod%s", dev, plural(dev))
	}
	for _, f := range reply.FailedProviders {
		text += fmt.Sprintf("; %s isn't answering (%s)", f.Provider, oneLine(f.Error, reasonChars))
	}
	return text
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// oneLine is text on one line, cut to limit characters (the last one an ellipsis when it was cut).
func oneLine(text string, limit int) string {
	line := strings.Join(strings.Fields(text), " ")
	r := []rune(line)
	if len(r) <= limit {
		return line
	}
	return string(r[:limit-1]) + "…"
}
