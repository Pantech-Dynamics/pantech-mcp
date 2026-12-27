package tools

import (
	"strings"
	"testing"
)

func TestCheckUserData(t *testing.T) {
	for _, ok := range []string{"", "#cloud-config\npackages: [nginx]\n", "#!/bin/bash\necho hi\n", "#cloud-boothook\n", "## template: jinja\n#cloud-config\n",
		"Content-Type: multipart/mixed; boundary=x\n", "#!/bin/sh\n" + strings.Repeat("a", maxUserData-10)} {
		if err := checkUserData("user_data", ok); err != nil {
			t.Errorf("%.30q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"I2Nsb3VkLWNvbmZpZw==", "echo hi", "\x1f\x8b\x08gzip", "#!/bin/sh\n" + strings.Repeat("a", maxUserData), "#!\xff\xfe"} {
		if err := checkUserData("user_data", bad); err == nil {
			t.Errorf("%.30q accepted", bad)
		}
	}
}

func TestUserDataSummaryHidesContent(t *testing.T) {
	s := userDataSummary("#cloud-config\npassword: SECRET-VALUE\n")
	for _, v := range s {
		if strings.Contains(strings.ToLower(strings.TrimSpace(toString(v))), "secret") {
			t.Fatalf("summary leaks content: %v", s)
		}
	}
	if s["kind"] != "cloud-config" || s["bytes"] != 37 {
		t.Fatalf("summary %v", s)
	}
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func TestCheckAdminAccessCIDR(t *testing.T) {
	for _, ok := range []string{"198.51.100.7", "198.51.100.7/32", "203.0.113.0/24", "8.8.0.0/16"} {
		if err := checkAdminAccessCIDR(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0/0", "8.0.0.0/8", "10.0.0.1/32", "192.168.1.10", "127.0.0.1", "169.254.169.254/32", "2001:db8::1", "not-an-ip", "224.0.0.1"} {
		if err := checkAdminAccessCIDR(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestLBSecurityChecks(t *testing.T) {
	good := lbSecurityInput{
		WAF:            &lbWAFInput{Mode: "detect", Paranoia: 2, Exclusions: []lbWAFExclusionInput{{PathPrefix: "/api/upload", RuleIDs: []int{942100}}}},
		RateLimits:     []lbRateLimitInput{{PathPrefix: "/login", Requests: 10, WindowSeconds: 60, Action: "deny"}},
		Geo:            &lbGeoInput{BlockCountries: []string{"XX"}},
		TrustedProxies: &lbTrustedProxiesInput{Preset: "cloudflare", Header: "CF-Connecting-IP"},
		CIDRPresets:    []string{"cloudflare"},
	}
	if err := good.check(); err != nil {
		t.Fatal(err)
	}
	req := good.request()
	if req.WAF.Mode != "detect" || *req.RateLimits[0].PathPrefix != "/login" || req.Geo.BlockCountries[0] != "XX" || *req.TrustedProxies.Header != "CF-Connecting-IP" {
		t.Fatalf("request %+v", req)
	}
	for _, bad := range []lbSecurityInput{
		{WAF: &lbWAFInput{Mode: "detect", Paranoia: 5}},
		{WAF: &lbWAFInput{Mode: "detect", BodyInspectLimitKB: 65}},
		{WAF: &lbWAFInput{Mode: "detect", DisabledRuleIDs: []int{-1}}},
		{Geo: &lbGeoInput{AllowCountries: []string{"GB"}}},
		{WAF: &lbWAFInput{Mode: "block"}, Geo: &lbGeoInput{AllowCountries: []string{"GB"}, BlockCountries: []string{"XX"}}},
		{WAF: &lbWAFInput{Mode: "block"}, Geo: &lbGeoInput{BlockCountries: []string{"gb"}}},
		{RateLimits: []lbRateLimitInput{{Requests: 1, WindowSeconds: 3601}}},
		{RateLimits: []lbRateLimitInput{{Requests: 1, WindowSeconds: 1, Key: "cookie"}}},
		{IPAllow: []string{"300.1.1.1"}},
		{TrustedProxies: &lbTrustedProxiesInput{Header: "X-Evil"}},
		{CIDRPresets: []string{"everyone"}},
		{WAF: &lbWAFInput{Mode: "detect", Exclusions: []lbWAFExclusionInput{{PathPrefix: "/a\nb", RuleIDs: []int{1}}}}},
	} {
		if err := bad.check(); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
