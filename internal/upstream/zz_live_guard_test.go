package upstream

import (
	"errors"
	"net/http"
	"testing"
)

// requireLiveProbeResult rejects transport/auth failures even for diagnostic probes that
// intentionally send malformed requests. Such probes must not print PASS after 401/403.
func requireLiveProbeResult(t *testing.T, label string, status int, err error) {
	t.Helper()
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		t.Fatalf("%s: real account rejected with HTTP %d; stop this account's probe sequence", label, status)
	}
	if status == 0 && err != nil {
		t.Fatalf("%s: transport/refresh failure before a valid response: %v", label, err)
	}
	var ue *Error
	if errors.As(err, &ue) && (ue.Status == http.StatusUnauthorized || ue.Status == http.StatusForbidden) {
		t.Fatalf("%s: real account rejected with HTTP %d; stop this account's probe sequence", label, ue.Status)
	}
	if status == 0 {
		t.Fatalf("%s: no HTTP response", label)
	}
}
