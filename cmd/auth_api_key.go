package cmd

import (
	"fmt"
	"strings"
)

// noAPIKeyNote goes in the help of commands the server refuses to every API
// key: nothing that mints credentials or changes who may do what is open to one.
const noAPIKeyNote = "Current Nudgebee servers refuse this to API keys, which is how nbctl signs in; use the web app instead."

// explainAPIKeyRefusal replaces the server's advice to add a scope to the
// token, which cannot help for these actions.
func explainAPIKeyRefusal(err error) error {
	if err == nil || !strings.Contains(err.Error(), "scopes do not allow '") {
		return err
	}
	return fmt.Errorf("the server does not allow this with an API key, whatever its scopes; use the Nudgebee web app instead: %w", err)
}
