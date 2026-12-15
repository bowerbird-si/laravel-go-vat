package vat

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Disallow live external hosts in test source and block all non-loopback
// outbound connections on http.DefaultTransport during tests.
var liveServiceHosts = []string{
	"ec." + "europa.eu", "raw." + "githubusercontent.com", "ip2c" + ".org", "api." + "ip2country.info",
}

func TestMain(m *testing.M) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	var baseDialer net.Dialer
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("test dial blocked invalid address %q: %w", addr, err)
		}
		if !isLoopbackHost(host) {
			return nil, fmt.Errorf("test tried to dial non-loopback host %q", host)
		}
		return baseDialer.DialContext(ctx, network, addr)
	}
	http.DefaultTransport = transport
	os.Exit(m.Run())
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

var allowedTestIPv4Prefixes = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("1.0.0.0/32"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.15.255.255/32"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("172.32.0.0/32"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func isAllowedSyntheticIPv4(addr netip.Addr) bool {
	for _, prefix := range allowedTestIPv4Prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func isSyntheticVATToken(token string) bool {
	upper := asciiUpper(token)
	if upper == "BE1000000000" || upper == "BE2000000000" {
		return true
	}
	digits := 0
	hasNonZero := false
	for i := range len(upper) {
		b := upper[i]
		if b >= '0' && b <= '9' {
			digits++
			if b != '0' {
				hasNonZero = true
			}
		}
	}
	return digits < 2 || !hasNonZero
}

func scanJSONSplitVATPairs(t *testing.T, path string, data []byte) {
	t.Helper()
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return
	}
	var walk func(v any)
	walk = func(v any) {
		switch node := v.(type) {
		case map[string]any:
			checkPair := func(ccKey, numKey string) {
				cc, ok1 := node[ccKey].(string)
				num, ok2 := node[numKey].(string)
				if ok1 && ok2 && cc != "" && num != "" {
					if !isSyntheticVATToken(cc + num) {
						t.Errorf("%s: split JSON VAT pair (%q, %q) contains non-synthetic digits", path, cc, num)
					}
				}
			}
			checkPair("country", "number")
			checkPair("countryCode", "vatNumber")
			for _, child := range node {
				walk(child)
			}
		case []any:
			for _, child := range node {
				walk(child)
			}
		}
	}
	walk(doc)
}

func TestSyntheticTestData(t *testing.T) {
	prefixes := append(CountryCodesInEU(), "EL", "EU", "GB")
	vatLike := regexp.MustCompile(`(?i)\b(?:` + strings.Join(prefixes, "|") + `)[a-z]{0,2}[0-9][a-z0-9]*(?:[ .-][0-9][a-z0-9]*)*`)
	ipv4Like := regexp.MustCompile(`\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b`)

	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative := filepath.ToSlash(path)
		if entry.IsDir() {
			if entry.Name() == ".git" || relative == "testdata/conformance/php" {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		ext := filepath.Ext(path)
		isConformanceJSON := strings.HasPrefix(relative, "testdata/conformance/cases/") ||
			strings.HasPrefix(relative, "testdata/conformance/fixtures/")
		switch ext {
		case ".go", ".md", ".toml":
		case ".json":
			if !isConformanceJSON && !strings.HasPrefix(relative, "testdata/") {
				return nil
			}
		default:
			if !strings.HasPrefix(relative, "testdata/") || strings.HasPrefix(relative, "testdata/conformance/") {
				return nil
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(data)
		for _, match := range vatLike.FindAllStringIndex(content, -1) {
			token := content[match[0]:match[1]]
			if !isSyntheticVATToken(token) {
				line := 1 + strings.Count(content[:match[0]], "\n")
				t.Errorf("%s:%d: VAT-like token %q contains non-synthetic digits", path, line, token)
			}
		}
		if ext == ".json" {
			scanJSONSplitVATPairs(t, path, data)
		}
		if strings.HasSuffix(path, "_test.go") || ext == ".md" || isConformanceJSON {
			for _, match := range ipv4Like.FindAllStringIndex(content, -1) {
				rawIP := content[match[0]:match[1]]
				addr, err := netip.ParseAddr(rawIP)
				if err == nil && addr.Is4() && !isAllowedSyntheticIPv4(addr) {
					line := 1 + strings.Count(content[:match[0]], "\n")
					t.Errorf("%s:%d: non-synthetic IPv4 literal %q", path, line, rawIP)
				}
			}
		}
		if strings.HasSuffix(path, "_test.go") {
			lower := strings.ToLower(content)
			for _, host := range liveServiceHosts {
				if strings.Contains(lower, "https://"+host) || strings.Contains(lower, "http://"+host) {
					t.Errorf("%s names live service %s", path, host)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
