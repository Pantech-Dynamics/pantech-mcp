package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strings"
	"unicode/utf8"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// maxUserData is the API's limit on cloud-init user data, in bytes.
const maxUserData = 10240

// userDataHeaders are the first lines cloud-init user data may start with.
var userDataHeaders = []string{"#cloud-config", "#!", "#cloud-boothook", "## template: jinja", "Content-Type: multipart/mixed"}

// checkUserData applies the API's rules to user data before it is sent, so
// the model gets a clear message instead of a refused order.
func checkUserData(field, ud string) error {
	if ud == "" {
		return nil
	}
	if len(ud) > maxUserData {
		return errorf("%s is %d bytes; at most %d are allowed. Move large files to object storage and download them from the script.", field, len(ud), maxUserData)
	}
	if !utf8.ValidString(ud) {
		return errorf("%s must be UTF-8 text: send the script itself, not base64 or gzip.", field)
	}
	if userDataKind(ud) == "" {
		return errorf("%s must start with #cloud-config, #!, #cloud-boothook, ## template: jinja or Content-Type: multipart/mixed: send the text itself, not base64.", field)
	}
	return nil
}

// userDataKind names the kind of user data from its first line, or "" when
// cloud-init would not recognise it.
func userDataKind(ud string) string {
	for _, h := range userDataHeaders {
		if strings.HasPrefix(ud, h) {
			switch h {
			case "#cloud-config":
				return "cloud-config"
			case "#!":
				return "script"
			case "#cloud-boothook":
				return "boothook"
			case "## template: jinja":
				return "jinja template"
			default:
				return "multipart"
			}
		}
	}
	return ""
}

// userDataSummary stands in for user data in previews and logs: its kind,
// size and a short fingerprint, never its content, which may hold secrets.
func userDataSummary(ud string) map[string]any {
	sum := sha256.Sum256([]byte(ud))
	return map[string]any{"kind": userDataKind(ud), "bytes": len(ud), "sha256_prefix": hex.EncodeToString(sum[:6])}
}

// requestView is the create request as a preview shows it: user data is
// summarised, never echoed.
func (in createInstanceInput) requestView() map[string]any {
	m, err := asMap(in.request())
	if err != nil {
		return map[string]any{}
	}
	if in.UserData != "" {
		m["user_data"] = userDataSummary(in.UserData)
	}
	return m
}

// checkSource checks which image the instance starts from: exactly one of
// image_slug and image_id, or an app (with its own image), and valid user
// data and app settings.
func (in createInstanceInput) checkSource() error {
	if err := checkOptionalIDs("image_id", in.ImageID, "app_slug", in.AppSlug); err != nil {
		return err
	}
	if in.AppSlug == "" {
		if in.AppSettings != nil {
			return errorf("app_settings is only for app_slug.")
		}
		if (in.ImageSlug == "") == (in.ImageID == "") {
			return errorf("Give image_slug (a catalogue image from list_images) or image_id (a custom image), not both and not neither.")
		}
	} else {
		if in.UserData != "" {
			return errorf("user_data cannot be sent with app_slug: the app installs itself at first boot. Leave one out.")
		}
		if in.ImageID != "" || in.Encrypted {
			return errorf("An app installs only on its own image: leave out image_id and encrypted.")
		}
		if s := in.AppSettings; s != nil {
			if len(s.AdminEmail) > 254 || (s.AdminEmail != "" && !strings.Contains(s.AdminEmail, "@")) {
				return errorf("app_settings.admin_email must be an email address of at most 254 characters.")
			}
			if len(s.Domain) > 253 {
				return errorf("app_settings.domain must be a host name of at most 253 characters.")
			}
			if s.AdminAccessCIDR != "" {
				if err := checkAdminAccessCIDR(s.AdminAccessCIDR); err != nil {
					return err
				}
			}
			if s.PublicIP && placementOf(in.SubnetID, in.NetworkID) != "vpc" {
				return errorf("app_settings.public_ip is only for an instance in a VPC subnet; a standard instance has its own public address.")
			}
		}
	}
	return checkUserData("user_data", in.UserData)
}

// checkAdminAccessCIDR accepts one public IPv4 address or a /16 to /32 range,
// as the API does: the admin page of a first_visitor app must not answer the
// whole internet before its administrator exists.
func checkAdminAccessCIDR(s string) error {
	bad := errorf("app_settings.admin_access_cidr must be the user's own public IPv4 address (for example 198.51.100.7/32) or a /16 to /32 range.")
	p, err := netip.ParsePrefix(s)
	if err != nil {
		a, aerr := netip.ParseAddr(s)
		if aerr != nil {
			return bad
		}
		p = netip.PrefixFrom(a, 32)
	}
	a := p.Addr()
	if !a.Is4() || p.Bits() < 16 || a.IsPrivate() || a.IsLoopback() || a.IsUnspecified() || a.IsLinkLocalUnicast() || a.IsMulticast() {
		return bad
	}
	return nil
}

// instanceSource is what a create's preview says about the image or app.
type instanceSource struct {
	what     string
	warnings []string
	data     map[string]any
}

// instanceSource reads the image or app a create starts from and checks it
// against the plan, for the preview.
func (c *Call) instanceSource(ctx context.Context, in createInstanceInput, plan *pantech.Plan) (*instanceSource, error) {
	src := &instanceSource{data: map[string]any{}}
	switch {
	case in.AppSlug != "":
		app, err := c.Client.Apps.Get(ctx, in.AppSlug)
		if err != nil {
			return nil, err
		}
		if err := checkAppFits(app, in, plan); err != nil {
			return nil, err
		}
		img, err := c.findImage(ctx, app.ImageSlug)
		if err != nil {
			return nil, err
		}
		if img != nil {
			if err := checkImageAccess(img, in, app.ImageSlug); err != nil {
				return nil, err
			}
		}
		src.what = fmt.Sprintf("one-click app %s %s (installed at first boot, about %d minutes)", arg(app.Slug), arg(app.Version), app.InstallMinutes)
		src.data["app"] = app
		switch app.AdminMode {
		case pantech.AppAdminModePreseeded:
			src.warnings = append(src.warnings, "The app's administrator password is generated by Pantech and never passes through this server: the user reads it once in the console (the instance's App tab), stores it in a password manager and changes it in the app.")
		case pantech.AppAdminModeFirstVisitor:
			src.warnings = append(src.warnings, "Whoever opens this app's admin page first becomes its administrator, so the page and SSH answer only admin_access_cidr. Once the user has made their own account, open_instance_app_admin opens the page to everyone.")
		}
		if len(app.Ports) > 0 && in.SecurityGroupID == "" && placementOf(in.SubnetID, in.NetworkID) == "standard" {
			src.warnings = append(src.warnings, "Pantech gives the instance a firewall of its own that opens the app's ports to the internet (SSH only from the admin address).")
		}
	case in.ImageID != "":
		img, err := c.Client.Images.Get(ctx, in.ImageID)
		if err != nil {
			return nil, err
		}
		if img.Status != nil && *img.Status != pantech.ImageStatusAvailable {
			return nil, errorf("Custom image %s is %s: instances can be created from it once it is available (check get_image).", img.ID, arg(*img.Status))
		}
		if img.MinDiskGB != nil && plan.DiskGB < *img.MinDiskGB {
			return nil, errorf("Plan %s has a %d GB disk, smaller than custom image %s needs (%d GB). Pick a plan with a bigger disk from list_plans.", plan.Slug, plan.DiskGB, img.ID, *img.MinDiskGB)
		}
		ci := &catalogImage{OSFamily: img.OSFamily, AgentZones: img.AgentZones, Zones: img.Zones}
		if err := checkImageAccess(ci, in, img.ID); err != nil {
			return nil, err
		}
		src.what = "custom image " + img.ID
		src.data["image"] = img
	default:
		img, err := c.findImage(ctx, in.ImageSlug)
		if err != nil {
			return nil, err
		}
		if img == nil {
			return nil, errorf("There is no image %s. Call list_images for the image slugs.", arg(in.ImageSlug))
		}
		if err := checkImageAccess(img, in, in.ImageSlug); err != nil {
			return nil, err
		}
		src.what = "image " + arg(in.ImageSlug)
	}
	if in.UserData != "" {
		src.warnings = append(src.warnings, "user_data is run as root on the first boot and stays readable on the server to anyone who can log in as root: it must not hold passwords, keys or tokens.")
	}
	return src, nil
}

// checkAppFits applies an app's requirements to a create.
func checkAppFits(app *pantech.App, in createInstanceInput, plan *pantech.Plan) error {
	if in.ImageSlug != "" && in.ImageSlug != app.ImageSlug {
		return errorf("App %s installs only on image %s: leave image_slug out.", arg(app.Slug), arg(app.ImageSlug))
	}
	m := app.Minimums
	if plan.VCPU < m.VCPU || plan.MemoryMB < m.MemoryMB || plan.DiskGB < m.DiskGB {
		return errorf("Plan %s is too small for app %s, which needs at least %d vCPU, %d MB memory and %d GB disk (plan %s or bigger).",
			plan.Slug, arg(app.Slug), m.VCPU, m.MemoryMB, m.DiskGB, arg(app.MinPlanSlug))
	}
	var s appSettingsInput
	if in.AppSettings != nil {
		s = *in.AppSettings
	}
	if app.AdminEmailRequired && s.AdminEmail == "" {
		return errorf("App %s needs app_settings.admin_email: ask the user which address its administrator account should use.", arg(app.Slug))
	}
	if s.Domain != "" && !app.DomainSupported {
		return errorf("App %s does not take app_settings.domain: leave it out.", arg(app.Slug))
	}
	if app.AdminMode == pantech.AppAdminModeFirstVisitor && s.AdminAccessCIDR == "" {
		return errorf("App %s makes whoever opens its admin page first the administrator, so app_settings.admin_access_cidr is required: ask the user for their own public IPv4 address (for example 198.51.100.7/32). Never guess it.", arg(app.Slug))
	}
	return nil
}

func (in rebuildInstanceInput) check() error {
	if err := checkIDs("instance_id", in.InstanceID); err != nil {
		return err
	}
	if err := checkOptionalIDs("image_id", in.ImageID); err != nil {
		return err
	}
	if in.ImageSlug != "" && in.ImageID != "" {
		return errorf("Give image_slug or image_id, not both.")
	}
	return checkUserData("user_data", in.UserData)
}
