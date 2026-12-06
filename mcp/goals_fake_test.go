package mcp

import "fmt"

const (
	fakeGoal = `{"id":"goal_1","name":"Dev VMs at night","kind":"stop_on_schedule",
"template":{"instances":{"all":false,"instance_ids":[],"tag_key":"env","tag_value":"dev"},"schedule":{"stop_at":"19:00","start_at":"07:00","time_zone":"Africa/Lagos","days":[]},"volumes":false,"snapshots":false},
"approval_mode":"ask_every_change","status":"active","paused_reason":null,"paused_action":null,"created_by":"usr_1","created_at":"2026-12-06T10:00:00Z","updated_at":"2026-12-06T10:00:00Z","version":1}`
	fakeProposal = `{"id":%q,"goal_id":"goal_1","change":%q,"resource":{"type":"instance","id":"vm_1","name":"dev-1"},"current":"running","proposed":"stopped","target_plan":null,
"monthly_effect":{"amount_minor":-850000,"currency":"NGN"},"risk":"low","state":%q,"approvable":%t,"expires_at":"2026-12-07T19:00:00Z","decided_by":null,"decided_at":null,
"auto_approved":false,"operation_id":%s,"failure_code":null,"created_at":"2026-12-06T19:00:00Z","updated_at":"2026-12-06T19:00:00Z","version":%d}`
	fakeResourceMap = `{"nodes":[{"id":"vm_1","kind":"instance","name":"web-1","status":"running","zone":"lagos-1","monthly_cost":{"amount_minor":412345,"currency":"NGN"}},
{"id":"vol_1","kind":"volume","name":"data","status":"attached","zone":"lagos-1","monthly_cost":{"amount_minor":50000,"currency":"NGN"}}],
"edges":[{"from":"vol_1","to":"vm_1","kind":"attached_to","how_known":"configured","bytes_from_to":null,"bytes_to_from":null}],"partial":[]}`
)

// goalProposalJSON is one proposal as the API returns it.
func goalProposalJSON(id, change, state string, approvable bool, operationID string, version int) string {
	op := "null"
	if operationID != "" {
		op = fmt.Sprintf("%q", operationID)
	}
	return fmt.Sprintf(fakeProposal, id, change, state, approvable, op, version)
}

// goals answers the resource map and goals routes for the end-to-end tests:
// the route test calls every tool with "x1" for ids and 100 for numbers.
func (f *fakeAPI) goals(method, path string, reply func(int, string)) {
	switch {
	case method == "GET" && path == "/resource-map":
		reply(200, fakeResourceMap)
	case method == "GET" && path == "/goals":
		reply(200, `{"data":[`+fakeGoal+`],"next_cursor":null}`)
	case method == "POST" && path == "/goals/draft":
		reply(200, `{"name":"Dev VMs at night","kind":"stop_idle","template":{"instances":{"all":true,"instance_ids":[],"tag_key":null,"tag_value":null},"schedule":null,"volumes":false,"snapshots":false},"approval_mode":"ask_every_change"}`)
	case method == "POST" && path == "/goals":
		reply(201, fakeGoal)
	case method == "GET" && len(path) > len("/proposals") && path[len(path)-len("/proposals"):] == "/proposals":
		reply(200, `{"data":[`+goalProposalJSON("x1", "stop_instance", "open", true, "", 100)+`],"next_cursor":null}`)
	case method == "POST" && path == "/goal-proposals/x1/approve":
		reply(200, goalProposalJSON("x1", "stop_instance", "running", false, "op_9", 101))
	case method == "POST" && path == "/goal-proposals/x1/reject":
		reply(200, goalProposalJSON("x1", "stop_instance", "rejected", false, "", 101))
	default:
		reply(404, `{"status":404,"code":"NOT_FOUND","title":"Not found","detail":"No such goal or proposal."}`)
	}
}
