PATCH

The model check no longer calls a model wrong when the harness has no login for its provider: it warns once per harness and provider that those models are not checked because the harness lists none for that provider (not logged in), and an empty listing says the harness is not logged in to any provider.
