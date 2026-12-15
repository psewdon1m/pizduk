package scenarios

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"pizduk/internal/core"
)

func TestServiceStatusChecksReleaseWithoutFetchingInstaller(t *testing.T) {
	for _, tc := range []struct {
		installed, latest, status string
		available                 bool
	}{
		{"1.9.9", "1.10.0", "available", true},
		{"1.10.0", "1.10.0", "up_to_date", false},
		{"2.0.0", "1.10.0", "ahead_of_channel", false},
		{"1.9.9", "broken", "unknown", false},
	} {
		t.Run(tc.status, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/manifest.json" {
					t.Errorf("unexpected release request: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				fmt.Fprintf(w, `{"schema_version":1,"product":"pizduk","version":%q,"repository":{"url":"https://example.org/pizduk","path":"."},"installer":{"url":"/install.sh","sha256":"00"}}`, tc.latest)
			}))
			defer server.Close()
			t.Setenv("PIZDUK_MANIFEST_URL", server.URL+"/manifest.json")
			env := testEnvironment(t)
			env.Version = tc.installed
			result := core.Execute(context.Background(), NewRegistry(env.Version, env.ProtocolVersion, env.BuildID), env, core.Request{Action: "meta.status"})
			if result.Status != core.StatusSuccess || result.Changed || result.Data["version"] != tc.installed || result.Data["runtime_status"] != "ready" || result.Data["update_status"] != tc.status {
				t.Fatalf("unexpected service status: %#v", result)
			}
			if tc.status == "unknown" {
				if result.Data["update_error"] == nil || result.Data["update_available"] != nil {
					t.Fatalf("invalid manifest version was treated as comparable: %#v", result.Data)
				}
			} else if result.Data["latest_version"] != tc.latest || result.Data["update_available"] != tc.available {
				t.Fatalf("unexpected update check: %#v", result.Data)
			}
		})
	}
}

func TestServiceStatusKeepsLocalDetailsWhenReleaseChannelFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	t.Setenv("PIZDUK_MANIFEST_URL", server.URL)
	env := testEnvironment(t)
	env.ConfigDir = filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(env.ConfigDir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := core.Context{Context: context.Background(), Env: env}
	result := serviceStatus(ctx, core.Request{}, nil)
	if result.Status != core.StatusSuccess || result.Changed || result.Data["build"] != env.BuildID ||
		result.Data["runtime_status"] != "degraded" || result.Data["runtime_issues"] == nil ||
		result.Data["update_status"] != "unknown" || result.Data["update_error"] != "release download returned HTTP 503" {
		t.Fatalf("unexpected degraded status: %#v", result)
	}
}
