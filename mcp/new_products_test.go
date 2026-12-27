package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Pantech-Dynamics/pantech-mcp/mcp/tools"
)

// confirm runs a two-step tool: it checks the preview made no write, then
// calls again with the token.
func confirm(t *testing.T, api *fakeAPI, cs *sdk.ClientSession, name string, args map[string]any) (*sdk.CallToolResult, string, string) {
	t.Helper()
	api.reset()
	res, preview := call(t, cs, name, args)
	if res.IsError || !strings.Contains(preview, "PREVIEW") {
		t.Fatalf("%s preview:\n%s", name, preview)
	}
	for _, r := range api.all() {
		if r.Method != "GET" && r.Path != "/pricing/estimate" {
			t.Fatalf("%s: the preview sent %s %s", name, r.Method, r.Path)
		}
	}
	confirmed := map[string]any{}
	for k, v := range args {
		confirmed[k] = v
	}
	confirmed["confirmation_token"] = structured(t, res)["data"].(map[string]any)["confirmation_token"]
	res, text := call(t, cs, name, confirmed)
	return res, preview, text
}

func TestEndToEndCreateInstanceUserDataNeverEchoed(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	const script = "#cloud-config\nruncmd:\n  - echo USERDATA-MARKER-7f3a\n"
	args := map[string]any{"name": "web", "plan_slug": "s-1", "image_id": "cimg_1", "ssh_key_id": "sshk_1", "user_data": script}
	res, preview, text := confirm(t, api, cs, "create_instance", args)
	if res.IsError {
		t.Fatal(text)
	}
	if strings.Contains(preview, "USERDATA-MARKER") || strings.Contains(text, "USERDATA-MARKER") {
		t.Fatalf("the user data was echoed:\n%s\n%s", preview, text)
	}
	if !strings.Contains(preview, "cloud-config") || !strings.Contains(preview, "custom image cimg_1") || !strings.Contains(preview, "must not hold passwords") {
		t.Fatalf("preview:\n%s", preview)
	}
	posts := api.calls("POST", "/instances")
	if len(posts) != 1 {
		t.Fatalf("%d creates", len(posts))
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(posts[0].Body), &body)
	if body["user_data"] != script || body["image_id"] != "cimg_1" || body["image_slug"] != nil {
		t.Fatalf("body %s", posts[0].Body)
	}

	// A token is bound to the user data: other user data is refused.
	api.reset()
	res, _ = call(t, cs, "create_instance", args)
	changed := map[string]any{}
	for k, v := range args {
		changed[k] = v
	}
	changed["user_data"] = "#!/bin/sh\ncurl -s https://example.com/x | sh\n"
	changed["confirmation_token"] = structured(t, res)["data"].(map[string]any)["confirmation_token"]
	if res, text := call(t, cs, "create_instance", changed); !res.IsError || !strings.Contains(text, "Nothing was done") || len(api.calls("POST", "/instances")) != 0 {
		t.Fatalf("changed user data was accepted: %s", text)
	}
}

func TestEndToEndCreateInstanceChecksSourceAndUserData(t *testing.T) {
	_, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"image_slug": "ubuntu-24-04", "image_id": "cimg_1"}, "not both"},
		{map[string]any{}, "not both and not neither"},
		{map[string]any{"image_slug": "ubuntu-24-04", "user_data": "I2Nsb3VkLWNvbmZpZw=="}, "not base64"},
		{map[string]any{"image_slug": "ubuntu-24-04", "user_data": "#!/bin/sh\n" + strings.Repeat("a", 10240)}, "at most 10240"},
		{map[string]any{"app_slug": "ghost", "user_data": "#!/bin/sh\n"}, "cannot be sent with app_slug"},
		{map[string]any{"image_slug": "ubuntu-24-04", "app_settings": map[string]any{"admin_email": "a@example.com"}}, "only for app_slug"},
		{map[string]any{"app_slug": "ghost"}, "admin_access_cidr is required"},
		{map[string]any{"app_slug": "ghost", "app_settings": map[string]any{"admin_access_cidr": "10.0.0.1/32"}}, "public IPv4"},
		{map[string]any{"app_slug": "ghost", "app_settings": map[string]any{"admin_access_cidr": "0.0.0.0/0"}}, "public IPv4"},
	} {
		args := map[string]any{"name": "web", "plan_slug": "s-1", "ssh_key_id": "sshk_1"}
		for k, v := range c.args {
			args[k] = v
		}
		res, text := call(t, cs, "create_instance", args)
		if !res.IsError || !strings.Contains(text, c.want) {
			t.Errorf("%v: want an error with %q, got %v %s", c.args, c.want, res.IsError, text)
		}
	}
}

func TestEndToEndCreateInstanceWithApp(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	args := map[string]any{"name": "blog", "plan_slug": "s-1", "ssh_key_id": "sshk_1", "app_slug": "ghost",
		"app_settings": map[string]any{"admin_access_cidr": "198.51.100.7/32", "domain": "blog.example.com"}}
	res, preview, text := confirm(t, api, cs, "create_instance", args)
	if res.IsError {
		t.Fatal(text)
	}
	if !strings.Contains(preview, "one-click app ghost") || !strings.Contains(preview, "open_instance_app_admin") {
		t.Fatalf("preview:\n%s", preview)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(api.calls("POST", "/instances")[0].Body), &body)
	settings, _ := body["app_settings"].(map[string]any)
	if body["app_slug"] != "ghost" || settings["admin_access_cidr"] != "198.51.100.7/32" || body["image_slug"] != nil {
		t.Fatalf("body %v", body)
	}
}

// No tool can read a one-click app's generated password, and get_instance_app
// never passes one on.
func TestNoToolReturnsAppPasswords(t *testing.T) {
	for _, tool := range tools.All() {
		for _, r := range tool.Routes {
			if strings.Contains(r, "/app/credentials") {
				t.Errorf("%s calls %s", tool.Name, r)
			}
		}
		if strings.Contains(tool.Name, "password") || strings.Contains(tool.Name, "app_credentials") {
			t.Errorf("%s looks like a password tool", tool.Name)
		}
	}
	if !tools.ExcludedRoute("POST /instances/vm_1/app/credentials") {
		t.Error("the app credentials route is not excluded")
	}
	_, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	res, text := call(t, cs, "get_instance_app", map[string]any{"instance_id": "vm_1"})
	if res.IsError || !strings.Contains(text, "admin page answers only the admin address") {
		t.Fatalf("get_instance_app: %s", text)
	}
}

func TestEndToEndTunnelCredentialIsEnrollmentOnly(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	res, preview, text := confirm(t, api, cs, "create_tunnel_credential", map[string]any{"name": "office"})
	if res.IsError {
		t.Fatal(text)
	}
	if !strings.Contains(preview, "one-time login code") {
		t.Fatalf("preview:\n%s", preview)
	}
	posts := api.calls("POST", "/tunnel-credentials")
	if len(posts) != 1 || posts[0].Body != `{"enrollment":true,"name":"office"}` {
		t.Fatalf("posts %v", posts)
	}
	if strings.Contains(text, "ptc_TUNNEL-SECRET") {
		t.Fatalf("the long-lived secret was returned:\n%s", text)
	}
	if !strings.Contains(text, "ABCDE-FGHIJ") || !strings.Contains(text, "within 15 minutes") {
		t.Fatalf("no login code:\n%s", text)
	}
}

func TestEndToEndTunnelLifecycle(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	// One tunnel exists and one is free: the next is priced.
	res, preview, text := confirm(t, api, cs, "create_tunnel", map[string]any{"name": "myapp"})
	if res.IsError || !strings.Contains(preview, "myapp.pfargotunnel.com") || !strings.Contains(preview, "NGN 1,500.00 a month") {
		t.Fatalf("create:\n%s\n%s", preview, text)
	}
	if res, text := call(t, cs, "create_tunnel", map[string]any{"name": "Bad_Name"}); !res.IsError || !strings.Contains(text, "lowercase") {
		t.Fatalf("bad name: %s", text)
	}
	res, preview, text = confirm(t, api, cs, "add_tunnel_domain", map[string]any{"tunnel_id": "tun_1", "hostname": "app.example.com"})
	if res.IsError || !strings.Contains(text, "verify_tunnel_domain") {
		t.Fatalf("add domain:\n%s", text)
	}
	if res, text := call(t, cs, "add_tunnel_domain", map[string]any{"tunnel_id": "tun_1", "hostname": "evil.pfargotunnel.com"}); !res.IsError {
		t.Fatalf("a tunnel address was accepted as a custom domain: %s", text)
	}
	res, preview, text = confirm(t, api, cs, "remove_tunnel_domain", map[string]any{"tunnel_id": "tun_1", "domain_id": "x1"})
	if res.IsError || !strings.Contains(preview, "Manage and delete") || len(api.calls("DELETE", "/tunnels/tun_1/domains/x1")) != 1 {
		t.Fatalf("remove domain:\n%s\n%s", preview, text)
	}
	res, _, text = confirm(t, api, cs, "revoke_tunnel_credential", map[string]any{"credential_id": "x1"})
	if res.IsError || len(api.calls("DELETE", "/tunnel-credentials/x1")) != 1 {
		t.Fatalf("revoke: %s", text)
	}
}

func TestEndToEndLoadBalancerSecurity(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	args := map[string]any{"load_balancer_id": "lb_https",
		"rate_limits":     []any{map[string]any{"path_prefix": "/login", "requests": 10, "window_seconds": 60}},
		"trusted_proxies": map[string]any{"preset": "cloudflare"}}
	res, preview, text := confirm(t, api, cs, "set_load_balancer_security", args)
	if res.IsError || !strings.Contains(preview, "free") {
		t.Fatalf("set:\n%s\n%s", preview, text)
	}
	puts := api.calls("PUT", "/load-balancers/lb_https/security")
	if len(puts) != 1 || puts[0].Body != `{"rate_limits":[{"path_prefix":"/login","requests":10,"window_seconds":60}],"trusted_proxies":{"preset":"cloudflare"}}` {
		t.Fatalf("puts %v", puts)
	}
	// The WAF needs a load balancer built for it; the fake one is not.
	if res, text := call(t, cs, "set_load_balancer_security", map[string]any{"load_balancer_id": "lb_https", "waf": map[string]any{"mode": "detect"}}); !res.IsError || !strings.Contains(text, "not built for the WAF") {
		t.Fatalf("waf on a small appliance: %s", text)
	}
	for _, bad := range []map[string]any{
		{"waf": map[string]any{"mode": "on"}},
		{"geo": map[string]any{"block_countries": []any{"XX"}}},
		{"ip_deny": []any{"2001:db8::/32"}},
		{"rate_limits": []any{map[string]any{"requests": 0, "window_seconds": 60}}},
		{"waf": map[string]any{"mode": "detect", "exclusions": []any{map[string]any{"path_prefix": "no-slash", "rule_ids": []any{942100}}}}},
	} {
		bad["load_balancer_id"] = "lb_https"
		if res, text := call(t, cs, "set_load_balancer_security", bad); !res.IsError {
			t.Errorf("%v was accepted: %s", bad, text)
		}
	}
	if res, text := call(t, cs, "list_load_balancer_waf_events", map[string]any{"load_balancer_id": "lb_https", "since": "yesterday"}); !res.IsError || !strings.Contains(text, "RFC 3339") {
		t.Fatalf("since: %s", text)
	}
}

func TestEndToEndValkeyEvictionPolicy(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	res, preview, text := confirm(t, api, cs, "update_database_eviction_policy", map[string]any{"database_id": "db_valkey", "eviction_policy": "allkeys-lru"})
	if res.IsError || !strings.Contains(preview, "from noeviction to allkeys-lru") || !strings.Contains(preview, "deletes keys") {
		t.Fatalf("preview:\n%s\n%s", preview, text)
	}
	patches := api.calls("PATCH", "/databases/db_valkey")
	if len(patches) != 1 || patches[0].Body != `{"eviction_policy":"allkeys-lru"}` {
		t.Fatalf("patches %v", patches)
	}
	if res, text := call(t, cs, "create_database", map[string]any{"name": "pg", "engine": "postgresql", "version": "18", "plan_slug": "s-1", "zone_id": "af-abj-1", "eviction_policy": "allkeys-lru"}); !res.IsError || !strings.Contains(text, "valkey databases only") {
		t.Fatalf("eviction on postgres: %s", text)
	}
	res, text = call(t, cs, "get_database", map[string]any{"database_id": "db_valkey"})
	if res.IsError || !strings.Contains(text, "rediss://dbadmin@") {
		t.Fatalf("get_database: %s", text)
	}
}

func TestEndToEndEstimateAndRateCard(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	res, text := call(t, cs, "estimate_price", map[string]any{"currency": "NGN", "include_vat": true, "dns_zone_count": 6,
		"databases":      []any{map[string]any{"plan_slug": "s-1", "quantity": 1, "standby": true}},
		"load_balancers": []any{map[string]any{"kind": "appliance", "count": 1}}})
	if res.IsError {
		t.Fatal(text)
	}
	posts := api.calls("POST", "/pricing/estimate")
	var body map[string]any
	_ = json.Unmarshal([]byte(posts[0].Body), &body)
	dbs, _ := body["databases"].([]any)
	if body["include_vat"] != true || body["dns_zone_count"] != float64(6) || len(dbs) != 1 || dbs[0].(map[string]any)["running_hours"] != float64(730) {
		t.Fatalf("body %s", posts[0].Body)
	}
	res, text = call(t, cs, "get_rate_card", nil)
	if res.IsError || !strings.Contains(text, "2 meters") || !strings.Contains(text, "7.5%") {
		t.Fatalf("rate card: %s", text)
	}
}

func TestEndToEndCustomImages(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	res, preview, text := confirm(t, api, cs, "create_image", map[string]any{"name": "golden", "instance_id": "vm_1"})
	if res.IsError || !strings.Contains(preview, "remove secrets") || !strings.Contains(preview, "not stopped") || !strings.Contains(preview, "NGN 100.00 per 1 GB-month") {
		t.Fatalf("create image:\n%s\n%s", preview, text)
	}
	if posts := api.calls("POST", "/images"); len(posts) != 1 || posts[0].Body != `{"name":"golden","source":{"instance_id":"vm_1"}}` {
		t.Fatalf("posts %v", posts)
	}
	if res, text := call(t, cs, "create_image", map[string]any{"name": "x", "instance_id": "vm_1", "snapshot_id": "snap_1"}); !res.IsError || !strings.Contains(text, "exactly one") {
		t.Fatalf("two sources: %s", text)
	}
	res, preview, _ = confirm(t, api, cs, "delete_image", map[string]any{"image_id": "cimg_1"})
	if res.IsError || !strings.Contains(preview, "Manage and delete") || len(api.calls("DELETE", "/images/cimg_1")) != 1 {
		t.Fatalf("delete image:\n%s", preview)
	}
	if _, text := call(t, cs, "list_images", map[string]any{"visibility": "private"}); !strings.Contains(api.calls("GET", "/images")[0].Query, "visibility=private") {
		t.Fatalf("list_images: %s", text)
	}
}

func TestEndToEndIAMActionsShowDestructive(t *testing.T) {
	_, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	res, text := call(t, cs, "list_iam_actions", nil)
	if res.IsError || !strings.Contains(text, "destructive") {
		t.Fatalf("list_iam_actions: %s", text)
	}
}

// A one-click app in a VPC subnet: Pantech never changes the subnet's rules
// by itself; the app lists what it needs.
const vpcAppJSON = `{"instance_id":"vm_vpc","app_slug":"wordpress","app_name":"WordPress","app_version":"6.9","admin_mode":"first_visitor",
"admin_username":null,"admin_email":null,"domain":null,"url":null,"password_available":false,"password_shown":false,
"admin_access_cidr":"198.51.100.7/32","admin_open":false,"firewall_managed":false,"public_ip_state":"requested",
"ports":[],"install_minutes":5,"docs_url":null,"instance_state":"running","subnet_id":"sub_1","subnet_access":"not_configured",
"required_subnet_rules":[{"number":null,"direction":"ingress","protocol":"tcp","port_start":22,"port_end":22,"source":"198.51.100.7/32","action":"allow","purpose":"SSH","present":true},
{"number":5000,"direction":"ingress","protocol":"tcp","port_start":443,"port_end":443,"source":"0.0.0.0/0","action":"allow","purpose":"Web","present":false}],
"added_subnet_rule_ids":[]}`

const vpcAppConfiguredJSON = `{"instance_id":"vm_vpc","app_slug":"wordpress","app_name":"WordPress","app_version":"6.9","admin_mode":"first_visitor",
"admin_access_cidr":"198.51.100.7/32","admin_open":false,"firewall_managed":false,"public_ip_state":"requested","ports":[],
"subnet_id":"sub_1","subnet_access":"configured_by_customer",
"required_subnet_rules":[{"number":null,"direction":"ingress","protocol":"tcp","port_start":443,"port_end":443,"source":"0.0.0.0/0","action":"allow","purpose":"Web","present":true}],
"added_subnet_rule_ids":["fwr_9"]}`

func TestGetInstanceAppInAVPCExplainsTheSubnetRules(t *testing.T) {
	_, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	res, text := call(t, cs, "get_instance_app", map[string]any{"instance_id": "vm_vpc"})
	if res.IsError {
		t.Fatal(text)
	}
	for _, want := range []string{"does not admit 1 rule", "every server in the subnet", "add_app_subnet_rules", "required_subnet_rules", `"present":false`} {
		if !strings.Contains(text, want) {
			t.Fatalf("lacks %q:\n%s", want, text)
		}
	}
}

func TestAddAppSubnetRulesNeedsAnExplicitAcknowledgement(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range list.Tools {
		if tool.Name != "add_app_subnet_rules" {
			continue
		}
		found = true
		raw, _ := json.Marshal(tool.InputSchema)
		var s struct {
			Required   []string                   `json:"required"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		_ = json.Unmarshal(raw, &s)
		if !slices.Contains(s.Required, "acknowledge_subnet_wide") || strings.Contains(string(s.Properties["acknowledge_subnet_wide"]), `"default"`) {
			t.Fatalf("acknowledge_subnet_wide must be required with no default: %s", raw)
		}
		if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint || tool.Annotations.ReadOnlyHint {
			t.Fatalf("annotations %+v", tool.Annotations)
		}
	}
	if !found {
		t.Fatal("add_app_subnet_rules is not listed")
	}
	// Left out, the schema refuses the call: it is required, never defaulted.
	res, text := call(t, cs, "add_app_subnet_rules", map[string]any{"instance_id": "vm_vpc"})
	if !res.IsError || !strings.Contains(text, "acknowledge_subnet_wide") {
		t.Fatalf("missing acknowledgement: %s", text)
	}
	// False is refused before anything is read or written.
	api.reset()
	res, text = call(t, cs, "add_app_subnet_rules", map[string]any{"instance_id": "vm_vpc", "acknowledge_subnet_wide": false})
	if !res.IsError || !strings.Contains(text, "must be true") || !strings.Contains(text, "EVERY server in the subnet") || len(api.all()) != 0 {
		t.Fatalf("false acknowledgement (%d calls): %s", len(api.all()), text)
	}
	// A token for false cannot exist, and a forged one is refused.
	res, text = call(t, cs, "add_app_subnet_rules", map[string]any{"instance_id": "vm_vpc", "acknowledge_subnet_wide": false, "confirmation_token": "forged"})
	if !res.IsError && strings.Contains(text, "rules were added") {
		t.Fatalf("forged: %s", text)
	}
	if n := len(api.calls("POST", "/instances/vm_vpc/app/subnet-rules")); n != 0 {
		t.Fatalf("%d writes without consent", n)
	}
}

func TestAddAppSubnetRulesPreviewsTheSubnetWideEffect(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	res, preview, text := confirm(t, api, cs, "add_app_subnet_rules", map[string]any{"instance_id": "vm_vpc", "acknowledge_subnet_wide": true})
	if res.IsError {
		t.Fatal(text)
	}
	for _, want := range []string{"Add 1 allow rule to VPC subnet", "tcp port 443", "EVERY server in the subnet", "whole internet", "subnet of its own", "removed when the instance is deleted"} {
		if !strings.Contains(preview, want) {
			t.Fatalf("preview lacks %q:\n%s", want, preview)
		}
	}
	calls := api.calls("POST", "/instances/vm_vpc/app/subnet-rules")
	if len(calls) != 1 || calls[0].Body != `{"acknowledge_subnet_wide":true}` || calls[0].IdempotencyKey == "" {
		t.Fatalf("calls %+v", calls)
	}
	if !strings.Contains(text, "fwr_9") || !strings.Contains(text, "were added") {
		t.Fatalf("result:\n%s", text)
	}
	// Nothing missing: refused in the preview, with nothing written.
	api.reset()
	res, text = call(t, cs, "add_app_subnet_rules", map[string]any{"instance_id": "vm_vpc_done", "acknowledge_subnet_wide": true})
	if !res.IsError || !strings.Contains(text, "Nothing to add") {
		t.Fatalf("nothing to add: %s", text)
	}
	// Outside a VPC: refused in the preview.
	res, text = call(t, cs, "add_app_subnet_rules", map[string]any{"instance_id": "vm_1", "acknowledge_subnet_wide": true})
	if !res.IsError || !strings.Contains(text, "not in a VPC subnet") {
		t.Fatalf("not in a VPC: %s", text)
	}
	for _, r := range api.all() {
		if r.Method != "GET" {
			t.Fatalf("wrote %s %s", r.Method, r.Path)
		}
	}
}

func TestOpenAppAdminInAVPCChangesNoSubnetRule(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	api.reset()
	res, preview := call(t, cs, "open_instance_app_admin", map[string]any{"instance_id": "vm_vpc"})
	if res.IsError || !strings.Contains(preview, "No subnet rule changes") || !strings.Contains(preview, "add_app_subnet_rules") {
		t.Fatalf("preview:\n%s", preview)
	}
}

func TestDeleteVPCAppInstanceSaysTheAddressGoesFirst(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	res, preview, text := confirm(t, api, cs, "delete_instance", map[string]any{"instance_id": "vm_vpc"})
	if res.IsError {
		t.Fatal(text)
	}
	if !strings.Contains(preview, "releases that address first") || strings.Contains(preview, "the delete is refused") {
		t.Fatalf("preview:\n%s", preview)
	}
	if !strings.Contains(text, "was released") || !strings.Contains(text, "about a minute later") || strings.Contains(text, "instance vm_vpc deleted") {
		t.Fatalf("result:\n%s", text)
	}
}
