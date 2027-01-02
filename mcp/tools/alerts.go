package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// Monitoring and alerts (Pantech Pro): rules that tell the organization when
// something unusual happens, and the alerts they fired. Alerts only tell;
// nothing is blocked. Turning a rule off, taking a channel away or deleting a
// rule silences a security signal, so those are confirmed: a planted
// instruction must not be able to switch the organization's alarms off in one
// step.

// alertTypes are the rule types the API knows, each one rule per
// organization.
var alertTypes = []string{
	pantech.AlertTypeVMBurst, pantech.AlertTypeDeleteBurst, pantech.AlertTypeSpendSpike, pantech.AlertTypeSignInNewCountry,
	pantech.AlertTypeFailedSignIns, pantech.AlertTypeAPIKeyNewLocation, pantech.AlertTypeTeamChange,
	pantech.AlertTypeRiskyNetwork, pantech.AlertTypeHighEgress,
}

const alertTypesHelp = "vm_burst (count [5] servers created within window_minutes [10]), delete_burst (count [3] servers, databases or volumes deleted within window_minutes [10]), spend_spike (today's spend at multiplier_percent [200] of the 14-day daily average, 0 turns that off, or over daily_budget_minor / monthly_budget_minor in minor units), sign_in_new_country (no parameters), failed_sign_ins (count [5] failed sign-ins of one member within window_minutes [15]), api_key_new_location (a key used from an address it has not used in lookback_days [30]), team_change (no parameters), risky_network (SSH or RDP opened to the internet; no parameters), high_egress (a server's last hour of outbound traffic at multiplier_percent [500] of its 7-day hourly average and at least floor_mb [1024])"

const proNote = " Part of Pantech Pro: without it the API answers PRO_REQUIRED, and PRO_RENEWAL_REQUIRED while a renewal is unpaid."

type alertRuleInput struct {
	RuleID string `json:"rule_id" jsonschema:"The rule's id, alr_… (from list_alert_rules)."`
}

type createAlertRuleInput struct {
	Type            string           `json:"type" jsonschema:"The rule type; one rule per type. One of: vm_burst, delete_burst, spend_spike, sign_in_new_country, failed_sign_ins, api_key_new_location, team_change, risky_network, high_egress."`
	Parameters      map[string]int64 `json:"parameters,omitempty" jsonschema:"Optional: the type's parameters to set (the others keep their defaults), e.g. {\"count\": 10, \"window_minutes\": 15}. Each type takes only its own; see the tool description."`
	Enabled         *bool            `json:"enabled,omitempty" jsonschema:"Default true."`
	Email           *bool            `json:"email,omitempty" jsonschema:"Email the recipients. Default true."`
	Inbox           *bool            `json:"inbox,omitempty" jsonschema:"An in-app notice for the same people. Default true."`
	Webhook         *bool            `json:"webhook,omitempty" jsonschema:"Send alert.fired to the organization's webhooks that subscribe to it. Default false."`
	EmailRecipients []string         `json:"email_recipients,omitempty" jsonschema:"Optional: up to 20 member user ids (usr_…). Left out: the active owners and admins."`
	CooldownMinutes int              `json:"cooldown_minutes,omitempty" jsonschema:"At most one alert per cooldown, 5 to 10080 minutes. Default 60."`
}

type updateAlertRuleInput struct {
	RuleID          string           `json:"rule_id" jsonschema:"The rule's id, alr_… (from list_alert_rules)."`
	Enabled         *bool            `json:"enabled,omitempty" jsonschema:"Turn the rule on or off. Left out: unchanged."`
	Parameters      map[string]int64 `json:"parameters,omitempty" jsonschema:"Optional: parameters to change, merged onto the rule's."`
	Email           *bool            `json:"email,omitempty" jsonschema:"Email the recipients. Left out: unchanged."`
	Inbox           *bool            `json:"inbox,omitempty" jsonschema:"In-app notice. Left out: unchanged."`
	Webhook         *bool            `json:"webhook,omitempty" jsonschema:"alert.fired to subscribed webhooks. Left out: unchanged."`
	EmailRecipients []string         `json:"email_recipients,omitzero" jsonschema:"Optional: the new recipients, up to 20 member user ids (usr_…); an empty list means the active owners and admins. Left out: unchanged."`
	CooldownMinutes int              `json:"cooldown_minutes,omitempty" jsonschema:"5 to 10080 minutes. Left out: unchanged."`
	Confirmation
}

type deleteAlertRuleInput struct {
	RuleID string `json:"rule_id" jsonschema:"The rule's id, alr_… (from list_alert_rules)."`
	Confirmation
}

type alertInput struct {
	AlertID string `json:"alert_id" jsonschema:"The alert's id, alt_… (from list_alerts)."`
}

func checkAlertSettings(params map[string]int64, recipients []string, cooldown int) error {
	if len(params) > 10 {
		return errorf("parameters takes at most a few names; see the tool description for each type's.")
	}
	for name := range params {
		if !idPattern.MatchString(name) {
			return errorf("parameters names are lowercase words such as count or window_minutes.")
		}
	}
	if len(recipients) > 20 {
		return errorf("email_recipients lists at most 20 members.")
	}
	for _, r := range recipients {
		if !strings.HasPrefix(r, "usr_") || checkIDs("email_recipients", r) != nil {
			return errorf("email_recipients must be member user ids (usr_…).")
		}
	}
	if cooldown != 0 && (cooldown < 5 || cooldown > 10080) {
		return errorf("cooldown_minutes must be 5 to 10080.")
	}
	return nil
}

func (in createAlertRuleInput) request() (pantech.CreateAlertRuleRequest, error) {
	if !slices.Contains(alertTypes, in.Type) {
		return pantech.CreateAlertRuleRequest{}, errorf("type must be one of: %s.", strings.Join(alertTypes, ", "))
	}
	if err := checkAlertSettings(in.Parameters, in.EmailRecipients, in.CooldownMinutes); err != nil {
		return pantech.CreateAlertRuleRequest{}, err
	}
	req := pantech.CreateAlertRuleRequest{Type: in.Type, Enabled: in.Enabled, Parameters: in.Parameters}
	if in.CooldownMinutes != 0 {
		req.CooldownMinutes = pantech.Ptr(in.CooldownMinutes)
	}
	if in.Email != nil || in.Inbox != nil || in.Webhook != nil || len(in.EmailRecipients) > 0 {
		// Channels are sent whole: start from the API's defaults.
		ch := pantech.AlertChannels{Email: true, Inbox: true, EmailRecipients: in.EmailRecipients}
		setBool(&ch.Email, in.Email)
		setBool(&ch.Inbox, in.Inbox)
		setBool(&ch.Webhook, in.Webhook)
		req.Channels = &ch
	}
	return req, nil
}

func setBool(dst *bool, v *bool) {
	if v != nil {
		*dst = *v
	}
}

// silencesAlerts reports whether an update turns the rule off or takes a
// channel away: those are confirmed.
func silencesAlerts(in updateAlertRuleInput) bool {
	return isFalse(in.Enabled) || isFalse(in.Email) || isFalse(in.Inbox) || isFalse(in.Webhook)
}

func (in updateAlertRuleInput) changesChannels() bool {
	return in.Email != nil || in.Inbox != nil || in.Webhook != nil || in.EmailRecipients != nil
}

// request builds the PATCH body. The API replaces channels as a whole, so a
// channel change is applied to the rule's current channels.
func (in updateAlertRuleInput) request(current *pantech.AlertRule) (pantech.UpdateAlertRuleRequest, error) {
	if err := checkAlertSettings(in.Parameters, in.EmailRecipients, in.CooldownMinutes); err != nil {
		return pantech.UpdateAlertRuleRequest{}, err
	}
	req := pantech.UpdateAlertRuleRequest{Enabled: in.Enabled, Parameters: in.Parameters}
	if in.CooldownMinutes != 0 {
		req.CooldownMinutes = pantech.Ptr(in.CooldownMinutes)
	}
	if in.changesChannels() {
		ch := current.Channels
		setBool(&ch.Email, in.Email)
		setBool(&ch.Inbox, in.Inbox)
		setBool(&ch.Webhook, in.Webhook)
		if in.EmailRecipients != nil {
			ch.EmailRecipients = in.EmailRecipients
		}
		if !ch.Email && !ch.Inbox && !ch.Webhook {
			return pantech.UpdateAlertRuleRequest{}, errNoAlertChannel
		}
		req.Channels = &ch
	}
	if req.Enabled == nil && req.Parameters == nil && req.CooldownMinutes == nil && req.Channels == nil {
		return pantech.UpdateAlertRuleRequest{}, errorf("Nothing to change: give enabled, parameters, email, inbox, webhook, email_recipients or cooldown_minutes.")
	}
	return req, nil
}

// errNoAlertChannel refuses a change that would leave a rule with no
// channel on.
var errNoAlertChannel = errorf("A rule needs at least one of email, inbox and webhook on: to silence it, set enabled to false, or delete it with delete_alert_rule.")

// findAlertRule reads one rule.
func (c *Call) findAlertRule(ctx context.Context, id string) (*pantech.AlertRule, error) {
	rule, err := c.Client.Alerts.GetRule(ctx, id)
	if pantech.IsCode(err, pantech.CodeAlertRuleNotFound) {
		return nil, errorf("There is no alert rule %s. Call list_alert_rules for the rules' ids.", id)
	}
	return rule, err
}

func alertRuleText(r *pantech.AlertRule) string {
	state := "on"
	if !r.Enabled {
		state = "off"
	}
	text := fmt.Sprintf("Alert rule %s (%s) is %s", r.ID, arg(r.Type), state)
	if r.Firing {
		text += " and firing"
	}
	return text + "."
}

func init() {
	add(Spec{
		Name: "list_alert_rules", Title: "List alert rules",
		Description: "List the organization's alert rules (Monitoring and alerts): for each, its type, whether it is on and firing, its parameters, channels (email, inbox, webhook) and cooldown; the catalogue of alert types with each parameter's default and range (alert_types); and where the database alert rules are (they stay on each database). There is at most one rule per type." + proNote,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /alert-rules"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		list, err := c.Client.Alerts.ListRules(ctx)
		if err != nil {
			return nil, err
		}
		firing := 0
		for _, r := range list.Data {
			if r.Firing {
				firing++
			}
		}
		return ok(fmt.Sprintf("%s, %d firing.", plural(len(list.Data), "alert rule", "alert rules"), firing), list)
	})

	add(Spec{
		Name: "get_alert_rule", Title: "Get an alert rule",
		Description: "Get one alert rule: its type, whether it is on and firing, when it last fired, its parameters, channels, recipients and cooldown." + proNote,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /alert-rules/{alert_rule_id}"},
	}, func(ctx context.Context, c *Call, in alertRuleInput) (*Result, error) {
		if err := checkIDs("rule_id", in.RuleID); err != nil {
			return nil, err
		}
		rule, err := c.findAlertRule(ctx, in.RuleID)
		if err != nil {
			return nil, err
		}
		return ok(alertRuleText(rule), rule)
	})

	add(Spec{
		Name: "create_alert_rule", Title: "Create an alert rule",
		Description: "Add an alert rule that tells the organization when something unusual happens. It only tells; nothing is blocked. One rule per type: a second answers ALERT_RULE_EXISTS, so change that rule with update_alert_rule instead. list_alert_rules has each type's parameters and ranges (alert_types). Types and their parameters (defaults in brackets): " + alertTypesHelp + ". Left out: on, email and inbox to the owners and admins, a 60-minute cooldown. Only events after the rule is created count. No charge beyond Pantech Pro." + proNote,
		Risk:        Write,
		Routes:      []string{"POST /alert-rules"},
	}, func(ctx context.Context, c *Call, in createAlertRuleInput) (*Result, error) {
		req, err := in.request()
		if err != nil {
			return nil, err
		}
		rule, err := c.Client.Alerts.CreateRule(ctx, req, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok("Created. "+alertRuleText(rule)+" Send a test with test_alert_rule.", rule)
	})

	addConfirmedWith(Spec{
		Name: "update_alert_rule", Title: "Change an alert rule",
		Description: "Change an alert rule: turn it on or off, change its parameters (merged onto the rule's), channels, recipients or cooldown. Fields left out stay as they are. Any change starts the rule over: it is no longer firing and only events from now on count. Turning the rule off or turning a channel off is confirmed, because it silences a security signal." + proNote,
		Risk:        Destructive, Destructive: true, Idempotent: true,
		ConfirmWhen: "when it turns the rule off or turns email, inbox or webhook off",
		Routes:      []string{"GET /alert-rules/{alert_rule_id}", "PATCH /alert-rules/{alert_rule_id}"},
	}, confirmOptions[updateAlertRuleInput]{
		when: silencesAlerts,
	}, func(ctx context.Context, c *Call, in updateAlertRuleInput) (*Preview, error) {
		if err := checkIDs("rule_id", in.RuleID); err != nil {
			return nil, err
		}
		rule, err := c.findAlertRule(ctx, in.RuleID)
		if err != nil {
			return nil, err
		}
		req, err := in.request(rule)
		if err != nil {
			return nil, err
		}
		warning := "The organization stops hearing about this through the channels turned off."
		if isFalse(in.Enabled) {
			warning = "While the rule is off, nobody is told when this happens in the organization."
		}
		return &Preview{
			Action:   fmt.Sprintf("Change alert rule %s (%s); the change is in the data.", rule.ID, arg(rule.Type)),
			Warnings: []string{warning},
			Data:     map[string]any{"rule": rule, "change": req},
		}, nil
	}, func(ctx context.Context, c *Call, in updateAlertRuleInput) (*Result, error) {
		if err := checkIDs("rule_id", in.RuleID); err != nil {
			return nil, err
		}
		var current *pantech.AlertRule
		if in.changesChannels() {
			var err error
			if current, err = c.findAlertRule(ctx, in.RuleID); err != nil {
				return nil, err
			}
		}
		req, err := in.request(current)
		if errors.Is(err, errNoAlertChannel) && c.idemKey != "" {
			// Confirmed, so the preview left a channel on: the rule's
			// channels changed since, perhaps by this very change, applied
			// once already with its answer lost.
			return nil, errorf("Nothing was sent: the rule's channels have changed since the preview (an earlier attempt of this change may already have been applied), and this change would now leave no channel on. Check the rule with get_alert_rule before doing anything else.")
		}
		if err != nil {
			return nil, err
		}
		rule, err := c.Client.Alerts.UpdateRule(ctx, in.RuleID, req, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok("Saved. "+alertRuleText(rule), rule)
	})

	addConfirmed(Spec{
		Name: "delete_alert_rule", Title: "Delete an alert rule",
		Description: "Delete an alert rule: nobody is told about that kind of event any more. Its past alerts stay in the history. To pause it instead, set enabled to false with update_alert_rule." + proNote,
		Risk:        Destructive, Destructive: true,
		Routes: []string{"GET /alert-rules/{alert_rule_id}", "DELETE /alert-rules/{alert_rule_id}"},
	}, func(ctx context.Context, c *Call, in deleteAlertRuleInput) (*Preview, error) {
		if err := checkIDs("rule_id", in.RuleID); err != nil {
			return nil, err
		}
		rule, err := c.findAlertRule(ctx, in.RuleID)
		if err != nil {
			return nil, err
		}
		return &Preview{
			Action:   fmt.Sprintf("Delete alert rule %s (%s).", rule.ID, arg(rule.Type)),
			Warnings: []string{"After this, nobody is told when this happens in the organization. Past alerts stay in the history."},
			Data:     rule,
		}, nil
	}, func(ctx context.Context, c *Call, in deleteAlertRuleInput) (*Result, error) {
		if err := checkIDs("rule_id", in.RuleID); err != nil {
			return nil, err
		}
		if err := c.Client.Alerts.DeleteRule(ctx, in.RuleID, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Alert rule %s deleted.", in.RuleID), nil)
	})

	add(Spec{
		Name: "test_alert_rule", Title: "Send a test alert",
		Description: "Send a test alert through the rule's channels (email, inbox, and alert.fired with test true to subscribed webhooks), with example facts, so the user can check it reaches them. The rule is not changed. At most one test a minute per rule (ALERT_TEST_TOO_SOON otherwise)." + proNote,
		Risk:        Write,
		Routes:      []string{"POST /alert-rules/{alert_rule_id}/test"},
	}, func(ctx context.Context, c *Call, in alertRuleInput) (*Result, error) {
		if err := checkIDs("rule_id", in.RuleID); err != nil {
			return nil, err
		}
		a, err := c.Client.Alerts.TestRule(ctx, in.RuleID, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Test alert %s queued; it is sent within seconds.", a.ID), a)
	})

	add(Spec{
		Name: "list_alerts", Title: "List alerts",
		Description: "List the alerts the organization's rules fired and the tests sent, newest first: each with its severity, a plain-English summary and suggested action, the facts behind it, console links and whether someone acknowledged it. Paginated." + proNote,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /alerts"},
	}, func(ctx context.Context, c *Call, in pageInput) (*Result, error) {
		page, err := c.Client.Alerts.List(ctx, in.params())
		if err != nil {
			return nil, err
		}
		return pageResult(page, "alert", "alerts")
	})

	add(Spec{
		Name: "acknowledge_alert", Title: "Acknowledge an alert",
		Description: "Mark an alert seen. Acknowledging again keeps the first time and person. Acknowledge only what the user says they have looked at." + proNote,
		Risk:        Write, Idempotent: true,
		Routes: []string{"POST /alerts/{alert_id}/acknowledge"},
	}, func(ctx context.Context, c *Call, in alertInput) (*Result, error) {
		if err := checkIDs("alert_id", in.AlertID); err != nil {
			return nil, err
		}
		a, err := c.Client.Alerts.Acknowledge(ctx, in.AlertID, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Alert %s acknowledged.", a.ID), a)
	})
}
