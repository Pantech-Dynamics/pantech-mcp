package tools

import (
	"context"
	"fmt"
	"strings"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// Custom images: private images made from one of the organization's servers,
// so new servers start with its software already installed. They exist only
// where custom images are enabled for the organization.

type imageInput struct {
	ImageID string `json:"image_id" jsonschema:"The image's id: cimg_… for a custom image, img_… for a catalogue image."`
}

type createImageInput struct {
	Name        string `json:"name" jsonschema:"1 to 64 characters, no leading or trailing spaces, e.g. web-golden-2026-12."`
	Description string `json:"description,omitempty" jsonschema:"Optional, at most 255 characters: what is installed on it."`
	InstanceID  string `json:"instance_id,omitempty" jsonschema:"Image this STOPPED instance's main disk. Give exactly one of instance_id or snapshot_id."`
	SnapshotID  string `json:"snapshot_id,omitempty" jsonschema:"Or image this snapshot of an instance's main disk (from list_instance_snapshots); the instance can keep running."`
	Confirmation
}

type updateImageInput struct {
	ImageID     string  `json:"image_id" jsonschema:"The custom image's id, cimg_…"`
	Name        string  `json:"name,omitempty" jsonschema:"A new name, 1 to 64 characters."`
	Description *string `json:"description,omitempty" jsonschema:"A new description, at most 255 characters; an empty string clears it."`
}

type deleteImageInput struct {
	ImageID string `json:"image_id" jsonschema:"The custom image's id, cimg_…"`
	Confirmation
}

// imageHygiene is said before every image is made: the whole disk is copied.
const imageHygiene = "Everything on the server's disk is copied into every server launched from this image. Before imaging, remove secrets and machine-specific files from it: SSH host keys, API tokens and .env files, cloud-init state, shell history and logs."

func (in createImageInput) check() error {
	name := strings.TrimSpace(in.Name)
	if name == "" || name != in.Name || len(in.Name) > 64 {
		return errorf("name must be 1 to 64 characters with no leading or trailing spaces.")
	}
	if len(in.Description) > 255 {
		return errorf("description must be at most 255 characters.")
	}
	if (in.InstanceID == "") == (in.SnapshotID == "") {
		return errorf("Give exactly one of instance_id (a stopped instance) or snapshot_id (a snapshot of an instance's main disk).")
	}
	return checkOptionalIDs("instance_id", in.InstanceID, "snapshot_id", in.SnapshotID)
}

func (in createImageInput) request() pantech.CreateImageRequest {
	req := pantech.CreateImageRequest{Name: in.Name}
	if in.Description != "" {
		req.Description = pantech.Ptr(in.Description)
	}
	if in.InstanceID != "" {
		req.Source.InstanceID = pantech.Ptr(in.InstanceID)
	} else {
		req.Source.SnapshotID = pantech.Ptr(in.SnapshotID)
	}
	return req
}

// snapshotRate describes what a stored image costs, from the rate card's
// snapshot storage meter in the organization's currency, or says where to
// find it when the rate card does not list one.
func (c *Call) snapshotRate(ctx context.Context) string {
	const fallback = "the stored size is billed per GiB-month (rounded up to whole GiB) at the snapshot storage rate (see get_rate_card) until the image is deleted"
	credit, err := c.Client.Billing.GetCredit(ctx)
	if err != nil {
		return fallback
	}
	rc, err := c.Client.Catalog.GetRateCard(ctx)
	if err != nil {
		return fallback
	}
	for _, m := range rc.Meters {
		if !strings.Contains(m.Meter, "snapshot") {
			continue
		}
		for _, p := range m.Prices {
			if p.Currency == credit.Currency && p.Priced && p.ReferenceAmountMinor != nil {
				return fmt.Sprintf("%s per %d %s of stored image (the snapshot storage rate, before VAT), rounded up to whole GiB, until the image is deleted",
					money(*p.ReferenceAmountMinor, p.Currency), m.ReferenceQuantity, arg(m.ReferenceUnit))
			}
		}
	}
	return fallback
}

func init() {
	add(Spec{
		Name: "get_image", Title: "Get an image",
		Description: "Get one image: a custom image of the organization (cimg_…: its status, stored size, smallest disk and where it was made from) or a catalogue image (img_…).",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /images/{image_id}"},
	}, func(ctx context.Context, c *Call, in imageInput) (*Result, error) {
		if err := checkIDs("image_id", in.ImageID); err != nil {
			return nil, err
		}
		img, err := c.Client.Images.Get(ctx, in.ImageID)
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("Image %s.", img.ID)
		if img.Status != nil {
			text = fmt.Sprintf("Custom image %s is %s.", img.ID, arg(*img.Status))
		}
		return ok(text, img)
	})

	addConfirmed(Spec{
		Name: "create_image", Title: "Create a custom image",
		Description: "Make a private custom image from a STOPPED instance or from a snapshot of an instance's main disk, so new instances can start from it (image_id in create_instance or rebuild_instance). It takes a few minutes; the image is usable once get_image shows status available. The stored image is billed per GiB-month at the snapshot rate until deleted. Encrypted, Windows and copied servers cannot be imaged. Tell the user to remove secrets from the server first: the whole disk is copied.",
		Risk:        Cost,
		Routes: []string{"GET /instances/{instance_id}", "GET /snapshots/{snapshot_id}", "GET /billing/credit", "GET /pricing/rate-card",
			"POST /images", "GET /operations/{operation_id}"},
	}, func(ctx context.Context, c *Call, in createImageInput) (*Preview, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		p := &Preview{Price: c.snapshotRate(ctx), Warnings: []string{imageHygiene}}
		if in.InstanceID != "" {
			vm, err := c.Client.Instances.Get(ctx, in.InstanceID)
			if err != nil {
				return nil, err
			}
			p.Action = fmt.Sprintf("Make a custom image from the main disk of instance %s.", vm.ID)
			if vm.ObservedState != "stopped" {
				p.Warnings = append(p.Warnings, fmt.Sprintf("Instance %s is %s, not stopped: Pantech refuses to image a running instance (IMAGE_SOURCE_NOT_STOPPED). Stop it first, or image a snapshot of it.", vm.ID, arg(vm.ObservedState)))
			}
			p.Warnings = append(p.Warnings, "The instance cannot be started while its image is being made.")
			p.Data = map[string]any{"request": in.request(), "instance": vm}
		} else {
			snap, err := c.Client.Snapshots.Get(ctx, in.SnapshotID)
			if err != nil {
				return nil, err
			}
			p.Action = fmt.Sprintf("Make a custom image from snapshot %s.", snap.ID)
			if snap.InstanceID == nil {
				p.Warnings = append(p.Warnings, "This snapshot is not of an instance's main disk, so Pantech refuses it (IMAGE_SOURCE_NOT_BOOTABLE).")
			}
			p.Data = map[string]any{"request": in.request(), "snapshot": snap}
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in createImageInput) (*Result, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		acc, err := c.Client.Images.Create(ctx, in.request(), c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return c.finish(ctx, acc, "custom image "+acc.ResourceID+" created; launch from it with image_id "+acc.ResourceID+" once get_image shows it available")
	})

	add(Spec{
		Name: "update_image", Title: "Rename a custom image",
		Description: "Rename a custom image or change its description. Instances already launched from it are not affected.",
		Risk:        Write, Idempotent: true,
		Routes: []string{"PATCH /images/{image_id}"},
	}, func(ctx context.Context, c *Call, in updateImageInput) (*Result, error) {
		if err := checkIDs("image_id", in.ImageID); err != nil {
			return nil, err
		}
		if in.Name == "" && in.Description == nil {
			return nil, errorf("Nothing to change: give name or description.")
		}
		req := pantech.UpdateImageRequest{Description: in.Description}
		if in.Name != "" {
			if strings.TrimSpace(in.Name) != in.Name || len(in.Name) > 64 {
				return nil, errorf("name must be 1 to 64 characters with no leading or trailing spaces.")
			}
			req.Name = pantech.Ptr(in.Name)
		}
		if in.Description != nil && len(*in.Description) > 255 {
			return nil, errorf("description must be at most 255 characters.")
		}
		img, err := c.Client.Images.Update(ctx, in.ImageID, req, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Custom image %s updated.", img.ID), img)
	})

	addConfirmed(Spec{
		Name: "delete_image", Title: "Delete a custom image",
		Description: "Delete a custom image. Instances already launched from it keep running and keep their disks; billing for the stored image stops at once. New instances can no longer be launched from it. An image still being made cannot be deleted. Needs an AI app connected with Manage and delete access.",
		Risk:        Destructive, Destructive: true,
		Routes: []string{"GET /images/{image_id}", "DELETE /images/{image_id}", "GET /operations/{operation_id}"},
	}, func(ctx context.Context, c *Call, in deleteImageInput) (*Preview, error) {
		if err := checkIDs("image_id", in.ImageID); err != nil {
			return nil, err
		}
		img, err := c.Client.Images.Get(ctx, in.ImageID)
		if err != nil {
			return nil, err
		}
		return &Preview{
			Action:   fmt.Sprintf("Delete custom image %s permanently. Instances launched from it keep running.", img.ID),
			Warnings: []string{"It cannot be recovered: new instances can no longer start from it.", deleteAccessNote},
			Data:     map[string]any{"image": img},
		}, nil
	}, func(ctx context.Context, c *Call, in deleteImageInput) (*Result, error) {
		acc, err := c.Client.Images.Delete(ctx, in.ImageID, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return c.finish(ctx, acc, "custom image "+in.ImageID+" deleted")
	})
}
