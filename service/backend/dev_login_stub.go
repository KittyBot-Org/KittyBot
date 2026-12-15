//go:build !dev

package backend

import "net/http"

// devBuild is false outside `-tags dev` builds, which have no dev login.
const devBuild = false

// registerDevRoutes is a no-op outside `-tags dev` builds; see dev_login.go.
func (s *Server) registerDevRoutes(*http.ServeMux) {}
