package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The web tools are hardened against server-side request forgery: only public
// http(s) destinations are reachable, DNS answers are checked and the vetted
// IP is dialed directly, redirects are re-validated, proxies are ignored and
// responses are size- and time-limited.

const (
	maxFetchBytes   = 400 << 10 // 400 KiB read cap
	maxFetchChars   = 4000
	maxSearchItems  = 8
	webRequestLimit = 10 * time.Second
)

var blockedPrefixes = mustParseCIDRs([]string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
	"172.16.0.0/12", "192.0.0.0/24", "192.168.0.0/16", "198.18.0.0/15",
	"224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "fc00::/7", "fe80::/10", "ff00::/8",
})

func mustParseCIDRs(cidrs []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, raw := range cidrs {
		_, network, err := net.ParseCIDR(raw)
		if err != nil {
			panic("tools: invalid blocked CIDR " + raw)
		}
		out = append(out, network)
	}
	return out
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	for _, network := range blockedPrefixes {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

var errBlockedDestination = errors.New("requests to local or private network addresses are not allowed")

// validatePublicURL checks scheme, credentials and literal hosts before any
// request is made. Hostnames are additionally resolved and checked at dial time.
func validatePublicURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errors.New("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("only http and https URLs are supported")
	}
	if u.User != nil {
		return nil, errors.New("URLs with embedded credentials are not allowed")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return nil, errors.New("URL is missing a host")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errBlockedDestination
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return nil, errBlockedDestination
	}
	return u, nil
}

func newSafeWebClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil, // never route through environment proxies
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, errors.New("invalid destination address")
			}
			if ip := net.ParseIP(host); ip != nil {
				if isBlockedIP(ip) {
					return nil, errBlockedDestination
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("could not resolve host")
			}
			var lastErr error = errBlockedDestination
			for _, addr := range addrs {
				if isBlockedIP(addr.IP) {
					continue
				}
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(addr.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Timeout:   webRequestLimit,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("unsupported redirect scheme")
			}
			if req.URL.User != nil {
				return errors.New("redirects with embedded credentials are not allowed")
			}
			return nil
		},
	}
}

var (
	scriptStyleRe = regexp.MustCompile(`(?is)<(script|style|noscript|svg|template)[^>]*>.*?</(script|style|noscript|svg|template)>`)
	titleRe       = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	tagRe         = regexp.MustCompile(`(?s)<[^>]+>`)
	spaceRe       = regexp.MustCompile(`\s+`)
)

func htmlToText(raw string) (title, text string) {
	raw = scriptStyleRe.ReplaceAllString(raw, " ")
	if m := titleRe.FindStringSubmatch(raw); len(m) == 2 {
		title = strings.TrimSpace(spaceRe.ReplaceAllString(html.UnescapeString(tagRe.ReplaceAllString(m[1], " ")), " "))
	}
	raw = tagRe.ReplaceAllString(raw, " ")
	text = strings.TrimSpace(spaceRe.ReplaceAllString(html.UnescapeString(raw), " "))
	return title, text
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return strings.TrimSpace(string(runes[:max])) + "…"
}

func fetchURL(_ *ToolContext, args map[string]any) (string, error) {
	raw := argString(args, "url")
	if raw == "" {
		return "", errors.New("url is required")
	}
	u, err := validatePublicURL(raw)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return "", errors.New("invalid URL")
	}
	req.Header.Set("User-Agent", "moorctl-fetch/1.0 (+https://github.com/moorctl/moorctl)")
	req.Header.Set("Accept", "text/html, text/plain, application/json, application/xml, text/xml;q=0.9")
	resp, err := newSafeWebClient().Do(req)
	if err != nil {
		if errors.Is(err, errBlockedDestination) {
			return "", errBlockedDestination
		}
		return "", fmt.Errorf("fetch failed: %v", sanitizeWebError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("request returned HTTP %d", resp.StatusCode)
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]))
	if contentType != "" && !strings.HasPrefix(contentType, "text/") && contentType != "application/json" &&
		contentType != "application/xml" && contentType != "application/xhtml+xml" {
		return "", fmt.Errorf("unsupported content type: %s", contentType)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes))
	if err != nil {
		return "", errors.New("failed to read response")
	}
	page := string(body)
	title, text := "", strings.TrimSpace(spaceRe.ReplaceAllString(page, " "))
	if strings.Contains(contentType, "html") || strings.Contains(strings.ToLower(page[:min(len(page), 512)]), "<html") {
		title, text = htmlToText(page)
	}
	header := "URL: " + u.String()
	if title != "" {
		header += "\nTitle: " + title
	}
	if text == "" {
		return header + "\n\nThe page contained no readable text.", nil
	}
	return header + "\n\n" + truncateRunes(text, maxFetchChars), nil
}

// sanitizeWebError strips the full request URL from net/http errors so query
// parameters are not echoed back into model context.
func sanitizeWebError(err error) string {
	if err == nil {
		return ""
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		if urlErr.Timeout() {
			return "request timed out"
		}
		return urlErr.Err.Error()
	}
	return err.Error()
}

type ddgTopic struct {
	Text     string     `json:"Text"`
	FirstURL string     `json:"FirstURL"`
	Topics   []ddgTopic `json:"Topics"`
}

type ddgResponse struct {
	Heading       string     `json:"Heading"`
	AbstractText  string     `json:"AbstractText"`
	AbstractURL   string     `json:"AbstractURL"`
	RelatedTopics []ddgTopic `json:"RelatedTopics"`
}

func collectTopics(topics []ddgTopic, out *[]string) {
	for _, topic := range topics {
		if len(*out) >= maxSearchItems {
			return
		}
		if len(topic.Topics) > 0 {
			collectTopics(topic.Topics, out)
			continue
		}
		text := strings.TrimSpace(topic.Text)
		if text == "" {
			continue
		}
		if topic.FirstURL != "" {
			*out = append(*out, "- "+text+" ("+topic.FirstURL+")")
		} else {
			*out = append(*out, "- "+text)
		}
	}
}

func searchWeb(_ *ToolContext, args map[string]any) (string, error) {
	query := argString(args, "query")
	if query == "" {
		return "", errors.New("query is required")
	}
	if len(query) > 300 {
		query = query[:300]
	}
	endpoint := "https://api.duckduckgo.com/?q=" + url.QueryEscape(query) + "&format=json&no_html=1&skip_disambig=1"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return "", errors.New("invalid query")
	}
	req.Header.Set("User-Agent", "moorctl-search/1.0 (+https://github.com/moorctl/moorctl)")
	resp, err := newSafeWebClient().Do(req)
	if err != nil {
		if errors.Is(err, errBlockedDestination) {
			return "", errBlockedDestination
		}
		return "", fmt.Errorf("web search failed: %v", sanitizeWebError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("web search returned HTTP %d", resp.StatusCode)
	}
	var parsed ddgResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&parsed); err != nil {
		return "", errors.New("web search returned an unreadable response")
	}
	lines := []string{}
	if parsed.AbstractText != "" {
		entry := "Summary: " + parsed.AbstractText
		if parsed.AbstractURL != "" {
			entry += " (" + parsed.AbstractURL + ")"
		}
		lines = append(lines, entry)
	}
	related := []string{}
	collectTopics(parsed.RelatedTopics, &related)
	if len(related) > 0 {
		lines = append(lines, "Related:", strings.Join(related, "\n"))
	}
	if len(lines) == 0 {
		return fmt.Sprintf("No instant-answer results found for %q. Try a more specific query or fetch a known URL directly.", query), nil
	}
	prefix := "Web search results for " + fmt.Sprintf("%q", query)
	if parsed.Heading != "" {
		prefix += " — " + parsed.Heading
	}
	return truncateRunes(prefix+"\n\n"+strings.Join(lines, "\n\n"), maxFetchChars), nil
}
