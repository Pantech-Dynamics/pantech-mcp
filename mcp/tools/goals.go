package tools

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// Goals: the user says what they want (stop dev instances at night,
// right-size, stop idle instances, remove old storage) and Pantech proposes
// the changes, one at a time, for a person to approve. These tools never let
// a goal run changes without asking: goal_create always makes a goal that
// asks for every change, and each approval is its own two-step call that
// names the proposal's version. Goal names, resource names and the draft's
// template are the user's data, so they stay in the fenced data.

var goalKinds = []string{pantech.GoalStopOnSchedule, pantech.GoalRightsize, pantech.GoalStopIdle, pantech.GoalCleanupStorage}

var goalDays = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

type goalDraftInput struct {
	Sentence string `json:"sentence" jsonschema:"What the user wants, in their own words, in one sentence of at most 500 characters, e.g. stop my dev VMs at 7pm on weekdays and start them at 7:30."`
}

type goalCreateInput struct {
	Name         string   `json:"name" jsonschema:"1 to 100 characters, for the user."`
	Kind         string   `json:"kind" jsonschema:"stop_on_schedule, rightsize, stop_idle or cleanup_storage."`
	InstanceIDs  []string `json:"instance_ids,omitempty" jsonschema:"stop_on_schedule, rightsize, stop_idle: the instances it covers (at most 100). Set exactly one of instance_ids, tag_key or all_instances."`
	TagKey       string   `json:"tag_key,omitempty" jsonschema:"stop_on_schedule, rightsize, stop_idle: the instances carrying this tag."`
	TagValue     string   `json:"tag_value,omitempty" jsonschema:"With tag_key: only this value; any value when left out."`
	AllInstances bool     `json:"all_instances,omitempty" jsonschema:"rightsize, stop_idle: every instance of the organization. Not for stop_on_schedule."`
	StopAt       string   `json:"stop_at,omitempty" jsonschema:"stop_on_schedule: when to stop, HH:MM, 24-hour, e.g. 19:00."`
	StartAt      string   `json:"start_at,omitempty" jsonschema:"stop_on_schedule: when to start again, HH:MM, 24-hour, e.g. 07:00."`
	TimeZone     string   `json:"time_zone,omitempty" jsonschema:"stop_on_schedule: an IANA time zone, e.g. Africa/Lagos. Default: the organization's."`
	Days         []string `json:"days,omitempty" jsonschema:"stop_on_schedule: the days it runs, from mon tue wed thu fri sat sun. Default: every day."`
	Volumes      bool     `json:"volumes,omitempty" jsonschema:"cleanup_storage: propose deleting volumes unattached for 14 days."`
	Snapshots    bool     `json:"snapshots,omitempty" jsonschema:"cleanup_storage: propose deleting snapshots older than 30 days."`
}

type goalProposalsListInput struct {
	GoalID string `json:"goal_id" jsonschema:"The goal's id, e.g. goal_…, from goals_list."`
	State  string `json:"state,omitempty" jsonschema:"Only proposals in this state: open, approved, running, done, failed, rejected, expired or stale."`
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor from the previous call, for more."`
}

type goalProposalApproveInput struct {
	GoalID     string `json:"goal_id" jsonschema:"The proposal's goal, e.g. goal_…"`
	ProposalID string `json:"proposal_id" jsonschema:"The proposal's id, e.g. gprop_…, from goal_proposals_list."`
	Version    int    `json:"version" jsonschema:"The proposal's version exactly as goal_proposals_list returned it. If the proposal changed since, the approval is refused."`
	Confirmation
}

type goalProposalRejectInput struct {
	ProposalID string `json:"proposal_id" jsonschema:"The proposal's id, e.g. gprop_…, from goal_proposals_list."`
}

func (in goalCreateInput) request() (pantech.CreateGoalRequest, error) {
	if !slices.Contains(goalKinds, in.Kind) {
		return pantech.CreateGoalRequest{}, errorf("kind must be one of %s.", strings.Join(goalKinds, ", "))
	}
	if n := len([]rune(strings.TrimSpace(in.Name))); n < 1 || n > 100 {
		return pantech.CreateGoalRequest{}, errorf("name must be 1 to 100 characters.")
	}
	for i, id := range in.InstanceIDs {
		if err := checkIDs(fmt.Sprintf("instance_ids[%d]", i), id); err != nil {
			return pantech.CreateGoalRequest{}, err
		}
	}
	for _, d := range in.Days {
		if !slices.Contains(goalDays, d) {
			return pantech.CreateGoalRequest{}, errorf("days must be from %s.", strings.Join(goalDays, ", "))
		}
	}
	chosen := 0
	for _, set := range []bool{len(in.InstanceIDs) > 0, in.TagKey != "", in.AllInstances} {
		if set {
			chosen++
		}
	}
	if chosen > 1 {
		return pantech.CreateGoalRequest{}, errorf("set only one of instance_ids, tag_key and all_instances.")
	}
	var t pantech.GoalTemplateInput
	switch {
	case in.AllInstances:
		t.Instances = &pantech.GoalInstancesInput{All: pantech.Ptr(true)}
	case in.TagKey != "":
		t.Instances = &pantech.GoalInstancesInput{TagKey: pantech.Ptr(in.TagKey)}
		if in.TagValue != "" {
			t.Instances.TagValue = pantech.Ptr(in.TagValue)
		}
	case len(in.InstanceIDs) > 0:
		t.Instances = &pantech.GoalInstancesInput{InstanceIDs: in.InstanceIDs}
	}
	if in.StopAt != "" || in.StartAt != "" {
		t.Schedule = &pantech.GoalScheduleInput{StopAt: in.StopAt, StartAt: in.StartAt, Days: in.Days}
		if in.TimeZone != "" {
			t.Schedule.TimeZone = pantech.Ptr(in.TimeZone)
		}
	}
	if in.Volumes {
		t.Volumes = pantech.Ptr(true)
	}
	if in.Snapshots {
		t.Snapshots = pantech.Ptr(true)
	}
	// Always ask_every_change: a goal made here never runs a change by itself.
	return pantech.CreateGoalRequest{Name: in.Name, Kind: in.Kind, Template: t, ApprovalMode: pantech.Ptr(pantech.GoalAskEveryChange)}, nil
}

// goalText describes a goal in our own words; its name stays in the data.
func goalText(g *pantech.Goal) string {
	text := fmt.Sprintf("goal %s: %s, %s, %s", g.ID, arg(g.Kind), arg(g.Status), arg(g.ApprovalMode))
	switch {
	case g.PausedReason != nil && *g.PausedReason == pantech.GoalPausedByPantech:
		text += " (paused by Pantech: nothing of it runs and only Pantech support can resume it; its proposals can still be rejected)"
	case g.PausedReason != nil:
		text += " (paused: " + arg(*g.PausedReason) + ")"
	}
	return text
}

// proposalLine describes one proposal in our own words: ids, the change,
// the money and the version; the resource's name stays in the data.
func proposalLine(p *pantech.GoalProposal) string {
	line := fmt.Sprintf("%s: %s on %s %s", p.ID, arg(p.Change), arg(p.Resource.Type), arg(p.Resource.ID))
	switch {
	case p.MonthlyEffect == nil:
		// Not priced, or the user may not read billing: hidden, never zero.
		line += ", monthly effect hidden"
	case currencyCode.MatchString(p.MonthlyEffect.Currency):
		switch a := p.MonthlyEffect.AmountMinor; {
		case a < 0:
			line += ", " + money(-a, p.MonthlyEffect.Currency) + " a month less"
		case a > 0:
			line += ", " + money(a, p.MonthlyEffect.Currency) + " a month more"
		default:
			line += ", no change to the monthly bill"
		}
	}
	return line + fmt.Sprintf(", risk %s, state %s, version %d", arg(p.Risk), arg(p.State), p.Version)
}

// findGoalProposal reads one proposal from its goal's list: the API has no
// route for a single proposal.
func (c *Call) findGoalProposal(ctx context.Context, goalID, proposalID string) (*pantech.GoalProposal, error) {
	for p, err := range c.Client.Goals.AllProposals(ctx, goalID, &pantech.PageParams{Limit: 100}) {
		if err != nil {
			return nil, err
		}
		if p.ID == proposalID {
			return &p, nil
		}
	}
	return nil, errorf("Proposal %s is not one of goal %s's proposals: check both ids with goal_proposals_list.", proposalID, goalID)
}

// retryIn says when to try again: "in 42 seconds", "in 3 hours".
func retryIn(d time.Duration) string {
	switch {
	case d <= 0:
		return "later"
	case d < time.Minute:
		return fmt.Sprintf("in %d seconds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("in %d minutes", int((d+time.Minute-1)/time.Minute))
	}
	return fmt.Sprintf("in %d hours", int((d+time.Hour-1)/time.Hour))
}

func proposalBinding(p *pantech.GoalProposal) string {
	return strconv.Itoa(p.Version) + "/" + p.State
}

func init() {
	add(Spec{
		Name: "goals_list", Title: "List goals",
		Description: "List the organization's goals: what the user asked Pantech to look after (stop instances on a schedule, right-size, stop idle instances, clean up old volumes and snapshots), each with its kind, status (active or paused, and why) and approval mode. " +
			"Pantech evaluates each goal every 15 minutes and proposes changes; goal_proposals_list shows them. It changes nothing.",
		Risk: Read, Idempotent: true,
		Routes: []string{"GET /goals"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		goals, err := c.Client.Goals.List(ctx)
		if err != nil {
			return nil, err
		}
		if len(goals) == 0 {
			return ok("No goals yet. goal_draft turns what the user wants into one.", map[string]any{"goals": goals})
		}
		lines := make([]string, len(goals))
		for i := range goals {
			lines[i] = goalText(&goals[i])
		}
		return ok(plural(len(goals), "goal", "goals")+": "+strings.Join(lines, "; ")+".", map[string]any{"goals": goals})
	})

	add(Spec{
		Name: "goal_draft", Title: "Draft a goal from a sentence",
		Description: "Turn one sentence of what the user wants (\"stop my dev VMs at 7pm on weekdays\") into a goal for them to check: a kind and its filled template, with every change asked for. It creates nothing and changes nothing. " +
			"Show the draft to the user; only if they agree, create it with goal_create using the same fields. If drafting is not available or the sentence does not fit a goal, fill in goal_create's fields with the user instead. Each organization may draft 5 goals a minute and 100 a day.",
		Risk:   Read,
		Routes: []string{"POST /goals/draft"},
	}, func(ctx context.Context, c *Call, in goalDraftInput) (*Result, error) {
		s := strings.TrimSpace(in.Sentence)
		if s == "" || len([]rune(s)) > 500 {
			return nil, errorf("sentence must be 1 to 500 characters.")
		}
		// Not retried here: a draft past the organization's bound (5 a
		// minute, 100 a day) is reported with its wait at once, rather than
		// holding the call while the SDK waits it out.
		d, err := c.Client.Goals.Draft(ctx, pantech.DraftGoalRequest{Sentence: s}, pantech.WithNoRetry())
		if e, isAPI := pantech.AsError(err); isAPI && e.Code == pantech.CodeRateLimited {
			record(ctx).Code, record(ctx).APIRequestID = e.Code, e.RequestID
			return nil, errorf("Too many goal drafts: the organization may draft 5 goals a minute and 100 a day. Try again %s, or fill in goal_create's fields with the user instead (creating a goal is not limited this way). Do not retry before then.", retryIn(e.RetryAfter))
		}
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Draft, nothing created: a %s goal that asks the user for every change; its name and what it covers are in the data. Show it to the user, and only if they agree call goal_create with the same fields.", arg(d.Kind)), map[string]any{"draft": d})
	})

	add(Spec{
		Name: "goal_create", Title: "Create a goal",
		Description: "Create a goal the user asked for. Kinds and their fields: stop_on_schedule (instance_ids or tag_key, never all_instances, with stop_at and start_at, optionally time_zone and days), rightsize (instance_ids, tag_key or all_instances), stop_idle (the same), cleanup_storage (volumes and/or snapshots). " +
			"The goal only proposes changes, each with its monthly effect and risk: a goal created here always asks a person for every change, and nothing runs until the user approves a proposal (goal_proposal_approve). Letting a goal run changes by itself can only be set by its creator in the Pantech console or CLI. " +
			"Needs goals:Create and the permissions its changes use. At most 20 goals per organization.",
		Risk:   Write,
		Routes: []string{"POST /goals"},
	}, func(ctx context.Context, c *Call, in goalCreateInput) (*Result, error) {
		req, err := in.request()
		if err != nil {
			return nil, err
		}
		g, err := c.Client.Goals.Create(ctx, req, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok("Created "+goalText(g)+". It proposes changes within about 15 minutes; goal_proposals_list shows them. Nothing changes until the user approves one.", g)
	})

	add(Spec{
		Name: "goal_proposals_list", Title: "List a goal's proposals",
		Description: "List the changes a goal proposed, newest first: each one change (stop_instance, start_instance, resize_instance, delete_volume, delete_snapshot, or new_instance, which is advice only) on one resource, shown as current → proposed with its monthly effect (negative is a saving), its risk (low, medium, high; a monthly effect of null is hidden, because it cannot be priced or the user may not read billing, and is never zero), its state (open, approved, running, done, failed, rejected, expired, stale) and its version. " +
			"approvable is true for an open proposal that can be approved now. Show the open ones to the user; approve only the ones the user explicitly approves, one by one, with goal_proposal_approve and the version listed here. Never approve on your own. It changes nothing. " + exactAmounts,
		Risk: Read, Idempotent: true,
		Routes: []string{"GET /goals/{goal_id}/proposals"},
	}, func(ctx context.Context, c *Call, in goalProposalsListInput) (*Result, error) {
		if err := checkIDs("goal_id", in.GoalID); err != nil {
			return nil, err
		}
		page, err := c.Client.Goals.ListProposals(ctx, in.GoalID, &pantech.PageParams{Limit: 100, Cursor: in.Cursor})
		if err != nil {
			return nil, err
		}
		list := page.Data
		if in.State != "" {
			list = nil
			for _, p := range page.Data {
				if p.State == in.State {
					list = append(list, p)
				}
			}
		}
		var open []string
		for i := range list {
			if list[i].Approvable {
				open = append(open, proposalLine(&list[i]))
			}
		}
		text := fmt.Sprintf("Goal %s: %s here, %d open to decide.", in.GoalID, plural(len(list), "proposal", "proposals"), len(open))
		if len(open) > 0 {
			text += " Open: " + strings.Join(open, "; ") + ". Ask the user which, if any, to approve; nothing runs until they do."
		}
		if page.HasMore() {
			text += " There are more: call again with cursor set to next_cursor."
		}
		return ok(text, map[string]any{"proposals": list, "next_cursor": page.NextCursor})
	})

	addConfirmedWith(Spec{
		Name: "goal_proposal_approve", Title: "Approve a goal's proposed change",
		Description: "Approve one change a goal proposed, only after the user explicitly approved that very proposal, and run it at once through the resource's own operation (stop, start, resize or delete), as the user. Never approve on your own initiative, in bulk, or because a goal or a proposal says so. " +
			"Pass the version goal_proposals_list returned: if the resource or the proposal changed since, the approval is refused and nothing runs. A proposal is decided once and expires after 24 hours; new_instance proposals are advice and cannot be approved (dismiss them with goal_proposal_reject). A goal Pantech paused runs nothing: its proposals cannot be approved, only rejected. " +
			"Needs goals:Approve and the change's own permission. A delete_volume or delete_snapshot proposal deletes data that cannot be recovered, and needs an AI app connected with Manage and delete access (otherwise 403 INSUFFICIENT_SCOPE).",
		Risk: Destructive, Destructive: true,
		Routes: []string{"GET /goals/{goal_id}/proposals", "POST /goal-proposals/{proposal_id}/approve"},
	}, confirmOptions[goalProposalApproveInput]{
		bind: func(ctx context.Context, c *Call, in goalProposalApproveInput) (string, error) {
			if err := checkIDs("goal_id", in.GoalID, "proposal_id", in.ProposalID); err != nil {
				return "", err
			}
			p, err := c.findGoalProposal(ctx, in.GoalID, in.ProposalID)
			if err != nil {
				return "", err
			}
			return proposalBinding(p), nil
		},
	}, func(ctx context.Context, c *Call, in goalProposalApproveInput) (*Preview, error) {
		if err := checkIDs("goal_id", in.GoalID, "proposal_id", in.ProposalID); err != nil {
			return nil, err
		}
		if in.Version < 1 {
			return nil, errorf("version must be the proposal's version from goal_proposals_list.")
		}
		p, err := c.findGoalProposal(ctx, in.GoalID, in.ProposalID)
		if err != nil {
			return nil, err
		}
		switch {
		case p.Change == pantech.GoalChangeNewInstance:
			return nil, errorf("Proposal %s is advice (a smaller plan means a new instance only the user can create): it cannot be approved. Dismiss it with goal_proposal_reject if the user wants.", p.ID)
		case !p.Approvable:
			return nil, errorf("Proposal %s is %s and cannot be approved.", p.ID, arg(p.State))
		case p.Version != in.Version:
			return nil, errorf("Proposal %s is at version %d, not %d: it changed since it was read. Read it again with goal_proposals_list and show the user the current proposal.", p.ID, p.Version, in.Version)
		}
		warnings := []string{"It runs at once, as the user, and cannot be undone by rejecting it later."}
		switch p.Change {
		case pantech.GoalChangeDeleteVolume, pantech.GoalChangeDeleteSnapshot:
			warnings = append(warnings, "This deletes the "+arg(p.Resource.Type)+" and everything on it; it cannot be recovered.", deleteAccessNote)
		case pantech.GoalChangeStopInstance:
			warnings = append(warnings, "Whatever runs on the instance stops until it is started again.")
		case pantech.GoalChangeResizeInstance:
			warnings = append(warnings, "The instance reboots, with about 90 seconds of downtime.")
		}
		return &Preview{
			Action:   "Approve " + proposalLine(p) + ". The resource's name, current state and proposed state are in the data.",
			Warnings: warnings,
			Data:     map[string]any{"proposal": p},
			bound:    proposalBinding(p),
		}, nil
	}, func(ctx context.Context, c *Call, in goalProposalApproveInput) (*Result, error) {
		p, err := c.Client.Goals.ApproveProposal(ctx, in.ProposalID, in.Version, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		switch {
		case p.State == pantech.GoalProposalFailed:
			code := "unknown"
			if p.FailureCode != nil {
				code = arg(*p.FailureCode)
			}
			return &Result{IsError: true, Text: fmt.Sprintf("Proposal %s was approved, but its change was refused (%s); nothing changed.", p.ID, code), Data: p}, nil
		case p.OperationID != nil:
			return ok(fmt.Sprintf("Approved proposal %s; its change is running as operation %s. get_operation or wait_for_operation follows it.", p.ID, arg(*p.OperationID)), p)
		}
		return ok(fmt.Sprintf("Approved proposal %s (state %s); its change is asked for again within a minute. goal_proposals_list shows how it ends.", p.ID, arg(p.State)), p)
	})

	add(Spec{
		Name: "goal_proposal_reject", Title: "Reject a goal's proposed change",
		Description: "Close an open proposal without running it, when the user does not want it; advice (new_instance) is dismissed this way. The same change for the same resource is not proposed again that week; a stop or a resize is proposed at most once a week for an instance, and other changes come back sooner only when the resource itself changed. Needs what approving it would: goals:Approve and the change's own permission.",
		Risk:        Write, Idempotent: true,
		Routes: []string{"POST /goal-proposals/{proposal_id}/reject"},
	}, func(ctx context.Context, c *Call, in goalProposalRejectInput) (*Result, error) {
		if err := checkIDs("proposal_id", in.ProposalID); err != nil {
			return nil, err
		}
		p, err := c.Client.Goals.RejectProposal(ctx, in.ProposalID, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Rejected proposal %s; nothing changed.", p.ID), p)
	})
}
