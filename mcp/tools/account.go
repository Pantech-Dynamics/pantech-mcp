package tools

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

type noInput struct{}

type listImagesInput struct {
	Visibility string `json:"visibility,omitempty" jsonschema:"all (default: the catalogue and your custom images), public (the operating system catalogue) or private (only your organization's custom images)."`
}

type listPlansInput struct {
	Placement string `json:"placement,omitempty" jsonschema:"standard (default: an instance with its own public address) or vpc (an instance in a VPC subnet). Prices differ."`
}

type estimateMachine struct {
	PlanSlug     string `json:"plan_slug" jsonschema:"A plan slug from list_plans."`
	Quantity     int    `json:"quantity" jsonschema:"How many machines of this plan."`
	RunningHours int    `json:"running_hours,omitempty" jsonschema:"Hours each runs per month; default 730 (all month)."`
	Placement    string `json:"placement,omitempty" jsonschema:"standard or vpc."`
}

type estimateInput struct {
	Currency       string            `json:"currency,omitempty" jsonschema:"NGN or USD. Default: the organization's billing currency."`
	Machines       []estimateMachine `json:"machines,omitempty" jsonschema:"Instances to price, up to 50 lines."`
	ExtraStorageGB int               `json:"extra_storage_gb,omitempty" jsonschema:"Extra volume storage in GB."`
	NetworkCount   int               `json:"network_count,omitempty" jsonschema:"Number of VPC networks."`
	SnapshotGB     int               `json:"snapshot_gb,omitempty" jsonschema:"Snapshot storage in GB."`
	ObjectStorage  *struct {
		StorageGB     int `json:"storage_gb,omitempty" jsonschema:"GiB stored on average over the month."`
		EgressGB      int `json:"egress_gb,omitempty" jsonschema:"GiB downloaded out of Pantech."`
		WriteRequests int `json:"write_requests,omitempty" jsonschema:"Uploads, copies, listings and bucket changes."`
		ReadRequests  int `json:"read_requests,omitempty" jsonschema:"Downloads and existence checks."`
	} `json:"object_storage,omitempty" jsonschema:"A month of object storage."`
	Databases []struct {
		PlanSlug         string `json:"plan_slug" jsonschema:"A plan slug from list_plans."`
		Quantity         int    `json:"quantity" jsonschema:"How many databases like this."`
		RunningHours     int    `json:"running_hours,omitempty" jsonschema:"Hours each runs per month; default 730."`
		StorageGB        int    `json:"storage_gb,omitempty" jsonschema:"Data disk in GB; default the plan's disk."`
		Standby          bool   `json:"standby,omitempty" jsonschema:"A standby server, billed as a second server."`
		ConnectionPooler bool   `json:"connection_pooler,omitempty"`
		PublicEndpoint   bool   `json:"public_endpoint,omitempty" jsonschema:"A public address, billed hourly."`
	} `json:"databases,omitempty" jsonschema:"Managed databases, up to 20 lines."`
	LoadBalancers []struct {
		Kind  string `json:"kind" jsonschema:"appliance (a VM with its own address) or vpc."`
		Count int    `json:"count" jsonschema:"How many."`
	} `json:"load_balancers,omitempty" jsonschema:"Load balancers, up to 10 lines."`
	PublicIPCount      int `json:"public_ip_count,omitempty" jsonschema:"Additional static public IPs held all month."`
	DNSZoneCount       int `json:"dns_zone_count,omitempty" jsonschema:"Hosted DNS zones, at most 25; the first 5 are free."`
	KubernetesClusters []struct {
		NodePlanSlug   string `json:"node_plan_slug" jsonschema:"The node plan slug from list_plans."`
		NodeCount      int    `json:"node_count" jsonschema:"Worker nodes, 1 to 100."`
		RunningHours   int    `json:"running_hours,omitempty" jsonschema:"Hours per month; default 730."`
		PublicEndpoint bool   `json:"public_endpoint,omitempty"`
	} `json:"kubernetes_clusters,omitempty" jsonschema:"Kubernetes clusters, up to 10 lines."`
	Functions *struct {
		Requests  int `json:"requests,omitempty" jsonschema:"Invocations a month."`
		GBSeconds int `json:"gb_seconds,omitempty" jsonschema:"Memory × run time, in GiB-seconds."`
	} `json:"functions,omitempty" jsonschema:"A month of serverless functions."`
	IncludeVAT bool `json:"include_vat,omitempty" jsonschema:"Also return VAT and the total with VAT."`
}

// hoursOr730 is a month's running hours, all month when left out.
func hoursOr730(h int) int {
	if h == 0 {
		return 730
	}
	return h
}

func init() {
	add(Spec{
		Name: "whoami", Title: "Who am I",
		Description: "Describe the Pantech API key this connection uses: its organization, project, kind (standard or ai_app), scopes (read, write, delete) and expiry. Call it first to see what you are allowed to do.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /me"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		me, err := c.Client.Me.Get(ctx)
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("Organization %s, project %s. Key %s (%s) with scopes: %s.",
			me.OrganizationID, me.ProjectID, me.APIKey.ID, me.APIKey.Kind, strings.Join(me.APIKey.Scopes, ", "))
		if me.APIKey.ExpiresAt != nil {
			text += " Expires " + me.APIKey.ExpiresAt.UTC().Format("2006-01-02") + "."
		}
		return ok(text, me)
	})

	add(Spec{
		Name: "list_regions", Title: "List regions",
		Description: "List the regions and zones where resources can be created, and whether each zone offers standard instances or VPC networks.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /regions"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		regions, err := c.Client.Catalog.ListRegions(ctx)
		if err != nil {
			return nil, err
		}
		return ok(plural(len(regions), "region", "regions")+".", regions)
	})

	add(Spec{
		Name: "list_plans", Title: "List plans",
		Description: "List instance sizes (vCPU, memory, disk) with their monthly price and initial payment, in the organization's currency. A plan's slug is the plan_slug for create_instance, resize_instance, create_database and Kubernetes node plans.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /plans"},
	}, func(ctx context.Context, c *Call, in listPlansInput) (*Result, error) {
		plans, err := c.Client.Catalog.ListPlans(ctx, &pantech.ListPlansParams{Placement: in.Placement})
		if err != nil {
			return nil, err
		}
		return ok(plural(len(plans), "plan", "plans")+". Prices are in minor units (kobo or cents).", plans)
	})

	add(Spec{
		Name: "list_images", Title: "List images",
		Description: "List the images an instance can be created from: the operating system catalogue (visibility public; its slug is the image_slug for create_instance) and, where custom images are enabled, the organization's own custom images (visibility private, ids cimg_…; use the id as image_id in create_instance or rebuild_instance once status is available). " +
			"agent_zones are the zones where an instance from it can have the Pantech agent (agent in create_instance), and dynamic_ip_zones those where it can have a dynamic IP, which the user turns on in the console or with the CLI when creating it; an image can have the first and not the second. Compare them with the zones in list_regions.",
		Risk: Read, Idempotent: true,
		Routes: []string{"GET /images"},
	}, func(ctx context.Context, c *Call, in listImagesInput) (*Result, error) {
		switch in.Visibility {
		case "", "all", "public", "private":
		default:
			return nil, errorf("visibility must be all, public or private.")
		}
		images, err := c.listImagesOf(ctx, in.Visibility)
		if err != nil {
			return nil, err
		}
		return ok(plural(len(images), "image", "images")+".", images)
	})

	add(Spec{
		Name: "estimate_price", Title: "Estimate a monthly bill",
		Description: "Price a whole configuration before building it: machines by plan and running hours, extra storage, VPC networks, snapshot storage, object storage, managed databases, load balancers, public IPs, DNS zones, Kubernetes clusters and functions, optionally with VAT (include_vat). Nothing is created or charged. Lines that cannot be priced are listed in unpriced_lines. The result is an ESTIMATE of a month's bill, not a charge or a quote: say so when reporting it. Its amounts are exact minor-unit values converted to the currency's major unit; report them exactly as given (as an estimate), never rounded or approximated.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /billing/credit", "POST /pricing/estimate"},
	}, func(ctx context.Context, c *Call, in estimateInput) (*Result, error) {
		currency := in.Currency
		if currency == "" {
			credit, err := c.Client.Billing.GetCredit(ctx)
			if err != nil {
				return nil, err
			}
			currency = credit.Currency
		}
		req := pantech.PricingEstimateRequest{Currency: currency}
		if len(in.Machines) > 0 {
			ms := make([]pantech.PricingEstimateMachineRequest, 0, len(in.Machines))
			for _, m := range in.Machines {
				hours := m.RunningHours
				if hours == 0 {
					hours = 730
				}
				mr := pantech.PricingEstimateMachineRequest{PlanSlug: m.PlanSlug, Quantity: m.Quantity, RunningHours: hours}
				if m.Placement != "" {
					mr.Placement = pantech.Ptr(m.Placement)
				}
				ms = append(ms, mr)
			}
			req.Machines = &ms
		}
		if in.ExtraStorageGB > 0 {
			req.ExtraStorageGB = pantech.Ptr(in.ExtraStorageGB)
		}
		if in.NetworkCount > 0 {
			req.NetworkCount = pantech.Ptr(in.NetworkCount)
		}
		if in.SnapshotGB > 0 {
			req.SnapshotGB = pantech.Ptr(in.SnapshotGB)
		}
		in.extend(&req)
		est, err := c.Client.Catalog.EstimatePrice(ctx, req)
		if err != nil {
			return nil, err
		}
		text := "Estimated monthly total: " + money(est.PricedSubtotalMinor, est.Currency) + " before VAT (an estimate of a month's bill, not a charge; the figure itself is exact, report it as given)."
		if est.VAT != nil && est.TotalMinor != nil {
			text += fmt.Sprintf(" With VAT (%s): %s.", exactNumber(float64(est.VAT.RateBasisPoints)/100)+"%", money(*est.TotalMinor, est.Currency))
		}
		if !est.PricingComplete {
			text += fmt.Sprintf(" %s could not be priced and are left out of the total; see unpriced_lines in the data.", plural(len(est.UnpricedLines), "line", "lines"))
		}
		return ok(text, est)
	})

	add(Spec{
		Name: "get_rate_card", Title: "Get the rate card",
		Description: "Every public price, before VAT: each billing meter's unit price (compute, storage, networking, DNS, object storage, databases, functions…), every plan's monthly server and Kubernetes node price, the appliance load balancer price, the object storage monthly minimum and the free DNS zones, in each currency. For the total of a planned setup, use estimate_price. " + exactAmounts,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /pricing/rate-card"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		rc, err := c.Client.Catalog.GetRateCard(ctx)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("%s and %s. Prices are before VAT (%s%% is added to bills); amounts are exact minor units (kobo or cents), and unit prices are in millionths of a minor unit. Report them exactly.",
			plural(len(rc.Meters), "meter", "meters"), plural(len(rc.Plans), "plan", "plans"), exactNumber(float64(rc.VATRateBasisPoints)/100)), rc)
	})

	add(Spec{
		Name: "get_usage", Title: "Get usage",
		Description: "Measured usage for the whole organization in the current billing period: running hours, storage, memory and network totals, with per-resource entries. These are measured quantities, not money: report them exactly as given, never rounded or approximated. For what each resource cost, use get_usage_by_resource.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /usage"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		u, err := c.Client.Billing.GetUsage(ctx)
		if err != nil {
			return nil, err
		}
		const maxEntries = 200
		text := fmt.Sprintf("Measured usage this period (exact): %s running hours, %s storage GB-hours, %s of usage entries.",
			exactNumber(u.Totals.RunningHours), exactNumber(u.Totals.StorageGBHours), plural(len(u.Entries), "entry", "entries"))
		if len(u.Entries) > maxEntries {
			u.Entries = u.Entries[:maxEntries]
			text += fmt.Sprintf(" Only the first %d entries are shown.", maxEntries)
		}
		return ok(text, u)
	})

	add(Spec{
		Name: "get_credit_balance", Title: "Get credit balance",
		Description: "The organization's prepaid credit: what is available now (exact), pending and prepaid, the next invoice so far and its date (a forecast that grows with usage until the bill date), and the account's standing. " + exactAmounts,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /billing/credit"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		cr, err := c.Client.Billing.GetCredit(ctx)
		if err != nil {
			return nil, err
		}
		text := fmt.Sprintf("Available credit: %s (exact, as of now). Next invoice so far: %s on %s — a forecast that grows with usage until the bill date. Standing: %s.",
			money(cr.AvailableMinor, cr.Currency), money(cr.EstimatedNextInvoiceMinor, cr.Currency),
			cr.NextInvoiceAt.UTC().Format("2006-01-02"), arg(cr.Standing))
		if cr.PendingMinor != 0 || cr.PrepaidMinor != 0 {
			text += fmt.Sprintf(" Pending purchases: %s; prepaid instance payments: %s (both exact).", money(cr.PendingMinor, cr.Currency), money(cr.PrepaidMinor, cr.Currency))
		}
		text += " Report these amounts exactly as given."
		return ok(text, cr)
	})

	add(Spec{
		Name: "get_usage_by_resource", Title: "Get cost by resource",
		Description: "What each resource cost over a period: the last 30d (default) or 7d, this month, or last_month, with its rate and days active. " + exactAmounts,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /usage/by-resource"},
	}, func(ctx context.Context, c *Call, in usageByResourceInput) (*Result, error) {
		if in.Period != "" && !slices.Contains([]string{"30d", "7d", "month", "last_month"}, in.Period) {
			return nil, errorf("period must be 30d, 7d, month or last_month.")
		}
		u, err := c.Client.Billing.GetUsageByResource(ctx, &pantech.UsageByResourceParams{Period: in.Period})
		if err != nil {
			return nil, err
		}
		var total int64
		for _, r := range u.Data {
			total += r.CostMinor
		}
		return ok(fmt.Sprintf("%s; together %s (exact charges for measured usage in the period). Report these amounts exactly as given.",
			plural(len(u.Data), "resource", "resources"), money(total, u.Currency)), u)
	})

	add(Spec{
		Name: "list_receipts", Title: "List receipts",
		Description: "Receipts for money that moved on the account (payments, top-ups, invoices paid, credit used for new resources, refunds), newest first. Paginated. " + exactAmounts,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /billing/receipts"},
	}, func(ctx context.Context, c *Call, in pageInput) (*Result, error) {
		page, err := c.Client.Billing.ListReceipts(ctx, in.params())
		if err != nil {
			return nil, err
		}
		for i := range page.Data {
			// The code that proves a printed copy genuine stays on the receipt.
			page.Data[i].Verification = ""
		}
		res, err := pageResult(page, "receipt", "receipts")
		if res != nil {
			res.Text += " amount_minor is exact, in minor units (kobo or cents); report amounts exactly."
		}
		return res, err
	})
}

type usageByResourceInput struct {
	Period string `json:"period,omitempty" jsonschema:"30d (default), 7d, month (this month so far) or last_month."`
}

// pageInput is a page of a list without a name filter.
type pageInput struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"Items per page, 1 to 100 (default 50)."`
	Cursor string `json:"cursor,omitempty" jsonschema:"The next_cursor of the previous page, to get the next one."`
}

func (in pageInput) params() *pantech.PageParams {
	return &pantech.PageParams{Limit: listLimit(in.Limit), Cursor: in.Cursor}
}

// exactNumber prints a measured quantity without rounding it.
func exactNumber(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// extend adds the lines beyond machines, storage, networks and snapshots.
func (in estimateInput) extend(req *pantech.PricingEstimateRequest) {
	if o := in.ObjectStorage; o != nil {
		req.ObjectStorage = &pantech.PricingObjectStorageRequest{StorageGB: pantech.Ptr(o.StorageGB), EgressGB: pantech.Ptr(o.EgressGB),
			WriteRequests: pantech.Ptr(o.WriteRequests), ReadRequests: pantech.Ptr(o.ReadRequests)}
	}
	if len(in.Databases) > 0 {
		dbs := make([]pantech.PricingDatabaseRequest, 0, len(in.Databases))
		for _, d := range in.Databases {
			r := pantech.PricingDatabaseRequest{PlanSlug: d.PlanSlug, Quantity: d.Quantity, RunningHours: hoursOr730(d.RunningHours)}
			if d.StorageGB > 0 {
				r.StorageGB = pantech.Ptr(d.StorageGB)
			}
			if d.Standby {
				r.Standby = pantech.Ptr(true)
			}
			if d.ConnectionPooler {
				r.ConnectionPooler = pantech.Ptr(true)
			}
			if d.PublicEndpoint {
				r.PublicEndpoint = pantech.Ptr(true)
			}
			dbs = append(dbs, r)
		}
		req.Databases = &dbs
	}
	if len(in.LoadBalancers) > 0 {
		lbs := make([]pantech.PricingLoadBalancerRequest, 0, len(in.LoadBalancers))
		for _, l := range in.LoadBalancers {
			lbs = append(lbs, pantech.PricingLoadBalancerRequest{Kind: l.Kind, Count: l.Count})
		}
		req.LoadBalancers = &lbs
	}
	if in.PublicIPCount > 0 {
		req.PublicIPCount = pantech.Ptr(in.PublicIPCount)
	}
	if in.DNSZoneCount > 0 {
		req.DNSZoneCount = pantech.Ptr(in.DNSZoneCount)
	}
	if len(in.KubernetesClusters) > 0 {
		ks := make([]pantech.PricingKubernetesClusterRequest, 0, len(in.KubernetesClusters))
		for _, k := range in.KubernetesClusters {
			r := pantech.PricingKubernetesClusterRequest{NodePlanSlug: k.NodePlanSlug, NodeCount: k.NodeCount, RunningHours: hoursOr730(k.RunningHours)}
			if k.PublicEndpoint {
				r.PublicEndpoint = pantech.Ptr(true)
			}
			ks = append(ks, r)
		}
		req.KubernetesClusters = &ks
	}
	if f := in.Functions; f != nil {
		req.Functions = &pantech.PricingFunctionsRequest{Requests: pantech.Ptr(f.Requests), GBSeconds: pantech.Ptr(f.GBSeconds)}
	}
	if in.IncludeVAT {
		req.IncludeVAT = pantech.Ptr(true)
	}
}
