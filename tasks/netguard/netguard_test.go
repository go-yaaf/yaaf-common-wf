package netguard

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateRequestBlocksMetadataAndPrivateTargets(t *testing.T) {
	policy := NewPolicy()

	blockedURLs := []string{
		"http://169.254.169.254/computeMetadata/v1/instance/service-accounts/default/token",
		"http://169.254.169.254/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://metadata.google.internal./computeMetadata/v1/",
		"http://sub.metadata.google.internal/",
		"http://metadata.goog/computeMetadata/v1/",
		"http://metadata/",
		"http://instance-data/",
		"http://169.254.170.2/v2/credentials",
		"http://168.63.129.16/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/computeMetadata/v1/",
		"http://2852039166/computeMetadata/v1/",
		"http://0xa9fea9fe/computeMetadata/v1/",
		"http://0251.0376.0251.0376/computeMetadata/v1/",
		"http://localhost:8080/health",
		"http://sub.localhost/secret",
		"http://127.0.0.1:8080/api",
		"http://[::1]:8080/api",
		"http://10.0.0.1/internal",
		"http://172.16.5.4/internal",
		"http://192.168.1.10/router",
		"http://100.100.100.200/latest/meta-data/",
		"http://0.0.0.0/",
		"file:///etc/passwd",
		"gopher://169.254.169.254:80/",
	}

	for _, raw := range blockedURLs {
		t.Run("url:"+raw, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, raw, nil)
			require.NoError(t, err)
			err = policy.ValidateRequest(req)
			require.ErrorIs(t, err, ErrBlockedRequest, "expected %s to be blocked", raw)
		})
	}

	blockedHdrs := []struct {
		key string
		val string
	}{
		{"Metadata-Flavor", "Google"},
		{"metadata-flavor", "Google"},
		{"X-Google-Metadata-Request", "True"},
		{"X-Aws-Ec2-Metadata-Token", "tok"},
		{"X-Aws-Ec2-Metadata-Token-Ttl-Seconds", "60"},
		{"Metadata", "true"},
	}

	for _, h := range blockedHdrs {
		t.Run("header:"+h.key, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, "https://api.example.com/ok", nil)
			require.NoError(t, err)
			req.Header.Set(h.key, h.val)
			err = policy.ValidateRequest(req)
			require.ErrorIs(t, err, ErrBlockedRequest, "expected header %s to be blocked", h.key)
		})
	}
}

func TestValidateAddrAndAllowPrivateNetworksStillBlocksMetadata(t *testing.T) {
	defaultPolicy := NewPolicy()
	assert.NoError(t, defaultPolicy.ValidateAddr(netip.MustParseAddr("93.184.216.34")))
	assert.NoError(t, defaultPolicy.ValidateAddr(netip.MustParseAddr("8.8.8.8")))
	assert.NoError(t, defaultPolicy.ValidateAddr(netip.MustParseAddr("2606:2800:220:1:248:1893:25c8:1946")))
	assert.Error(t, defaultPolicy.ValidateAddr(netip.MustParseAddr("169.254.169.254")))
	assert.Error(t, defaultPolicy.ValidateAddr(netip.MustParseAddr("::ffff:169.254.169.254")))
	assert.Error(t, defaultPolicy.ValidateAddr(netip.MustParseAddr("127.0.0.1")))
	assert.Error(t, defaultPolicy.ValidateAddr(netip.MustParseAddr("10.20.30.40")))

	privateAllowed := NewPolicy(WithAllowPrivateNetworks(true))
	assert.NoError(t, privateAllowed.ValidateAddr(netip.MustParseAddr("127.0.0.1")))
	assert.NoError(t, privateAllowed.ValidateAddr(netip.MustParseAddr("10.20.30.40")))
	// Metadata and link-local must STILL be blocked even with AllowPrivateNetworks=true.
	assert.Error(t, privateAllowed.ValidateAddr(netip.MustParseAddr("169.254.169.254")))
	assert.Error(t, privateAllowed.ValidateAddr(netip.MustParseAddr("169.254.170.2")))
	assert.Error(t, privateAllowed.ValidateAddr(netip.MustParseAddr("168.63.129.16")))
	assert.Error(t, privateAllowed.ValidateAddr(netip.MustParseAddr("fe80::1")))
	assert.Error(t, privateAllowed.ValidateAddr(netip.MustParseAddr("fd00:ec2::254")))

	u, err := url.Parse("http://metadata.google.internal/computeMetadata/v1/")
	require.NoError(t, err)
	assert.ErrorIs(t, privateAllowed.ValidateURL(u), ErrBlockedRequest)

	// NAT64 well-known prefix embedding metadata IPv4 must be blocked even with AllowPrivateNetworks=true.
	assert.Error(t, defaultPolicy.ValidateAddr(netip.MustParseAddr("64:ff9b::169.254.169.254")))
	assert.Error(t, privateAllowed.ValidateAddr(netip.MustParseAddr("64:ff9b::169.254.169.254")))
	nat64URL, err := url.Parse("http://[64:ff9b::169.254.169.254]/computeMetadata/v1/")
	require.NoError(t, err)
	assert.ErrorIs(t, privateAllowed.ValidateURL(nat64URL), ErrBlockedRequest)
}

func TestAllowlistAndRequireHTTPS(t *testing.T) {
	policy := NewPolicy(
		WithAllowedHosts("api.openai.com", "*.slack.com"),
		WithRequireHTTPS(true),
	)

	okURLs := []string{
		"https://api.openai.com/v1/chat/completions",
		"https://hooks.slack.com/services/T00/B00/XXX",
	}
	for _, raw := range okURLs {
		req, err := http.NewRequest(http.MethodPost, raw, nil)
		require.NoError(t, err)
		assert.NoError(t, policy.ValidateRequest(req))
	}

	deniedURLs := []string{
		"http://api.openai.com/v1/chat/completions", // http rejected
		"https://evil.example.com/exfil",            // not in allowlist
		"https://slack.com/root",                    // *.slack.com requires subdomain
		"https://evil-slack.com/services",           // suffix spoof rejected
		"https://metadata.google.internal/anything", // metadata blocked
	}
	for _, raw := range deniedURLs {
		req, err := http.NewRequest(http.MethodPost, raw, nil)
		require.NoError(t, err)
		assert.ErrorIs(t, policy.ValidateRequest(req), ErrBlockedRequest)
	}
}

func TestEnvAllowlistEnforcedDynamically(t *testing.T) {
	t.Setenv(EnvAllowedHTTPHosts, "hooks.allowed.example,*.corp.example")
	client := NewSafeClientFromEnv(5 * time.Second)

	req, err := http.NewRequest(http.MethodGet, "https://blocked.other.example/data", nil)
	require.NoError(t, err)
	_, err = client.Do(req)
	require.ErrorIs(t, err, ErrBlockedRequest)
}

func TestRedirectToMetadataBlocked(t *testing.T) {
	metaRedirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/computeMetadata/v1/instance/service-accounts/default/token", http.StatusFound)
	}))
	defer metaRedirect.Close()

	// Allow loopback only for the test server itself; metadata redirect MUST still fail.
	client := NewSafeClient(5*time.Second, WithAllowPrivateNetworks(true))
	_, err := client.Get(metaRedirect.URL)
	require.ErrorIs(t, err, ErrBlockedRequest)

	// Default client blocks loopback test server directly.
	strictClient := NewSafeClient(5 * time.Second)
	_, err = strictClient.Get(metaRedirect.URL)
	require.ErrorIs(t, err, ErrBlockedRequest)
}

func TestReadBodyLimited(t *testing.T) {
	data, err := ReadBodyLimited(bytes.NewReader([]byte("hello")), 10)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(data))

	_, err = ReadBodyLimited(bytes.NewReader(bytes.Repeat([]byte("a"), 11)), 10)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exceeded limit")
}
