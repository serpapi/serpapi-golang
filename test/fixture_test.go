package serpapi

import (
	"os"
)

func getApiKey() string {
	return os.Getenv("SERPAPI_KEY")
}

// shoulSkip reports whether a test that calls serpapi.com must skip.
// Every such test skips without SERPAPI_KEY, even one that sends an invalid
// key on purpose, so a run without the key is fully offline. CI relies on
// this: only its latest-Go job gets the key.
func shoulSkip() bool {
	return getApiKey() == ""
}
