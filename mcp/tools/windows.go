package tools

import (
	"context"
	"fmt"
	"net/url"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// Windows Server instances sign in over Remote Desktop as Administrator with
// a password the user chooses when they create the instance, and can reset
// later. Both happen in the console, never through this server: like every
// other secret the password stays out of the AI app's transcript (see
// excluded.go). So a Windows image cannot be created here at all, since the
// API needs that password with the order.

const rdpPort = 3389

// catalogImage is an image with the parts the SDK does not carry yet: how it
// signs in, the smallest plan it takes, and where an instance from it can have
// the Pantech agent and a dynamic IP.
type catalogImage struct {
	ID                 string   `json:"id"`
	Slug               string   `json:"slug"`
	Name               string   `json:"name"`
	Version            string   `json:"version"`
	Zones              []string `json:"zones"`
	Encrypted          bool     `json:"encrypted"`
	EncryptedVariantOf *string  `json:"encrypted_variant_of"`
	OSFamily           string   `json:"os_family"`
	MinVCPU            int      `json:"min_vcpu"`
	MinMemoryMB        int      `json:"min_memory_mb"`
	AgentSupported     bool     `json:"agent_supported"`
	AgentZones         []string `json:"agent_zones"`
	DynamicIPZones     []string `json:"dynamic_ip_zones"`
	// Custom images only (visibility private): who owns it, its state, its
	// stored size and the smallest plan disk it fits on.
	Visibility    string  `json:"visibility,omitempty"`
	Owner         *string `json:"owner,omitempty"`
	Description   *string `json:"description,omitempty"`
	Status        *string `json:"status,omitempty"`
	SizeBytes     *int64  `json:"size_bytes,omitempty"`
	MinDiskGB     *int    `json:"min_disk_gb,omitempty"`
	SourceImageID *string `json:"source_image_id,omitempty"`
	CreatedAt     *string `json:"created_at,omitempty"`
}

func (i *catalogImage) windows() bool { return i != nil && i.OSFamily == "windows" }

// listImages reads the whole catalogue of images.
func (c *Call) listImages(ctx context.Context) ([]catalogImage, error) {
	return c.listImagesOf(ctx, "")
}

// listImagesOf reads every image of a visibility: "" or all (the catalogue
// and the organization's custom images), public or private.
func (c *Call) listImagesOf(ctx context.Context, visibility string) ([]catalogImage, error) {
	images := []catalogImage{}
	cursor := ""
	for range 20 {
		q := url.Values{"limit": {"100"}}
		if visibility != "" {
			q.Set("visibility", visibility)
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page pantech.Page[catalogImage]
		if err := c.Client.Do(ctx, "GET", "/images", q, nil, &page); err != nil {
			return nil, err
		}
		images = append(images, page.Data...)
		if !page.HasMore() {
			break
		}
		cursor = *page.NextCursor
	}
	for i := range images {
		images[i].fillZones()
	}
	return images, nil
}

// fillZones gives the zone lists an older API leaves out: it sends only
// agent_supported, for every zone the image runs in, and a dynamic IP was
// possible wherever the agent was.
func (i *catalogImage) fillZones() {
	if i.AgentZones == nil {
		i.AgentZones = []string{}
		if i.AgentSupported {
			i.AgentZones = append(i.AgentZones, i.Zones...)
		}
	}
	if i.DynamicIPZones == nil {
		i.DynamicIPZones = i.AgentZones
	}
}

// findImage looks an image up by slug; nil when the catalogue does not list it.
func (c *Call) findImage(ctx context.Context, slug string) (*catalogImage, error) {
	images, err := c.listImages(ctx)
	if err != nil {
		return nil, err
	}
	for i := range images {
		if images[i].Slug == slug {
			return &images[i], nil
		}
	}
	return nil, nil
}

// checkImageAccess applies an image's sign-in rules to a create: a Windows
// image is created in the console, where the user types its password; any
// other image needs a key. With the agent, the image must be one it runs on.
func checkImageAccess(img *catalogImage, in createInstanceInput, name string) error {
	if img.windows() {
		return errorf("Image %s is Windows Server, which signs in with an Administrator password the user types when creating it. Passwords never pass through this server, so ask the user to create it in the console (Virtual machines > Create). Once it exists, get_remote_desktop gives its address.", arg(name))
	}
	if in.Agent && len(img.AgentZones) == 0 {
		return errorf("The Pantech agent does not run on image %s. Choose an image with agent_zones in list_images, or leave agent out.", arg(name))
	}
	if in.SSHKeyID == "" {
		return errorf("ssh_key_id is required for image %s. Call list_ssh_keys, or create_ssh_key with the user's public key.", arg(name))
	}
	return nil
}

type remoteDesktopInstance struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	OSFamily      string  `json:"os_family"`
	ObservedState string  `json:"observed_state"`
	PublicIPv4    *string `json:"public_ipv4"`
	PrivateIPv4   *string `json:"private_ipv4"`
	SubnetID      *string `json:"subnet_id"`
}

func init() {
	add(Spec{
		Name: "get_remote_desktop", Title: "Get Remote Desktop details",
		Description: "How to connect to a Windows Server instance over Remote Desktop: the address and port and the Administrator user. The password is the one the user chose when creating it; it never passes through this tool, and the user resets it in the console. For a Linux instance, use get_ssh_access instead.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /instances/{instance_id}"},
	}, func(ctx context.Context, c *Call, in instanceInput) (*Result, error) {
		if err := checkIDs("instance_id", in.InstanceID); err != nil {
			return nil, err
		}
		var vm remoteDesktopInstance
		if err := c.Client.Do(ctx, "GET", "/instances/"+url.PathEscape(in.InstanceID), nil, nil, &vm); err != nil {
			return nil, err
		}
		if vm.OSFamily != "windows" {
			return nil, errorf("Instance %s is not Windows Server; it signs in with SSH. Use get_ssh_access or open_ssh_access.", vm.ID)
		}
		vpc := vm.SubnetID != nil && *vm.SubnetID != ""
		address := ""
		if vm.PublicIPv4 != nil {
			address = *vm.PublicIPv4
		}
		text := fmt.Sprintf("Instance %s (%s) is %s. Remote Desktop user: Administrator.", vm.ID, vm.Name, vm.ObservedState)
		switch {
		case address != "":
			text += fmt.Sprintf(" Connect to %s:%d.", address, rdpPort)
		case vpc:
			text += fmt.Sprintf(" It is in a VPC with no public address of its own: attach a public IP and add a port forward for %d (create_port_forwarding_rule), then connect to that IP.", rdpPort)
		default:
			text += " It has no public address yet."
		}
		text += " The password is the one the user chose when creating it; this tool cannot read it. A forgotten one is reset in the console, on the instance's RDP tab."
		return ok(text, map[string]any{
			"instance_id": vm.ID, "username": "Administrator", "address": address, "port": rdpPort, "in_vpc": vpc,
		})
	})
}
