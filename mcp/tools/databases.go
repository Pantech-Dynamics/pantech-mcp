package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"

	pantech "github.com/Pantech-Dynamics/pantech-go"
)

type databaseInput struct {
	DatabaseID string `json:"database_id" jsonschema:"The database's id, e.g. db_…"`
}

// No password field: the server never lets a password pass through the
// conversation. The API generates one, which this tool does not return; the
// user sets their own in the console.
type createDatabaseInput struct {
	Name           string   `json:"name" jsonschema:"1 to 255 characters, unique among your databases."`
	Engine         string   `json:"engine" jsonschema:"postgresql, mysql, mariadb or valkey (an in-memory key-value store compatible with Redis clients, where enabled)."`
	Version        string   `json:"version" jsonschema:"A version line offered for the engine in the zone, e.g. 18 for PostgreSQL or 8.4 for MySQL."`
	PlanSlug       string   `json:"plan_slug" jsonschema:"The size, from list_plans."`
	ZoneID         string   `json:"zone_id" jsonschema:"The zone, e.g. af-abj-1 (standard) or af-abj-2 (VPC)."`
	SubnetID       string   `json:"subnet_id,omitempty" jsonschema:"Required in a VPC zone: one of your subnets there."`
	AccessRules    []string `json:"access_rules,omitempty" jsonschema:"The initial allow-list: IPv4 CIDRs with a prefix of /8 or longer, never 0.0.0.0/0."`
	AdminUsername  string   `json:"admin_username,omitempty" jsonschema:"The admin login's name: 3 to 32 lowercase letters, digits and underscores, starting with a letter."`
	StorageGB      int      `json:"storage_gb,omitempty" jsonschema:"Data disk size in GB."`
	EvictionPolicy string   `json:"eviction_policy,omitempty" jsonschema:"Valkey only: what happens when memory is full. noeviction (default: refuse writes; safest for queues and sessions), allkeys-lru (evict least recently used keys; right for a pure cache), volatile-lru, allkeys-lfu, volatile-lfu or volatile-ttl."`
	Confirmation
}

type updateEvictionPolicyInput struct {
	DatabaseID     string `json:"database_id" jsonschema:"A Valkey database's id, db_…"`
	EvictionPolicy string `json:"eviction_policy" jsonschema:"noeviction, allkeys-lru, volatile-lru, allkeys-lfu, volatile-lfu or volatile-ttl."`
	Confirmation
}

var evictionPolicies = []string{pantech.EvictionPolicyNoEviction, pantech.EvictionPolicyAllKeysLRU, pantech.EvictionPolicyVolatileLRU,
	pantech.EvictionPolicyAllKeysLFU, pantech.EvictionPolicyVolatileLFU, pantech.EvictionPolicyVolatileTTL}

func checkEvictionPolicy(engine, policy string) error {
	if policy == "" {
		return nil
	}
	if engine != pantech.DatabaseEngineValkey {
		return errorf("eviction_policy is for valkey databases only.")
	}
	if !slices.Contains(evictionPolicies, policy) {
		return errorf("eviction_policy must be one of %s.", strings.Join(evictionPolicies, ", "))
	}
	return nil
}

type updateDatabaseAccessRulesInput struct {
	DatabaseID string   `json:"database_id" jsonschema:"The database's id."`
	CIDRs      []string `json:"cidrs" jsonschema:"The COMPLETE new allow-list of IPv4 CIDRs (prefix /8 or longer, never 0.0.0.0/0). It replaces every current rule; [] removes them all."`
	Confirmation
}

func init() {
	add(Spec{
		Name: "list_databases", Title: "List databases",
		Description: "List the organization's managed databases (PostgreSQL, MySQL, MariaDB, Valkey) with their engine, version, hostname and state.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /databases"},
	}, func(ctx context.Context, c *Call, in listInput) (*Result, error) {
		page, err := c.Client.Databases.List(ctx, in.params())
		if err != nil {
			return nil, err
		}
		return pageResult(page, "database", "databases")
	})

	add(Spec{
		Name: "get_database", Title: "Get a database",
		Description: "Get one managed database: engine, version, hostname, port, storage, access rules and state; for Valkey also its eviction_policy and connection_uri (rediss://user@host:port/0, TLS only, without the password). Never returns passwords: the user adds theirs to the URI in their app's secret settings.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /databases/{database_id}"},
	}, func(ctx context.Context, c *Call, in databaseInput) (*Result, error) {
		if err := checkIDs("database_id", in.DatabaseID); err != nil {
			return nil, err
		}
		db, err := c.Client.Databases.Get(ctx, in.DatabaseID)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Database %s (%s %s) is %s.", db.ID, db.Engine, db.Version, db.ObservedState), db)
	})

	addConfirmed(Spec{
		Name: "create_database", Title: "Create a database",
		Description: "Create a single-node managed PostgreSQL, MySQL, MariaDB or Valkey database. Paid first like an instance. The admin password is generated and is NOT returned here: the user sets or resets it in the console. For Valkey, choose eviction_policy by use: noeviction for queues and sessions (writes are refused when full rather than losing keys), allkeys-lru for a pure cache.",
		Risk:        Cost,
		Routes:      []string{"GET /plans", "GET /billing/credit", "POST /databases", "GET /database-orders/{order_id}", "GET /operations/{operation_id}"},
	}, func(ctx context.Context, c *Call, in createDatabaseInput) (*Preview, error) {
		if err := checkEvictionPolicy(in.Engine, in.EvictionPolicy); err != nil {
			return nil, err
		}
		placement := placementOf(in.SubnetID, "")
		plan, err := c.findPlan(ctx, in.PlanSlug, placement)
		if err != nil {
			return nil, err
		}
		p := &Preview{
			Action:   fmt.Sprintf("Create a %s %s database on plan %s (%d vCPU, %d MB memory) in zone %s.", arg(in.Engine), arg(in.Version), plan.Slug, plan.VCPU, plan.MemoryMB, arg(in.ZoneID)),
			Price:    planPrice(plan) + " (storage beyond the plan's disk is extra)",
			Warnings: []string{"The admin password is generated by Pantech and not shown here; the user sets their own in the console (Databases › the database › Reset password)."},
			Data:     map[string]any{"request": in.request(), "plan": plan},
		}
		if in.Engine == pantech.DatabaseEngineValkey {
			p.Action += fmt.Sprintf(" Eviction policy: %s.", arg(valueOr(in.EvictionPolicy, pantech.EvictionPolicyNoEviction)))
			p.Warnings = append(p.Warnings, "Valkey has no SQL features, read replicas, standby, pooling or point-in-time recovery. Connections use TLS only (rediss://).")
		}
		if note := c.creditNote(ctx); note != "" {
			p.Warnings = append(p.Warnings, note)
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in createDatabaseInput) (*Result, error) {
		if err := checkEvictionPolicy(in.Engine, in.EvictionPolicy); err != nil {
			return nil, err
		}
		// Decode only what is safe: a generated password in the response is dropped here.
		var order struct {
			OrderID    string `json:"order_id"`
			DatabaseID string `json:"database_id"`
		}
		if err := c.Client.Do(ctx, "POST", "/databases", nil, in.request(), &order, c.writeOpts()...); err != nil {
			return nil, err
		}
		res, err := c.followOrder(ctx, "database", order.OrderID, order.DatabaseID, func(ctx context.Context) (string, *string, *string, error) {
			o, err := c.Client.Databases.GetOrder(ctx, order.OrderID)
			if err != nil {
				return "", nil, nil, err
			}
			return o.Status, o.OperationID, o.FailureCode, nil
		})
		if res != nil {
			res.Text += " The admin password is not shown here: set one in the console."
		}
		return res, err
	})

	addConfirmed(Spec{
		Name: "update_database_access_rules", Title: "Replace a database's access rules",
		Description: "Replace a database's whole allow-list of IPv4 ranges. Removing a range also ends connections already open from it. Get the current rules with get_database first.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"GET /databases/{database_id}", "PUT /databases/{database_id}/access-rules", "GET /operations/{operation_id}"},
	}, func(ctx context.Context, c *Call, in updateDatabaseAccessRulesInput) (*Preview, error) {
		if err := checkIDs("database_id", in.DatabaseID); err != nil {
			return nil, err
		}
		db, err := c.Client.Databases.Get(ctx, in.DatabaseID)
		if err != nil {
			return nil, err
		}
		var current []string
		for _, r := range db.AccessRules {
			current = append(current, r.CIDR)
		}
		added, removed := diffStrings(current, in.CIDRs)
		p := &Preview{
			Action: fmt.Sprintf("Replace the allow-list of database %s (%s) with %s: %d added, %d removed.",
				db.ID, plural(len(current), "range now", "ranges now"), plural(len(in.CIDRs), "range", "ranges"), len(added), len(removed)),
			Data: map[string]any{"current": current, "new": in.CIDRs, "added": added, "removed": removed},
		}
		if len(removed) > 0 {
			p.Warnings = append(p.Warnings, "Connections already open from removed ranges are ended.")
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in updateDatabaseAccessRulesInput) (*Result, error) {
		rules := make([]pantech.DatabaseAccessRuleRequest, 0, len(in.CIDRs))
		for _, cidr := range in.CIDRs {
			rules = append(rules, pantech.DatabaseAccessRuleRequest{CIDR: cidr})
		}
		acc, err := c.Client.Databases.ReplaceAccessRules(ctx, in.DatabaseID, pantech.ReplaceDatabaseAccessRulesRequest{Rules: rules}, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return c.finish(ctx, acc, "database "+in.DatabaseID+" access rules replaced")
	})
}

func (in createDatabaseInput) request() pantech.CreateDatabaseRequest {
	req := pantech.CreateDatabaseRequest{Name: in.Name, Engine: in.Engine, Version: in.Version, PlanSlug: in.PlanSlug, ZoneID: in.ZoneID}
	if in.SubnetID != "" {
		req.SubnetID = pantech.Ptr(in.SubnetID)
	}
	if len(in.AccessRules) > 0 {
		req.AccessRules = &in.AccessRules
	}
	if in.AdminUsername != "" {
		req.AdminUsername = pantech.Ptr(in.AdminUsername)
	}
	if in.StorageGB > 0 {
		req.StorageGB = pantech.Ptr(in.StorageGB)
	}
	if in.EvictionPolicy != "" {
		req.EvictionPolicy = pantech.Ptr(in.EvictionPolicy)
	}
	return req
}

func init() {
	addConfirmed(Spec{
		Name: "update_database_eviction_policy", Title: "Change a Valkey database's eviction policy",
		Description: "Change what a Valkey database does when its memory is full, applied within about 10 minutes with no restart. Moving to an evicting policy (allkeys-*, volatile-*) lets Valkey delete keys to make room, which loses data an app may rely on (queues, sessions); noeviction refuses writes instead. Get the current policy with get_database.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"GET /databases/{database_id}", "PATCH /databases/{database_id}"},
	}, func(ctx context.Context, c *Call, in updateEvictionPolicyInput) (*Preview, error) {
		if err := checkIDs("database_id", in.DatabaseID); err != nil {
			return nil, err
		}
		db, err := c.Client.Databases.Get(ctx, in.DatabaseID)
		if err != nil {
			return nil, err
		}
		if err := checkEvictionPolicy(db.Engine, in.EvictionPolicy); err != nil {
			return nil, err
		}
		if in.EvictionPolicy == "" {
			return nil, errorf("eviction_policy is required.")
		}
		current := str(db.EvictionPolicy)
		p := &Preview{
			Action: fmt.Sprintf("Change the eviction policy of Valkey database %s from %s to %s.", db.ID, arg(valueOr(current, "(unknown)")), in.EvictionPolicy),
			Data:   map[string]any{"database": db},
		}
		if in.EvictionPolicy != pantech.EvictionPolicyNoEviction {
			p.Warnings = append(p.Warnings, "With an evicting policy, Valkey deletes keys when memory is full: do not use it for queues, sessions or anything that is not a cache.")
		} else {
			p.Warnings = append(p.Warnings, "With noeviction, writes that need memory are refused once memory is full: apps must handle those errors.")
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in updateEvictionPolicyInput) (*Result, error) {
		if !slices.Contains(evictionPolicies, in.EvictionPolicy) {
			return nil, errorf("eviction_policy must be one of %s.", strings.Join(evictionPolicies, ", "))
		}
		db, err := c.Client.Databases.Update(ctx, in.DatabaseID, pantech.UpdateDatabaseRequest{EvictionPolicy: pantech.Ptr(in.EvictionPolicy)}, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Database %s's eviction policy is now %s; it reaches the server within about 10 minutes.", db.ID, arg(str(db.EvictionPolicy))), db)
	})
}

func diffStrings(current, next []string) (added, removed []string) {
	has := func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	}
	for _, s := range next {
		if !has(current, s) {
			added = append(added, s)
		}
	}
	for _, s := range current {
		if !has(next, s) {
			removed = append(removed, s)
		}
	}
	return added, removed
}

type deleteDatabaseInput struct {
	DatabaseID string `json:"database_id" jsonschema:"The database's id."`
	Confirmation
}

type resizeDatabaseStorageInput struct {
	DatabaseID string `json:"database_id" jsonschema:"The database's id. It must be running."`
	StorageGB  int    `json:"storage_gb" jsonschema:"The new data disk size in GB: larger than the current one, at most the zone's maximum (2000 today) and a multiple of its step (10 today). Disks only grow."`
	Confirmation
}

type databaseListInput struct {
	DatabaseID string `json:"database_id" jsonschema:"The database's id."`
	pageInput
}

type createDatabaseSnapshotInput struct {
	DatabaseID string `json:"database_id" jsonschema:"The database's id. It must be running or stopped."`
	Name       string `json:"name" jsonschema:"The snapshot's name, unique among this database's snapshots."`
	Confirmation
}

func init() {
	databaseAction := func(name, title, desc, verb, route string, call func(*pantech.DatabasesService) func(context.Context, string, ...pantech.RequestOption) (*pantech.Accepted, error)) {
		add(Spec{
			Name: name, Title: title, Description: desc,
			Risk: Write, Idempotent: true,
			Routes: []string{route, "GET /operations/{operation_id}"},
		}, func(ctx context.Context, c *Call, in databaseInput) (*Result, error) {
			if err := checkIDs("database_id", in.DatabaseID); err != nil {
				return nil, err
			}
			acc, err := call(c.Client.Databases)(ctx, in.DatabaseID, c.writeOpts()...)
			if err != nil {
				return nil, err
			}
			return c.finish(ctx, acc, fmt.Sprintf("database %s %s", in.DatabaseID, verb))
		})
	}
	databaseAction("start_database", "Start a database", "Start a stopped database. Its hostname, data and access rules are unchanged; it is billed for its plan again. Waits up to a minute.", "started",
		"POST /databases/{database_id}/start", func(s *pantech.DatabasesService) func(context.Context, string, ...pantech.RequestOption) (*pantech.Accepted, error) {
			return s.Start
		})
	databaseAction("stop_database", "Stop a database", "Shut a database down cleanly. It keeps its data, hostname and access rules, refuses connections, and is billed for storage only. Waits up to a minute.", "stopped",
		"POST /databases/{database_id}/stop", func(s *pantech.DatabasesService) func(context.Context, string, ...pantech.RequestOption) (*pantech.Accepted, error) {
			return s.Stop
		})

	addConfirmed(Spec{
		Name: "resize_database_storage", Title: "Grow a database's storage",
		Description: "Grow a running database's data disk online, without a restart. Disks only grow; the larger size is billed hourly once the resize completes (no upfront charge).",
		Risk:        Cost, Idempotent: true,
		Routes: []string{"GET /databases/{database_id}", "GET /database-engines", "POST /databases/{database_id}/resize-storage", "GET /operations/{operation_id}"},
	}, func(ctx context.Context, c *Call, in resizeDatabaseStorageInput) (*Preview, error) {
		if err := checkIDs("database_id", in.DatabaseID); err != nil {
			return nil, err
		}
		db, err := c.Client.Databases.Get(ctx, in.DatabaseID)
		if err != nil {
			return nil, err
		}
		if in.StorageGB <= db.DataVolumeSizeGB {
			return nil, errorf("storage_gb must be larger than the current %d GB: database disks only grow.", db.DataVolumeSizeGB)
		}
		p := &Preview{
			Action:   fmt.Sprintf("Grow the data disk of database %s from %d GB to %d GB, online.", db.ID, db.DataVolumeSizeGB, in.StorageGB),
			Price:    "storage is billed hourly at the new size once the resize completes",
			Warnings: []string{"Disks only grow: this cannot be undone."},
			Data:     map[string]any{"database": db},
		}
		if st := c.databaseStorage(ctx, db.Engine, db.ZoneID); st != nil && st.PricePerGBMonthMinor != nil && st.Currency != nil {
			per := *st.PricePerGBMonthMinor
			p.Price = fmt.Sprintf("%s more a month (%d GB more at %s per GB a month; %s a month for the whole %d GB disk), billed hourly once the resize completes, no upfront charge",
				money(per*int64(in.StorageGB-db.DataVolumeSizeGB), *st.Currency), in.StorageGB-db.DataVolumeSizeGB, money(per, *st.Currency), money(per*int64(in.StorageGB), *st.Currency), in.StorageGB)
			if st.StepGB > 0 && in.StorageGB%st.StepGB != 0 || st.MaxGB > 0 && in.StorageGB > st.MaxGB {
				p.Warnings = append(p.Warnings, fmt.Sprintf("In this zone the size must be a multiple of %d GB and at most %d GB, or Pantech refuses.", st.StepGB, st.MaxGB))
			}
		}
		return p, nil
	}, func(ctx context.Context, c *Call, in resizeDatabaseStorageInput) (*Result, error) {
		acc, err := c.Client.Databases.ResizeStorage(ctx, in.DatabaseID, pantech.ResizeDatabaseStorageRequest{StorageGB: in.StorageGB}, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return c.finish(ctx, acc, fmt.Sprintf("database %s storage grown to %d GB", in.DatabaseID, in.StorageGB))
	})

	addConfirmed(Spec{
		Name: "delete_database", Title: "Delete a database",
		Description: "Delete a managed database and all its data. Its data is deleted and cannot be recovered, and billing for it stops; snapshots you took are kept and stay billed. The unused part of its upfront payment returns to credit. Needs an AI app connected with Manage and delete access.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"GET /databases/{database_id}", "DELETE /databases/{database_id}", "GET /operations/{operation_id}"},
	}, func(ctx context.Context, c *Call, in deleteDatabaseInput) (*Preview, error) {
		if err := checkIDs("database_id", in.DatabaseID); err != nil {
			return nil, err
		}
		db, err := c.Client.Databases.Get(ctx, in.DatabaseID)
		if err != nil {
			return nil, err
		}
		return &Preview{
			Action: fmt.Sprintf("Permanently delete database %s (%s %s, %d GB) and all its data. Its hostname stops working at once, and its data is deleted and cannot be recovered.", db.ID, arg(db.Engine), arg(db.Version), db.DataVolumeSizeGB),
			Warnings: []string{
				"Data loss: every table and row is gone once retention ends. Take a snapshot first (create_database_snapshot) if it may be needed.",
				"Snapshots you took are kept and stay billed until you delete them. The unused part of the upfront payment returns to your credit.",
				deleteAccessNote,
			},
			Data: map[string]any{"database": db},
		}, nil
	}, func(ctx context.Context, c *Call, in deleteDatabaseInput) (*Result, error) {
		acc, err := c.Client.Databases.Delete(ctx, in.DatabaseID, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return c.finish(ctx, acc, "database "+in.DatabaseID+" deleted")
	})

	add(Spec{
		Name: "list_database_snapshots", Title: "List a database's snapshots",
		Description: "List the snapshots of a managed database's data disk.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /databases/{database_id}/snapshots"},
	}, func(ctx context.Context, c *Call, in databaseListInput) (*Result, error) {
		if err := checkIDs("database_id", in.DatabaseID); err != nil {
			return nil, err
		}
		page, err := c.Client.Databases.ListSnapshots(ctx, in.DatabaseID, &pantech.ListParams{Limit: listLimit(in.Limit), Cursor: in.Cursor})
		if err != nil {
			return nil, err
		}
		return pageResult(page, "snapshot", "snapshots")
	})

	addConfirmed(Spec{
		Name: "create_database_snapshot", Title: "Snapshot a database",
		Description: "Take a crash-consistent snapshot of a database's data disk (not an engine-level backup; stop the database first for a quiesced copy). Billed hourly on its stored size until deleted, even after the database is gone.",
		Risk:        Cost,
		Routes:      []string{"GET /databases/{database_id}", "GET /snapshots/quote", "POST /databases/{database_id}/snapshots", "GET /operations/{operation_id}"},
	}, func(ctx context.Context, c *Call, in createDatabaseSnapshotInput) (*Preview, error) {
		if err := checkIDs("database_id", in.DatabaseID); err != nil {
			return nil, err
		}
		db, err := c.Client.Databases.Get(ctx, in.DatabaseID)
		if err != nil {
			return nil, err
		}
		return &Preview{
			Action:   fmt.Sprintf("Take a crash-consistent snapshot of the data disk of database %s (%d GB).", db.ID, db.DataVolumeSizeGB),
			Price:    c.snapshotPrice(ctx, db.DataVolumeSizeGB),
			Warnings: []string{"Restoring a database from a snapshot is not available yet."},
			Data:     map[string]any{"database": db, "name": in.Name},
		}, nil
	}, func(ctx context.Context, c *Call, in createDatabaseSnapshotInput) (*Result, error) {
		acc, err := c.Client.Databases.CreateSnapshot(ctx, in.DatabaseID, pantech.CreateSnapshotRequest{Name: in.Name}, c.writeOpts()...)
		if err != nil {
			return nil, err
		}
		return c.finish(ctx, acc, "snapshot "+acc.ResourceID+" of database "+in.DatabaseID+" taken")
	})

	add(Spec{
		Name: "get_database_order", Title: "Get a database order",
		Description: "Get how a new database is being paid for and provisioned: awaiting_payment, paid, provisioning, provisioned, or payment_failed / failed with a reason. With wait, follows it (and its create operation) for up to a minute. Never returns a password. " + exactAmounts,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /database-orders/{order_id}", "GET /operations/{operation_id}"},
	}, func(ctx context.Context, c *Call, in orderInput) (*Result, error) {
		if err := checkIDs("order_id", in.OrderID); err != nil {
			return nil, err
		}
		o, err := c.Client.Databases.GetOrder(ctx, in.OrderID)
		if err != nil {
			return nil, err
		}
		if in.Wait && o.Status != pantech.OrderFailed && o.Status != pantech.OrderPaymentFailed {
			return c.followOrder(ctx, "database", o.ID, o.DatabaseID, func(ctx context.Context) (string, *string, *string, error) {
				o, err := c.Client.Databases.GetOrder(ctx, in.OrderID)
				if err != nil {
					return "", nil, nil, err
				}
				return o.Status, o.OperationID, o.FailureCode, nil
			})
		}
		return ok(orderText("database", o.ID, o.DatabaseID, o.Status, o.FailureCode, o.AmountMinor, o.Currency), o)
	})
}

// databaseStorage finds an engine's storage limits and price in a zone, best
// effort.
func (c *Call) databaseStorage(ctx context.Context, engine, zone string) *pantech.DatabaseEngineStorage {
	engines, err := c.Client.Catalog.ListDatabaseEngines(ctx)
	if err != nil {
		return nil
	}
	for _, e := range engines {
		if e.Engine != engine {
			continue
		}
		for i := range e.Storage {
			if e.Storage[i].ZoneID == zone {
				return &e.Storage[i]
			}
		}
	}
	return nil
}
