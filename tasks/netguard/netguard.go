package netguard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// EnvAllowedHTTPHosts configures a comma-separated host allowlist for outbound task HTTP calls.
	// Example: ALLOWED_HTTP_HOSTS="api.openai.com,*.slack.com,hooks.example.com"
	EnvAllowedHTTPHosts = "ALLOWED_HTTP_HOSTS"

	// DefaultMaxResponseBytes limits outbound HTTP response bodies read into memory (10 MB).
	DefaultMaxResponseBytes int64 = 10 << 20

	// DefaultMaxRedirects limits HTTP redirect hops followed by SafeClient.
	DefaultMaxRedirects = 5
)

// ErrBlockedRequest is returned when an outbound HTTP request violates SSRF security policy.
var ErrBlockedRequest = errors.New("outbound request blocked by SSRF policy")

// alwaysBlockedPrefixes contains cloud metadata and link-local ranges blocked even if AllowPrivateNetworks is true.
var alwaysBlockedPrefixes = mustParsePrefixes(
	"169.254.0.0/16",    // IPv4 link-local (includes GCP/AWS/Azure IMDS 169.254.169.254 & ECS 169.254.170.2)
	"168.63.129.16/32",  // Azure WireServer / metadata endpoint
	"fe80::/10",         // IPv6 link-local
	"fd00:ec2::254/128", // AWS IPv6 IMDS
)

// nat64WellKnownPrefix identifies RFC 6052 well-known NAT64 IPv6 addresses embedding an IPv4 address.
var nat64WellKnownPrefix = netip.MustParsePrefix("64:ff9b::/96")

// privateAndSpecialPrefixes contains non-public IP ranges blocked by default.
var privateAndSpecialPrefixes = mustParsePrefixes(
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10", // CGNAT / RFC 6598 (also includes Alibaba Cloud metadata 100.100.100.200)
	"127.0.0.0/8",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4", // Multicast
	"240.0.0.0/4", // Reserved
	"::/128",
	"::1/128",
	"64:ff9b::/96",   // NAT64 well-known prefix (RFC 6052)
	"64:ff9b:1::/48", // NAT64 local-use prefix (RFC 8215)
	"fc00::/7",
	"ff00::/8",
	"2001:db8::/32",
)

var blockedHostnames = map[string]struct{}{
	"metadata.google.internal": {},
	"metadata.goog":            {},
	"metadata":                 {},
	"instance-data":            {},
	"localhost":                {},
	"ip6-localhost":            {},
	"ip6-loopback":             {},
}

var blockedHostnameSuffixes = []string{
	".metadata.google.internal",
	".metadata.goog",
	".localhost",
}

// blockedHeaders lists cloud metadata request headers that must never be sent by workflow tasks.
var blockedHeaders = map[string]struct{}{
	"metadata-flavor":                      {},
	"x-google-metadata-request":            {},
	"x-aws-ec2-metadata-token":             {},
	"x-aws-ec2-metadata-token-ttl-seconds": {},
	"metadata":                             {},
}

func mustParsePrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		out = append(out, netip.MustParsePrefix(c))
	}
	return out
}

// Policy defines outbound HTTP SSRF validation rules.
type Policy struct {
	AllowedHosts         []string
	AllowPrivateNetworks bool
	RequireHTTPS         bool
	MaxRedirects         int
	useEnvAllowlist      bool
}

// Option configures a Policy.
type Option func(*Policy)

// WithAllowedHosts restricts outbound requests to the specified hostnames (exact or "*.suffix" / ".suffix").
func WithAllowedHosts(hosts ...string) Option {
	return func(p *Policy) {
		p.AllowedHosts = append([]string(nil), normalizeHosts(hosts)...)
	}
}

// WithAllowPrivateNetworks permits RFC1918/loopback destinations when explicitly required.
// Cloud metadata IPs, link-local ranges, metadata hostnames, and metadata headers remain unconditionally blocked.
func WithAllowPrivateNetworks(allow bool) Option {
	return func(p *Policy) {
		p.AllowPrivateNetworks = allow
	}
}

// WithRequireHTTPS blocks non-HTTPS outbound URLs.
func WithRequireHTTPS(require bool) Option {
	return func(p *Policy) {
		p.RequireHTTPS = require
	}
}

// WithMaxRedirects sets the maximum redirect hops allowed (0 disables redirects).
func WithMaxRedirects(n int) Option {
	return func(p *Policy) {
		if n < 0 {
			n = 0
		}
		p.MaxRedirects = n
	}
}

// NewPolicy constructs a Policy with secure defaults (block metadata + private/loopback IPs, max 5 redirects).
func NewPolicy(opts ...Option) *Policy {
	p := &Policy{
		MaxRedirects: DefaultMaxRedirects,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// NewSafeClient returns an *http.Client hardened against SSRF via pre-request URL/header validation,
// redirect re-validation, and TCP dial-time IP checks (defeating DNS rebinding and IP encoding bypasses).
func NewSafeClient(timeout time.Duration, opts ...Option) *http.Client {
	return buildClient(timeout, NewPolicy(opts...))
}

// NewSafeClientFromEnv returns an *http.Client with secure defaults that additionally enforces
// the comma-separated ALLOWED_HTTP_HOSTS environment variable dynamically on each request.
func NewSafeClientFromEnv(timeout time.Duration) *http.Client {
	p := NewPolicy()
	p.useEnvAllowlist = true
	return buildClient(timeout, p)
}

func buildClient(timeout time.Duration, policy *Policy) *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   policy.DialControl,
	}

	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: &guardedRoundTripper{base: transport, policy: policy},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > policy.MaxRedirects {
				return fmt.Errorf("%w: too many redirects (%d)", ErrBlockedRequest, len(via))
			}
			return policy.ValidateRequest(req)
		},
	}
}

type guardedRoundTripper struct {
	base   http.RoundTripper
	policy *Policy
}

func (g *guardedRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := g.policy.ValidateRequest(req); err != nil {
		return nil, err
	}
	return g.base.RoundTrip(req)
}

// ValidateRequest checks URL scheme, host, obfuscated IP encodings, allowlist, and blocked metadata headers.
func (p *Policy) ValidateRequest(req *http.Request) error {
	if req == nil || req.URL == nil {
		return fmt.Errorf("%w: missing request URL", ErrBlockedRequest)
	}
	for headerName := range req.Header {
		if _, blocked := blockedHeaders[strings.ToLower(strings.TrimSpace(headerName))]; blocked {
			return fmt.Errorf("%w: header %q is not allowed", ErrBlockedRequest, headerName)
		}
	}
	return p.ValidateURL(req.URL)
}

// ValidateURL validates scheme, hostname, literal/obfuscated IP address, and optional host allowlist.
func (p *Policy) ValidateURL(u *url.URL) error {
	if u == nil {
		return fmt.Errorf("%w: nil URL", ErrBlockedRequest)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if p.RequireHTTPS {
		if scheme != "https" {
			return fmt.Errorf("%w: scheme %q is not allowed (https required)", ErrBlockedRequest, u.Scheme)
		}
	} else if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: scheme %q is not allowed (expected http or https)", ErrBlockedRequest, u.Scheme)
	}

	host := normalizeHost(u.Hostname())
	if host == "" {
		return fmt.Errorf("%w: empty hostname", ErrBlockedRequest)
	}

	// Reject blocked cloud metadata and loopback hostnames.
	if isBlockedHostname(host, p.AllowPrivateNetworks) {
		return fmt.Errorf("%w: host %q is blocked", ErrBlockedRequest, host)
	}

	// Reject standard literal IP addresses (including IPv4-mapped IPv6).
	if addr, err := netip.ParseAddr(host); err == nil {
		if err := p.ValidateAddr(addr); err != nil {
			return fmt.Errorf("%w: host %q: %w", ErrBlockedRequest, host, err)
		}
	} else if isObfuscatedIPv4(host) {
		// Reject integer (2852039166), hex (0xa9fea9fe), or octal (0251.0376.0251.0376) IPv4 forms.
		return fmt.Errorf("%w: obfuscated IPv4 host %q is not allowed", ErrBlockedRequest, host)
	}

	// Enforce optional host allowlist.
	allowlist := p.effectiveAllowedHosts()
	if len(allowlist) > 0 && !matchesAllowlist(host, allowlist) {
		return fmt.Errorf("%w: host %q is not in allowed hosts list", ErrBlockedRequest, host)
	}

	return nil
}

// DialControl is a net.Dialer.Control hook executed after DNS resolution and before TCP connect().
// This defends against DNS rebinding, redirect targets, and alternate IP encodings.
func (p *Policy) DialControl(_ string, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: invalid dial address %q: %w", ErrBlockedRequest, address, err)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("%w: unresolved dial IP %q: %w", ErrBlockedRequest, host, err)
	}
	if err := p.ValidateAddr(addr); err != nil {
		return fmt.Errorf("%w: resolved IP %s blocked: %w", ErrBlockedRequest, addr.Unmap().String(), err)
	}
	return nil
}

// ValidateAddr returns an error if ip is a cloud metadata, link-local, or (by default) non-public address.
func (p *Policy) ValidateAddr(ip netip.Addr) error {
	if !ip.IsValid() {
		return errors.New("invalid IP address")
	}
	ip = ip.Unmap()

	// Always block cloud metadata and link-local ranges regardless of AllowPrivateNetworks.
	for _, prefix := range alwaysBlockedPrefixes {
		if prefix.Contains(ip) {
			return fmt.Errorf("link-local/metadata range %s", prefix)
		}
	}
	if ip.Is6() && nat64WellKnownPrefix.Contains(ip) {
		b := ip.As16()
		embedded := netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]})
		for _, prefix := range alwaysBlockedPrefixes {
			if prefix.Contains(embedded) {
				return fmt.Errorf("NAT64 embedded metadata/link-local range %s", prefix)
			}
		}
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() {
		return errors.New("link-local address")
	}

	if p.AllowPrivateNetworks {
		return nil
	}

	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsMulticast() || ip.IsUnspecified() {
		return errors.New("non-public IP address")
	}
	for _, prefix := range privateAndSpecialPrefixes {
		if prefix.Contains(ip) {
			return fmt.Errorf("restricted range %s", prefix)
		}
	}
	return nil
}

// ReadBodyLimited reads up to maxBytes from r (defaulting to DefaultMaxResponseBytes when <= 0).
// Returns an error if the stream exceeds maxBytes.
func ReadBodyLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("response body exceeded limit of %d bytes", maxBytes)
	}
	return data, nil
}

// DialContext dials network/addr using a net.Dialer configured with this Policy's DialControl hook.
func (p *Policy) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   p.DialControl,
	}
	return d.DialContext(ctx, network, addr)
}

func (p *Policy) effectiveAllowedHosts() []string {
	if !p.useEnvAllowlist {
		return p.AllowedHosts
	}
	raw := strings.TrimSpace(os.Getenv(EnvAllowedHTTPHosts))
	if raw == "" {
		return p.AllowedHosts
	}
	parts := strings.Split(raw, ",")
	combined := make([]string, 0, len(p.AllowedHosts)+len(parts))
	combined = append(combined, p.AllowedHosts...)
	combined = append(combined, normalizeHosts(parts)...)
	return combined
}

func normalizeHosts(hosts []string) []string {
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		nh := normalizeHost(h)
		if nh != "" {
			out = append(out, nh)
		}
	}
	return out
}

func normalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = strings.TrimSuffix(h, ".")
	return h
}

func isBlockedHostname(host string, allowLoopback bool) bool {
	if host == "localhost" || host == "ip6-localhost" || host == "ip6-loopback" || strings.HasSuffix(host, ".localhost") {
		return !allowLoopback
	}
	if _, ok := blockedHostnames[host]; ok {
		return true
	}
	for _, suffix := range blockedHostnameSuffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func matchesAllowlist(host string, allowlist []string) bool {
	for _, entry := range allowlist {
		switch {
		case strings.HasPrefix(entry, "*."):
			suffix := entry[1:] // ".example.com"
			if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
				return true
			}
		case strings.HasPrefix(entry, "."):
			if strings.HasSuffix(host, entry) && len(host) > len(entry) {
				return true
			}
		default:
			if host == entry {
				return true
			}
		}
	}
	return false
}

// isObfuscatedIPv4 detects single-integer (e.g. 2852039166), hex (0xa9fea9fe),
// or dotted octal/hex IPv4 representations that bypass naive netip.ParseAddr checks.
func isObfuscatedIPv4(host string) bool {
	if host == "" {
		return false
	}
	// Single numeric/hex token (e.g. "2852039166", "0xa9fea9fe", "025177524776").
	if isNumericOrHexToken(host) {
		return true
	}
	// Dotted 2-4 part numeric/hex/octal representation (e.g. "0251.0376.0251.0376", "169.254.0xa9fe").
	parts := strings.Split(host, ".")
	if len(parts) >= 2 && len(parts) <= 4 {
		allNum := true
		for _, part := range parts {
			if !isNumericOrHexToken(part) {
				allNum = false
				break
			}
		}
		if allNum {
			return true
		}
	}
	return false
}

func isNumericOrHexToken(s string) bool {
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "0x") {
		_, err := strconv.ParseUint(s[2:], 16, 64)
		return err == nil
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}
