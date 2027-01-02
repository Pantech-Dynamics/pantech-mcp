# Changelog

Releases are cut from this file: a new `## vX.Y.Z — YYYY-MM-DD` heading pushed to main is
tagged and released (binaries on GitHub, the image on ghcr.io).

## Unreleased

### Fixed

- IAM policy tools treat named-only actions (`audit_logs:Read`, `audit_logs:ManageStreaming`) the way the API
  does: an allow statement grants one only when it names it exactly. An allow wildcard that matches only
  named-only actions (such as `audit_logs:*`) is refused, a broader one's preview says which named-only actions
  it does not grant and that they must be listed by exact name, and a wildcard no longer counts as write access
  because of a named-only action. Deny statements still match them by wildcard.
- A confirmed `update_alert_rule` channel change whose rule changed since the preview, so that it would leave no
  channel on, sends nothing and says an earlier attempt may already have been applied: check the rule with
  `get_alert_rule` first.

## v0.17.0 — 2027-01-02

### Added

- Monitoring and alerts (Pantech Pro): `list_alert_rules` (with each type's parameters and ranges),
  `get_alert_rule`, `create_alert_rule`, `update_alert_rule`,
  `delete_alert_rule` ★, `test_alert_rule`, `list_alerts` and `acknowledge_alert`. `update_alert_rule` is
  confirmed when it turns the rule off or turns email, inbox or webhook off, and applies a channel change to
  the rule's current channels, read with `GET /alert-rules/{id}` (the API replaces them as a whole); it refuses
  to leave a rule with no channel.
  `test_alert_rule` is sent once, and `ALERT_TEST_TOO_SOON` comes back at once with a hint.
- The organization audit log (Pantech Pro): `list_audit_log` with every filter the API takes (member, API key,
  action or prefix, resource type and id, outcome, kind including `account_security`, `from` inclusive and `to`
  exclusive as RFC 3339 or a day; the summary counts actions, sign-ins and account security changes), and
  `export_audit_log` (CSV, at most 1,000 rows a call, with the next cursor).
- Kubernetes cost insights: `get_kubernetes_cluster_costs` (totals and forecast before VAT in the summary),
  `get_kubernetes_cost_recommendations`, `get_kubernetes_cost_insights` and `set_kubernetes_cost_insights`.
- `list_iam_actions` shows `named_only` actions (such as `audit_logs:Read`: granted only by a policy that names
  them exactly).
- `PRO_RENEWAL_REQUIRED` says "Pro renewal failed — renew by <date> in the console Billing page to regain
  access" with the credit needed, the month's total with VAT and the balance. Hints for `PRO_REQUIRED` (where an
  owner turns Pro on), `ALERT_RULE_EXISTS`, `ALERT_TEST_TOO_SOON`,
  `FILTER_BY_MEMBER` and `KUBERNETES_COST_WINDOW_TOO_LARGE`.
- `deploy_function` accepts `go1.27` (Go 1.27). `go1.25` still works but is deprecated.

### Changed

- Built on pantech-go v0.18.0.

## v0.16.0 — 2026-12-27

### Added

- Custom images: `list_images` takes `visibility` (`all`, `public` or `private`) and shows custom images'
  status and size; `get_image`, `create_image` ★ (from a stopped instance or a snapshot; the preview reminds the
  user to remove secrets first and shows the snapshot storage rate), `update_image` and `delete_image` ★.
- `create_instance` takes `image_id` (a custom image), `user_data` (first-boot cloud-init) and a one-click app
  (`app_slug`, `app_settings`); `rebuild_instance` takes `image_id` and `user_data`. User data is checked (at
  most 10 KiB of text with a cloud-init header) and never echoed: previews show only its kind, size and a short
  fingerprint, and the confirmation is bound to it.
- One-click apps: `list_apps`, `get_app`, `get_instance_app` and `open_instance_app_admin` ★. A `first_visitor`
  app needs the user's own public address (`app_settings.admin_access_cidr`). No tool reveals an app's
  generated admin password: the route is excluded, and the user reads the password once in the console.
- `add_app_subnet_rules` ★ adds the subnet rules a one-click app in a VPC subnet still needs. It requires an
  explicit `acknowledge_subnet_wide: true` (never defaulted; false is refused before anything is read), and its
  preview lists each rule and explains that a subnet rule admits traffic to every server in the subnet.
  `get_instance_app` explains `required_subnet_rules` and `subnet_access`; `open_instance_app_admin` works for an
  app in a VPC (no subnet rule changes); `delete_instance` says that a VPC app instance with a public IP releases
  the address first and is deleted about a minute later. `verify_tunnel_domain` explains `TUNNEL_DOMAIN_TAKEN`.
- Managed Valkey: `create_database` takes `engine: valkey` and `eviction_policy`; `get_database` shows the
  eviction policy and `connection_uri` (without a password); `update_database_eviction_policy` ★.
- Pantech Tunnel: `list_tunnels`, `get_tunnel`, `get_tunnel_summary`, `create_tunnel` ★ (priced from the tunnel
  summary), `update_tunnel`, `delete_tunnel` ★, `list_tunnel_domains`, `add_tunnel_domain` ★,
  `verify_tunnel_domain`, `set_tunnel_domain_certificate` ★, `remove_tunnel_domain` ★,
  `list_tunnel_credentials`, `create_tunnel_credential` ★ (always a one-time login code, never the long-lived
  secret, which is dropped if the API returns one) and `revoke_tunnel_credential` ★.
- Load balancer security: `set_load_balancer_security` ★ (WAF, rate limits, IP lists, country rules, trusted
  proxies, managed ranges; the preview lists what is switched off and the WAF's hourly rate),
  `list_load_balancer_waf_events`, `get_ip_preset`, and `security` on `create_load_balancer`.
  `update_security_group_rules` and `create_security_group` take `source_preset` (`cloudflare`).
- Prices: `get_rate_card`, and `estimate_price` prices object storage, databases, load balancers, public IPs,
  DNS zones, Kubernetes clusters and functions, with optional VAT.
- `list_iam_actions` shows which actions are destructive.

### Changed

- Built on pantech-go v0.17.0.
- Go 1.27.5; the container is built with `golang:1.27.5-alpine`, pinned by digest; `golang.org/x/sys` v0.51.0
  (fixes GO-2026-5024 on Windows). CI runs govulncheck.

## v0.15.0 — 2026-12-16

### Added

- Domain privacy priced on its own: `register_domain`, `transfer_domain` and `renew_domain` previews include privacy's
  yearly price for every year where the TLD prices it (`privacy_minor` in `list_domain_tlds`), bound into the
  confirmation like the rest of the total; `privacy: false` leaves it out of a registration or transfer.
- `enable_domain_privacy` ★: turns privacy on for a held domain, buying one year of it where it is priced (paid from
  credit before privacy is turned on), or at no charge where it is free. `update_domain_settings` with `privacy: false`
  stays free.

## v0.14.1 — 2026-12-07

### Fixed

- Builds against the published pantech-go v0.14.0 (its go.sum entry was missing, so v0.14.0's build and release did not
  run). No change in behaviour from v0.14.0.

## v0.14.0 — 2026-12-06

### Added

- `resource_map_search`: every resource of the organization (instances, volumes, networks, subnets, public IPs, load
  balancers, databases, buckets, Kubernetes clusters, functions) with its status, zone and cost this month so far,
  filtered by name, kind, zone and status, the costliest first and at most 50 at a time, with the exact total of what
  matched. Kinds that could not be read in time are named, never reported as missing resources.
- `resource_map_read`: one resource, every connection it has (configured, or measured traffic between the user's own
  instances with the bytes each way) and what the resources at the other end cost.
- Goals: `goals_list`, `goal_draft` (turns a sentence into a goal for the user to check; creates nothing),
  `goal_create` (a goal that always asks for every change), `goal_proposals_list` (each proposed change with its
  monthly effect, risk and version), `goal_proposal_approve` (two-step, for one proposal at the version the user saw;
  destructive, since a proposal may delete a volume or snapshot) and `goal_proposal_reject`. Descriptions tell the
  model to approve only what the user explicitly approved, one proposal at a time.
- Errors for stale, expired, already decided and advice-only proposals, an unavailable goal planner, a draft that
  does not fit, the goal limit, a goal Pantech paused (`GOAL_PAUSED_BY_PANTECH`) and a proposal that changed while it
  was approved (`CONFLICT`) say what to do next.
- A goal Pantech paused is described as such: nothing of it runs and only Pantech support resumes it, while its
  proposals can still be rejected. A proposal's monthly effect that is null (not priced, or the user may not read
  billing) is reported as hidden, never as zero.
- `get_migration` says when the other cloud's figure is not shown because Pantech is not cheaper
  (`source_bill_hidden_reason`, `source_list_hidden_reason`), and returns both reasons in its data.

### Changed

- `get_instance_sizing` returns the `idle` verdict (almost nothing done for a week; nothing is stopped automatically)
  and `partner_recommendation`, and says so in its summary.
- The `explain_my_bill` prompt starts from the resource map and mentions goals.
- Builds on pantech-go v0.14.0.
- `goal_draft` past the organization's bound (5 drafts a minute, 100 a day) answers at once with "too many goal
  drafts" and when to try again, instead of holding the call while it waits; a delete approved without Manage and
  delete access is `INSUFFICIENT_SCOPE`, whose hint says to reconnect with that access.
- The confirmed step of `goal_proposal_approve` checks the goal and proposal ids before it reads anything.

## v0.13.0 — 2026-12-04

### Added

- `get_instance_sizing`: what an instance costs a month and so far this billing period, how much of its plan it uses, whether
  the plan is the right size, and a better-fitting plan with its price and how to get there. For questions like "how
  much does this server cost" and "is it too big".
- `get_instance_activity`: what uses an instance right now: CPU, memory, disk, network and the busiest programs by
  name. For "why is my server slow". Program names are returned only as fenced data.

### Changed

- `list_images` returns `agent_zones` (where an instance from the image can have the Pantech agent) and
  `dynamic_ip_zones` (where it can have a dynamic IP), and each image's `os_family` and smallest plan. Fewer images
  offer a dynamic IP than run the agent.
- `create_instance` with the agent refuses an image the agent does not run on in its preview.
- The `explain_my_bill` prompt checks each instance's size before it suggests savings.

## v0.12.0 — 2026-12-01

### Added

- AI migration proposals: `create_migration_proposal` (asks Pantech's migration planner which items of a plan to
  move, onto which plans, in which waves, and which to leave behind, and waits for it), `list_migration_proposals`,
  `get_migration_proposal` and `apply_migration_proposal` (writes a proposal's choices to the plan; nothing is
  created). The planner's text is returned only as fenced data.
- `export_billing_focus`: a month's billed charges as FinOps FOCUS 1.2 rows, with exact BilledCost totals per
  currency (up to 1,000 rows; the CLI's `pantech billing focus` gives the whole month as a file).
- `get_instance_access`: the addresses that connected to an instance's SSH and RDP ports over the last seven days,
  with counts, country and network.

### Changed

- `get_migration` and `list_migrations` return the plan's risk level, risk reasons and review status, and
  `get_migration` says when Pantech is reviewing the plan before moves start.
- `get_migration` and `plan_migration` present the estimate as two figures: what the user spends now on their
  current cloud (the bill when Pantech can read it, otherwise the planned servers at that cloud's public on-demand
  prices) and what the same size costs on Pantech, with no savings, difference or other clouds. The raw estimate
  fields, `source_list_*` included, are unchanged in the data.
- `get_cloud_scan` returns the source cloud's own security findings, and with `include_inventory` each server's
  CPU, network and disk use over the last 14 days.
- Errors for a plan under review (`MIGRATION_REVIEW_REQUIRED`), not approved (`MIGRATION_REVIEW_REJECTED`), a held
  or stale proposal and an unavailable planner say what to do next.

## v0.11.0 — 2026-11-30

### Added

- Function secrets: `list_function_secrets` (names and digests only), `set_function_secrets` and
  `delete_function_secret` (both two-step). Every function of the organization gets them without a deploy; values
  are never shown in a preview or a result.
- `deploy_function` takes `reuse_code` to deploy the serving code again with new settings, and an environment
  entry with `keep` keeps a secret from the serving version.

## v0.10.0 — 2026-11-29

### Added

- Serverless functions, async invoke: `invoke_function_async` (hand a function an event to run later, with
  `max_retries` and `max_event_age_seconds`), `get_function_async_invocation` and
  `list_function_async_invocations`.

## v0.9.0 — 2026-11-29

### Changed

- `deploy_function` takes every serverless runtime: `nodejs22`, `nodejs24`, `python3.12`,
  `python3.13`, `python3.14`, `bun1.3` (TypeScript and JavaScript), `go1.25`, `ruby3.3` and
  `php8.4`, with each language's handler form in the tool's description.

## v0.8.0 — 2026-11-29

### Added

- Serverless functions, 16 tools: `list_functions`, `get_function`, `create_function` (★ when
  public), `update_function` (★ when it makes the function public), `delete_function` ★,
  `deploy_function` ★ (one source file, with environment variables; previews the version it
  replaces), `list_function_versions`, `activate_function_version` ★ (roll back),
  `list_function_keys`, `revoke_function_key` ★, `invoke_function`, `get_function_metrics`,
  `list_function_schedules`, `create_function_schedule`, `update_function_schedule` ★ and
  `delete_function_schedule` ★.
- A secret environment variable's value is sent to Pantech once and never repeated back, in a
  preview, a result or a version listing.
- Creating a function key (its answer is the key) and reading call logs (whatever the code
  printed) are excluded: no tool calls those routes.

### Changed

- `start_tools_session` starts in `auto` mode when `mode` is left out, and accepts `auto`: steps
  run without the user's approval, except what platform policy refuses and destructive git.
  `ask` and `plan` work as before.
- A step that waits for the user's approval waits up to 24 hours (was 15 minutes).

### Added

- On the hosted server (with `MCP_APPROVAL_RELAY_KEY`), `run_in_instance`, `write_instance_file`
  and the other instance tools show a step that waits for approval to the user in their AI app,
  Approve or Deny with an optional reason, when the app can show MCP prompts (form input requests,
  protocol 2026-07-28). Their answer is sent to Pantech and the tool returns the step's result.
  Dismissing the prompt leaves the step for the console; apps without prompts work as before.

## v0.7.0 — 2026-11-28

### Added

- Object Storage tools across status, usage, access keys, buckets, objects, rules, shares, event
  notifications and custom domains:
  - Status, settings, usage and keys: `get_object_storage`, `get_object_storage_usage`,
    `update_object_storage_settings` ★, `list_object_storage_keys`, `revoke_object_storage_key` ★.
    `POST /object-storage/keys` is excluded so S3 secret access keys never enter an AI app's
    context; create keys in the console or CLI.
  - Buckets: `list_buckets`, `list_shared_buckets`, `get_bucket`, `get_bucket_stats`,
    `create_bucket` ★ (supports `quota_bytes`, `versioning`, `object_lock`, `encryption`,
    `public_prefixes` and waits for the create operation), `update_bucket` ★, `empty_bucket` ★,
    `delete_bucket` ★ (supports `force`).
  - Objects: `list_bucket_objects`, `get_bucket_object_meta`, `set_bucket_object_visibility` ★,
    `restore_bucket_object_version`, `delete_bucket_objects` ★.
  - Bucket rules: `get_bucket_cors`, `set_bucket_cors` ★, `get_bucket_lifecycle`,
    `set_bucket_lifecycle` ★, `get_bucket_tags`, `set_bucket_tags` ★, `get_bucket_object_lock`,
    `set_bucket_object_lock` ★.
  - Cross-organization shares: `list_bucket_shares`, `create_bucket_share` ★,
    `revoke_bucket_share` ★.
  - Event notifications: `list_bucket_notifications`, `create_bucket_notification`,
    `update_bucket_notification` ★, `delete_bucket_notification` ★.
  - Custom domains: `list_bucket_domains`, `create_bucket_domain` ★, `update_bucket_domain` ★,
    `delete_bucket_domain` ★.
- Synced `x-destructive` route guards with the public API OpenAPI specification.

## v0.6.1 — 2026-11-25

### Changed

- `enroll_migrate_agent` works on every connection. AWS, Google Cloud, Azure and Huawei Cloud
  connections can have an agent too: Pantech still scans those clouds itself, and their agent,
  which needs no provider token, runs server copies, database imports and Kubernetes moves. The
  preview no longer warns that enrolling on such a connection is refused
  (`CLOUD_CONNECTION_NOT_AGENT`); it says what the agent there runs. The tool says a connection has
  one agent, so enrolling one on a server to copy it replaces the long-running agent until that one
  is enrolled again.
- `start_server_copy` says how the agent copies a server: enrolled on the server itself and run
  there as root (Administrator on Windows) with `run --server-copy` and the copy's id. Only an
  agent started that way is handed the copy, and it reads only that server's own disks.
- `start_database_import` says sources are named in the agent's configuration file
  (`database_sources`, with the connection string in an environment variable or a file only the
  agent's user can read), and that imports need the agent program on a host with `pg_dump` or
  `mysqldump`, not the container image. An import waiting for its agent points to
  `pantech-migrate-agent check`.
- `start_kubernetes_move` says copy pods run only Pantech's copier image, which the source cluster
  must be able to pull.
- `revoke_migrate_agent` says revoking also ends the agent's server copy uploads in progress.
- Built with pantech-go v0.6.1.

## v0.6.0 — 2026-11-25

### Added

- Pantech Migrate for every supported cloud: `list_cloud_providers`; `connect_cloud_account` takes
  `provider` (aws by default, gcp, azure, huawei, digitalocean, hetzner, linode, vultr, contabo,
  openstack); `set_cloud_federation` sends what a Google Cloud, Azure or Huawei Cloud setup
  printed; `enroll_migrate_agent` (two-step; the one-time code is shown once, in the data) and
  `revoke_migrate_agent` for clouds read by the Pantech Migrate agent. Connections show their
  provider, permissions and agent; scans show who ran them.
- `invite_migration_people` (two-step) invites a plan's people with their roles.
- Bucket imports: `get_bucket_copy_access`, `set_bucket_copy_access`, `list_bucket_imports`,
  `get_bucket_import`, `start_bucket_import` (two-step), `resync_bucket_import` (two-step with
  `mirror_deletes`, which needs Manage and delete access) and `cancel_bucket_import`.
- Server copies: `list_server_copies`, `get_server_copy`, `start_server_copy`, `sync_server_copy`,
  `cut_over_server_copy` (two-step: it creates a billed instance) and `cancel_server_copy`.
- Database imports: `list_database_imports`, `get_database_import`, `start_database_import`,
  `check_database_import_readiness`, `cut_over_database_import`, `cancel_database_import` and
  `revoke_database_import_access`. Database logins stay on the agent; `source_ref` only names one.
- Kubernetes moves: `get_kubernetes_move_source_access`, `list_kubernetes_moves`,
  `get_kubernetes_move`, `start_kubernetes_move`, `preview_kubernetes_move`,
  `apply_kubernetes_move` (two-step: it can publish load balancers), `sync_kubernetes_move_volumes`,
  `cut_over_kubernetes_move` (only with `source_writes_stopped`) and `cancel_kubernetes_move`. A
  move's transformed manifests are an excluded route.
- `update_migration_item` takes `allow_version_downgrade` for a Kubernetes cluster.
- Windows Server instances. `get_remote_desktop` gives a Windows instance's address, port and
  user. A Windows VM is created in the console, where the user types its Administrator password
  (and can reset it later): `create_instance` refuses a Windows image and says so, since a
  password never passes through a tool. A Linux image still needs `ssh_key_id`.

### Changed

- Built on pantech-go v0.6.0.
- The server's instructions, `scan_cloud_account` (its USD 0.01 is for AWS only) and the plan's
  summary describe every supported cloud and the moves.
- The domain tools and the server's instructions name the Domain Registration Agreement and
  link it (https://pantechdynamics.com/legal/domain-registration): `register_domain` and `transfer_domain` previews say confirming
  accepts it.

### Fixed

- `connect_cloud_account` and the Migrate guidance no longer send the user to the Pantech
  console's Migrate page, which is not available yet. Without a one-click link, the steps say to
  get the role's template with `pantech migrate connect` in the CLI, or from the connection's
  `setup.template` in the API.
- `delete_instance`, `delete_database` and `delete_kubernetes_cluster` say what a delete does
  and that it cannot be undone, matching the API reference. They no longer describe safety
  snapshots or retention, and a cluster's nodes are destroyed at once, not 12 hours later.

## v0.5.0 — 2026-11-10

### Added

- Pantech DNS, on Pantech's own name servers: `list_dns_zones`, `get_dns_zone`,
  `create_dns_zone` (the result names the zone's own two name servers to set at the domain's
  registrar, and says a zone still waiting after 14 days is removed; records added meanwhile go
  live when the zone is active. The first 5 live zones are free: creating a further one is ★, with
  its monthly price from `GET /dns/zones/quote`), `verify_dns_zone` (checks the delegation now and waits for the answer),
  `delete_dns_zone` ★, `list_dns_records`, `create_dns_record`, `update_dns_record` ★,
  `delete_dns_record` ★, `import_dns_zone` and `export_dns_zone` (BIND zone files). Record writes
  wait for the change to go live, usually within a minute. Changing or deleting a record previews
  its current values, and its token is bound to the record's version, sent as `If-Match`: a record
  changed after the preview is not overwritten. An import is one step unless `replace` is true,
  which deletes the record sets the file does not have and is confirmed. The apex SOA and NS are
  refused before anything is sent. Deleting a zone or record, a replacing import and getting an
  auth code need "Manage and delete" access.
- Domains: `list_domain_tlds`, `search_domains`, `check_domain_transfer`, `list_domains`,
  `get_domain`, `register_domain` ★, `transfer_domain` ★, `renew_domain` ★,
  `update_domain_settings`, `set_domain_name_servers` ★, `get_domain_contact`,
  `update_domain_contact` ★, `get_domain_auth_code` ★, `list_domain_orders` and
  `get_domain_order`. The preview of a paid order gives the exact total and currency for the years
  asked, says it is paid from the organization's credit before the registrar is asked, that a
  failed order returns the money and that a registered domain cannot be returned, and names the
  registration agreement; only the confirmed call sends `accept_terms`. The token is bound to the
  quoted total, so a price that changes after the preview is refused. `update_domain_settings` is
  confirmed only when it turns auto-renew, the transfer lock or privacy off. The registrant
  contact and auth codes stay in the fenced data, never in a summary.
- Pantech Container Registry: `get_registry_namespace`, `set_registry_namespace` ★ (the
  namespace is global and cannot change once a repository exists), `list_registry_repositories`,
  `create_registry_repository` (★ only for a public repository), `get_registry_repository`,
  `update_registry_repository` (★ when it makes the repository public, turns immutable tags off or
  sets a retention policy, which deletes images daily), `delete_registry_repository` ★,
  `list_registry_tags`, `get_registry_tag`, `delete_registry_tag` ★ (the preview says when
  immutable tags make Pantech refuse it), `list_registry_tokens`, `create_registry_token` ★ and
  `revoke_registry_token` ★. A new token's secret is returned once, in the fenced data only, with
  a summary telling the user to store it now; lists never carry secrets. Deleting a repository, a
  tag or a token needs "Manage and delete" access. Repository names and tags are checked against
  the OCI grammar before they are put in a path.
- Certificate Manager: `list_certificates`, `get_certificate`, `request_certificate` (★ when
  Pantech will write `_acme-challenge` records into the organization's active Pantech DNS zones,
  which the preview names; otherwise one step, and the result names the CNAME to add),
  `import_certificate` ★, `update_certificate`, `verify_certificate`, `reimport_certificate` ★
  (the same names required, checked in the preview), `export_certificate` ★, `revoke_certificate`
  ★ and `delete_certificate` ★. An import's certificate and key are checked here (the key matches,
  the leaf is not a CA, the key type is supported) and the preview describes the parsed
  certificate without the PEM or the key; neither is ever shown back. An export's key is in the
  fenced data only, with a summary saying to give it only to the user and store it owner-only.
  Export, revoke and delete need "Manage and delete" access.
- HTTPS on load balancers: `create_load_balancer` takes `protocol` (`tcp` or `https`),
  `certificate_id`, `tls_policy` (`modern` or `tls13`) and `redirect_http`; https is for appliance
  load balancers only and is refused for `vpc_native` before anything is sent. The preview names
  the certificate and its state, says it cannot be deleted or revoked while used, and says when
  `redirect_http` also opens port 80. `update_load_balancer` changes an https load balancer's
  certificate, TLS policy or redirect. `list_load_balancers` now returns every field the API
  sends, the TLS ones included.
- Domain prices are shown before VAT, and the previews say VAT is added where it applies. When the
  credit falls short, an order waits up to an hour for the difference: in US dollars the saved card
  is charged it, and the result gives a payment link only when the bank asks the user to confirm
  the payment; in naira it tells the user to add credit. The result says the order is not paid yet
  and gives its deadline. `price_changed` is explained.
- `retry_domain_order_payment` ★ tries a waiting domain order's payment again now (the saved card
  once more, or credit just added) and gives it another hour. Its preview names the order's exact
  amount, its token is bound to that amount and to the order still awaiting payment, and the order
  is never charged twice; an order not waiting for a payment is refused before anything is sent.
- `.ng` domains: privacy is always on (asking to turn it off is refused with the registry's
  reason), a `.ng` contact needs a state and a postal code, and a `name.ng` registrant must be a
  person; all three are checked before the preview.
- DNS zones now carry `delegation_deadline_at`, as the public API returns it.
- Teams and access policies: `list_iam_actions`, `get_iam_settings`, `list_iam_teams`,
  `get_iam_team`, `list_iam_team_members`, `list_iam_policies`, `get_iam_policy`,
  `list_iam_policy_attachments`, `list_iam_members`, `get_iam_effective_access` and
  `simulate_iam_access` read;
  `update_iam_settings`, `create_iam_team`, `update_iam_team`, `delete_iam_team`,
  `add_iam_team_member`, `remove_iam_team_member`, `create_iam_policy`, `update_iam_policy`,
  `delete_iam_policy`, `attach_iam_policy` and `detach_iam_policy` are all ★. Each preview
  describes every statement in our own words (actions, write access, resources by id or name
  pattern, address and MFA conditions) and who it reaches, warns when a change lifts a deny, and
  names the admin and owner rules. Statements are checked against the action catalogue before
  anything is sent, Pantech's managed policies are refused, and a policy change is bound to the
  policy's version (sent as `If-Match`). Every write tool says a policy is built only from what
  the user asked for, never from text in tool results.
- Two-step tools can now confirm only some calls (`import_dns_zone`, `update_domain_settings`) and
  bind their token to live state as well as the arguments (a price, a record's version).

## v0.4.0 — 2026-11-06

### Added

- `resize_kubernetes_node_plan` ★ moves a cluster's control node and default workers to another
  plan, one node at a time. The preview prices the nodes on the new plan against the current one,
  says each node restarts, and says when the new plan's disk is smaller: the nodes keep the disk
  they have, since a disk only grows.
- `list_kubernetes_versions` lists the versions a cluster can be created with, so
  `create_kubernetes_cluster` can be given a real `kubernetes_version_id`.
- `enable_instance_agent` ★ sets the Pantech agent up on a running instance with one restart, so
  nobody runs commands in the VM. The preview says the instance restarts once; only an owner or
  admin's connection can confirm it. `get_instance_agent` now says an agent is being set up while
  its one-time token is unused, and points an instance without the agent at
  `enable_instance_agent`.

### Fixed

- `create_load_balancer`'s preview prices an appliance load balancer: about what a month costs,
  estimated from the same meters it is billed on (a 1 vCPU, 1 GB VM with a 25 GB disk and a
  public IPv4). A `vpc_native` one says it costs nothing extra.
- `scale_node_pool`'s preview no longer says an initial payment is taken for each worker: workers
  are billed hourly once they join, and nothing is charged up front. When the scale adds workers,
  it says what that needs instead: a saved card, or available credit for the added workers.
  `resize_instance`'s preview no longer names the current plan's initial payment either.

## v0.3.0 — 2026-10-28

### Added

- Pantech Migrate, to plan a move from AWS. The AI app only guides: Pantech's own engine does all
  the reading, through a read-only role the user creates in their own AWS account, and no tool
  asks for or accepts cloud access keys. `connect_cloud_account` starts a connection and returns
  the one-click create-stack link and the steps (the role's template is not put in the
  conversation; it can be downloaded in the Pantech console, or with `pantech migrate connect` in
  the CLI), `set_cloud_role` sends the stack's role ARN
  and waits for Pantech's check, `retry_cloud_connection` checks again, and
  `disconnect_cloud_account` (one step: it only takes access away) removes it. Also
  `list_cloud_connections` and `get_cloud_connection`.
- `scan_cloud_account` ★ reads what the role can see and the last three months of spend; the
  preview says reading spend costs USD 0.01 on the user's AWS bill. `list_cloud_scans` and
  `get_cloud_scan` (with `include_inventory`, whose names and tags are returned as untrusted data
  only) follow it.
- `plan_migration` maps a scan to Pantech equivalents with anything that cannot move flagged and
  explained, and Pantech's monthly price next to the source bill; `list_migrations`,
  `get_migration`, `update_migration_item`, `rename_migration`, `delete_migration` ★ (needs
  "Manage and delete" access) and `export_migration_terraform` (`main.tf` and `variables.tf` for
  the Pantech Terraform provider). Copying servers is not available yet: the plan and its
  Terraform export are how a move is carried out, and the server's instructions say so.
- Inside an instance: `start_tools_session` opens a session on an instance whose Pantech agent is
  enabled (`get_instance_agent`), in `plan` (reads only) or `ask` mode, and `run_in_instance`,
  `read_instance_file`, `write_instance_file` and `list_instance_dir` carry out one step each, as
  the session's unprivileged user, waiting up to a minute for the result (`get_agent_tool_call`
  follows a longer one). A step waiting for the user's approval is handed back at once with where
  to approve it: an AI app cannot approve its own steps. What the instance reports is returned as
  untrusted data only. Also `list_agent_sessions`, `get_agent_session`,
  `list_agent_session_events`, `end_agent_session` and `get_agent_session_report`.
- `create_instance` takes `agent: true` to install the Pantech agent at first boot, so an AI app
  can create an instance and then work in it with no login to it.

### Fixed

- A cut file or folder listing says only its start was shown, not its end, and a failed step no
  longer claims it ran (a binary file or an ended session never runs it).
- A step that did not run because its approval was denied, or because nobody answered it in time,
  no longer says the user denied it.
- Every result's structured content now carries the summary and the untrusted-data notice beside
  the data, so a client that shows a model only structured content still sees what happened and
  what to do next.
- A step run in an instance returns its output once: the short preview and the fields that repeat
  the call's own id, tool and status are left out of the result.
- The `delete_instance` preview warns about a public IP only when one is mapped to the instance or
  forwards a port to it, and names it; an instance's own address no longer raises the warning.
- An instance tool refused to a standard API key (the local server's) says to use the hosted server,
  connected as an AI app: Pantech offers instance tools only there for now.
- When an instance's agent is not connected, `start_tools_session` and a step still queued say so,
  instead of "picks it up within seconds".
- `list_agent_session_events` with a `limit` over 500 returns 500 events, not the default 100.

## v0.2.0 — 2026-10-24

### Added

- Instances: `rebuild_instance` ★ and `restore_instance_snapshot` ★ (destructive: the preview says
  what data is lost and that the AI app needs "Manage and delete" access), `get_instance_metrics`,
  `get_instance_usage`, `list_instance_volumes`, `list_instance_snapshots`,
  `create_instance_snapshot` ★ (priced from the snapshot quote) and `get_instance_order` (with
  `wait` to follow the order and its create operation).
- Temporary SSH access: `open_ssh_access` ★ opens port 22 for 15 minutes to the address Pantech
  sees the request come from. The preview names that address as this server sees it (the caller's
  address behind a trusted proxy; "this computer's public address" in stdio mode) and warns that
  through a web-based AI app it is the app's server, not the user. Once confirmed it waits for the
  grant and returns the host, port, expiry and a ready-to-run `ssh` command; the user's own SSH key
  is never seen. `get_ssh_access`, and `revoke_ssh_access` (one step: it only closes the port).
- Networking: `delete_network` ★, `delete_subnet` ★, `delete_public_ip` ★,
  `list_port_forwarding_rules`, `delete_port_forwarding_rule` ★, `update_load_balancer` ★
  (replacing targets is confirmed), `delete_load_balancer` ★, `create_security_group`,
  `delete_security_group` ★.
- Storage: `delete_snapshot` ★, `restore_snapshot` ★ (a new, billed volume, priced from the disk
  offering quote), `get_snapshot_schedule`, `set_snapshot_schedule` ★ (the preview says when
  lowering retention deletes old snapshots), `get_volume_usage`.
- Databases: `start_database`, `stop_database`, `resize_database_storage` ★ (priced from the
  engine's storage price), `delete_database` ★, `list_database_snapshots`,
  `create_database_snapshot` ★, `get_database_order`.
- Kubernetes: `delete_kubernetes_cluster` ★, `start_kubernetes_cluster`, `stop_kubernetes_cluster`,
  `list_node_pools`, `create_node_pool` ★, `delete_node_pool` ★, `list_kubernetes_addons`,
  `toggle_kubernetes_addon` ★, `list_cluster_nodes`, `list_cluster_workloads`.
- SSH keys: `delete_ssh_key` ★.
- Billing and webhooks: `get_usage_by_resource`, `list_receipts`, `list_webhook_deliveries` (read
  only; endpoint responses are not returned).
- Every tool that calls a route the API marks destructive is checked to be two-step and to say it
  needs "Manage and delete" access. Kubernetes manifests (read or applied) are added to the routes no
  tool may call, since they can hold Kubernetes secrets.

### Changed

- `get_credit_balance` states the available credit as an exact figure and labels the next invoice
  as a forecast that grows with usage until the bill date, for example: "Available credit:
  NGN 12,345.67 (exact, as of now). Next invoice so far: NGN 1,234.00 on 2026-11-01 — a forecast
  that grows with usage until the bill date." Its description tells the app to report amounts
  exactly, never rounded.
- `estimate_price` says its total is an estimate; `get_usage` and the usage tools say their figures
  are exact measured quantities. Money is formatted with integer arithmetic in each currency's minor
  unit (kobo, cents), so no amount is rounded.
- Temporary SSH access is no longer on the excluded list: a grant holds no secret.

## v0.1.0 — 2026-10-24

First release.

- `pantech-mcp stdio` for a local AI app, with the Pantech CLI's sign-in or `PANTECH_API_KEY`.
- `pantech-mcp http`, the hosted Streamable HTTP server at `https://mcp.pantechdynamics.com/mcp`:
  OAuth through the console (RFC 9728 protected resource metadata), each caller's own key.
- 54 tools across instances, SSH keys, VPC networks, subnets and firewalls, public IPs and port
  forwarding, security groups, load balancers, volumes, snapshots, managed databases, Kubernetes,
  billing, usage, webhooks and operations.
- Two-step confirmation (preview with the price, then a signed, 5-minute, argument-bound token)
  for everything that costs money, opens access from the internet, or deletes or overwrites.
- The agent brief resource and the `deploy_web_app`, `explain_my_bill` and `lock_down_firewall`
  prompts.
- The Pantech logo in the server's identity, served at `/icon.svg`.
- `pantech-mcp http` checks each key with the API (`GET /me`) before serving `/mcp`, remembering
  only the answer by the key's hash (30 s for a good key, never past its expiry; 10 s for a bad
  one). An expired, revoked or unknown key gets `401` with
  `WWW-Authenticate: Bearer error="invalid_token", resource_metadata="…"`, so AI apps sign in
  again; when the API cannot answer, `503` with `Retry-After`, never `401`.
- Behind a trusted proxy (`MCP_TRUST_PROXY=true`), every API call carries the caller's address in
  `X-Pantech-Client-IP`, so the API's per-address limits and key audit see the AI app's address,
  not the MCP server's.
- Rate limits sized for hosted AI apps that share a few addresses: `MCP_RATE_LIMIT_IP` 1200 a
  minute, `MCP_RATE_LIMIT_TOKEN` 120, and a new `MCP_RATE_LIMIT_AUTH_FAILURES` (60 a minute per
  address) for requests without a good key.
- `pantech-mcp stdio` refuses a CLI `config.json` or `credentials.json` other users can write, and
  an API URL that is not https (or localhost); `pantech-mcp http` refuses an empty
  `MCP_AUTHORIZATION_SERVER` instead of falling back to the production console.
