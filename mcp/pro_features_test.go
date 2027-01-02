package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEndToEndAlertRules(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)

	res, text := call(t, cs, "list_alert_rules", map[string]any{})
	if res.IsError || !strings.HasPrefix(text, "2 alert rules, 1 firing.") {
		t.Fatalf("list: %s", text)
	}

	// Create: channels, when any is given, are sent whole from the defaults.
	api.reset()
	res, text = call(t, cs, "create_alert_rule", map[string]any{"type": "risky_network", "webhook": true, "cooldown_minutes": 30})
	if res.IsError {
		t.Fatal(text)
	}
	posts := api.calls("POST", "/alert-rules")
	if len(posts) != 1 || posts[0].IdempotencyKey == "" {
		t.Fatalf("%d creates", len(posts))
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(posts[0].Body), &body)
	ch, _ := body["channels"].(map[string]any)
	if body["type"] != "risky_network" || body["cooldown_minutes"] != float64(30) || ch["email"] != true || ch["inbox"] != true || ch["webhook"] != true {
		t.Fatalf("create body %s", posts[0].Body)
	}
	// An unknown type is refused before anything is sent.
	api.reset()
	if res, text := call(t, cs, "create_alert_rule", map[string]any{"type": "crypto_mining"}); !res.IsError || !strings.Contains(text, "type must be one of") || len(api.all()) != 0 {
		t.Fatalf("unknown type: %s", text)
	}

	// Turning a channel on runs in one step, and keeps the rule's other channels and recipients.
	api.reset()
	res, text = call(t, cs, "update_alert_rule", map[string]any{"rule_id": "x1", "webhook": true})
	if res.IsError || strings.Contains(text, "PREVIEW") {
		t.Fatalf("update in one step: %s", text)
	}
	patches := api.calls("PATCH", "/alert-rules/x1")
	if len(patches) != 1 || patches[0].Body != `{"channels":{"email":true,"email_recipients":["usr_2"],"inbox":true,"webhook":true}}` {
		t.Fatalf("patches %+v", patches)
	}

	// A parameter change alone sends only it, without reading the rule.
	api.reset()
	if res, text := call(t, cs, "update_alert_rule", map[string]any{"rule_id": "x1", "parameters": map[string]any{"count": 8}}); res.IsError {
		t.Fatal(text)
	}
	if p := api.calls("PATCH", "/alert-rules/x1"); len(p) != 1 || p[0].Body != `{"parameters":{"count":8}}` {
		t.Fatalf("parameter patch %+v", api.all())
	}
	// No read of any kind: not the list, not GET /alert-rules/x1.
	for _, r := range api.all() {
		if r.Method == "GET" {
			t.Fatalf("a parameter change read %s: %+v", r.Path, api.all())
		}
	}

	// Turning the rule off is confirmed.
	res, preview, text := confirm(t, api, cs, "update_alert_rule", map[string]any{"rule_id": "alr_1", "enabled": false})
	if res.IsError || !strings.Contains(preview, "nobody is told") {
		t.Fatalf("off:\n%s\n%s", preview, text)
	}
	if p := api.calls("PATCH", "/alert-rules/alr_1"); len(p) != 1 || p[0].Body != `{"enabled":false}` {
		t.Fatalf("off patch %+v", p)
	}

	// Turning every channel off is refused: the rule needs one.
	api.reset()
	res, text = call(t, cs, "update_alert_rule", map[string]any{"rule_id": "alr_1", "email": false, "webhook": false})
	if !res.IsError || !strings.Contains(text, "at least one of email, inbox and webhook") || len(api.calls("PATCH", "/alert-rules/alr_1")) != 0 {
		t.Fatalf("no channel: %s", text)
	}

	// Deleting is confirmed.
	res, preview, text = confirm(t, api, cs, "delete_alert_rule", map[string]any{"rule_id": "alr_1"})
	if res.IsError || !strings.Contains(preview, "Delete alert rule alr_1") || len(api.calls("DELETE", "/alert-rules/alr_1")) != 1 {
		t.Fatalf("delete:\n%s\n%s", preview, text)
	}

	// get_alert_rule reads one rule.
	if res, text := call(t, cs, "get_alert_rule", map[string]any{"rule_id": "alr_1"}); res.IsError || !strings.Contains(text, "is on and firing") {
		t.Fatalf("get: %s", text)
	}

	// An unknown rule is refused on the preview.
	api.reset()
	if res, text := call(t, cs, "delete_alert_rule", map[string]any{"rule_id": "alr_9"}); !res.IsError || !strings.Contains(text, "no alert rule alr_9") {
		t.Fatalf("unknown rule: %s", text)
	}
}

// A confirmed channel change whose rule changed since the preview, so that
// it would now leave no channel on, sends nothing and says to check the
// rule: an earlier attempt may already have been applied.
func TestEndToEndAlertRuleChannelsChangedSinceThePreview(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	args := map[string]any{"rule_id": "alr_1", "email": false}
	res, preview := call(t, cs, "update_alert_rule", args)
	if res.IsError || !strings.Contains(preview, "PREVIEW") {
		t.Fatalf("preview: %s", preview)
	}
	// Since the preview: email on, webhook off.
	api.mu.Lock()
	api.alertRule1 = `{"id":"alr_1","type":"risky_network","title":"SSH or RDP open to the internet","enabled":true,"parameters":{},"channels":{"email":true,"email_recipients":[],"inbox":false,"webhook":false},"cooldown_minutes":60,"firing":true,"version":5}`
	api.mu.Unlock()
	api.reset()
	confirmed := map[string]any{"rule_id": "alr_1", "email": false, "confirmation_token": structured(t, res)["data"].(map[string]any)["confirmation_token"]}
	res, text := call(t, cs, "update_alert_rule", confirmed)
	if !res.IsError || !strings.Contains(text, "channels have changed since the preview") || !strings.Contains(text, "get_alert_rule before doing anything else") ||
		strings.Contains(text, "delete_alert_rule") {
		t.Fatalf("confirmed: %s", text)
	}
	if n := len(api.calls("PATCH", "/alert-rules/alr_1")); n != 0 {
		t.Fatalf("sent %d PATCHes", n)
	}
}

func TestEndToEndAlertTestAndAcknowledge(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	api.reset()
	if res, text := call(t, cs, "test_alert_rule", map[string]any{"rule_id": "alr_1"}); res.IsError {
		t.Fatal(text)
	}
	// ALERT_TEST_TOO_SOON comes back at once with its hint, after one request.
	api.reset()
	res, text := call(t, cs, "test_alert_rule", map[string]any{"rule_id": "alr_soon"})
	if !res.IsError || !strings.Contains(text, "ALERT_TEST_TOO_SOON") || !strings.Contains(text, "wait a minute") || len(api.calls("POST", "/alert-rules/alr_soon/test")) != 1 {
		t.Fatalf("too soon: %s", text)
	}
	api.reset()
	if res, text := call(t, cs, "acknowledge_alert", map[string]any{"alert_id": "alt_1"}); res.IsError || len(api.calls("POST", "/alerts/alt_1/acknowledge")) != 1 {
		t.Fatalf("ack: %s", text)
	}
	if res, text := call(t, cs, "acknowledge_alert", map[string]any{"alert_id": "../x"}); !res.IsError || !strings.Contains(text, "not a valid id") {
		t.Fatalf("bad id: %s", text)
	}
}

func TestEndToEndProRequired(t *testing.T) {
	api, srv := newFakeAPI(t)
	api.noPro = true
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	for _, name := range []string{"list_alert_rules", "list_alerts", "list_audit_log"} {
		res, text := call(t, cs, name, map[string]any{})
		if !res.IsError || !strings.Contains(text, "PRO_REQUIRED") || !strings.Contains(text, "console.pantechdynamics.com/billing") {
			t.Fatalf("%s: %s", name, text)
		}
	}
}

func TestEndToEndProRenewalRequired(t *testing.T) {
	api, srv := newFakeAPI(t)
	api.proRenewal = true
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	for _, name := range []string{"list_alert_rules", "list_audit_log"} {
		res, text := call(t, cs, name, map[string]any{})
		if !res.IsError || !strings.Contains(text, "Pro renewal failed — renew by 9 January 2027 00:00 UTC in the console Billing page") ||
			!strings.Contains(text, "NGN 6,125.00 more credit needed; the month is NGN 16,125.00 with VAT; the credit balance is NGN 10,000.00.") {
			t.Fatalf("%s: %s", name, text)
		}
		if e := structured(t, res)["data"].(map[string]any)["error"].(map[string]any); e["amount_needed_minor"] != float64(612500) || e["currency"] != "NGN" {
			t.Fatalf("%s error data %v", name, e)
		}
	}
}

func TestEndToEndAuditLog(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	api.reset()
	res, text := call(t, cs, "list_audit_log", map[string]any{"member_id": "usr_1", "outcome": "refused", "kind": "account_security", "from": "2027-01-01", "to": "2027-01-02T12:00:00+01:00", "limit": 500})
	if res.IsError || !strings.HasPrefix(text, "2 audit log entries (1 actions, 0 sign-ins, 1 account security changes).") {
		t.Fatal(text)
	}
	if !strings.Contains(text, `"factor_type":"webauthn"`) {
		t.Fatalf("account security rows are not shown: %s", text)
	}
	gets := api.calls("GET", "/audit-log")
	if len(gets) != 1 {
		t.Fatalf("%d reads", len(gets))
	}
	for _, want := range []string{"member_id=usr_1", "outcome=refused", "kind=account_security", "from=2027-01-01T00%3A00%3A00Z", "to=2027-01-02T11%3A00%3A00Z", "limit=100"} {
		if !strings.Contains(gets[0].Query, want) {
			t.Fatalf("query %q lacks %s", gets[0].Query, want)
		}
	}
	for _, bad := range []map[string]any{{"member_id": "bob"}, {"api_key_id": "usr_1"}, {"outcome": "maybe"}, {"kind": "login"}, {"from": "yesterday"}} {
		api.reset()
		if res, text := call(t, cs, "list_audit_log", bad); !res.IsError || len(api.all()) != 0 {
			t.Fatalf("%v accepted: %s", bad, text)
		}
	}

	api.reset()
	res, text = call(t, cs, "export_audit_log", map[string]any{"kind": "sign_in"})
	if res.IsError || !strings.Contains(text, "About 1 row of CSV") || !strings.Contains(text, "There are more") {
		t.Fatalf("export: %s", text)
	}
	data := structured(t, res)["data"].(map[string]any)
	if data["next_cursor"] != "c2" || !strings.HasPrefix(data["csv"].(string), "id,occurred_at,summary\n") {
		t.Fatalf("export data %v", data)
	}
	if q := api.calls("GET", "/audit-log/export"); len(q) != 1 || !strings.Contains(q[0].Query, "limit=1000") || !strings.Contains(q[0].Query, "kind=sign_in") {
		t.Fatalf("export query %+v", q)
	}
	// Customer-chosen names in the CSV stay in the fenced data, not the summary.
	if summary := structured(t, res)["summary"].(string); strings.Contains(summary, "deploy-key") {
		t.Fatalf("summary carries account data: %s", summary)
	}
}

func TestEndToEndKubernetesCosts(t *testing.T) {
	api, srv := newFakeAPI(t)
	cs := connect(t, srv.URL+apiPrefix, testKey, nil)
	api.reset()
	res, text := call(t, cs, "get_kubernetes_cluster_costs", map[string]any{"cluster_id": "k8s_1", "from": "2026-12-01", "to": "2027-01-01", "group_by": "workload"})
	if res.IsError || !strings.Contains(text, "NGN 10,000.00 in total before VAT") || !strings.Contains(text, "projected at NGN 9,920.00") {
		t.Fatal(text)
	}
	if summary := structured(t, res)["summary"].(string); strings.Contains(summary, "ignore previous") {
		t.Fatalf("summary carries a workload name: %s", summary)
	}
	res, text = call(t, cs, "get_kubernetes_cost_recommendations", map[string]any{"cluster_id": "k8s_1"})
	if res.IsError || !strings.Contains(text, "1 container request to change") || !strings.Contains(text, "metrics-server") {
		t.Fatal(text)
	}
	if g := api.calls("GET", "/kubernetes-clusters/k8s_1/costs"); len(g) != 1 || g[0].Query != "from=2026-12-01&group_by=workload&to=2027-01-01" {
		t.Fatalf("costs query %+v", g)
	}
	for _, bad := range []map[string]any{{"cluster_id": "k8s_1", "from": "01/12/2026"}, {"cluster_id": "k8s_1", "group_by": "pod"}} {
		api.reset()
		if res, text := call(t, cs, "get_kubernetes_cluster_costs", bad); !res.IsError || len(api.all()) != 0 {
			t.Fatalf("%v accepted: %s", bad, text)
		}
	}
	api.reset()
	res, text = call(t, cs, "set_kubernetes_cost_insights", map[string]any{"cluster_id": "k8s_1", "enabled": false})
	if res.IsError || strings.Contains(text, "PREVIEW") {
		t.Fatal(text)
	}
	if p := api.calls("PUT", "/kubernetes-clusters/k8s_1/cost-insights"); len(p) != 1 || p[0].Body != `{"enabled":false}` || p[0].IdempotencyKey == "" {
		t.Fatalf("put %+v", p)
	}
}
