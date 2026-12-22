package toolconn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	maxHTTPResponseBytes = 256 << 10 // 256 KiB response read cap
	maxToolOutputChars   = 8000
	maxErrorBodyChars    = 300
)

// HTTPToolConfig is the runtime configuration for a custom HTTP tool call.
type HTTPToolConfig struct {
	Method  string
	URL     string
	Headers map[string]string
	Timeout time.Duration
}

// ToolHTTPClient returns the bounded HTTP client used for connected tools.
// Redirects are never followed so configured headers cannot leak to another
// host and operators always see the real endpoint response.
func ToolHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// ClipRunes truncates a string to max runes.
func ClipRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func clipOutput(s string) string {
	runes := []rune(s)
	if len(runes) <= maxToolOutputChars {
		return s
	}
	return string(runes[:maxToolOutputChars]) + "… (truncated)"
}

func clipErrText(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	return msg
}

// CallHTTPTool executes a custom HTTP tool.
//
// POST sends the tool arguments as a JSON object body. GET appends the
// arguments as query parameters (scalars verbatim, nested values JSON-encoded).
// Only 2xx responses succeed, redirects are not followed and responses are
// capped so a misbehaving endpoint cannot exhaust memory or flood the model.
func CallHTTPTool(ctx context.Context, cfg HTTPToolConfig, args map[string]any) (string, error) {
	method, err := ValidateMethod(cfg.Method)
	if err != nil {
		return "", err
	}
	target, err := ValidateURL(cfg.URL)
	if err != nil {
		return "", err
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultHTTPTimeoutMS * time.Millisecond
	}
	if timeout < MinHTTPTimeoutMS*time.Millisecond {
		timeout = MinHTTPTimeoutMS * time.Millisecond
	}
	if timeout > MaxHTTPTimeoutMS*time.Millisecond {
		timeout = MaxHTTPTimeoutMS * time.Millisecond
	}
	if args == nil {
		args = map[string]any{}
	}

	var body io.Reader
	switch method {
	case http.MethodGet:
		if len(args) > 0 {
			parsed, perr := url.Parse(target)
			if perr != nil {
				return "", errors.New("invalid URL")
			}
			query := parsed.Query()
			keys := make([]string, 0, len(args))
			for key := range args {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if strings.TrimSpace(key) == "" {
					continue
				}
				value := args[key]
				if value == nil {
					continue
				}
				switch typed := value.(type) {
				case string:
					query.Set(key, typed)
				case bool, float64, json.Number:
					query.Set(key, fmt.Sprint(typed))
				default:
					raw, merr := json.Marshal(typed)
					if merr != nil {
						return "", fmt.Errorf("argument %q could not be encoded", key)
					}
					query.Set(key, string(raw))
				}
			}
			parsed.RawQuery = query.Encode()
			target = parsed.String()
		}
	default:
		raw, merr := json.Marshal(args)
		if merr != nil {
			return "", errors.New("tool arguments could not be encoded as JSON")
		}
		body = bytes.NewReader(raw)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, target, body)
	if err != nil {
		return "", errors.New("could not build the request")
	}
	for name, value := range cfg.Headers {
		req.Header.Set(name, value)
	}
	if method == http.MethodPost && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.5")
	}

	client := ToolHTTPClient(timeout)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("HTTP request failed: %s", clipErrText(err))
	}
	defer resp.Body.Close()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBytes+1))
	if rerr != nil {
		return "", fmt.Errorf("reading the response failed: %s", clipErrText(rerr))
	}
	truncated := len(raw) > maxHTTPResponseBytes
	if truncated {
		raw = raw[:maxHTTPResponseBytes]
	}
	text := strings.TrimSpace(string(raw))
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if location := strings.TrimSpace(resp.Header.Get("Location")); location != "" {
			return "", fmt.Errorf("HTTP %d redirect to %s was not followed; use the final URL", resp.StatusCode, ClipRunes(location, 200))
		}
		return "", fmt.Errorf("HTTP %d redirect was not followed; use the final URL", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if text == "" {
			return "", fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, ClipRunes(text, maxErrorBodyChars))
	}
	if text == "" {
		text = "(empty response)"
	}
	if truncated {
		text += "\n…(response truncated)"
	}
	return clipOutput(text), nil
}
