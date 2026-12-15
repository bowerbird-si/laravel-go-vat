package vat

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Disallow these hosts in test source and block default-transport requests at
// runtime, including requests built using the production endpoint constants.
var liveServiceHosts = []string{
	"ec." + "europa.eu", "raw." + "githubusercontent.com", "ip2c" + ".org", "api." + "ip2country.info",
}

func TestMain(m *testing.M) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	proxy := transport.Proxy
	transport.Proxy = func(req *http.Request) (*url.URL, error) {
		host := strings.TrimSuffix(strings.ToLower(req.URL.Hostname()), ".")
		for _, service := range liveServiceHosts {
			if host == service {
				return nil, fmt.Errorf("test tried to contact live service %s", host)
			}
		}
		return proxy(req)
	}
	http.DefaultTransport = transport
	os.Exit(m.Run())
}

func TestSyntheticTestData(t *testing.T) {
	// Include legacy and deliberately invalid prefixes such as GB and GR, and
	// recognize digit groups separated by the spaces used in DK and XI numbers.
	prefixes := append(CountryCodesInEU(), "EL", "EU", "GB")
	vatLike := regexp.MustCompile(`(?i)\b(?:` + strings.Join(prefixes, "|") + `)[a-z]{0,2}[0-9][a-z0-9]*(?:[ .-][0-9][a-z0-9]*)*`)
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative := filepath.ToSlash(path)
		if entry.IsDir() {
			if entry.Name() == ".git" || relative == "testdata/conformance" {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".md", ".toml":
		default:
			if !strings.HasPrefix(relative, "testdata/") {
				return nil
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(data)
		for _, match := range vatLike.FindAllStringIndex(content, -1) {
			token := strings.ToUpper(content[match[0]:match[1]])
			if token == "BE1000000000" || token == "BE2000000000" {
				continue
			}
			digits := strings.Count(strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' {
					return '0'
				}
				return -1
			}, token), "0")
			if digits >= 2 && strings.ContainsAny(token, "123456789") {
				line := 1 + strings.Count(content[:match[0]], "\n")
				t.Errorf("%s:%d: VAT-like token contains non-synthetic digits", path, line)
			}
		}
		if strings.HasSuffix(path, "_test.go") {
			for _, host := range liveServiceHosts {
				lower := strings.ToLower(content)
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
