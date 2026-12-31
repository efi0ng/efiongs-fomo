package pool_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// repoConfig is a pool of 3 places, 1 kept for landings, with repositories acme/one and acme/two that have images of
// their own and acme/plain whose image is named as the default one.
func repoConfig() pool.Config {
	c := landingConfig()
	c.CPU = &pool.CPU{MaxPricePerHour: 0.2, DiskGB: 40, Flavours: []string{"cpu5c"}, VCPUs: 4, RAMGB: 8}
	c.Rental = &pool.Rental{Image: "default-img"}
	c.Repositories = []pool.Repository{
		{Name: "Acme/One", Image: "one-img", DevImage: "one-dev", DevRegistryID: "one-cred"},
		{Name: "acme/two", Image: "two-img"},
		{Name: "acme/plain", Image: "default-img", DevImage: "default-dev"},
	}
	return c
}

func repoIn(repository string) pool.RequestIn {
	return pool.RequestIn{V: pool.ProtocolVersion, Plan: "p", Branch: "b", WaitS: 60, Repository: repository}
}

func (r *rig) send(in pool.RequestIn) pool.Reply { return r.pool.Request(r.ctx, in) }

func TestAnotherRepositorysIdlePodsNeverServeOrHoldUpAReview(t *testing.T) {
	r := newRig(t, repoConfig())
	a, b := r.send(repoIn("acme/one")), r.send(repoIn("acme/one")) // the two shared places
	r.release(a.Lease)                                             // one idle, one leased
	in := repoIn("acme/two")
	in.RefuseIfFull = true
	two := r.send(in)
	if !two.OK || two.Pod.Name == a.Pod.Name || two.Pod.Name == b.Pod.Name || r.fake.Has(a.Pod.Name) || !r.fake.Has(b.Pod.Name) {
		t.Fatalf("the other repository's review: %+v, removed %v", two, r.fake.Removed())
	}
	if rec := r.saved()[a.Pod.Name]; rec.Why != pool.WhyMadeRoom {
		t.Errorf("the idle pod's record: %+v", rec)
	}
	if full := r.send(in); full.OK || !full.Full || len(r.fake.Removed()) != 1 { // only leased pods are left
		t.Fatalf("with every place leased: %+v, removed %v", full, r.fake.Removed())
	}

	// One removal for one waiting review, however often the pool looks again while it is under way.
	r = newRig(t, repoConfig())
	a, b = r.send(repoIn("acme/one")), r.send(repoIn("acme/one"))
	r.release(a.Lease)
	r.clock.Advance(time.Second) // a is the longest idle
	r.release(b.Lease)
	r.fake.RemoveErr = errors.New("provider busy")
	ticket := r.pool.Enqueue(repoIn("")) // the default image is another image too
	r.tick(time.Second)
	r.pool.Wait()
	r.fake.RemoveErr = nil
	r.tick(20 * time.Second)
	if got := ticket.Wait(r.ctx); !got.OK || got.Pod.Name == b.Pod.Name || !slices.Equal(r.fake.Removed(), []string{a.Pod.Name}) {
		t.Fatalf("the waiting review: %+v, removed %v", got, r.fake.Removed())
	}
}

func TestAnIdlePodGoesOnlyToItsOwnRepositoryOrToThoseThatShare(t *testing.T) {
	cfg := repoConfig()
	cfg.MaxPods, cfg.Landing = 12, nil
	cfg.Repositories[1].Image = "one-img"
	r := newRig(t, cfg)
	used := func(repository string) string {
		got := r.send(repoIn(repository))
		if !got.OK {
			t.Fatalf("%q: %+v", repository, got)
		}
		r.release(got.Lease)
		return got.Pod.Name
	}
	one, two, plain := used("acme/one"), used("acme/two"), used("acme/plain")
	shared := used("acme/unknown")
	r.open(cfg)
	if one == two || plain == shared || used("acme/one") != one || used("acme/two") != two || used("acme/plain") != plain || used("") != shared {
		t.Fatalf("pods: one %s, two %s, plain %s, shared %s", one, two, plain, shared)
	}
}

func TestAChangedDefaultImageNeverServesAnOlderPodAfterARestart(t *testing.T) {
	r := newRig(t, repoConfig())
	old := r.send(repoIn(""))
	r.release(old.Lease)
	cfg := repoConfig()
	cfg.Rental = &pool.Rental{Image: "newer-img"}
	r.open(cfg)
	if got := r.send(repoIn("")); !got.OK || got.Pod.Name == old.Pod.Name {
		t.Fatalf("the old default's pod was served: %+v", got)
	}
}

// A repository that sets its CPU size is rented it, one that sets none is rented as before; a pod of the old size stays
// unserved after the setting changes, and a size no flavour gives is refused by name.
func TestARepositorysCPUSizeIsRentedAndNeverServedByAnOlderPod(t *testing.T) {
	sized := func() pool.Config {
		c := repoConfig()
		c.Repositories[0].CPURAMGB, c.Repositories[0].CPUFlavours = 16, []string{"cpu5g", "cpu3g"}
		return c
	}
	cpu := func(repository string) pool.RequestIn {
		in := repoIn(repository)
		in.CPU = true
		return in
	}
	r := newRig(t, repoConfig())
	old := r.send(cpu("acme/one"))
	r.release(old.Lease)
	r.open(sized())
	got, other := r.send(cpu("acme/one")), r.send(cpu("acme/two"))
	sorts := r.fake.SortsRented()
	if !got.OK || got.Pod.Name == old.Pod.Name || !other.OK || len(sorts) != 3 || sorts[1].RAMGB != 16 || !slices.Equal(*sorts[1].Flavours, []string{"cpu5g", "cpu3g"}) || sorts[2].RAMGB != 0 {
		t.Fatalf("%+v and %+v, rented %+v", got, other, sorts)
	}
	r.release(got.Lease)
	r.open(sized())
	if again := r.send(cpu("acme/one")); again.Pod == nil || again.Pod.Name != got.Pod.Name {
		t.Fatalf("the sized pod was not served again after a restart: %+v", again)
	}

	r = newRig(t, sized())
	r.fake.RentErr, r.other.RentErr = pool.ErrNoSize, pool.ErrNoSize
	if no := r.send(cpu("acme/one")); !no.NoPod || no.Provider != "" || no.Error != "no allowed CPU flavour gives the 16 GB of repository acme/one" {
		t.Fatalf("a size no flavour gives: %+v", no)
	}

	// A landing takes over its pull request's waiting pod only at the size it now asks for; a dev pod is sized too.
	landing := cpu("acme/one")
	landing.Kind, landing.Origin = pool.KindLanding, &pool.Origin{For: "PR-1"}
	leftWaiting := func() string {
		r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 3)
		first := r.pool.Enqueue(landing)
		name := <-r.fake.Entered
		r.tick(61 * time.Second)
		first.Wait(r.ctx)
		close(r.fake.Hold)
		r.pool.Wait()
		r.fake.Hold, r.fake.Entered = nil, nil
		return name
	}
	r = newRig(t, repoConfig())
	small := leftWaiting()
	r.open(sized())
	mine := r.send(landing)
	if sorts = r.fake.SortsRented(); !mine.OK || mine.Pod.Name == small || sorts[len(sorts)-1].RAMGB != 16 {
		t.Fatalf("a landing after the size changed: %+v, the old pod %s, rented %+v", mine, small, sorts)
	}
	cfg := sized()
	cfg.MaxPods, cfg.Dev = 6, &pool.Dev{NamePrefix: "dev-", KeepFree: 1, CapHours: 12, Image: "default-dev"}
	r = newRig(t, cfg)
	waiting := leftWaiting()
	if again := r.send(landing); !again.OK || again.Pod.Name != waiting {
		t.Fatalf("a sized landing's own waiting pod: %+v, want %s", again, waiting)
	}
	dev := cpu("acme/one")
	dev.Kind = pool.KindDev
	if got, all := r.send(dev), r.fake.SortsRented(); !got.OK || all[len(all)-1].RAMGB != 16 {
		t.Fatalf("a dev pod: %+v, rented %+v", got, all)
	}
}

func TestARentalUnderWayCountsOnlyForRequestsOfItsImage(t *testing.T) {
	r := newRig(t, repoConfig())
	r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 3)
	one, two := r.pool.Enqueue(repoIn("acme/one")), r.pool.Enqueue(repoIn("acme/two"))
	<-r.fake.Entered
	<-r.fake.Entered // a second rental: the first is not the second request's
	close(r.fake.Hold)
	a, b := one.Wait(r.ctx), two.Wait(r.ctx)
	images := []string{}
	for _, s := range r.fake.SortsRented() {
		images = append(images, s.Image)
	}
	slices.Sort(images)
	if !a.OK || !b.OK || a.Repository != "acme/one" || b.Repository != "acme/two" || !slices.Equal(images, []string{"one-img", "two-img"}) {
		t.Fatalf("%+v and %+v, images rented %v", a, b, images)
	}
}

func TestALandingTakesOverOnlyItsOwnRepositorysPodOrFailure(t *testing.T) {
	landing := func(repository string) pool.RequestIn {
		in := landingIn("PR-1")
		in.Repository = repository
		return in
	}
	// Both repositories have the default image, so only the name keeps them apart.
	r := newRig(t, repoConfig())
	r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 3)
	first := r.pool.Enqueue(landing("acme/plain"))
	orphan := <-r.fake.Entered
	r.tick(61 * time.Second)
	first.Wait(r.ctx)
	close(r.fake.Hold)
	r.pool.Wait()
	if other := r.send(landing("acme/other")); !other.OK || other.Pod.Name == orphan {
		t.Fatalf("another repository's landing: %+v (the waiting pod is %s)", other, orphan)
	}
	if mine := r.send(landing("ACME/Plain")); !mine.OK || mine.Pod.Name != orphan {
		t.Fatalf("the same repository's landing: %+v, want %s", mine, orphan)
	}

	r = newRig(t, repoConfig())
	r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 3)
	first = r.pool.Enqueue(landing("acme/one"))
	<-r.fake.Entered
	r.tick(61 * time.Second)
	first.Wait(r.ctx)
	r.fake.RentErr, r.other.RentErr = errors.New("did not start"), errors.New("did not start")
	close(r.fake.Hold)
	r.pool.Wait()
	r.fake.RentErr, r.other.RentErr = nil, nil
	if other := r.send(landing("acme/two")); !other.OK {
		t.Fatalf("another repository was told the failure: %+v", other)
	}
	if mine := r.send(landing("acme/one")); !mine.NoPod || mine.Provider == "" {
		t.Fatalf("the same repository's next request: %+v", mine)
	}
}

func TestAGrantNamesTheRepositoryOnlyWhenThePodHasItsImage(t *testing.T) {
	cfg := repoConfig()
	cfg.MaxPods, cfg.Landing = 12, nil
	cfg.Dev = &pool.Dev{NamePrefix: "dev-", KeepFree: 1, CapHours: 12, Image: "default-dev", RegistryID: "default-cred"}
	r := newRig(t, cfg)
	for _, c := range []struct {
		repository, kind, named, image, registry string
	}{
		{"", "", "", "default-img", ""},
		{"acme/unknown", "", "", "default-img", ""},
		{"ACME/one", "", "acme/one", "one-img", ""},
		{"acme/plain", "", "acme/plain", "default-img", ""},
		{"acme/one", pool.KindDev, "acme/one", "one-dev", "one-cred"},
		{"acme/two", pool.KindDev, "", "default-dev", "default-cred"}, // no dev_image: the pool's dev pod
		{"acme/plain", pool.KindDev, "acme/plain", "default-dev", ""}, // named as the default: still its own credential, none
		{"acme/one", pool.KindLanding, "acme/one", "one-img", ""},
	} {
		in := repoIn(c.repository)
		in.Kind, in.Origin = c.kind, &pool.Origin{For: "PR-1"}
		got := r.send(in)
		sorts := r.fake.SortsRented()
		s := sorts[len(sorts)-1]
		if !got.OK || got.Repository != c.named || s.Image != c.image || s.Registry != c.registry {
			t.Errorf("%q %q: grant %+v, rented %+v", c.repository, c.kind, got, s)
		}
		if mine := r.pool.Mine(r.lease(got.Lease)); mine.Repository != c.named {
			t.Errorf("%q %q: mine says %q", c.repository, c.kind, mine.Repository)
		}
	}
}

func TestARestartKeepsEachPodsImageAndAnOlderRecordIsTheDefaults(t *testing.T) {
	r := newRig(t, repoConfig())
	one, old := r.send(repoIn("acme/one")), r.send(repoIn(""))
	r.release(one.Lease)
	r.release(old.Lease)
	kv, err := r.js.KeyValue(r.ctx, pool.Bucket)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := kv.Get(r.ctx, "pod."+old.Pod.Name)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(entry.Value(), &record); err != nil || record["image"] != "default-img" || record["repository"] != nil {
		t.Fatalf("a shared pod's record holds the image it was rented from: %s, %v", entry.Value(), err)
	}
	delete(record, "image") // as an older pool saved it
	older, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kv.Put(r.ctx, "pod."+old.Pod.Name, older); err != nil {
		t.Fatal(err)
	}
	r.open(repoConfig())
	if got := r.send(repoIn("acme/unknown")); got.Pod.Name != old.Pod.Name {
		t.Errorf("the default pod after a restart: %+v", got)
	}
	if got := r.send(repoIn("acme/one")); got.Pod.Name != one.Pod.Name || got.Repository != "acme/one" || r.fake.Rented() != 2 {
		t.Errorf("the repository's pod after a restart: %+v", got)
	}
}

// A repository's registry_id is rented with its image from a provider that can carry it, and a pod rented under another
// credential, or none, is never granted: neither an idle one nor a landing's waiting one.
func TestAnImagesCredentialIsRentedAndNoPodOfAnotherIsGranted(t *testing.T) {
	with := func(credential string) pool.Config {
		c := repoConfig()
		c.MaxPods, c.Repositories[1].RegistryID = 12, credential
		return c
	}
	landing := repoIn("acme/two")
	landing.Kind, landing.Origin = pool.KindLanding, &pool.Origin{For: "PR-1"}
	r := newRig(t, with("c1"))
	rented := func() string {
		sorts := r.fake.SortsRented()
		return sorts[len(sorts)-1].Registry
	}
	old := r.send(repoIn("acme/two"))
	r.release(old.Lease)
	for _, credential := range []string{"c2", ""} {
		r.open(with(credential))
		got := r.send(repoIn("acme/two"))
		if !got.OK || got.Pod.Name == old.Pod.Name || rented() != credential {
			t.Errorf("under %q: %+v, rented with %q; the pod of c1 is %s", credential, got, rented(), old.Pod.Name)
		}
	}
	r.open(with("c1"))
	if got := r.send(repoIn("acme/two")); !got.OK || got.Pod.Name != old.Pod.Name {
		t.Errorf("under its own credential again: %+v, want %s", got, old.Pod.Name)
	}

	r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 3)
	first := r.pool.Enqueue(landing)
	waiting := <-r.fake.Entered
	r.tick(61 * time.Second)
	first.Wait(r.ctx)
	close(r.fake.Hold)
	r.pool.Wait()
	r.fake.Hold, r.fake.Entered = nil, nil
	r.open(with("c2"))
	if got := r.send(landing); !got.OK || got.Pod.Name == waiting || rented() != "c2" {
		t.Errorf("a landing after the credential changed: %+v, rented with %q; the old pod is %s", got, rented(), waiting)
	}

	// A pod rented with no credential is not granted once the key is set.
	r = newRig(t, with(""))
	bare := r.send(repoIn("acme/two"))
	r.release(bare.Lease)
	r.open(with("c1"))
	if got := r.send(repoIn("acme/two")); !got.OK || got.Pod.Name == bare.Pod.Name || rented() != "c1" {
		t.Errorf("after the key was set: %+v, rented with %q; the bare pod is %s", got, rented(), bare.Pod.Name)
	}

	// The fake that cannot carry a credential is tried first: it rents the public repository's pod and is never asked for
	// the private one's. With no other provider, nothing is rented.
	r = newRig(t, with("c1"))
	r.fake.NoDev = true
	public, private := r.send(repoIn("acme/one")), r.send(repoIn("acme/two"))
	asked, carried := r.fake.SortsRented(), r.other.SortsRented()
	if !public.OK || !private.OK || len(asked) != 1 || asked[0].Image != "one-img" || asked[0].Registry != "" ||
		len(carried) != 1 || carried[0].Image != "two-img" || carried[0].Registry != "c1" {
		t.Errorf("public %+v, private %+v; the first provider rented %+v, the second %+v", public, private, asked, carried)
	}
	r = newRig(t, with("c1"))
	r.fake.NoDev = true
	if a, b := r.send(repoIn("acme/two")), r.send(landing); !a.OK || !b.OK || r.fake.Rented() != 0 || r.other.Rented() != 2 {
		t.Errorf("%+v and %+v, rented %d and %d", a, b, r.fake.Rented(), r.other.Rented())
	}
	r = newRig(t, with("c1"))
	r.fake.NoDev, r.other.NoDev = true, true
	for _, in := range []pool.RequestIn{repoIn("acme/two"), landing} {
		if no := r.send(in); no.OK || !strings.Contains(no.Error, "no provider of this pool can rent a pod with a registry credential") {
			t.Errorf("%q: %+v", in.Kind, no)
		}
	}
	if n := r.fake.Rented() + r.other.Rented(); n != 0 {
		t.Errorf("%d pods rented", n)
	}
}

func TestReviewCPUGivesThatRepositorysReviewsACPUPodAndNeverACard(t *testing.T) {
	cfg := repoConfig()
	cfg.MaxPods, cfg.Landing = 12, nil
	cfg.Dev = &pool.Dev{NamePrefix: "dev-", KeepFree: 1, CapHours: 12, Image: "default-dev"}
	cfg.Repositories[0].ReviewCPU = true
	r := newRig(t, cfg)
	with := func(repository, kind string) pool.Reply {
		in := repoIn(repository)
		in.Kind, in.Origin = kind, &pool.Origin{For: "PR-1"}
		return r.send(in)
	}
	review, dev, landing, other := with("acme/one", ""), with("acme/one", pool.KindDev), with("acme/one", pool.KindLanding), with("acme/two", "")
	if !review.OK || !review.CPU || dev.CPU || landing.CPU || other.CPU || !dev.OK || !landing.OK || !other.OK {
		t.Fatalf("review %+v, dev %+v, landing %+v, other %+v", review, dev, landing, other)
	}
	r.fake.RentErr, r.other.RentErr = pool.ErrNoStock, pool.ErrNoStock
	rented := len(r.fake.SortsRented())
	if no := with("acme/one", ""); no.OK || !no.NoPod || !strings.Contains(no.Error, "no allowed CPU flavour is on offer") || len(r.fake.SortsRented()) != rented {
		t.Fatalf("with no CPU machine free: %+v", no)
	}
}

func TestABadRepositoryTableIsRefusedByName(t *testing.T) {
	const head = "prefix = \"pool-\"\nmax_pods = 2\nlease_minutes = 25\nidle_minutes = 5\nbackstop_minutes = 15\n"
	table := func(keys string) string {
		return head + "[[repository]]\nname = \"acme/one\"\nimage = \"img\"\n" + keys
	}
	for name, c := range map[string]struct{ text, want string }{
		"good":                 {table("dev_image = \"dev\"\ndev_registry_id = \"c\"\n"), ""},
		"twice":                {table("[[repository]]\nname = \"ACME/One\"\nimage = \"img\"\n"), `"ACME/One": is named twice`},
		"no owner":             {head + "[[repository]]\nname = \"one\"\nimage = \"img\"\n", `"one": name is not owner/name`},
		"no image":             {head + "[[repository]]\nname = \"acme/one\"\n", `"acme/one": image "" is not a container image`},
		"a bad image":          {table("dev_image = \"a b\"\n"), `"acme/one": dev_image "a b"`},
		"a credential alone":   {table("dev_registry_id = \"c\"\n"), `"acme/one": dev_registry_id needs a dev_image`},
		"review_cpu, no table": {table("review_cpu = true\n"), `"acme/one": review_cpu needs CPU pods`},
		"an unknown key":       {table("colour = \"red\"\n"), "unknown key repository.colour"},
	} {
		file := filepath.Join(t.TempDir(), "pod-pool.toml")
		if err := os.WriteFile(file, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := pool.LoadConfig(file)
		if (c.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}
