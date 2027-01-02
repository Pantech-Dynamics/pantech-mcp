package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// The organization audit log (Pantech Pro): sign-ins and every change made
// through the console and the API. Rows carry members' names, emails,
// addresses and customer-chosen resource names, so they go in Result.Data.

// auditExportMaxRows bounds one export_audit_log call, so a result stays a
// size an AI app can read; the API allows up to 5,000 per request.
const auditExportMaxRows = 1000

type auditLogInput struct {
	MemberID     string `json:"member_id,omitempty" jsonschema:"Optional: only this member's sign-ins and actions (usr_…)."`
	APIKeyID     string `json:"api_key_id,omitempty" jsonschema:"Optional: only what this API key did (key_…)."`
	Action       string `json:"action,omitempty" jsonschema:"Optional: an action name, exact or a prefix, e.g. instances. or sign_in.failed."`
	ResourceType string `json:"resource_type,omitempty" jsonschema:"Optional: only actions on this kind of resource, by id prefix, e.g. vm or sshk."`
	ResourceID   string `json:"resource_id,omitempty" jsonschema:"Optional: only actions on this resource."`
	Outcome      string `json:"outcome,omitempty" jsonschema:"Optional: allowed or refused."`
	Kind         string `json:"kind,omitempty" jsonschema:"Optional: action (a change made through the console or the API), sign_in or account_security (a member's own security change: password, two-factor, passkeys, recovery codes, email, sessions signed out)."`
	From         string `json:"from,omitempty" jsonschema:"Optional: only entries at or after this time (inclusive), RFC 3339 (2027-01-02T00:00:00Z) or a day (2027-01-02, UTC)."`
	To           string `json:"to,omitempty" jsonschema:"Optional: only entries before this time (exclusive), RFC 3339 or a day (UTC)."`
	Limit        int    `json:"limit,omitempty" jsonschema:"Entries per page, 1 to 100 (default 50); for export_audit_log, rows, 1 to 1000 (default 1000)."`
	Cursor       string `json:"cursor,omitempty" jsonschema:"The next_cursor of the previous call, with the same filters."`
}

func parseAuditTime(name, v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.DateOnly, v); err == nil {
		return t, nil
	}
	return time.Time{}, errorf("%s must be an RFC 3339 time such as 2027-01-02T00:00:00Z, or a day such as 2027-01-02.", name)
}

func (in auditLogInput) params(maxLimit int) (*pantech.AuditLogParams, error) {
	p := &pantech.AuditLogParams{Action: in.Action, ResourceType: in.ResourceType, Cursor: in.Cursor}
	if in.MemberID != "" {
		if !strings.HasPrefix(in.MemberID, "usr_") || checkIDs("member_id", in.MemberID) != nil {
			return nil, errorf("member_id must be a member's user id (usr_…).")
		}
		p.MemberID = in.MemberID
	}
	if in.APIKeyID != "" {
		if !strings.HasPrefix(in.APIKeyID, "key_") || checkIDs("api_key_id", in.APIKeyID) != nil {
			return nil, errorf("api_key_id must be an API key's id (key_…).")
		}
		p.APIKeyID = in.APIKeyID
	}
	if in.ResourceID != "" {
		if err := checkIDs("resource_id", in.ResourceID); err != nil {
			return nil, err
		}
		p.ResourceID = in.ResourceID
	}
	if len(in.Action) > 96 || len(in.ResourceType) > 32 || len(in.Cursor) > 1024 {
		return nil, errorf("action is at most 96 characters, resource_type 32 and cursor 1024.")
	}
	switch in.Outcome {
	case "", "allowed", "refused":
		p.Outcome = in.Outcome
	default:
		return nil, errorf("outcome must be allowed or refused.")
	}
	switch in.Kind {
	case "", pantech.AuditLogKindAction, pantech.AuditLogKindSignIn, pantech.AuditLogKindAccountSecurity:
		p.Kind = in.Kind
	default:
		return nil, errorf("kind must be action, sign_in or account_security.")
	}
	var err error
	if p.From, err = parseAuditTime("from", in.From); err != nil {
		return nil, err
	}
	if p.To, err = parseAuditTime("to", in.To); err != nil {
		return nil, err
	}
	switch {
	case in.Limit <= 0 && maxLimit == auditExportMaxRows:
		p.Limit = auditExportMaxRows
	case in.Limit <= 0:
		p.Limit = 50
	default:
		p.Limit = min(in.Limit, maxLimit)
	}
	return p, nil
}

const auditAccessNote = " Reading it needs an API key whose own access policy names audit_logs:Read (a key with no policy, even an owner's, is refused). Part of Pantech Pro: rows are kept only for the time the organization had Pro; without it the API answers PRO_REQUIRED, and PRO_RENEWAL_REQUIRED while a renewal is unpaid (recording goes on)."

func init() {
	add(Spec{
		Name: "list_audit_log", Title: "Read the audit log",
		Description: "Read the organization's audit log, newest first: members' sign-ins (with address, approximate place and whether the country or device is new), their own security changes (kind account_security: password, two-factor, passkeys, recovery codes, email, sessions signed out, with the factor and whether every session was signed out) and every change made through the console and the API, each with who did it (a member or an API key), the action, what it was on, and whether it was allowed or refused. Filters combine with AND. History is 13 months. Paginated: pass next_cursor back as cursor with the same filters." + auditAccessNote,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /audit-log"},
	}, func(ctx context.Context, c *Call, in auditLogInput) (*Result, error) {
		params, err := in.params(100)
		if err != nil {
			return nil, err
		}
		page, err := c.Client.AuditLog.List(ctx, params)
		if err != nil {
			return nil, err
		}
		counts := map[string]int{}
		for _, e := range page.Data {
			counts[e.Kind]++
		}
		text := fmt.Sprintf("%s (%d actions, %d sign-ins, %d account security changes).", plural(len(page.Data), "audit log entry", "audit log entries"),
			counts[pantech.AuditLogKindAction], counts[pantech.AuditLogKindSignIn], counts[pantech.AuditLogKindAccountSecurity])
		if page.HasMore() {
			text += " There are more: call again with cursor set to next_cursor and the same filters."
		}
		return ok(text, page)
	})

	add(Spec{
		Name: "export_audit_log", Title: "Export the audit log as CSV",
		Description: fmt.Sprintf("The audit log with the same filters as list_audit_log, as CSV text (header row first), up to %d rows per call; next_cursor continues it (empty on the last). Cells a spreadsheet would read as a formula are prefixed with '. For the user to keep or load into a spreadsheet; to answer questions, list_audit_log is easier to read.", auditExportMaxRows) + auditAccessNote,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /audit-log/export"},
	}, func(ctx context.Context, c *Call, in auditLogInput) (*Result, error) {
		params, err := in.params(auditExportMaxRows)
		if err != nil {
			return nil, err
		}
		out, err := c.Client.AuditLog.Export(ctx, params)
		if err != nil {
			return nil, err
		}
		rows := max(strings.Count(string(out.CSV), "\n")-1, 0)
		text := fmt.Sprintf("About %s of CSV.", plural(rows, "row", "rows"))
		if out.NextCursor != "" {
			text += " There are more: call again with cursor set to next_cursor and the same filters."
		}
		return ok(text, map[string]any{"csv": string(out.CSV), "next_cursor": out.NextCursor})
	})
}
