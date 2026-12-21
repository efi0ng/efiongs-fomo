package sources

import "testing"

func TestAModelsProviderIsReadFromItsName(t *testing.T) {
	for model, provider := range map[string]string{"claude-sonnet-5": "anthropic", "gpt-6.2": "openai", "o3": "openai", "gemini-3": "other", "": ""} {
		if ProviderOfModel(model) != provider {
			t.Errorf("%q is %q, not %q", model, ProviderOfModel(model), provider)
		}
	}
}
