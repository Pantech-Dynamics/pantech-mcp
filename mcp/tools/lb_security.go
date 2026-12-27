package tools

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// Load balancer security: a WAF, rate limits, IP lists, country rules,
// trusted proxies and managed source ranges on https appliance load
// balancers. Setting them replaces the whole configuration, so the tool is
// two-step and shows what is switched off.

var (
	isoCountryPattern = regexp.MustCompile(`^[A-Z]{2}$`)
	pathPrefixPattern = regexp.MustCompile(`^/[A-Za-z0-9\-._~/%:@!$&()*+,;=]{0,127}$`)
)

type lbSecurityInput struct {
	WAF            *lbWAFInput            `json:"waf,omitempty" jsonschema:"The web application firewall (a paid add-on billed per hour while on). Left out: off."`
	RateLimits     []lbRateLimitInput     `json:"rate_limits,omitempty" jsonschema:"At most 10 rate limits per visitor address (free)."`
	IPAllow        []string               `json:"ip_allow,omitempty" jsonschema:"IPv4 addresses or CIDRs (at most 500) that country rules and rate limits never refuse; they still go through the WAF."`
	IPDeny         []string               `json:"ip_deny,omitempty" jsonschema:"IPv4 addresses or CIDRs (at most 500) always refused with 403."`
	Geo            *lbGeoInput            `json:"geo,omitempty" jsonschema:"Country rules by the visitor's address (part of the WAF add-on: needs waf.mode detect or block). Set at most one list."`
	TrustedProxies *lbTrustedProxiesInput `json:"trusted_proxies,omitempty" jsonschema:"Proxies in front of the load balancer (such as Cloudflare) whose header carries the real visitor address, so rate limits and IP rules see the visitor and not the proxy."`
	CIDRPresets    []string               `json:"cidr_presets,omitempty" jsonschema:"Managed ranges added to the connection allow-list (cidr_list) and the firewall, kept current: cloudflare (only Cloudflare can connect)."`
}

type lbWAFInput struct {
	Mode               string                `json:"mode" jsonschema:"off, detect (match and record, never refuse: start here) or block (refuse requests the rules flag with 403)."`
	Paranoia           int                   `json:"paranoia,omitempty" jsonschema:"Rule set strictness, 1 (default) to 4. Higher catches more and flags more ordinary traffic."`
	FailClosed         bool                  `json:"fail_closed,omitempty" jsonschema:"In block mode, answer 503 when the WAF engine does not answer. Default false: requests pass uninspected (and Pantech is alerted)."`
	BodyInspectLimitKB int                   `json:"body_inspect_limit_kb,omitempty" jsonschema:"How much of a request body is inspected, 1 to 64 KiB (default 16)."`
	DisabledRuleIDs    []int                 `json:"disabled_rule_ids,omitempty" jsonschema:"Rule ids switched off everywhere (at most 100), e.g. 942190."`
	Exclusions         []lbWAFExclusionInput `json:"exclusions,omitempty" jsonschema:"Rules switched off for paths starting with a prefix (at most 50): the fix for a false positive on one part of the site."`
}

type lbWAFExclusionInput struct {
	PathPrefix string `json:"path_prefix" jsonschema:"Starts with /, at most 128 characters, e.g. /api/upload."`
	RuleIDs    []int  `json:"rule_ids" jsonschema:"1 to 50 rule ids from list_load_balancer_waf_events."`
}

type lbRateLimitInput struct {
	PathPrefix    string `json:"path_prefix,omitempty" jsonschema:"Only requests whose path starts with this, e.g. /login. Left out: every path."`
	Requests      int    `json:"requests" jsonschema:"Requests allowed per window, 1 to 100000."`
	WindowSeconds int    `json:"window_seconds" jsonschema:"The window, 1 to 3600 seconds."`
	Key           string `json:"key,omitempty" jsonschema:"ip (default: per visitor address) or ip_path (per address and path)."`
	Action        string `json:"action,omitempty" jsonschema:"429 (default: answer 429 with Retry-After) or deny (answer 403)."`
}

type lbGeoInput struct {
	BlockCountries []string `json:"block_countries,omitempty" jsonschema:"ISO 3166-1 alpha-2 codes (at most 60) to refuse, e.g. XX."`
	AllowCountries []string `json:"allow_countries,omitempty" jsonschema:"ISO 3166-1 alpha-2 codes (at most 60) to allow; every other country is refused."`
}

type lbTrustedProxiesInput struct {
	Preset string   `json:"preset,omitempty" jsonschema:"none (default) or cloudflare (trust Cloudflare's ranges, kept current; header CF-Connecting-IP by default)."`
	CIDRs  []string `json:"cidrs,omitempty" jsonschema:"Your own proxies' IPv4 addresses or CIDRs (at most 20)."`
	Header string   `json:"header,omitempty" jsonschema:"The header the visitor's address is in: CF-Connecting-IP, X-Forwarded-For (its last value), X-Real-IP or True-Client-IP."`
}

type setLBSecurityInput struct {
	LoadBalancerID string `json:"load_balancer_id" jsonschema:"An https appliance load balancer's id, lb_…"`
	lbSecurityInput
	Confirmation
}

type wafEventsInput struct {
	LoadBalancerID string `json:"load_balancer_id" jsonschema:"The load balancer's id, lb_…"`
	Action         string `json:"action,omitempty" jsonschema:"Only blocked or only detected events."`
	RuleID         int    `json:"rule_id,omitempty" jsonschema:"Only this rule's matches, e.g. 942100."`
	ClientIP       string `json:"client_ip,omitempty" jsonschema:"Only this visitor's address."`
	Since          string `json:"since,omitempty" jsonschema:"Only events at or after this RFC 3339 time."`
	Until          string `json:"until,omitempty" jsonschema:"Only events before this RFC 3339 time."`
	Limit          int    `json:"limit,omitempty" jsonschema:"Events per page, 1 to 200 (default 50)."`
	Cursor         string `json:"cursor,omitempty" jsonschema:"The next_cursor of the previous page, with the same filters."`
}

type ipPresetInput struct {
	Preset string `json:"preset" jsonschema:"The preset's name: cloudflare."`
}

func checkIPv4List(field string, list []string, limit int) error {
	if len(list) > limit {
		return errorf("%s takes at most %d entries.", field, limit)
	}
	for i, s := range list {
		if p, err := netip.ParsePrefix(s); err == nil && p.Addr().Is4() {
			continue
		}
		if a, err := netip.ParseAddr(s); err == nil && a.Is4() {
			continue
		}
		return errorf("%s[%d] must be an IPv4 address or CIDR such as 203.0.113.0/24 (IPv6 is not supported).", field, i)
	}
	return nil
}

func checkRuleIDs(field string, ids []int, limit int) error {
	if len(ids) > limit {
		return errorf("%s takes at most %d rule ids.", field, limit)
	}
	for i, id := range ids {
		if id < 1 || id > 9999999 {
			return errorf("%s[%d] must be a rule id such as 942100.", field, i)
		}
	}
	return nil
}

func checkCountries(field string, list []string) error {
	if len(list) > 60 {
		return errorf("%s takes at most 60 countries.", field)
	}
	for i, cc := range list {
		if !isoCountryPattern.MatchString(cc) {
			return errorf("%s[%d] must be an ISO 3166-1 alpha-2 code in capitals, such as GB.", field, i)
		}
	}
	return nil
}

// check applies the API's rules, so the model learns what to fix before
// anything is sent.
func (in lbSecurityInput) check() error {
	if w := in.WAF; w != nil {
		if !slices.Contains([]string{"off", "detect", "block"}, w.Mode) {
			return errorf("waf.mode must be off, detect or block.")
		}
		if w.Paranoia != 0 && (w.Paranoia < 1 || w.Paranoia > 4) {
			return errorf("waf.paranoia must be 1 to 4.")
		}
		if w.BodyInspectLimitKB != 0 && (w.BodyInspectLimitKB < 1 || w.BodyInspectLimitKB > 64) {
			return errorf("waf.body_inspect_limit_kb must be 1 to 64.")
		}
		if err := checkRuleIDs("waf.disabled_rule_ids", w.DisabledRuleIDs, 100); err != nil {
			return err
		}
		if len(w.Exclusions) > 50 {
			return errorf("waf.exclusions takes at most 50 entries.")
		}
		for i, e := range w.Exclusions {
			if !pathPrefixPattern.MatchString(e.PathPrefix) {
				return errorf("waf.exclusions[%d].path_prefix must start with / and be at most 128 characters of letters, digits and -._~/%%:@!$&()*+,;=.", i)
			}
			if len(e.RuleIDs) == 0 {
				return errorf("waf.exclusions[%d].rule_ids needs at least one rule id.", i)
			}
			if err := checkRuleIDs(fmt.Sprintf("waf.exclusions[%d].rule_ids", i), e.RuleIDs, 50); err != nil {
				return err
			}
		}
	}
	if len(in.RateLimits) > 10 {
		return errorf("rate_limits takes at most 10 entries.")
	}
	for i, r := range in.RateLimits {
		if r.PathPrefix != "" && !pathPrefixPattern.MatchString(r.PathPrefix) {
			return errorf("rate_limits[%d].path_prefix must start with / and be at most 128 characters.", i)
		}
		if r.Requests < 1 || r.Requests > 100000 {
			return errorf("rate_limits[%d].requests must be 1 to 100000.", i)
		}
		if r.WindowSeconds < 1 || r.WindowSeconds > 3600 {
			return errorf("rate_limits[%d].window_seconds must be 1 to 3600.", i)
		}
		if r.Key != "" && r.Key != "ip" && r.Key != "ip_path" {
			return errorf("rate_limits[%d].key must be ip or ip_path.", i)
		}
		if r.Action != "" && r.Action != "429" && r.Action != "deny" {
			return errorf("rate_limits[%d].action must be 429 or deny.", i)
		}
	}
	if err := checkIPv4List("ip_allow", in.IPAllow, 500); err != nil {
		return err
	}
	if err := checkIPv4List("ip_deny", in.IPDeny, 500); err != nil {
		return err
	}
	if g := in.Geo; g != nil && (len(g.BlockCountries) > 0 || len(g.AllowCountries) > 0) {
		if len(g.BlockCountries) > 0 && len(g.AllowCountries) > 0 {
			return errorf("geo takes block_countries or allow_countries, not both.")
		}
		if !in.wafOn() {
			return errorf("Country rules are part of the WAF add-on: set waf.mode to detect or block, or leave geo out.")
		}
		if err := checkCountries("geo.block_countries", g.BlockCountries); err != nil {
			return err
		}
		if err := checkCountries("geo.allow_countries", g.AllowCountries); err != nil {
			return err
		}
	}
	if t := in.TrustedProxies; t != nil {
		if t.Preset != "" && t.Preset != "none" && t.Preset != "cloudflare" {
			return errorf("trusted_proxies.preset must be none or cloudflare.")
		}
		if err := checkIPv4List("trusted_proxies.cidrs", t.CIDRs, 20); err != nil {
			return err
		}
		if t.Header != "" && !slices.Contains([]string{"CF-Connecting-IP", "X-Forwarded-For", "X-Real-IP", "True-Client-IP"}, t.Header) {
			return errorf("trusted_proxies.header must be CF-Connecting-IP, X-Forwarded-For, X-Real-IP or True-Client-IP.")
		}
	}
	for i, p := range in.CIDRPresets {
		if p != "cloudflare" {
			return errorf("cidr_presets[%d] must be cloudflare.", i)
		}
	}
	return nil
}

func (in lbSecurityInput) wafOn() bool {
	return in.WAF != nil && (in.WAF.Mode == "detect" || in.WAF.Mode == "block")
}

// request is the API's security settings for this input.
func (in lbSecurityInput) request() pantech.LoadBalancerSecurity {
	sec := pantech.LoadBalancerSecurity{IPAllow: in.IPAllow, IPDeny: in.IPDeny, CIDRPresets: in.CIDRPresets}
	if w := in.WAF; w != nil {
		waf := &pantech.LoadBalancerWAF{Mode: w.Mode, Paranoia: w.Paranoia, FailClosed: w.FailClosed,
			BodyInspectLimitKB: w.BodyInspectLimitKB, DisabledRuleIDs: w.DisabledRuleIDs}
		for _, e := range w.Exclusions {
			waf.Exclusions = append(waf.Exclusions, pantech.LoadBalancerWAFExclusion{PathPrefix: e.PathPrefix, RuleIDs: e.RuleIDs})
		}
		sec.WAF = waf
	}
	for _, r := range in.RateLimits {
		rl := pantech.LoadBalancerRateLimit{Requests: r.Requests, WindowSeconds: r.WindowSeconds, Key: r.Key, Action: r.Action}
		if r.PathPrefix != "" {
			rl.PathPrefix = pantech.Ptr(r.PathPrefix)
		}
		sec.RateLimits = append(sec.RateLimits, rl)
	}
	if g := in.Geo; g != nil && (len(g.BlockCountries) > 0 || len(g.AllowCountries) > 0) {
		sec.Geo = &pantech.LoadBalancerGeoRules{BlockCountries: g.BlockCountries, AllowCountries: g.AllowCountries}
	}
	if t := in.TrustedProxies; t != nil {
		tp := &pantech.LoadBalancerTrustedProxies{Preset: t.Preset, CIDRs: t.CIDRs}
		if t.Header != "" {
			tp.Header = pantech.Ptr(t.Header)
		}
		sec.TrustedProxies = tp
	}
	return sec
}

// switchedOff lists what the current settings have on that the new ones
// leave out, for the preview.
func switchedOff(cur pantech.LoadBalancerSecurity, next lbSecurityInput) []string {
	var off []string
	if cur.WAF != nil && cur.WAF.Mode != "" && cur.WAF.Mode != "off" && !next.wafOn() {
		off = append(off, "the WAF (now "+arg(cur.WAF.Mode)+")")
	}
	if len(cur.RateLimits) > len(next.RateLimits) {
		off = append(off, fmt.Sprintf("%d of %d rate limits", len(cur.RateLimits)-len(next.RateLimits), len(cur.RateLimits)))
	}
	if len(cur.IPDeny) > len(next.IPDeny) {
		off = append(off, fmt.Sprintf("%d denied addresses", len(cur.IPDeny)-len(next.IPDeny)))
	}
	if len(cur.IPAllow) > len(next.IPAllow) {
		off = append(off, fmt.Sprintf("%d allowed addresses", len(cur.IPAllow)-len(next.IPAllow)))
	}
	if cur.Geo != nil && len(cur.Geo.BlockCountries)+len(cur.Geo.AllowCountries) > 0 && (next.Geo == nil || len(next.Geo.BlockCountries)+len(next.Geo.AllowCountries) == 0) {
		off = append(off, "the country rules")
	}
	if cur.TrustedProxies != nil && (cur.TrustedProxies.Preset == "cloudflare" || len(cur.TrustedProxies.CIDRs) > 0) && next.TrustedProxies == nil {
		off = append(off, "the trusted proxies")
	}
	if len(cur.CIDRPresets) > 0 && len(next.CIDRPresets) == 0 {
		off = append(off, "the managed source ranges (cidr_presets)")
	}
	return off
}

// wafPrice says what the WAF add-on costs, from the rate card in the
// organization's currency.
func (c *Call) wafPrice(ctx context.Context) string {
	const fallback = "the WAF add-on (with country rules) is billed per load balancer per hour while the WAF is on: see get_rate_card for the rate"
	credit, err := c.Client.Billing.GetCredit(ctx)
	if err != nil {
		return fallback
	}
	rc, err := c.Client.Catalog.GetRateCard(ctx)
	if err != nil {
		return fallback
	}
	for _, m := range rc.Meters {
		if !strings.Contains(strings.ToLower(m.Meter), "waf") {
			continue
		}
		for _, p := range m.Prices {
			if p.Currency == credit.Currency && p.Priced && p.ReferenceAmountMinor != nil {
				return fmt.Sprintf("WAF add-on: %s per %d %s while the WAF is on, before VAT; rate limits, IP lists, trusted proxies and managed ranges are free",
					money(*p.ReferenceAmountMinor, p.Currency), m.ReferenceQuantity, arg(m.ReferenceUnit))
			}
		}
	}
	return fallback
}

func init() {
	addConfirmed(Spec{
		Name: "set_load_balancer_security", Title: "Set a load balancer's security",
		Description: "Replace an https appliance load balancer's security settings: a web application firewall (WAF), rate limits, IP allow and deny lists, country rules, trusted proxies (such as Cloudflare) and managed source ranges. Send the WHOLE configuration: anything left out is switched off (get the current one with list_load_balancers). Safe path: turn the WAF on in detect mode, read list_load_balancer_waf_events, add exclusions for false positives, then switch to block. The WAF and country rules are a paid add-on billed per hour while the WAF is on and need a load balancer built for it (appliance.waf_capable); the rest is free. The load balancer reloads without dropping connections.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"GET /load-balancers/{load_balancer_id}", "GET /billing/credit", "GET /pricing/rate-card",
			"PUT /load-balancers/{load_balancer_id}/security", "GET /operations/{operation_id}"},
	}, func(ctx context.Context, c *Call, in setLBSecurityInput) (*Preview, error) {
		if err := checkIDs("load_balancer_id", in.LoadBalancerID); err != nil {
			return nil, err
		}
		if err := in.lbSecurityInput.check(); err != nil {
			return nil, err
		}
		lb, err := c.Client.LoadBalancers.Get(ctx, in.LoadBalancerID)
		if err != nil {
			return nil, err
		}
		if lb.Kind != "appliance" || lb.Protocol != "https" {
			return nil, errorf("Load balancer %s is a %s %s load balancer: security settings are for https appliance load balancers only.", lb.ID, arg(lb.Kind), arg(lb.Protocol))
		}
		if in.wafOn() && (lb.Appliance == nil || !lb.Appliance.WAFCapable) {
			return nil, errorf("Load balancer %s is not built for the WAF (it needs at least 2 vCPUs). Create a new https appliance load balancer with security.waf set, move the targets to it, then delete this one. Rate limits, IP lists and trusted proxies work here without the WAF.", lb.ID)
		}
		p := &Preview{
			Action: fmt.Sprintf("Replace the security settings of load balancer %s.", lb.ID),
			Price:  "free: rate limits, IP lists, trusted proxies and managed ranges cost nothing",
			Data:   map[string]any{"current": lb.Security, "new": in.request(), "waf_status": lb.WAFStatus},
		}
		if in.wafOn() {
			p.Price = c.wafPrice(ctx)
			p.Action += fmt.Sprintf(" The WAF runs in %s mode.", in.WAF.Mode)
			if in.WAF.Mode == "block" {
				p.Warnings = append(p.Warnings, "Block mode refuses requests the rules flag, which can include ordinary traffic: run detect first and check list_load_balancer_waf_events.")
			}
		}
		if off := switchedOff(lb.Security, in.lbSecurityInput); len(off) > 0 {
			p.Warnings = append(p.Warnings, "Left out, so switched off: "+strings.Join(off, ", ")+".")
		}
		if len(in.CIDRPresets) > 0 {
			p.Warnings = append(p.Warnings, "cidr_presets limits who can connect: with cloudflare, only Cloudflare's ranges (plus cidr_list) reach the load balancer.")
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in setLBSecurityInput) (*Result, error) {
		if err := in.lbSecurityInput.check(); err != nil {
			return nil, err
		}
		acc, err := c.Client.LoadBalancers.SetSecurity(ctx, in.LoadBalancerID, in.request(), c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		if acc.OperationID == "" {
			return ok(fmt.Sprintf("Load balancer %s already had these settings: nothing changed.", in.LoadBalancerID), acc)
		}
		return c.finish(ctx, acc, "load balancer "+in.LoadBalancerID+" security updated")
	})

	add(Spec{
		Name: "list_load_balancer_waf_events", Title: "List WAF events",
		Description: "List requests the WAF matched on a load balancer, newest first: the rule, its message, the path, the visitor's address and whether it was blocked or only detected. Use it in detect mode to find false positives before switching to block, and to look up the request_id a blocked visitor was shown. Events hold visitors' addresses: the API key needs write scope.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /load-balancers/{load_balancer_id}/waf-events"},
	}, func(ctx context.Context, c *Call, in wafEventsInput) (*Result, error) {
		if err := checkIDs("load_balancer_id", in.LoadBalancerID); err != nil {
			return nil, err
		}
		params := &pantech.ListWAFEventsParams{Action: in.Action, RuleID: in.RuleID, ClientIP: in.ClientIP, Cursor: in.Cursor}
		if in.Action != "" && in.Action != "blocked" && in.Action != "detected" {
			return nil, errorf("action must be blocked or detected.")
		}
		if in.ClientIP != "" {
			if _, err := netip.ParseAddr(in.ClientIP); err != nil {
				return nil, errorf("client_ip must be an IP address.")
			}
		}
		if in.Limit != 0 {
			params.Limit = min(max(in.Limit, 1), 200)
		}
		for _, t := range []struct {
			name, v string
			dst     *time.Time
		}{{"since", in.Since, &params.Since}, {"until", in.Until, &params.Until}} {
			if t.v == "" {
				continue
			}
			parsed, err := time.Parse(time.RFC3339, t.v)
			if err != nil {
				return nil, errorf("%s must be an RFC 3339 time such as 2026-12-27T09:00:00Z.", t.name)
			}
			*t.dst = parsed
		}
		page, err := c.Client.LoadBalancers.ListWAFEvents(ctx, in.LoadBalancerID, params)
		if err != nil {
			return nil, err
		}
		return pageResult(page, "WAF event", "WAF events")
	})

	add(Spec{
		Name: "get_ip_preset", Title: "Get a managed IP range set",
		Description: "List the address ranges a managed preset admits (cloudflare), as used by a load balancer's cidr_presets and trusted_proxies.preset and a security group rule's source_preset, and when they last changed. Pantech keeps them current.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /ip-presets/{preset}"},
	}, func(ctx context.Context, c *Call, in ipPresetInput) (*Result, error) {
		if in.Preset != "cloudflare" {
			return nil, errorf("preset must be cloudflare.")
		}
		p, err := c.Client.LoadBalancers.GetIPPreset(ctx, in.Preset)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Preset %s admits %s.", arg(p.Name), plural(len(p.CIDRs), "range", "ranges")), p)
	})
}
