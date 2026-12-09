package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// headersHelperTimeout is Claude Code's limit for an MCP headersHelper; a var so tests can shorten it.
var headersHelperTimeout = 10 * time.Second

// withHelperHeaders runs cfg.HeadersHelper the way Claude Code does: in a shell at connect time,
// with CLAUDE_CODE_MCP_SERVER_NAME and CLAUDE_CODE_MCP_SERVER_URL set. Its JSON object of string
// values is laid over the static headers, replacing any of the same name. The output carries
// credentials, so no error quotes it, nor the helper's stderr.
func withHelperHeaders(ctx context.Context, server ScopedServer, cfg MCPServerConfig) (map[string]string, error) {
	if cfg.HeadersHelper == "" {
		return cfg.Headers, nil
	}
	ctx, cancel := context.WithTimeout(ctx, headersHelperTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", cfg.HeadersHelper)
	cmd.Env = append(buildChildEnv(server), "CLAUDE_CODE_MCP_SERVER_NAME="+server.Name, "CLAUDE_CODE_MCP_SERVER_URL="+cfg.URL)
	cmd.Dir = server.WorkDir
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("headersHelper timed out after %s", headersHelperTimeout)
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return nil, fmt.Errorf("headersHelper failed: exit status %d", exitErr.ExitCode())
	}
	if err != nil {
		return nil, fmt.Errorf("headersHelper could not run: %w", err)
	}
	var dynamic map[string]string
	if err := json.Unmarshal(out, &dynamic); err != nil || dynamic == nil {
		return nil, errors.New("headersHelper did not print a JSON object of string values")
	}
	headers := make(map[string]string, len(cfg.Headers)+len(dynamic))
	for name, value := range cfg.Headers {
		headers[name] = value
	}
	for name, value := range dynamic {
		for static := range headers {
			if strings.EqualFold(static, name) {
				delete(headers, static)
			}
		}
		headers[name] = value
	}
	return headers, nil
}
