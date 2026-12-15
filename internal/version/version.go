// Package version says which build is running. The image sets it through the environment instead of the linker: the
// Docker workflow deploys a service when its binary changed, and a commit in the binary would change it every time.
package version

import "os"

var (
	// Version is the branch or tag the image was built from, dev without one.
	Version = env("KITTYBOT_VERSION", "dev")
	// Commit is the commit the image was built from, which is the last one that changed the service.
	Commit = env("KITTYBOT_COMMIT", "unknown")
)

func env(name string, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
