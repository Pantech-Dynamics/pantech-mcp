package tools

import (
	"context"
	"fmt"
	"strings"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// One-click apps. There is deliberately no tool that reveals a preseeded
// app's generated administrator password: like every other password it stays
// out of the AI app's transcript (see excluded.go). The user reads it once in
// the console.

type appInput struct {
	Slug string `json:"slug" jsonschema:"The app's slug from list_apps, e.g. wordpress."`
}

type openAppAdminInput struct {
	InstanceID string `json:"instance_id" jsonschema:"The instance's id, vm_…"`
	Confirmation
}

// addAppSubnetRulesInput has no omitempty on acknowledge_subnet_wide, so the
// schema requires it: the model must pass it explicitly, and only true is
// accepted. It is never defaulted.
type addAppSubnetRulesInput struct {
	InstanceID            string `json:"instance_id" jsonschema:"The instance's id, vm_…"`
	AcknowledgeSubnetWide bool   `json:"acknowledge_subnet_wide" jsonschema:"Required, and must be true: the user confirms they understand that a subnet rule admits traffic to EVERY server in the subnet, not only this instance. Set it only after the user has seen required_subnet_rules (get_instance_app) and agreed; never set it on your own."`
	Confirmation
}

// subnetWideWarning is the effect the user must accept before any subnet
// rule is added for an app.
const subnetWideWarning = "A subnet rule admits traffic to EVERY server in the subnet, not only this instance: each port below also opens on the other servers there. Safer alternatives: put the app in a subnet of its own, or add narrower rules with add_firewall_rule."

// missingSubnetRules is the rules an app in a VPC subnet needs that its
// subnet does not admit yet.
func missingSubnetRules(app *pantech.InstanceApp) []pantech.InstanceAppSubnetRule {
	var out []pantech.InstanceAppSubnetRule
	for _, r := range app.RequiredSubnetRules {
		if !r.Present {
			out = append(out, r)
		}
	}
	return out
}

// inVPC reports whether the app's instance is in a VPC subnet.
func inVPC(app *pantech.InstanceApp) bool { return app.SubnetID != nil && *app.SubnetID != "" }

// subnetRulePhrase is "allow tcp 443 from 0.0.0.0/0 (the whole internet)".
func subnetRulePhrase(r pantech.InstanceAppSubnetRule) string {
	return fmt.Sprintf("%s %s %s %s", arg(r.Action), arg(r.Direction), describePorts(r.Protocol, r.PortStart, r.PortEnd), cidrPhrase(r.Direction, r.Source))
}

func init() {
	add(Spec{
		Name: "list_apps", Title: "List one-click apps",
		Description: "List the one-click apps Pantech can install on a new instance at first boot (pinned, tested versions): each app's smallest plan and minimums, ports, how its administrator is set up (admin_mode preseeded or first_visitor) and the app_settings it needs. Create one with create_instance and app_slug. Available where one-click apps are enabled for the organization.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /apps"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		apps, err := c.Client.Apps.List(ctx)
		if err != nil {
			return nil, err
		}
		return ok(plural(len(apps), "app", "apps")+".", apps)
	})

	add(Spec{
		Name: "get_app", Title: "Get a one-click app",
		Description: "Get one one-click app: its version, smallest plan (min_plan_slug) and minimums, ports, admin_mode, whether app_settings.admin_email is required and whether it takes a domain. Read it before create_instance with app_slug.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /apps/{slug}"},
	}, func(ctx context.Context, c *Call, in appInput) (*Result, error) {
		if err := checkIDs("slug", in.Slug); err != nil {
			return nil, err
		}
		app, err := c.Client.Apps.Get(ctx, in.Slug)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("App %s, admin mode %s, smallest plan %s.", arg(app.Slug), arg(app.AdminMode), arg(app.MinPlanSlug)), app)
	})

	add(Spec{
		Name: "get_instance_app", Title: "Get an instance's app",
		Description: "Get the one-click app on an instance: where it answers (url), its admin mode, whether its admin page is still limited to the admin address (admin_open), the firewall rules Pantech made for it, and whether the user can still read its generated password (password_available). The password itself is never returned here: the user reads it once in the console (the instance's App tab). In a VPC subnet Pantech changes no subnet rule by itself (firewall_managed is false): required_subnet_rules lists the ingress rules the app needs, each with present (the subnet already admits it) and a suggested number, and subnet_access is configured_by_customer once all are in place, not_configured otherwise. added_subnet_rule_ids are rules Pantech added at the user's request (add_app_subnet_rules).",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /instances/{instance_id}/app"},
	}, func(ctx context.Context, c *Call, in instanceInput) (*Result, error) {
		if err := checkIDs("instance_id", in.InstanceID); err != nil {
			return nil, err
		}
		app, err := c.Client.Instances.GetApp(ctx, in.InstanceID)
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("Instance %s runs app %s %s.", app.InstanceID, arg(app.AppSlug), arg(app.AppVersion))
		if app.PasswordAvailable {
			text += " Its generated admin password has not been read yet: the user reads it once in the console (the instance's App tab); it is deleted after 7 days if never read."
		}
		if !app.AdminOpen {
			text += " Its admin page answers only the admin address: once the user has made their own account, open_instance_app_admin opens it to everyone."
		}
		if inVPC(app) {
			missing := missingSubnetRules(app)
			switch {
			case len(missing) == 0:
				text += fmt.Sprintf(" It is in VPC subnet %s, which already admits every rule the app needs.", arg(*app.SubnetID))
			default:
				text += fmt.Sprintf(" It is in VPC subnet %s, which does not admit %s the app needs yet (see required_subnet_rules), so the app is not reachable from the internet. Pantech never changes subnet rules by itself, because a subnet rule admits traffic to every server in the subnet. Explain that to the user and let them choose: a subnet of the app's own, narrower rules with add_firewall_rule, or add_app_subnet_rules.",
					arg(*app.SubnetID), plural(len(missing), "rule", "rules"))
			}
		}
		return ok(text, app)
	})

	addConfirmed(Spec{
		Name: "open_instance_app_admin", Title: "Open an app's admin page to everyone",
		Description: "For a first_visitor app (whoever opens its admin page first becomes its administrator), open the admin page to the whole internet. Call it only after the user confirms they have created their own administrator account in the app: before that, anyone could claim it. SSH stays limited to the admin address. Refused when the instance uses a firewall the user chose: they open the port there themselves. In a VPC subnet no subnet rule changes: afterwards required_subnet_rules lists the admin port from 0.0.0.0/0, which the user adds themselves or with add_app_subnet_rules.",
		Risk:        Exposure,
		Routes:      []string{"GET /instances/{instance_id}/app", "POST /instances/{instance_id}/app/open-admin"},
	}, func(ctx context.Context, c *Call, in openAppAdminInput) (*Preview, error) {
		if err := checkIDs("instance_id", in.InstanceID); err != nil {
			return nil, err
		}
		app, err := c.Client.Instances.GetApp(ctx, in.InstanceID)
		if err != nil {
			return nil, err
		}
		if app.AdminOpen {
			return nil, errorf("The admin page of the app on instance %s is already open to everyone.", app.InstanceID)
		}
		if !app.FirewallManaged && !inVPC(app) {
			return nil, errorf("Instance %s uses a firewall the user chose, so Pantech does not change it: open the admin page's port there.", app.InstanceID)
		}
		p := &Preview{
			Action: fmt.Sprintf("Open the admin page of app %s on instance %s to the whole internet (SSH stays limited to the admin address).", arg(app.AppSlug), app.InstanceID),
			Warnings: []string{
				"Only do this once the user has created their own administrator account in the app: until then, the first person to open the page becomes its administrator.",
			},
			Data: map[string]any{"app": app},
		}
		if inVPC(app) {
			p.Action = fmt.Sprintf("Record that the admin page of app %s on instance %s may answer the whole internet (SSH stays limited to the admin address). No subnet rule changes.", arg(app.AppSlug), app.InstanceID)
			p.Warnings = append(p.Warnings, "The instance is in a VPC subnet: the admin page becomes reachable only once the subnet admits its port from 0.0.0.0/0. Afterwards get_instance_app lists that rule in required_subnet_rules; the user adds it themselves or with add_app_subnet_rules.")
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in openAppAdminInput) (*Result, error) {
		app, err := c.Client.Instances.OpenAppAdmin(ctx, in.InstanceID, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("The admin page of the app on instance %s now answers everyone.", app.InstanceID)
		if inVPC(app) && len(missingSubnetRules(app)) > 0 {
			text = fmt.Sprintf("The admin page of the app on instance %s may now answer everyone, once its subnet admits the port: see required_subnet_rules.", app.InstanceID)
		}
		return ok(text, app)
	})

	addConfirmed(Spec{
		Name: "add_app_subnet_rules", Title: "Add the subnet rules a VPC app needs",
		Description: "For a one-click app instance in a VPC subnet: add the ingress rules its subnet does not admit yet (required_subnet_rules from get_instance_app), as allow rules at the suggested numbers. Pantech never does this by itself, because a subnet rule admits traffic to EVERY server in the subnet, not only this instance. Use it only when the user, having seen the rules and that effect, chooses it over a subnet of the app's own or narrower rules (add_firewall_rule). acknowledge_subnet_wide must be true, and only the user can give it. Rules already admitted are left alone; the user's own rules are never changed; the rules added are removed when the instance is deleted. Refused outside a VPC (APP_NOT_IN_VPC).",
		Risk:        Exposure, Destructive: true, Idempotent: true,
		Routes: []string{"GET /instances/{instance_id}/app", "POST /instances/{instance_id}/app/subnet-rules"},
	}, func(ctx context.Context, c *Call, in addAppSubnetRulesInput) (*Preview, error) {
		if err := checkIDs("instance_id", in.InstanceID); err != nil {
			return nil, err
		}
		if !in.AcknowledgeSubnetWide {
			return nil, errorf("acknowledge_subnet_wide must be true. %s Show the user required_subnet_rules from get_instance_app, explain this, and call again with acknowledge_subnet_wide true only if they agree.", subnetWideWarning)
		}
		app, err := c.Client.Instances.GetApp(ctx, in.InstanceID)
		if err != nil {
			return nil, err
		}
		if !inVPC(app) {
			return nil, errorf("Instance %s is not in a VPC subnet: its own firewall already carries the app's ports, so there are no subnet rules to add.", app.InstanceID)
		}
		missing := missingSubnetRules(app)
		if len(missing) == 0 {
			return nil, errorf("Nothing to add: subnet %s already admits every rule the app on instance %s needs.", arg(*app.SubnetID), app.InstanceID)
		}
		phrases := make([]string, len(missing))
		for i, r := range missing {
			phrases[i] = subnetRulePhrase(r)
		}
		warnings := []string{subnetWideWarning}
		for _, r := range missing {
			if isAnywhere(r.Source) {
				warnings = append(warnings, "At least one rule admits the whole internet (0.0.0.0/0): that port becomes reachable from anywhere on every server in the subnet.")
				break
			}
		}
		warnings = append(warnings, "A deny rule of the user's with a lower number still takes precedence. The rules added are removed when the instance is deleted.")
		return &Preview{
			Action:   fmt.Sprintf("Add %s to VPC subnet %s for the app on instance %s: %s.", plural(len(missing), "allow rule", "allow rules"), arg(*app.SubnetID), app.InstanceID, strings.Join(phrases, "; ")),
			Warnings: warnings,
			Data:     map[string]any{"subnet_id": *app.SubnetID, "rules_to_add": missing, "required_subnet_rules": app.RequiredSubnetRules},
		}, nil
	}, func(ctx context.Context, c *Call, in addAppSubnetRulesInput) (*Result, error) {
		if !in.AcknowledgeSubnetWide {
			return nil, errorf("acknowledge_subnet_wide must be true. %s", subnetWideWarning)
		}
		app, err := c.Client.Instances.AddAppSubnetRules(ctx, in.InstanceID, pantech.AddAppSubnetRulesRequest{AcknowledgeSubnetWide: true}, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("The missing subnet rules for the app on instance %s were added (%s added at the user's request in all, listed in added_subnet_rule_ids). They take a few seconds to apply and are removed when the instance is deleted.", app.InstanceID, plural(len(app.AddedSubnetRuleIDs), "rule", "rules")), app)
	})
}
