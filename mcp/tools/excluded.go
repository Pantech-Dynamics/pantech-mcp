package tools

import (
	"regexp"
	"strings"
)

// excludedRoutes return or take secrets (kubeconfig, volume key credential,
// console, Kubernetes manifests read or applied, which may hold Kubernetes
// secrets (a Kubernetes move's transformed manifests too), database passwords,
// webhook signing secrets, object storage S3 access key secrets) or act on the
// caller's own key or money, a function key's secret, a one-click app's
// generated admin password, and function call logs,
// which hold whatever the customer's code printed. Temporary SSH
// access is allowed: a grant holds only a host, a port and an expiry, and the
// user logs in with their own key. No tool may call them: TestNoExcludedRoutes
// checks every tool's routes and the end-to-end test every request made.
var excludedRoutes = []*regexp.Regexp{
	regexp.MustCompile(`/kubeconfig$`),
	regexp.MustCompile(`/volume-key-credential$`),
	regexp.MustCompile(`/instances/[^/]+/console$`),
	regexp.MustCompile(`/live-manifests$`),
	regexp.MustCompile(`/apply-manifest$`),
	regexp.MustCompile(`^/kubernetes-moves/[^/]+/manifests$`),
	regexp.MustCompile(`/password$`),
	regexp.MustCompile(`/reset-password$`),
	regexp.MustCompile(`^POST /webhooks$`),
	regexp.MustCompile(`^POST /object-storage/keys$`),
	regexp.MustCompile(`/rotate-secret$`),
	regexp.MustCompile(`/billing/credit/purchases`),
	regexp.MustCompile(`/me$`), // DELETE /me revokes the caller's key; GET /me is allowed below
	// A new function key's answer is the key itself.
	regexp.MustCompile(`^POST /functions/[^/]+/keys$`),
	// Call logs: whatever the code printed, secrets included. Invoking (POST) is allowed.
	regexp.MustCompile(`^GET /functions/[^/]+/invocations`),
	// A one-click app's generated administrator password: the user reads it
	// once in the console, and an AI app's key is refused anyway.
	regexp.MustCompile(`/app/credentials$`),
}

// ExcludedRoute reports whether "METHOD /path" is a route no tool may call.
func ExcludedRoute(route string) bool {
	if route == "GET /me" {
		return false
	}
	_, path, _ := strings.Cut(route, " ")
	for _, re := range excludedRoutes {
		if re.MatchString(route) || re.MatchString(path) {
			return true
		}
	}
	return false
}
