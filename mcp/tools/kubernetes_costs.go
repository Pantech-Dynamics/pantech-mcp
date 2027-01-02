package tools

import (
	"context"
	"fmt"
	"time"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

// Kubernetes cost insights: what a cluster's nodes cost and how that splits
// between the customer's workloads, idle capacity and the cluster itself,
// from a read-only cost add-on in the cluster.

type clusterCostsInput struct {
	ClusterID string `json:"cluster_id" jsonschema:"The Kubernetes cluster's id, k8s_…"`
	From      string `json:"from,omitempty" jsonschema:"Optional first day, YYYY-MM-DD (UTC). Default: 30 days before to."`
	To        string `json:"to,omitempty" jsonschema:"Optional day after the last, YYYY-MM-DD (UTC), not included. Default: tomorrow, so today counts. At most 92 days after from."`
	GroupBy   string `json:"group_by,omitempty" jsonschema:"namespace (default) or workload."`
}

type setCostInsightsInput struct {
	ClusterID string `json:"cluster_id" jsonschema:"The Kubernetes cluster's id, k8s_…"`
	Enabled   bool   `json:"enabled" jsonschema:"true to collect the cluster's costs, false to stop and remove its read-only cost add-on."`
}

func checkCostDay(name, v string) error {
	if v == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, v); err != nil {
		return errorf("%s must be a day, YYYY-MM-DD.", name)
	}
	return nil
}

func (in clusterCostsInput) params() (*pantech.KubernetesCostsParams, error) {
	if err := checkIDs("cluster_id", in.ClusterID); err != nil {
		return nil, err
	}
	if err := checkCostDay("from", in.From); err != nil {
		return nil, err
	}
	if err := checkCostDay("to", in.To); err != nil {
		return nil, err
	}
	if in.GroupBy != "" && in.GroupBy != "namespace" && in.GroupBy != "workload" {
		return nil, errorf("group_by must be namespace or workload.")
	}
	return &pantech.KubernetesCostsParams{From: in.From, To: in.To, GroupBy: in.GroupBy}, nil
}

// costStateNote explains a collection state that is not collecting.
func costStateNote(s pantech.KubernetesCostStatus) string {
	switch s.State {
	case pantech.KubernetesCostStateCollecting:
		if !s.UsageAvailable {
			return " Usage is not measured (the cluster's metrics-server add-on is off), so costs follow requests only."
		}
		return ""
	case pantech.KubernetesCostStateWaiting:
		return " Nothing has been measured yet: figures appear within minutes of the add-on starting."
	case pantech.KubernetesCostStateOff:
		return " Collection is off for this cluster: turn it on with set_kubernetes_cost_insights."
	case pantech.KubernetesCostStateUsageUnavailable:
		return " Usage is not measured (the cluster's metrics-server add-on is off), so costs follow requests only: turn that add-on on with toggle_kubernetes_addon."
	default:
		return " Collection is " + arg(s.State) + "."
	}
}

func init() {
	add(Spec{
		Name: "get_kubernetes_cluster_costs", Title: "Get a cluster's cost breakdown",
		Description: "What a Kubernetes cluster's nodes cost over a window of days (30 by default), and how that splits between the customer's workloads (per namespace, or per workload with group_by workload), capacity nobody used (idle) and what runs the cluster itself (shared), per day, with this month's forecast. Amounts are in minor units of the currency, before VAT (plus VAT, like every Pantech price), and null while the nodes cannot be priced. Use it to find what costs the most; get_kubernetes_cost_recommendations says what to change.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /kubernetes-clusters/{cluster_id}/costs"},
	}, func(ctx context.Context, c *Call, in clusterCostsInput) (*Result, error) {
		params, err := in.params()
		if err != nil {
			return nil, err
		}
		costs, err := c.Client.Kubernetes.GetCosts(ctx, in.ClusterID, params)
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("Cluster %s from %s to %s (not included): ", arg(costs.ClusterID), arg(costs.From), arg(costs.To))
		if costs.Priced && costs.Currency != nil && costs.TotalMinor != nil && costs.AllocatedMinor != nil && costs.IdleMinor != nil && costs.SharedMinor != nil {
			cur := *costs.Currency
			text += fmt.Sprintf("%s in total before VAT: %s allocated to workloads, %s idle, %s shared.",
				money(*costs.TotalMinor, cur), money(*costs.AllocatedMinor, cur), money(*costs.IdleMinor, cur), money(*costs.SharedMinor, cur))
			if f := costs.Forecast; f != nil {
				text += fmt.Sprintf(" This month is projected at %s before VAT.", money(f.ProjectedMonthMinor, cur))
			}
		} else {
			text += "the nodes cannot be priced right now, so amounts are null; usage figures are in the data."
		}
		return ok(text+costStateNote(costs.Status), costs)
	})

	add(Spec{
		Name: "get_kubernetes_cost_recommendations", Title: "Get a cluster's cost recommendations",
		Description: "Over the last week: whether to increase, decrease or keep each container's CPU request (cores) or memory request (bytes), with a reason and, for a decrease, the monthly saving at the cluster's node prices (minor units, before VAT), and a verdict for each node pool (right_size, too_small, too_big with suggested_workers, or not_enough_data). Nothing is changed: the user applies a change in their manifests, or resizes a pool with scale_node_pool.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /kubernetes-clusters/{cluster_id}/cost-recommendations"},
	}, func(ctx context.Context, c *Call, in clusterInput) (*Result, error) {
		if err := checkIDs("cluster_id", in.ClusterID); err != nil {
			return nil, err
		}
		adv, err := c.Client.Kubernetes.GetCostRecommendations(ctx, in.ClusterID)
		if err != nil {
			return nil, err
		}
		var saving int64
		changes := 0
		for _, w := range adv.Workloads {
			if w.Action != "keep" {
				changes++
			}
			if w.MonthlySavingMinor != nil {
				saving += *w.MonthlySavingMinor
			}
		}
		text := fmt.Sprintf("%s to change and %s.", plural(changes, "container request", "container requests"), plural(len(adv.NodePools), "node pool verdict", "node pool verdicts"))
		if adv.Currency != nil && saving > 0 {
			text += fmt.Sprintf(" The decreases would save about %s a month before VAT.", money(saving, *adv.Currency))
		}
		return ok(text+costStateNote(adv.Status), adv)
	})

	add(Spec{
		Name: "get_kubernetes_cost_insights", Title: "Get a cluster's cost collection setting",
		Description: "Whether a Kubernetes cluster's costs are collected and how collection is going: collecting, waiting (nothing measured yet), off, paused (by Pantech), excluded, not_running, unreachable or usage_unavailable (the metrics-server add-on is off). Collection is on for every cluster until the user turns it off; it runs a read-only add-on that cannot read Secrets, ConfigMaps or ServiceAccounts.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /kubernetes-clusters/{cluster_id}/cost-insights"},
	}, func(ctx context.Context, c *Call, in clusterInput) (*Result, error) {
		if err := checkIDs("cluster_id", in.ClusterID); err != nil {
			return nil, err
		}
		s, err := c.Client.Kubernetes.GetCostInsights(ctx, in.ClusterID)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Cost collection for cluster %s is %s.", arg(s.ClusterID), arg(s.Status.State))+costStateNote(s.Status), s)
	})

	add(Spec{
		Name: "set_kubernetes_cost_insights", Title: "Turn a cluster's cost collection on or off",
		Description: "Turn a Kubernetes cluster's cost collection on or off. Off stops collecting and removes the read-only cost add-on within about five minutes; figures already collected are kept for 90 days. On installs the add-on again. Setting it to what it already is changes nothing. No charge.",
		Risk:        Write, Idempotent: true,
		Routes: []string{"PUT /kubernetes-clusters/{cluster_id}/cost-insights"},
	}, func(ctx context.Context, c *Call, in setCostInsightsInput) (*Result, error) {
		if err := checkIDs("cluster_id", in.ClusterID); err != nil {
			return nil, err
		}
		s, err := c.Client.Kubernetes.SetCostInsights(ctx, in.ClusterID, pantech.SetKubernetesCostInsightsRequest{Enabled: in.Enabled}, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Saved: cost collection for cluster %s is %s.", arg(s.ClusterID), arg(s.Status.State)), s)
	})
}
