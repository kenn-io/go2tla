package t3code_test

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

// Does an embed request wait on another request's network call to T3 Code once
// a valid session is cached? Every proxied HTTP request and WebSocket upgrade
// asks the client for a session.
func TestEnsureSessionLock(t *testing.T) {
	const file = "internal/t3code/client.go"
	network := []string{"NetStart", "NetEnd"}

	// The first cut revalidated the cached session over the network while
	// holding the client lock, so a concurrent embed request waited on it.
	t.Run("before", func(t *testing.T) {
		m := modelcheck.Model{
			File: forgeFile(t, before, file), Function: "ensureSessionForHome",
			Actors: []string{"First", "Second"},
			Calls: map[string][]string{
				"c.mu.Lock":              {"Request", "Acquire"},
				"c.mu.Unlock":            {"Release"},
				"c.fetchDescriptor":      network,
				"c.validateSession":      network,
				"c.pairToken":            network,
				"c.exchangePairingToken": network,
			},
			// The default T3 home is running and the cached cookie is valid.
			Conditions: map[string]string{
				"err != nil":                            "FALSE",
				"forceRePair":                           "FALSE",
				`homeOverride == ""`:                    "TRUE",
				"c.session == nil":                      "FALSE",
				"s != nil":                              "TRUE",
				"s.Origin == state.Origin":              "TRUE",
				"s.EnvironmentID == desc.EnvironmentID": "TRUE",
				`s.CookieName != ""`:                    "TRUE",
				`s.CookieValue != ""`:                   "TRUE",
				"err == nil && valid":                   "TRUE",
			},
		}
		failure := violation(t, m, "SessionLock.tla", "NoWaitBehindNetwork")
		if last := failure.Steps[len(failure.Steps)-1]; !strings.Contains(last, "/ NetStart") {
			t.Fatalf("expected the counterexample to end with the lock holder calling T3, got %s", last)
		}
	})

	// The fix returns a session cached for the same running server after a
	// file-only check. Revalidation and pairing moved to revalidateOrPair,
	// which takes the lock and then calls T3.
	t.Run("after", func(t *testing.T) {
		const sameServer = "state, err := c.readState(c.Home()); err == nil && state.Origin == cached.Origin && state.PID == cached.PID"
		m := modelcheck.Model{
			File: forgeFile(t, after, file), Function: "EnsureSession",
			Actors: []string{"First", "Second"},
			Calls: map[string][]string{
				"c.mu.Lock":          {"Request", "Acquire"},
				"c.mu.Unlock":        {"Release"},
				"c.revalidateOrPair": {"Request", "Acquire", "NetStart", "NetEnd", "Release"},
			},
			Conditions: map[string]string{
				"forceRePair":      "FALSE",
				"c.session == nil": "FALSE",
				"cached != nil":    "TRUE",
				sameServer:         "TRUE",
			},
		}
		modelcheck.Verify(t, m, "SessionLock.tla")

		// Control: when the server restarted, callers revalidate under the
		// lock and wait again.
		m.Conditions[sameServer] = "FALSE"
		violation(t, m, "SessionLock.tla", "NoWaitBehindNetwork")
	})
}
