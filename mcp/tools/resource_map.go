package tools

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// The resource map: everything the organization runs, what each resource has
// cost this month, and how the resources connect, in one API call. The tools
// filter it here, so the model sees at most mapSearchLimit nodes at a time.
// Names are customer-chosen, so they stay in the fenced data.

const mapSearchLimit = 50

var mapNodeKinds = []string{"instance", "volume", "network", "subnet", "public_ip", "load_balancer", "database", "bucket", "kubernetes_cluster", "function"}

type resourceMapSearchInput struct {
	Query  string `json:"query,omitempty" jsonschema:"Only resources whose name contains this text, ignoring case."`
	Kind   string `json:"kind,omitempty" jsonschema:"Only this kind: instance, volume, network, subnet, public_ip, load_balancer, database, bucket, kubernetes_cluster or function."`
	Zone   string `json:"zone,omitempty" jsonschema:"Only resources in this zone, e.g. lagos-1. Buckets have no zone."`
	Status string `json:"status,omitempty" jsonschema:"Only resources in this state, as their own endpoint reports it, e.g. running, stopped or active."`
}

type resourceMapReadInput struct {
	ResourceID string `json:"resource_id" jsonschema:"The resource's id, from resource_map_search or any list tool, e.g. vm_…"`
}

// mapNode is a node as the tools return it, with how many connections it has.
type mapNode struct {
	pantech.ResourceMapNode
	Connections int `json:"connections"`
}

// mapConnection is one edge seen from a node: the other end and the way.
type mapConnection struct {
	Direction   string         `json:"direction"` // "to" (this resource → other) or "from" (other → this resource)
	Kind        string         `json:"kind"`
	HowKnown    string         `json:"how_known"`
	OtherID     string         `json:"other_id"`
	OtherKind   string         `json:"other_kind"`
	OtherName   string         `json:"other_name"`
	BytesSent   *int64         `json:"bytes_sent_last_24h"`
	BytesRecvd  *int64         `json:"bytes_received_last_24h"`
	Description string         `json:"description"`
	OtherCost   *pantech.Money `json:"other_monthly_cost"`
}

// partialText names the kinds the map could not read in time, in our words.
func mapPartialText(partial []string) string {
	if len(partial) == 0 {
		return ""
	}
	kinds := make([]string, 0, len(partial))
	for _, k := range partial {
		if argPattern.MatchString(k) {
			kinds = append(kinds, k)
		}
	}
	return " Not read in time, so missing from the map: " + strings.Join(kinds, ", ") + ". Call again in a moment for the rest; do not tell the user these resources do not exist."
}

// costTotals sums monthly costs per currency, exactly.
func costTotals(nodes []mapNode) string {
	totals := map[string]int64{}
	for _, n := range nodes {
		if n.MonthlyCost != nil && currencyCode.MatchString(n.MonthlyCost.Currency) {
			totals[n.MonthlyCost.Currency] += n.MonthlyCost.AmountMinor
		}
	}
	cur := make([]string, 0, len(totals))
	for c := range totals {
		cur = append(cur, c)
	}
	sort.Strings(cur)
	parts := make([]string, len(cur))
	for i, c := range cur {
		parts[i] = money(totals[c], c)
	}
	return strings.Join(parts, " and ")
}

func edgeWords(kind string) string {
	switch kind {
	case "attached_to":
		return "is attached to"
	case "in_subnet", "in_network":
		return "is in"
	case "ip_of":
		return "is the public IP of"
	case "targets":
		return "sends traffic to"
	case "database_network":
		return "is a database in"
	case "traffic":
		return "exchanged traffic with"
	}
	return "is linked to"
}

func init() {
	add(Spec{
		Name: "resource_map_search", Title: "Search the resource map",
		Description: "Find resources on the organization's resource map: instances, volumes, networks, subnets, public IPs, load balancers, managed databases, buckets, Kubernetes clusters and functions, each with its status, zone, what it has cost this calendar month so far (before VAT; null when billing could not answer or the user may not read billing) and how many connections it has. " +
			"Use it for \"what do I run\", \"what costs the most\", \"what is in lagos-1\" and \"show my stopped servers\". Filter by name (query), kind, zone and status; at most 50 resources are returned, the costliest first, with the total for everything that matched. " +
			"Each kind is on the map only where the user may read it. When a kind could not be read in time it is named as missing: call again rather than say it does not exist. Use resource_map_read for one resource's connections. It changes nothing. " + exactAmounts,
		Risk: Read, Idempotent: true,
		Routes: []string{"GET /resource-map"},
	}, func(ctx context.Context, c *Call, in resourceMapSearchInput) (*Result, error) {
		if in.Kind != "" && !slices.Contains(mapNodeKinds, in.Kind) {
			return nil, errorf("kind must be one of %s.", strings.Join(mapNodeKinds, ", "))
		}
		m, err := c.Client.ResourceMap.Get(ctx)
		if err != nil {
			return nil, err
		}
		conns := map[string]int{}
		for _, e := range m.Edges {
			conns[e.From]++
			conns[e.To]++
		}
		q := strings.ToLower(strings.TrimSpace(in.Query))
		var matched []mapNode
		for _, n := range m.Nodes {
			switch {
			case in.Kind != "" && n.Kind != in.Kind,
				in.Status != "" && !strings.EqualFold(n.Status, in.Status),
				in.Zone != "" && (n.Zone == nil || !strings.EqualFold(*n.Zone, in.Zone)),
				q != "" && !strings.Contains(strings.ToLower(n.Name), q):
				continue
			}
			matched = append(matched, mapNode{ResourceMapNode: n, Connections: conns[n.ID]})
		}
		// The costliest first, then by kind and name as the API sorts them.
		sort.SliceStable(matched, func(i, j int) bool {
			ci, cj := matched[i].MonthlyCost, matched[j].MonthlyCost
			switch {
			case ci != nil && cj != nil:
				return ci.AmountMinor > cj.AmountMinor
			case ci != nil:
				return true
			}
			return false
		})
		shown := matched
		if len(shown) > mapSearchLimit {
			shown = shown[:mapSearchLimit]
		}
		text := plural(len(matched), "resource matches", "resources match")
		if len(matched) > len(shown) {
			text += fmt.Sprintf("; the %d costliest are in the data (narrow the search for the rest)", len(shown))
		}
		text += "."
		if t := costTotals(matched); t != "" {
			text += " Together they cost " + t + " this month so far, before VAT."
		}
		text += mapPartialText(m.Partial)
		if len(m.Partial) == 0 {
			text += " " + exactAmounts
		}
		return ok(text, map[string]any{
			"resources": shown, "matched": len(matched), "returned": len(shown), "truncated": len(matched) > len(shown),
			"partial": m.Partial,
		})
	})

	add(Spec{
		Name: "resource_map_read", Title: "Read one resource on the map",
		Description: "One resource from the organization's resource map: its kind, status, zone and what it has cost this calendar month so far (before VAT), and every connection it has, with the resource at the other end and what that one costs. " +
			"A connection is configured (a volume attached to an instance, something in a subnet or network, a public IP on an instance or load balancer, a load balancer's targets, a database's subnet) or measured: traffic between two of the user's own instances over the last 24 hours, with the bytes each way. " +
			"Use it for \"what is attached to this server\", \"what does this load balancer send traffic to\" and \"what would be affected if I removed this\". It changes nothing; nothing here deletes or stops anything. " + exactAmounts,
		Risk: Read, Idempotent: true,
		Routes: []string{"GET /resource-map"},
	}, func(ctx context.Context, c *Call, in resourceMapReadInput) (*Result, error) {
		if err := checkIDs("resource_id", in.ResourceID); err != nil {
			return nil, err
		}
		m, err := c.Client.ResourceMap.Get(ctx)
		if err != nil {
			return nil, err
		}
		nodes := map[string]pantech.ResourceMapNode{}
		for _, n := range m.Nodes {
			nodes[n.ID] = n
		}
		node, found := nodes[in.ResourceID]
		if !found {
			if len(m.Partial) > 0 {
				return nil, errorf("%s is not on the map right now.%s", in.ResourceID, mapPartialText(m.Partial))
			}
			return nil, errorf("%s is not on the resource map: it may be deleted, or of a kind the user may not read. Use resource_map_search to find it.", in.ResourceID)
		}
		var connections []mapConnection
		for _, e := range m.Edges {
			var other string
			mc := mapConnection{Kind: e.Kind, HowKnown: e.HowKnown}
			from := false
			switch in.ResourceID {
			case e.From:
				other, mc.Direction, mc.BytesSent, mc.BytesRecvd = e.To, "to", e.BytesFromTo, e.BytesToFrom
				from = true
			case e.To:
				other, mc.Direction, mc.BytesSent, mc.BytesRecvd = e.From, "from", e.BytesToFrom, e.BytesFromTo
			default:
				continue
			}
			o := nodes[other]
			them := o.Name
			if them == "" {
				them = other
			}
			them = fmt.Sprintf("%s (%s)", them, o.Kind)
			if from {
				mc.Description = "this resource " + edgeWords(e.Kind) + " " + them
			} else {
				mc.Description = them + " " + edgeWords(e.Kind) + " this resource"
			}
			mc.OtherID, mc.OtherKind, mc.OtherName, mc.OtherCost = other, o.Kind, o.Name, o.MonthlyCost
			connections = append(connections, mc)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Resource %s (%s), status %s", node.ID, arg(node.Kind), arg(node.Status))
		if node.Zone != nil {
			fmt.Fprintf(&b, ", in zone %s", arg(*node.Zone))
		}
		b.WriteString(". ")
		if mc := node.MonthlyCost; mc != nil && currencyCode.MatchString(mc.Currency) {
			fmt.Fprintf(&b, "It has cost %s this month so far, before VAT. ", money(mc.AmountMinor, mc.Currency))
		} else {
			b.WriteString("Its cost this month is not known right now. ")
		}
		measured := 0
		for _, mc := range connections {
			if mc.HowKnown == "measured" {
				measured++
			}
		}
		fmt.Fprintf(&b, "%s in the data", plural(len(connections), "connection", "connections"))
		if measured > 0 {
			fmt.Fprintf(&b, " (%d measured from traffic over the last 24 hours)", measured)
		}
		b.WriteString(".")
		b.WriteString(mapPartialText(m.Partial))
		return ok(b.String(), map[string]any{"resource": node, "connections": connections, "partial": m.Partial})
	})
}
