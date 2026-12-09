package bridge

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// A Claude Code headersHelper: a shell command run at connect time whose JSON object of
// strings becomes request headers, overriding static headers of the same name.
func TestProxyConnectsWithHeadersFromHeadersHelper(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fixture := newClaudeStyleSSEFixture(t, "Bearer secret-token")
	defer fixture.Close()

	proxy := newProxyServer(slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := proxy.connectChildren(ctx, []ScopedServer{{
		Name:  "secret",
		Scope: "user",
		Config: MCPServerConfig{
			Type:          "sse",
			URL:           fixture.URL + "/sse",
			Headers:       map[string]string{"authorization": "Bearer stale-token"},
			HeadersHelper: `printf '{"Authorization":"Bearer %s-token"}' "$CLAUDE_CODE_MCP_SERVER_NAME"`,
		},
	}}); err != nil {
		t.Fatal(err)
	}
	defer proxy.close()

	if got := fixture.AuthenticatedRequests(); got < 1 {
		t.Fatalf("authenticated requests = %d, want the helper's header on the connection", got)
	}
}

func TestHeadersHelperFailureNeverQuotesItsOutput(t *testing.T) {
	cases := []struct {
		name   string
		helper string
		want   string
	}{
		{"output that is not a JSON object of strings", `printf 'Bearer leaked-secret'`, "JSON object"},
		{"a header value that is not a string", `printf '{"Authorization":7,"X":"leaked-secret"}'`, "JSON object"},
		{"a helper that exits non-zero", `printf '{"Authorization":"Bearer leaked-secret"}'; echo leaked-secret >&2; exit 3`, "exit status 3"},
		{"a helper that never finishes", `printf 'leaked-secret'; exec sleep 5`, "timed out"},
	}
	defer func(previous time.Duration) { headersHelperTimeout = previous }(headersHelperTimeout)
	headersHelperTimeout = 300 * time.Millisecond
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			fixture := newClaudeStyleSSEFixture(t, "Bearer secret-token")
			defer fixture.Close()

			proxy := newProxyServer(slog.New(slog.NewTextHandler(io.Discard, nil)))
			err := proxy.connectChildren(ctx, []ScopedServer{{
				Name:   "secret",
				Scope:  "user",
				Config: MCPServerConfig{Type: "sse", URL: fixture.URL + "/sse", HeadersHelper: tc.helper},
			}})
			defer proxy.close()
			if err == nil {
				t.Fatal("connected although the headersHelper failed")
			}
			if !strings.Contains(err.Error(), "headersHelper") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to name the headersHelper and %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "leaked-secret") {
				t.Fatalf("error quotes the helper's output: %q", err)
			}
		})
	}
}
