package sources

import (
	"context"
	"fmt"

	pv "github.com/efi0ng/efiongs-fomo/internal/provider"
	"github.com/efi0ng/efiongs-fomo/internal/provider/rest"
	"github.com/efi0ng/efiongs-fomo/internal/provider/runpod"
	"github.com/efi0ng/efiongs-fomo/internal/provider/vast"
)

// providerAPI is the provider's calls under one account key.
func (d ProviderDeps) providerAPI(provider, key string) pv.API {
	var c *rest.Client
	var api pv.API
	switch provider {
	case "runpod":
		a := runpod.New(runpod.BaseURL, key)
		c, api = a.Rest(), a
	default:
		a := vast.New(vast.BaseURL, key)
		c, api = a.Rest(), a
	}
	if d.HTTP != nil {
		c.HTTP = d.HTTP
	}
	if d.Wait != nil {
		c.Wait = d.Wait
	}
	return api
}

// RemoveMachine removes one rented machine of the Factory's. It looks the machine up again under each of the account's keys, and removes it
// only when its name begins as a listed project's pods do (d.Pods): any other machine, and a machine that is no longer listed, is left alone
// and the answer says so (removed is false). It returns what to tell; err is a provider that could not be asked.
func RemoveMachine(ctx context.Context, d ProviderDeps, provider, id string) (text string, removed bool, err error) {
	p, known := providers[provider]
	if !known {
		return "", false, fmt.Errorf("%q is not a provider", provider)
	}
	keys, err := d.keys(provider)
	if err != nil {
		return "", false, err
	}
	foreign := false
	for _, key := range keys {
		api := d.providerAPI(provider, key)
		listed, err := api.List(ctx)
		if err != nil {
			return "", false, err
		}
		for _, l := range listed {
			if l.ID != id {
				continue
			}
			if _, ours := d.Pods.Of(l.Name); !ours {
				foreign = true
				continue
			}
			if err := api.Remove(ctx, id); err != nil {
				return "", false, err
			}
			return fmt.Sprintf("Removed the %s machine %s.", p.label, id), true, nil
		}
	}
	if foreign {
		return fmt.Sprintf("The %s machine %s is not one of the Factory's (its name does not begin as a listed project's pods do), so nothing was removed.", p.label, id), false, nil
	}
	return fmt.Sprintf("The %s machine %s is not listed any more, so nothing was removed.", p.label, id), false, nil
}
