package tools

import (
	"context"
	"fmt"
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
		Description: "Get the one-click app on an instance: where it answers (url), its admin mode, whether its admin page is still limited to the admin address (admin_open), the firewall rules Pantech made for it, and whether the user can still read its generated password (password_available). The password itself is never returned here: the user reads it once in the console (the instance's App tab).",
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
		return ok(text, app)
	})

	addConfirmed(Spec{
		Name: "open_instance_app_admin", Title: "Open an app's admin page to everyone",
		Description: "For a first_visitor app (whoever opens its admin page first becomes its administrator), open the admin page to the whole internet. Call it only after the user confirms they have created their own administrator account in the app: before that, anyone could claim it. SSH stays limited to the admin address. Refused when the instance uses a firewall the user chose: they open the port there themselves.",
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
		if !app.FirewallManaged {
			return nil, errorf("Instance %s uses a firewall the user chose, so Pantech does not change it: open the admin page's port there.", app.InstanceID)
		}
		return &Preview{
			Action: fmt.Sprintf("Open the admin page of app %s on instance %s to the whole internet (SSH stays limited to the admin address).", arg(app.AppSlug), app.InstanceID),
			Warnings: []string{
				"Only do this once the user has created their own administrator account in the app: until then, the first person to open the page becomes its administrator.",
			},
			Data: map[string]any{"app": app},
		}, nil
	}, func(ctx context.Context, c *Call, in openAppAdminInput) (*Result, error) {
		app, err := c.Client.Instances.OpenAppAdmin(ctx, in.InstanceID, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("The admin page of the app on instance %s now answers everyone.", app.InstanceID), app)
	})
}
