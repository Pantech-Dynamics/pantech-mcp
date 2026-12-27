package tools

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// Pantech Tunnel: a public HTTPS address for a service on the user's own
// machine, served through the pantech-tunnel client with no inbound port.
// Credentials are created only with a one-time enrollment code, so the
// long-lived secret is made on the user's machine and never passes through
// this server or the AI app's transcript.

var (
	tunnelNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,38}[a-z0-9]$`)
	hostnamePattern   = regexp.MustCompile(`^(?i)([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

type tunnelInput struct {
	TunnelID string `json:"tunnel_id" jsonschema:"The tunnel's id, tun_…"`
}

type createTunnelInput struct {
	Name        string `json:"name,omitempty" jsonschema:"3 to 40 lowercase letters, digits and dashes, starting with a letter and not ending with a dash; it becomes <name>.pfargotunnel.com. Left out: a random name."`
	Description string `json:"description,omitempty" jsonschema:"Optional, at most 255 characters: what it serves."`
	Confirmation
}

type updateTunnelInput struct {
	TunnelID    string `json:"tunnel_id" jsonschema:"The tunnel's id, tun_…"`
	Description string `json:"description" jsonschema:"The new description, at most 255 characters; an empty string clears it."`
}

type deleteTunnelInput struct {
	TunnelID string `json:"tunnel_id" jsonschema:"The tunnel's id, tun_…"`
	Confirmation
}

type addTunnelDomainInput struct {
	TunnelID      string `json:"tunnel_id" jsonschema:"The tunnel's id, tun_…"`
	Hostname      string `json:"hostname" jsonschema:"One of the user's own host names, e.g. app.example.com."`
	CertificateID string `json:"certificate_id,omitempty" jsonschema:"Optional: an issued certificate covering the host name (cert_… from list_certificates). It can also be set later with set_tunnel_domain_certificate."`
	Confirmation
}

type tunnelDomainInput struct {
	TunnelID string `json:"tunnel_id" jsonschema:"The tunnel's id, tun_…"`
	DomainID string `json:"domain_id" jsonschema:"The custom domain's id, tud_…"`
}

type setTunnelDomainCertificateInput struct {
	TunnelID      string `json:"tunnel_id" jsonschema:"The tunnel's id, tun_…"`
	DomainID      string `json:"domain_id" jsonschema:"The custom domain's id, tud_…"`
	CertificateID string `json:"certificate_id,omitempty" jsonschema:"An issued certificate covering the host name (cert_… from list_certificates). Leave it out to remove the certificate: the edges then stop serving the domain."`
	Confirmation
}

type removeTunnelDomainInput struct {
	TunnelID string `json:"tunnel_id" jsonschema:"The tunnel's id, tun_…"`
	DomainID string `json:"domain_id" jsonschema:"The custom domain's id, tud_…"`
	Confirmation
}

type createTunnelCredentialInput struct {
	Name string `json:"name" jsonschema:"1 to 64 characters naming the machine it is for, e.g. office-server."`
	Confirmation
}

type revokeTunnelCredentialInput struct {
	CredentialID string `json:"credential_id" jsonschema:"The credential's id, tuc_…"`
	Confirmation
}

// enrolledCredential is what create_tunnel_credential returns: never a
// secret field, so a secret in the answer is dropped when it is decoded.
type enrolledCredential struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Status              string  `json:"status"`
	EnrollmentExpiresAt *string `json:"enrollment_expires_at"`
	EnrollmentCode      *string `json:"enrollment_code"`
	LoginCommand        string  `json:"login_command"`
}

func (in createTunnelInput) check() error {
	if in.Name != "" && !tunnelNamePattern.MatchString(in.Name) {
		return errorf("name must be 3 to 40 lowercase letters, digits and dashes, starting with a letter and not ending with a dash.")
	}
	if len(in.Description) > 255 {
		return errorf("description must be at most 255 characters.")
	}
	return nil
}

// tunnelPrice says what one more tunnel costs, from the tunnel summary.
func tunnelPrice(sum *pantech.TunnelSummary) string {
	if sum.Tunnels < sum.FreeTunnels {
		return "free: the organization's first tunnel is included (traffic beyond the free data is billed)"
	}
	if sum.Prices == nil {
		return "this tunnel is beyond the free one, and tunnel prices are not published yet: see get_tunnel_summary"
	}
	return fmt.Sprintf("%s a month (billed per hour while it exists) for this tunnel beyond the free one, before VAT; data beyond the free allowance is billed per GB",
		money(sum.Prices.ExtraTunnelMonthlyMinor, sum.Prices.Currency))
}

// findTunnelDomain reads one custom domain of a tunnel.
func (c *Call) findTunnelDomain(ctx context.Context, tunnelID, domainID string) (*pantech.TunnelCustomDomain, error) {
	domains, err := c.Client.Tunnels.ListDomains(ctx, tunnelID)
	if err != nil {
		return nil, err
	}
	for i := range domains {
		if domains[i].ID == domainID {
			return &domains[i], nil
		}
	}
	return nil, errorf("Tunnel %s has no custom domain %s. Call list_tunnel_domains for its domains.", tunnelID, domainID)
}

// findTunnelCredential reads one tunnel credential from the list.
func (c *Call) findTunnelCredential(ctx context.Context, id string) (*pantech.TunnelCredential, error) {
	for cred, err := range c.Client.Tunnels.AllCredentials(ctx, &pantech.PageParams{Limit: 100}) {
		if err != nil {
			return nil, err
		}
		if cred.ID == id {
			return &cred, nil
		}
	}
	return nil, errorf("There is no tunnel credential %s. Call list_tunnel_credentials for their ids.", id)
}

func init() {
	add(Spec{
		Name: "list_tunnels", Title: "List tunnels",
		Description: "List the organization's tunnels: each one's public address (url), whether a client is connected (status online), its custom domains and this month's traffic. Paginated.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /tunnels"},
	}, func(ctx context.Context, c *Call, in pageInput) (*Result, error) {
		page, err := c.Client.Tunnels.List(ctx, in.params())
		if err != nil {
			return nil, err
		}
		return pageResult(page, "tunnel", "tunnels")
	})

	add(Spec{
		Name: "get_tunnel", Title: "Get a tunnel",
		Description: "Get one tunnel: its public address, the command that serves it (run_command), connected clients, custom domains, this month's traffic, and why Pantech took it down if it did.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /tunnels/{tunnel_id}"},
	}, func(ctx context.Context, c *Call, in tunnelInput) (*Result, error) {
		if err := checkIDs("tunnel_id", in.TunnelID); err != nil {
			return nil, err
		}
		tun, err := c.Client.Tunnels.Get(ctx, in.TunnelID)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Tunnel %s is %s with %s connected.", tun.ID, arg(tun.Status), plural(len(tun.Connections), "client", "clients")), tun)
	})

	add(Spec{
		Name: "get_tunnel_summary", Title: "Get tunnel usage and prices",
		Description: "This billing period's tunnel usage (tunnels, data), the free allowance, whether data is capped because billing is not set up, the prices, and where to download the pantech-tunnel client.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /tunnel-summary"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		sum, err := c.Client.Tunnels.Summary(ctx)
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("%d of at most %d tunnels (%d free); %d bytes of data this period (%d free).", sum.Tunnels, sum.MaxTunnels, sum.FreeTunnels, sum.DataBytes, sum.FreeDataBytes)
		if sum.DataCapped {
			text += " Billing is not set up, so tunnels stop at the free data."
		}
		return ok(text, sum)
	})

	addConfirmed(Spec{
		Name: "create_tunnel", Title: "Create a tunnel",
		Description: "Reserve a tunnel: a public HTTPS address (<name>.pfargotunnel.com) for a service on the user's own machine, with no open inbound port. Nothing is served until the user runs the returned run_command with the pantech-tunnel client (signed in with create_tunnel_credential). The first tunnel is free; another is billed per hour while it exists. Names that look like impersonation or phishing are refused.",
		Risk:        Cost,
		Routes:      []string{"GET /tunnel-summary", "POST /tunnels"},
	}, func(ctx context.Context, c *Call, in createTunnelInput) (*Preview, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		sum, err := c.Client.Tunnels.Summary(ctx)
		if err != nil {
			return nil, err
		}
		name := "a random name"
		if in.Name != "" {
			name = in.Name + "." + arg(sum.Domain)
		}
		p := &Preview{
			Action:   fmt.Sprintf("Reserve a tunnel at %s.", name),
			Price:    tunnelPrice(sum),
			Warnings: []string{"Whatever the user's machine serves on the forwarded port becomes reachable from the internet once the client runs: add authentication to anything private."},
			Data:     map[string]any{"request": in},
		}
		if sum.Tunnels >= sum.MaxTunnels {
			p.Warnings = append(p.Warnings, fmt.Sprintf("The organization already has %d tunnels, its limit: Pantech refuses another until one is deleted.", sum.Tunnels))
		}
		if sum.Interstitial {
			p.Warnings = append(p.Warnings, "Browsers see a warning page before the tunnel's site.")
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in createTunnelInput) (*Result, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		req := pantech.CreateTunnelRequest{}
		if in.Name != "" {
			req.Name = pantech.Ptr(in.Name)
		}
		if in.Description != "" {
			req.Description = pantech.Ptr(in.Description)
		}
		tun, err := c.Client.Tunnels.Create(ctx, req, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Tunnel %s is reserved. On the user's machine, sign the client in (create_tunnel_credential), then run the command in run_command (in the data) with the local port of the service.", tun.ID), tun)
	})

	add(Spec{
		Name: "update_tunnel", Title: "Change a tunnel's description",
		Description: "Change a tunnel's description. Its name and address cannot change.",
		Risk:        Write, Idempotent: true,
		Routes: []string{"PATCH /tunnels/{tunnel_id}"},
	}, func(ctx context.Context, c *Call, in updateTunnelInput) (*Result, error) {
		if err := checkIDs("tunnel_id", in.TunnelID); err != nil {
			return nil, err
		}
		if len(in.Description) > 255 {
			return nil, errorf("description must be at most 255 characters.")
		}
		tun, err := c.Client.Tunnels.Update(ctx, in.TunnelID, pantech.UpdateTunnelRequest{Description: in.Description}, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Tunnel %s updated.", tun.ID), tun)
	})

	addConfirmed(Spec{
		Name: "delete_tunnel", Title: "Delete a tunnel",
		Description: "Delete a tunnel and its custom domains. Connected clients are disconnected within 15 seconds and its address stops answering; the name stays reserved to the organization for 7 days. Needs an AI app connected with Manage and delete access.",
		Risk:        Destructive, Destructive: true,
		Routes: []string{"GET /tunnels/{tunnel_id}", "DELETE /tunnels/{tunnel_id}"},
	}, func(ctx context.Context, c *Call, in deleteTunnelInput) (*Preview, error) {
		if err := checkIDs("tunnel_id", in.TunnelID); err != nil {
			return nil, err
		}
		tun, err := c.Client.Tunnels.Get(ctx, in.TunnelID)
		if err != nil {
			return nil, err
		}
		p := &Preview{
			Action:   fmt.Sprintf("Delete tunnel %s and its %s.", tun.ID, plural(len(tun.CustomDomains), "custom domain", "custom domains")),
			Warnings: []string{deleteAccessNote},
			Data:     map[string]any{"tunnel": tun},
		}
		if len(tun.Connections) > 0 {
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s connected now: whatever they serve stops being reachable.", plural(len(tun.Connections), "client is", "clients are")))
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in deleteTunnelInput) (*Result, error) {
		if err := c.Client.Tunnels.Delete(ctx, in.TunnelID, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Tunnel %s is deleted.", in.TunnelID), nil)
	})

	add(Spec{
		Name: "list_tunnel_domains", Title: "List a tunnel's custom domains",
		Description: "List a tunnel's custom domains with the DNS records each needs (records, with found true once seen), whether it is verified, its certificate and whether the edges serve it.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /tunnels/{tunnel_id}/domains"},
	}, func(ctx context.Context, c *Call, in tunnelInput) (*Result, error) {
		if err := checkIDs("tunnel_id", in.TunnelID); err != nil {
			return nil, err
		}
		domains, err := c.Client.Tunnels.ListDomains(ctx, in.TunnelID)
		if err != nil {
			return nil, err
		}
		return ok(plural(len(domains), "custom domain", "custom domains")+".", domains)
	})

	addConfirmed(Spec{
		Name: "add_tunnel_domain", Title: "Add a custom domain to a tunnel",
		Description: "Serve one of the user's own host names (e.g. app.example.com) through a tunnel. The result lists a CNAME and a TXT record for the user to create at the domain's DNS host; then call verify_tunnel_domain, and attach an issued certificate (here or with set_tunnel_domain_certificate). The edges serve it once it is verified and has a certificate.",
		Risk:        Exposure,
		Routes:      []string{"GET /tunnels/{tunnel_id}", "GET /certificates/{certificate_id}", "POST /tunnels/{tunnel_id}/domains"},
	}, func(ctx context.Context, c *Call, in addTunnelDomainInput) (*Preview, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		tun, err := c.Client.Tunnels.Get(ctx, in.TunnelID)
		if err != nil {
			return nil, err
		}
		p := &Preview{
			Action:   fmt.Sprintf("Add host name %s to tunnel %s.", arg(in.Hostname), tun.ID),
			Warnings: []string{"Once verified and given a certificate, the host name serves whatever the tunnel's client serves, to anyone on the internet."},
			Data:     map[string]any{"tunnel": tun, "request": in},
		}
		if in.CertificateID != "" {
			p.Warnings = append(p.Warnings, c.certificateNote(ctx, in.CertificateID))
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in addTunnelDomainInput) (*Result, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		req := pantech.AddTunnelDomainRequest{Hostname: in.Hostname}
		if in.CertificateID != "" {
			req.CertificateID = pantech.Ptr(in.CertificateID)
		}
		d, err := c.Client.Tunnels.AddDomain(ctx, in.TunnelID, req, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Custom domain %s was added and is %s. Ask the user to create the DNS records in records (in the data) at the domain's DNS host, then call verify_tunnel_domain.", d.ID, arg(d.Status)), d)
	})

	add(Spec{
		Name: "verify_tunnel_domain", Title: "Check a tunnel domain's DNS records",
		Description: "Check a tunnel custom domain's DNS records now, instead of waiting for the automatic check (every 5 minutes, for up to 72 hours). Records not found yet are refused with TUNNEL_DOMAIN_NOT_VERIFIED: DNS changes can take a few minutes to be seen. TUNNEL_DOMAIN_TAKEN means the host name is verified on another tunnel, so this domain cannot serve it: the user removes it from the other tunnel first, or removes this domain.",
		Risk:        Write, Idempotent: true,
		Routes: []string{"POST /tunnels/{tunnel_id}/domains/{tunnel_domain_id}/verify"},
	}, func(ctx context.Context, c *Call, in tunnelDomainInput) (*Result, error) {
		if err := checkIDs("tunnel_id", in.TunnelID, "domain_id", in.DomainID); err != nil {
			return nil, err
		}
		d, err := c.Client.Tunnels.VerifyDomain(ctx, in.TunnelID, in.DomainID, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("Custom domain %s is %s.", d.ID, arg(d.Status))
		if d.Status == pantech.TunnelDomainStatusVerified && !d.Serving {
			text += " Attach an issued certificate with set_tunnel_domain_certificate so the edges serve it."
		}
		return ok(text, d)
	})

	addConfirmed(Spec{
		Name: "set_tunnel_domain_certificate", Title: "Set a tunnel domain's certificate",
		Description: "Attach an issued certificate covering a tunnel custom domain's host name, so the edges serve it over HTTPS; or, with certificate_id left out, remove the certificate so the edges stop serving the domain.",
		Risk:        Exposure,
		Routes:      []string{"GET /tunnels/{tunnel_id}/domains", "GET /certificates/{certificate_id}", "PATCH /tunnels/{tunnel_id}/domains/{tunnel_domain_id}"},
	}, func(ctx context.Context, c *Call, in setTunnelDomainCertificateInput) (*Preview, error) {
		if err := checkIDs("tunnel_id", in.TunnelID, "domain_id", in.DomainID); err != nil {
			return nil, err
		}
		if err := checkOptionalIDs("certificate_id", in.CertificateID); err != nil {
			return nil, err
		}
		d, err := c.findTunnelDomain(ctx, in.TunnelID, in.DomainID)
		if err != nil {
			return nil, err
		}
		p := &Preview{Data: map[string]any{"domain": d, "certificate_id": in.CertificateID}}
		if in.CertificateID == "" {
			p.Action = fmt.Sprintf("Remove the certificate of custom domain %s: the edges stop serving it.", d.ID)
		} else {
			p.Action = fmt.Sprintf("Serve custom domain %s with certificate %s.", d.ID, in.CertificateID)
			p.Warnings = append(p.Warnings, c.certificateNote(ctx, in.CertificateID))
			if d.Status == pantech.TunnelDomainStatusVerified {
				p.Warnings = append(p.Warnings, "The domain is verified, so it starts answering from the internet with whatever the tunnel serves.")
			}
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in setTunnelDomainCertificateInput) (*Result, error) {
		req := pantech.UpdateTunnelDomainRequest{}
		if in.CertificateID != "" {
			req.CertificateID = pantech.Ptr(in.CertificateID)
		}
		d, err := c.Client.Tunnels.UpdateDomain(ctx, in.TunnelID, in.DomainID, req, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Custom domain %s updated; the edges serve it: %t.", d.ID, d.Serving), d)
	})

	addConfirmed(Spec{
		Name: "remove_tunnel_domain", Title: "Remove a tunnel's custom domain",
		Description: "Take a custom host name off a tunnel: the edges stop serving it within 15 seconds and its certificate is released. The DNS records at the user's DNS host stay until they remove them. Needs an AI app connected with Manage and delete access.",
		Risk:        Destructive, Destructive: true,
		Routes: []string{"GET /tunnels/{tunnel_id}/domains", "DELETE /tunnels/{tunnel_id}/domains/{tunnel_domain_id}"},
	}, func(ctx context.Context, c *Call, in removeTunnelDomainInput) (*Preview, error) {
		if err := checkIDs("tunnel_id", in.TunnelID, "domain_id", in.DomainID); err != nil {
			return nil, err
		}
		d, err := c.findTunnelDomain(ctx, in.TunnelID, in.DomainID)
		if err != nil {
			return nil, err
		}
		return &Preview{
			Action:   fmt.Sprintf("Remove custom domain %s from tunnel %s.", d.ID, in.TunnelID),
			Warnings: []string{"Visitors to the host name get no answer afterwards.", deleteAccessNote},
			Data:     map[string]any{"domain": d},
		}, nil
	}, func(ctx context.Context, c *Call, in removeTunnelDomainInput) (*Result, error) {
		if err := c.Client.Tunnels.RemoveDomain(ctx, in.TunnelID, in.DomainID, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Custom domain %s is removed from tunnel %s.", in.DomainID, in.TunnelID), nil)
	})

	add(Spec{
		Name: "list_tunnel_credentials", Title: "List tunnel credentials",
		Description: "List the credentials the pantech-tunnel client signs in with (never their secrets): each one's name, status (pending_enrollment, active or revoked) and when it was last used. Revoke ones that are unused or belong to a retired machine.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /tunnel-credentials"},
	}, func(ctx context.Context, c *Call, in pageInput) (*Result, error) {
		page, err := c.Client.Tunnels.ListCredentials(ctx, in.params())
		if err != nil {
			return nil, err
		}
		return pageResult(page, "credential", "credentials")
	})

	addConfirmed(Spec{
		Name: "create_tunnel_credential", Title: "Create a tunnel credential",
		Description: "Create a credential for the pantech-tunnel client on one machine, as a one-time login code valid for 15 minutes: the user runs the returned login_command on that machine, which then holds the long-lived secret itself (it never passes through this conversation). A credential reaches every tunnel of the organization and nothing else. The code is shown only in this result; if it was lost or expired, revoke the credential and create another.",
		Risk:        Exposure,
		Routes:      []string{"POST /tunnel-credentials"},
	}, func(ctx context.Context, c *Call, in createTunnelCredentialInput) (*Preview, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		return &Preview{
			Action: "Create a tunnel credential with a one-time login code (valid 15 minutes) for one machine.",
			Warnings: []string{
				"Whoever uses the code first gets a credential that can serve every tunnel of the organization: the user should run the login command themselves, on that machine, right away, and not paste it anywhere else.",
			},
			Data: map[string]any{"request": in},
		}, nil
	}, func(ctx context.Context, c *Call, in createTunnelCredentialInput) (*Result, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		var cred enrolledCredential
		body := map[string]any{"name": in.Name, "enrollment": true}
		if err := c.Client.Do(ctx, "POST", "/tunnel-credentials", nil, body, &cred, c.writeOpts()...); err != nil {
			return nil, err
		}
		if cred.EnrollmentCode == nil || *cred.EnrollmentCode == "" {
			cred.LoginCommand = ""
			return ok(fmt.Sprintf("Tunnel credential %s was created, but no login code was returned. Revoke it (revoke_tunnel_credential) and ask the user to create one in the console.", cred.ID), cred)
		}
		return ok(fmt.Sprintf("Tunnel credential %s was created. Give the user login_command (in the data) to run on their machine within 15 minutes, until %s; it works once. It is not shown again.",
			cred.ID, arg(str(cred.EnrollmentExpiresAt))), cred)
	})

	addConfirmed(Spec{
		Name: "revoke_tunnel_credential", Title: "Revoke a tunnel credential",
		Description: "Revoke a tunnel credential at once: clients signed in with it are disconnected within 15 seconds and cannot sign in again. Use it for a lost code, a retired machine or a leaked secret. Needs an AI app connected with Manage and delete access.",
		Risk:        Destructive, Destructive: true,
		Routes: []string{"GET /tunnel-credentials", "DELETE /tunnel-credentials/{tunnel_credential_id}"},
	}, func(ctx context.Context, c *Call, in revokeTunnelCredentialInput) (*Preview, error) {
		if err := checkIDs("credential_id", in.CredentialID); err != nil {
			return nil, err
		}
		cred, err := c.findTunnelCredential(ctx, in.CredentialID)
		if err != nil {
			return nil, err
		}
		return &Preview{
			Action:   fmt.Sprintf("Revoke tunnel credential %s.", cred.ID),
			Warnings: []string{"Tunnels served by clients signed in with it go offline until those machines sign in with another credential.", deleteAccessNote},
			Data:     map[string]any{"credential": cred},
		}, nil
	}, func(ctx context.Context, c *Call, in revokeTunnelCredentialInput) (*Result, error) {
		if err := c.Client.Tunnels.RevokeCredential(ctx, in.CredentialID, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Tunnel credential %s is revoked.", in.CredentialID), nil)
	})
}

func (in addTunnelDomainInput) check() error {
	if err := checkIDs("tunnel_id", in.TunnelID); err != nil {
		return err
	}
	if len(in.Hostname) > 253 || !hostnamePattern.MatchString(in.Hostname) {
		return errorf("hostname must be a host name such as app.example.com.")
	}
	if strings.HasSuffix(strings.ToLower(in.Hostname), ".pfargotunnel.com") {
		return errorf("hostname must be one of the user's own domains, not a tunnel address.")
	}
	return checkOptionalIDs("certificate_id", in.CertificateID)
}

func (in createTunnelCredentialInput) check() error {
	if n := strings.TrimSpace(in.Name); n == "" || len(in.Name) > 64 {
		return errorf("name must be 1 to 64 characters.")
	}
	return nil
}

// certificateNote says whether a certificate can be attached.
func (c *Call) certificateNote(ctx context.Context, id string) string {
	ct, err := c.getCertificate(ctx, id)
	switch {
	case err != nil:
		return "Certificate " + id + " could not be read now; Pantech refuses it unless it is issued, covers the host name and is in this organization."
	case ct.Status != "issued" && ct.Status != "renewing":
		return fmt.Sprintf("Certificate %s is %s, not issued, so Pantech refuses it.", ct.ID, arg(ct.Status))
	default:
		return fmt.Sprintf("Certificate %s (%s) must cover the host name; its renewals are picked up by themselves.", ct.ID, plural(len(ct.Names), "name", "names"))
	}
}
