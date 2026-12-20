package tailnet_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
)

func status(t *testing.T, text string) tailnet.Status {
	t.Helper()
	var s tailnet.Status
	if err := json.Unmarshal([]byte(text), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The Droplet found on the tailnet is the one named: another machine's name, a trial's or a similar name is never it,
// and an offline twin of the same name is not chosen over the online node a stale one made Tailscale name with "-1".
func TestTheDropletFoundOnTheTailnetIsTheOneNamed(t *testing.T) {
	s := status(t, `{"Peer":{
	 "a":{"HostName":"desktop","Online":true,"TailscaleIPs":["100.9.9.9"]},
	 "b":{"HostName":"example-ci","Online":false,"TailscaleIPs":["100.1.1.1"]},
	 "c":{"HostName":"example-ci-1","DNSName":"example-ci-1.tail1.ts.net.","Online":true,"TailscaleIPs":["100.1.2.3"]},
	 "d":{"HostName":"example-ci-trial","Online":true,"TailscaleIPs":["100.4.4.4"]},
	 "e":{"HostName":"example-cix","Online":true,"TailscaleIPs":["100.5.5.5"]},
	 "f":{"HostName":"example-trial-abc","Online":true,"TailscaleIPs":["100.6.6.6"]}}}`)
	box, ok := s.Find("example-ci")
	if !ok || box.Name != "example-ci-1" || box.DNS != "example-ci-1.tail1.ts.net" || box.IP != "100.1.2.3" {
		t.Errorf("found %+v, %v", box, ok)
	}
	if trial, ok := s.Find("example-trial-abc"); !ok || trial.IP != "100.6.6.6" {
		t.Errorf("the trial is %+v, %v", trial, ok)
	}
	named := s.Named("example-ci")
	slices.Sort(named)
	if !slices.Equal(named, []string{"example-ci", "example-ci-1"}) {
		t.Errorf("named like the box: %v", named)
	}
	if _, ok := status(t, `{"Peer":null}`).Find("example-ci"); ok {
		t.Error("a tailnet with no peers has a box")
	}
	both := status(t, `{"Peer":{"a":{"HostName":"example-ci","Online":true,"TailscaleIPs":["100.1.1.1"]},"b":{"HostName":"example-ci-1","Online":true,"TailscaleIPs":["100.1.1.2"]}}}`)
	if box, ok := both.Find("example-ci"); ok {
		t.Errorf("the exact name and its suffixed twin are both online, so no one box: %+v", box)
	}
	twins := status(t, `{"Peer":{"a":{"HostName":"example-ci-1","Online":true,"TailscaleIPs":["100.1.1.1"]},"b":{"HostName":"example-ci-2","Online":true,"TailscaleIPs":["100.1.1.2"]}}}`)
	if box, ok := twins.Find("example-ci"); ok {
		t.Errorf("two online twins are no one box: %+v", box)
	}
	offline := status(t, `{"Peer":{"b":{"HostName":"example-ci","Online":false,"TailscaleIPs":["100.1.1.1"]}}}`)
	if _, ok := offline.Find("example-ci"); ok {
		t.Error("an offline twin alone is found")
	}
}
