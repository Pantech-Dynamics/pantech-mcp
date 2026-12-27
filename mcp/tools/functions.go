package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Serverless functions run the customer's code on each request to its own
// URL (https://<random>.fn.pantechdynamics.com), on a schedule, or when
// invoked. These tools create functions, deploy one source file, roll back,
// change access and concurrency, revoke keys, invoke, read metrics and manage
// schedules. Two things are deliberately out of reach (excluded.go): creating
// a function key, whose answer is the key's secret, and reading call logs,
// which hold whatever the code printed, secrets included. Code, names and
// environment values are the customer's own text: they go only in the fenced
// data, and a secret variable's value is never repeated back.

type function struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	ZoneID         string `json:"zone_id"`
	URL            string `json:"url"`
	DefaultURL     string `json:"default_url,omitempty"`
	Auth           string `json:"auth"`
	MaxConcurrency int    `json:"max_concurrency"`
	LatestVersion  int    `json:"latest_version"`
	ActiveVersion  int    `json:"active_version"`
	State          string `json:"state"`
	CreatedAt      string `json:"created_at"`
	OperationID    string `json:"operation_id,omitempty"`
}

type functionEnvVar struct {
	Name   string `json:"name" jsonschema:"Letters, digits and underscores, not starting with a digit or PANTECH_."`
	Value  string `json:"value" jsonschema:"The value. For a secret it is stored encrypted and never returned."`
	Secret bool   `json:"secret,omitempty" jsonschema:"true for API keys, passwords and tokens: stored encrypted, never shown again."`
	Keep   bool   `json:"keep,omitempty" jsonschema:"On a deploy: keep this secret's value from the serving version instead of typing it again. Set secret true and leave value empty."`
}

type functionVersion struct {
	ID             string           `json:"id"`
	Number         int              `json:"number"`
	Runtime        string           `json:"runtime"`
	Handler        string           `json:"handler"`
	MemoryMiB      int              `json:"memory_mib"`
	TimeoutSeconds int              `json:"timeout_seconds"`
	Environment    []functionEnvVar `json:"environment"`
	State          string           `json:"state"`
	FailureReason  *string          `json:"failure_reason"`
	Active         bool             `json:"active"`
	CreatedAt      string           `json:"created_at"`
	FinishedAt     *string          `json:"finished_at"`
}

type functionDeployment struct {
	OperationID string          `json:"operation_id"`
	Status      string          `json:"status"`
	Version     functionVersion `json:"version"`
}

type functionKey struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Hint      string  `json:"hint"`
	CreatedAt string  `json:"created_at"`
	RevokedAt *string `json:"revoked_at"`
}

type functionSchedule struct {
	ID            string          `json:"id"`
	Expression    string          `json:"expression"`
	TimeZone      string          `json:"time_zone"`
	Description   string          `json:"description"`
	Input         json.RawMessage `json:"input"`
	State         string          `json:"state"`
	NextRunAt     *string         `json:"next_run_at"`
	LastRunAt     *string         `json:"last_run_at"`
	LastOutcome   *string         `json:"last_outcome"`
	LastRequestID *string         `json:"last_request_id"`
	CreatedAt     string          `json:"created_at"`
}

var (
	functionIDPattern = regexp.MustCompile(`^fn_[0-9a-z]{1,64}$`)
	functionKeyID     = regexp.MustCompile(`^fnk_[0-9a-z]{1,64}$`)
	scheduleIDPattern = regexp.MustCompile(`^fns_[0-9a-z]{1,64}$`)
	functionName      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	envName           = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	sourceFilename    = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

func checkFunctionID(id string) error {
	if !functionIDPattern.MatchString(id) {
		return errorf("function_id must be a function's id, e.g. fn_…, from list_functions.")
	}
	return nil
}

func functionPath(id string) string { return "/functions/" + url.PathEscape(id) }

func functionText(f *function) string {
	who := "Callers need one of its keys."
	if f.Auth == "public" {
		who = "Anyone with the URL can call it."
	}
	serving := "Nothing serves yet: deploy code with deploy_function."
	if f.ActiveVersion > 0 {
		serving = fmt.Sprintf("Version %d serves.", f.ActiveVersion)
	}
	return fmt.Sprintf("Function %s (%s) answers at %s in %s. %s %s At most %d calls run at once.",
		arg(f.ID), arg(f.Name), arg(f.URL), arg(f.ZoneID), who, serving, f.MaxConcurrency)
}

// redactedEnv repeats variable names, and values only when not secret.
func redactedEnv(vars []functionEnvVar) []functionEnvVar {
	out := make([]functionEnvVar, len(vars))
	for i, v := range vars {
		out[i] = v
		if v.Secret {
			out[i].Value = "(secret, not shown)"
		}
	}
	return out
}

type functionInput struct {
	FunctionID string `json:"function_id" jsonschema:"The function's id, e.g. fn_…, from list_functions."`
}

type createFunctionInput struct {
	Name           string `json:"name" jsonschema:"1 to 63 lower-case letters, digits and hyphens, starting with a letter, e.g. orders-webhook."`
	ZoneID         string `json:"zone_id,omitempty" jsonschema:"The zone it runs in. Default af-abj-1."`
	Auth           string `json:"auth,omitempty" jsonschema:"key (default: callers send one of its keys, made in the console) or public (anyone with the URL can call it)."`
	MaxConcurrency int    `json:"max_concurrency,omitempty" jsonschema:"The most calls it runs at once, 1 to 50. Default 10."`
	Confirmation
}

type updateFunctionInput struct {
	FunctionID     string `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	Auth           string `json:"auth,omitempty" jsonschema:"key (callers send one of its keys) or public (anyone with the URL can call it). Leave out to keep it."`
	MaxConcurrency int    `json:"max_concurrency,omitempty" jsonschema:"The most calls it runs at once, 1 to 50. Leave out to keep it."`
	Confirmation
}

type deleteFunctionInput struct {
	FunctionID string `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	Confirmation
}

type deployFunctionInput struct {
	FunctionID     string           `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	Runtime        string           `json:"runtime" jsonschema:"The language and version: nodejs22, nodejs24, python3.12, python3.13, python3.14, bun1.3 (TypeScript or JavaScript), go1.27, ruby3.3 or php8.4. go1.25 still works but is deprecated: use go1.27 for Go."`
	Filename       string           `json:"filename,omitempty" jsonschema:"The source file's name with no folders, e.g. index.mjs, main.py, index.ts, handler.go, handler.rb or index.php. Required unless reuse_code."`
	Content        string           `json:"content,omitempty" jsonschema:"The file's code, at most 256 KiB. The handler receives the request as an event (method, path, query, headers, body) and returns {status, headers, body}. Required unless reuse_code."`
	ReuseCode      bool             `json:"reuse_code,omitempty" jsonschema:"true to deploy the serving version's code again with new settings (variables, memory, timeout, handler); leave out filename and content."`
	Handler        string           `json:"handler,omitempty" jsonschema:"file.export for Node.js, Bun and PHP (default index.handler) and Ruby (default handler.handler); module.function for Python (default main.handler); main.Name for Go (default main.Handler), an exported func(ctx context.Context, event json.RawMessage) (any, error) in package main with no func main."`
	MemoryMiB      int              `json:"memory_mib,omitempty" jsonschema:"128 (default), 256, 512, 1024 or 2048."`
	TimeoutSeconds int              `json:"timeout_seconds,omitempty" jsonschema:"How long one request may run, 1 to 900. Default 30."`
	Environment    []functionEnvVar `json:"environment,omitempty" jsonschema:"Environment variables, at most 4 KiB in all. They replace the serving version's: include every variable the code needs; keep a secret without typing it again with keep. Secrets every function shares belong in set_function_secrets."`
	Confirmation
}

// functionRuntimes are the runtimes a deploy may name: a language and its version.
var functionRuntimes = []string{"nodejs22", "nodejs24", "python3.12", "python3.13", "python3.14", "bun1.3", "go1.27", "go1.25", "ruby3.3", "php8.4"}

type activateFunctionVersionInput struct {
	FunctionID string `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	Number     int    `json:"number" jsonschema:"The version number to serve, a ready one from list_function_versions."`
	Confirmation
}

type revokeFunctionKeyInput struct {
	FunctionID string `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	KeyID      string `json:"key_id" jsonschema:"The key's id, e.g. fnk_…, from list_function_keys."`
	Confirmation
}

type invokeFunctionInput struct {
	FunctionID string          `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	Event      json.RawMessage `json:"event,omitempty" jsonschema:"The event the handler receives, any JSON value, at most 6 MiB. For an HTTP-style call: {\"method\":\"GET\",\"path\":\"/\",\"query\":{\"name\":\"Ada\"}}. Default {}."`
}

type invokeFunctionAsyncInput struct {
	FunctionID         string          `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	Event              json.RawMessage `json:"event,omitempty" jsonschema:"The event the handler receives, any JSON value, at most 256 KiB. Default {}."`
	MaxRetries         *int            `json:"max_retries,omitempty" jsonschema:"How often a failed handler is tried again, 0 to 2. Default 2."`
	MaxEventAgeSeconds int             `json:"max_event_age_seconds,omitempty" jsonschema:"How long it may wait for a successful run, 60 to 21600 seconds. Default 21600."`
}

type functionAsyncInput struct {
	FunctionID   string `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	InvocationID string `json:"invocation_id" jsonschema:"The async invocation's id, e.g. fna_…, from invoke_function_async."`
}

type listFunctionAsyncInput struct {
	FunctionID string `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	Status     string `json:"status,omitempty" jsonschema:"Only queued, succeeded, failed or expired."`
}

// functionAsync is an async invocation as the tools return it.
type functionAsync struct {
	ID            string  `json:"id"`
	Status        string  `json:"status"`
	Attempts      int     `json:"attempts"`
	MaxRetries    int     `json:"max_retries"`
	LastOutcome   *string `json:"last_outcome"`
	LastRequestID *string `json:"last_request_id"`
	CreatedAt     string  `json:"created_at"`
	NextAttemptAt *string `json:"next_attempt_at"`
	FinishedAt    *string `json:"finished_at"`
}

var functionAsyncID = regexp.MustCompile(`^fna_[0-9a-z]{1,64}$`)

// functionSecret is a project secret: never its value.
type functionSecret struct {
	Name      string `json:"name"`
	Digest    string `json:"digest"`
	UpdatedAt string `json:"updated_at"`
}

type functionSecretValue struct {
	Name  string `json:"name" jsonschema:"Letters, digits and underscores, not starting with a digit or PANTECH_."`
	Value string `json:"value" jsonschema:"The value, at most 4 KiB. Stored encrypted and never shown again."`
}

type setFunctionSecretsInput struct {
	Secrets []functionSecretValue `json:"secrets" jsonschema:"The secrets to add or replace, 1 to 100. Secrets not named stay as they are."`
	Confirmation
}

func (in setFunctionSecretsInput) check() error {
	if len(in.Secrets) == 0 || len(in.Secrets) > 100 {
		return errorf("secrets must name 1 to 100 secrets.")
	}
	seen, size := map[string]bool{}, 0
	for _, s := range in.Secrets {
		switch {
		case !secretName.MatchString(s.Name):
			return errorf("secret names are letters, digits and underscores, not starting with a digit.")
		case strings.HasPrefix(strings.ToUpper(s.Name), "PANTECH_"):
			return errorf("secret names starting PANTECH_ are the platform's own.")
		case seen[s.Name]:
			return errorf("secret %s is named twice.", s.Name)
		case len(s.Value) > 4<<10:
			return errorf("secret %s is over 4 KiB.", s.Name)
		}
		seen[s.Name] = true
		size += len(s.Value)
	}
	if size > 32<<10 {
		return errorf("secrets may hold at most 32 KiB in all.")
	}
	return nil
}

type deleteFunctionSecretInput struct {
	Name string `json:"name" jsonschema:"The secret's name, from list_function_secrets."`
	Confirmation
}

var secretName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

type functionMetricsInput struct {
	FunctionID string `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	Period     string `json:"period,omitempty" jsonschema:"1h, 6h, 24h (default), 7d or 14d."`
}

type createFunctionScheduleInput struct {
	FunctionID  string          `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	Expression  string          `json:"expression" jsonschema:"Five-field cron (e.g. 0 6 * * 1-5), @hourly / @daily / @weekly / @monthly, or rate(N minutes|hours|days)."`
	TimeZone    string          `json:"time_zone,omitempty" jsonschema:"IANA time zone the expression is read in, e.g. Africa/Lagos. Default UTC."`
	Description string          `json:"description,omitempty" jsonschema:"A note for the team."`
	Input       json.RawMessage `json:"input,omitempty" jsonschema:"JSON handed to the function as the event's input, at most 8 KiB."`
}

type updateFunctionScheduleInput struct {
	FunctionID  string          `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	ScheduleID  string          `json:"schedule_id" jsonschema:"The schedule's id, e.g. fns_…, from list_function_schedules."`
	Expression  string          `json:"expression,omitempty" jsonschema:"A new cron or rate expression. Leave out to keep it."`
	TimeZone    string          `json:"time_zone,omitempty" jsonschema:"A new IANA time zone. Leave out to keep it."`
	Description string          `json:"description,omitempty" jsonschema:"A new note. Leave out to keep it."`
	Input       json.RawMessage `json:"input,omitempty" jsonschema:"New JSON input. Leave out to keep it."`
	State       string          `json:"state,omitempty" jsonschema:"paused stops it firing; active resumes it."`
	Confirmation
}

func (in updateFunctionScheduleInput) body() (map[string]any, error) {
	if err := checkSchedule(in.FunctionID, in.ScheduleID); err != nil {
		return nil, err
	}
	if in.State != "" && in.State != "active" && in.State != "paused" {
		return nil, errorf("state must be active or paused.")
	}
	if len(in.Input) > 0 && (!json.Valid(in.Input) || len(in.Input) > 8<<10) {
		return nil, errorf("input must be JSON of at most 8 KiB.")
	}
	body := map[string]any{}
	setBody(body, "expression", in.Expression)
	setBody(body, "time_zone", in.TimeZone)
	setBody(body, "description", in.Description)
	setBody(body, "state", in.State)
	if len(in.Input) > 0 {
		body["input"] = in.Input
	}
	if len(body) == 0 {
		return nil, errorf("give at least one field to change.")
	}
	return body, nil
}

type deleteFunctionScheduleInput struct {
	FunctionID string `json:"function_id" jsonschema:"The function's id, e.g. fn_…"`
	ScheduleID string `json:"schedule_id" jsonschema:"The schedule's id, e.g. fns_…"`
	Confirmation
}

func checkAuth(a string) error {
	if a != "" && a != "key" && a != "public" {
		return errorf("auth must be key or public.")
	}
	return nil
}

func checkConcurrency(n int) error {
	if n != 0 && (n < 1 || n > 50) {
		return errorf("max_concurrency must be from 1 to 50.")
	}
	return nil
}

func (in deployFunctionInput) check() error {
	if err := checkFunctionID(in.FunctionID); err != nil {
		return err
	}
	if !slices.Contains(functionRuntimes, in.Runtime) {
		return errorf("runtime must be one of %s.", strings.Join(functionRuntimes, ", "))
	}
	if in.ReuseCode {
		if in.Filename != "" || in.Content != "" {
			return errorf("leave out filename and content with reuse_code: the serving version's code is deployed again.")
		}
	} else {
		if !sourceFilename.MatchString(in.Filename) {
			return errorf("filename must be a file name such as index.mjs, main.py or handler.go, with no folders (or set reuse_code to change only settings).")
		}
		if strings.TrimSpace(in.Content) == "" || len(in.Content) > 256<<10 {
			return errorf("content must be the code, 1 byte to 256 KiB.")
		}
	}
	switch in.MemoryMiB {
	case 0, 128, 256, 512, 1024, 2048:
	default:
		return errorf("memory_mib must be 128, 256, 512, 1024 or 2048.")
	}
	if in.TimeoutSeconds != 0 && (in.TimeoutSeconds < 1 || in.TimeoutSeconds > 900) {
		return errorf("timeout_seconds must be from 1 to 900.")
	}
	seen, size := map[string]bool{}, 0
	for _, v := range in.Environment {
		switch {
		case !envName.MatchString(v.Name):
			return errorf("environment variable names are letters, digits and underscores, not starting with a digit.")
		case strings.HasPrefix(strings.ToUpper(v.Name), "PANTECH_"):
			return errorf("environment variable names starting PANTECH_ are the platform's own.")
		case seen[v.Name]:
			return errorf("environment variable %s is set twice.", v.Name)
		case v.Keep && (!v.Secret || v.Value != ""):
			return errorf("to keep %s, set secret true and leave value empty: only a secret of the serving version can be kept.", v.Name)
		case v.Secret && v.Value == "" && !v.Keep:
			return errorf("secret %s needs its value, or keep true to keep the serving version's.", v.Name)
		}
		seen[v.Name] = true
		size += len(v.Name) + len(v.Value)
	}
	if size > 4<<10 {
		return errorf("environment variables may hold at most 4 KiB in all.")
	}
	return nil
}

func (in deployFunctionInput) body() map[string]any {
	b := map[string]any{"runtime": in.Runtime}
	if in.ReuseCode {
		b["reuse_code"] = true
	} else {
		b["source"] = map[string]string{"filename": in.Filename, "content": in.Content}
	}
	if in.Handler != "" {
		b["handler"] = in.Handler
	}
	if in.MemoryMiB != 0 {
		b["memory_mib"] = in.MemoryMiB
	}
	if in.TimeoutSeconds != 0 {
		b["timeout_seconds"] = in.TimeoutSeconds
	}
	if len(in.Environment) > 0 {
		b["environment"] = in.Environment
	}
	return b
}

func (in createFunctionInput) check() error {
	if !functionName.MatchString(in.Name) {
		return errorf("name must be 1 to 63 lower-case letters, digits and hyphens, starting with a letter.")
	}
	if err := checkAuth(in.Auth); err != nil {
		return err
	}
	return checkConcurrency(in.MaxConcurrency)
}

func (in updateFunctionInput) check() error {
	if err := checkFunctionID(in.FunctionID); err != nil {
		return err
	}
	if err := checkAuth(in.Auth); err != nil {
		return err
	}
	if in.Auth == "" && in.MaxConcurrency == 0 {
		return errorf("give auth, max_concurrency or both.")
	}
	return checkConcurrency(in.MaxConcurrency)
}

func checkSchedule(fnID, scheduleID string) error {
	if err := checkFunctionID(fnID); err != nil {
		return err
	}
	if !scheduleIDPattern.MatchString(scheduleID) {
		return errorf("schedule_id must be a schedule's id, e.g. fns_…, from list_function_schedules.")
	}
	return nil
}

func init() {
	add(Spec{
		Name: "list_functions", Title: "List serverless functions",
		Description: "List the organization's serverless functions with each one's URL, zone, access (key or public), serving version and concurrency limit.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /functions"},
	}, func(ctx context.Context, c *Call, _ noInput) (*Result, error) {
		var out struct {
			Data []function `json:"data"`
		}
		if err := c.Client.Do(ctx, "GET", "/functions", nil, nil, &out); err != nil {
			return nil, err
		}
		return ok(plural(len(out.Data), "function", "functions")+".", out.Data)
	})

	add(Spec{
		Name: "get_function", Title: "Get a serverless function",
		Description: "Get one serverless function: its URL, access, serving and newest version, and concurrency limit.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}"},
	}, func(ctx context.Context, c *Call, in functionInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		var f function
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID), nil, nil, &f); err != nil {
			return nil, err
		}
		return ok(functionText(&f), f)
	})

	addConfirmedWith(Spec{
		Name: "create_function", Title: "Create a serverless function",
		Description: "Create a serverless function and give it its URL. It serves nothing until deploy_function's first build succeeds. Billed only per call and run time. Owners, admins and developers.",
		Risk:        Exposure, Idempotent: true,
		ConfirmWhen: "when auth is public",
		Routes:      []string{"POST /functions"},
	}, confirmOptions[createFunctionInput]{
		when: func(in createFunctionInput) bool { return in.Auth == "public" },
	}, func(ctx context.Context, c *Call, in createFunctionInput) (*Preview, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		return &Preview{
			Action:   fmt.Sprintf("Create the public function %s: anyone on the internet who has its URL can call it and run its code.", in.Name),
			Warnings: []string{"Make sure the code checks its own input; there is no key to stop a caller."},
			Data:     map[string]any{"request": in},
		}, nil
	}, func(ctx context.Context, c *Call, in createFunctionInput) (*Result, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		body := map[string]any{"name": in.Name, "zone_id": "af-abj-1"}
		if in.ZoneID != "" {
			body["zone_id"] = in.ZoneID
		}
		if in.Auth != "" {
			body["auth"] = in.Auth
		}
		if in.MaxConcurrency != 0 {
			body["max_concurrency"] = in.MaxConcurrency
		}
		var f function
		if err := c.Client.Do(ctx, "POST", "/functions", nil, body, &f, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(functionText(&f), f)
	})

	addConfirmedWith(Spec{
		Name: "update_function", Title: "Change a function's access or concurrency",
		Description: "Change who may call a function (key or public) or how many calls run at once (1 to 50). Takes effect at once.",
		Risk:        Exposure, Idempotent: true,
		ConfirmWhen: "when auth becomes public",
		Routes:      []string{"PATCH /functions/{function_id}"},
	}, confirmOptions[updateFunctionInput]{
		when: func(in updateFunctionInput) bool { return in.Auth == "public" },
	}, func(ctx context.Context, c *Call, in updateFunctionInput) (*Preview, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		return &Preview{
			Action:   fmt.Sprintf("Make function %s public: anyone on the internet who has its URL can call it, with no key.", in.FunctionID),
			Warnings: []string{"Its keys stop being needed at once."},
			Data:     map[string]any{"request": in},
		}, nil
	}, func(ctx context.Context, c *Call, in updateFunctionInput) (*Result, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		body := map[string]any{}
		if in.Auth != "" {
			body["auth"] = in.Auth
		}
		if in.MaxConcurrency != 0 {
			body["max_concurrency"] = in.MaxConcurrency
		}
		var f function
		if err := c.Client.Do(ctx, "PATCH", functionPath(in.FunctionID), nil, body, &f, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(functionText(&f), f)
	})

	addConfirmed(Spec{
		Name: "delete_function", Title: "Delete a serverless function",
		Description: "Delete a serverless function and every version of it. Its URL stops answering and its schedules stop. Cannot be undone. Needs an AI app connected with Manage and delete access.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}", "DELETE /functions/{function_id}"},
	}, func(ctx context.Context, c *Call, in deleteFunctionInput) (*Preview, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		var f function
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID), nil, nil, &f); err != nil {
			return nil, err
		}
		return &Preview{
			Action:   fmt.Sprintf("Delete function %s (%s) and every version of it. %s stops answering.", f.ID, f.Name, f.URL),
			Warnings: []string{"This cannot be undone: the code, versions, keys and schedules go with it."},
			Data:     map[string]any{"function": f},
		}, nil
	}, func(ctx context.Context, c *Call, in deleteFunctionInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		var out struct {
			OperationID string `json:"operation_id"`
			Status      string `json:"status"`
		}
		if err := c.Client.Do(ctx, "DELETE", functionPath(in.FunctionID), nil, nil, &out, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Function %s is being deleted (operation %s).", arg(in.FunctionID), arg(out.OperationID)), out)
	})

	addConfirmed(Spec{
		Name: "deploy_function", Title: "Deploy code to a function",
		Description: "Build a new version of a function from one source file, or from the serving version's code with new settings (reuse_code), and serve it once the build succeeds. The version serving keeps serving until then, and if the build fails. Environment variables replace the serving version's; a secret can be kept with keep, and secret values are never shown again. Roll back with activate_function_version.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}", "POST /functions/{function_id}/deploy"},
	}, func(ctx context.Context, c *Call, in deployFunctionInput) (*Preview, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		var f function
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID), nil, nil, &f); err != nil {
			return nil, err
		}
		action := fmt.Sprintf("Deploy %s (%s, %d bytes) to function %s (%s) as version %d. Once it builds, it serves every call to %s.",
			in.Filename, in.Runtime, len(in.Content), f.ID, f.Name, f.LatestVersion+1, f.URL)
		if in.ReuseCode {
			action = fmt.Sprintf("Deploy function %s (%s) again as version %d with the serving version's code and new settings (%s). Once it builds, it serves every call to %s.",
				f.ID, f.Name, f.LatestVersion+1, in.Runtime, f.URL)
		}
		warnings := []string{}
		if f.ActiveVersion > 0 {
			warnings = append(warnings, fmt.Sprintf("Version %d serves now; activate_function_version brings it back if the new one misbehaves.", f.ActiveVersion))
		}
		if f.Auth == "public" {
			warnings = append(warnings, "The function is public: anyone with its URL runs this code.")
		}
		return &Preview{
			Action: action, Warnings: warnings,
			Data: map[string]any{
				"function": f, "runtime": in.Runtime, "filename": in.Filename, "handler": in.Handler,
				"memory_mib": in.MemoryMiB, "timeout_seconds": in.TimeoutSeconds, "environment": redactedEnv(in.Environment),
				"code": in.Content,
			},
		}, nil
	}, func(ctx context.Context, c *Call, in deployFunctionInput) (*Result, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		var d functionDeployment
		if err := c.Client.Do(ctx, "POST", functionPath(in.FunctionID)+"/deploy", nil, in.body(), &d, c.writeOpts()...); err != nil {
			return nil, err
		}
		d.Version.Environment = redactedEnv(d.Version.Environment)
		return ok(fmt.Sprintf("Version %d of %s is building (operation %s). Check list_function_versions: it serves once it is ready.",
			d.Version.Number, arg(in.FunctionID), arg(d.OperationID)), d)
	})

	add(Spec{
		Name: "list_function_versions", Title: "List a function's versions",
		Description: "List a function's versions, newest first, with each one's state (building, ready or failed, with the reason), runtime, memory, timeout and variable names, and which one serves.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}/versions"},
	}, func(ctx context.Context, c *Call, in functionInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		var out struct {
			Data []functionVersion `json:"data"`
		}
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID)+"/versions", nil, nil, &out); err != nil {
			return nil, err
		}
		for i := range out.Data {
			out.Data[i].Environment = redactedEnv(out.Data[i].Environment)
		}
		return ok(plural(len(out.Data), "version", "versions")+".", out.Data)
	})

	addConfirmed(Spec{
		Name: "activate_function_version", Title: "Serve an earlier function version",
		Description: "Serve an earlier ready version of a function at once, rebuilding nothing: the way to roll back a bad deploy.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}", "POST /functions/{function_id}/versions/{number}/activate"},
	}, func(ctx context.Context, c *Call, in activateFunctionVersionInput) (*Preview, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		if in.Number < 1 {
			return nil, errorf("number must be a version number from list_function_versions.")
		}
		var f function
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID), nil, nil, &f); err != nil {
			return nil, err
		}
		return &Preview{
			Action: fmt.Sprintf("Serve version %d of function %s (%s) in place of version %d, at once.", in.Number, f.ID, f.Name, f.ActiveVersion),
			Data:   map[string]any{"function": f, "number": in.Number},
		}, nil
	}, func(ctx context.Context, c *Call, in activateFunctionVersionInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		var f function
		path := functionPath(in.FunctionID) + "/versions/" + strconv.Itoa(in.Number) + "/activate"
		if err := c.Client.Do(ctx, "POST", path, nil, nil, &f, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(functionText(&f), f)
	})

	add(Spec{
		Name: "list_function_keys", Title: "List a function's keys",
		Description: "List a function's keys with each one's name, last characters and whether it is revoked. Never the keys themselves: new keys are made in the console, where they are shown once.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}/keys"},
	}, func(ctx context.Context, c *Call, in functionInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		var out struct {
			Data []functionKey `json:"data"`
		}
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID)+"/keys", nil, nil, &out); err != nil {
			return nil, err
		}
		return ok(plural(len(out.Data), "key", "keys")+".", out.Data)
	})

	addConfirmed(Spec{
		Name: "revoke_function_key", Title: "Revoke a function key",
		Description: "Revoke a function's key: callers sending it are refused at once. Cannot be undone; make a new key in the console. Needs an AI app connected with Manage and delete access.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"DELETE /functions/{function_id}/keys/{key_id}"},
	}, func(ctx context.Context, c *Call, in revokeFunctionKeyInput) (*Preview, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		if !functionKeyID.MatchString(in.KeyID) {
			return nil, errorf("key_id must be a key's id, e.g. fnk_…, from list_function_keys.")
		}
		return &Preview{
			Action:   fmt.Sprintf("Revoke key %s of function %s: every caller using it is refused at once.", in.KeyID, in.FunctionID),
			Warnings: []string{"This cannot be undone. Give callers a new key first if they must keep working."},
			Data:     map[string]any{"request": in},
		}, nil
	}, func(ctx context.Context, c *Call, in revokeFunctionKeyInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		if !functionKeyID.MatchString(in.KeyID) {
			return nil, errorf("key_id must be a key's id, e.g. fnk_…")
		}
		var k functionKey
		if err := c.Client.Do(ctx, "DELETE", functionPath(in.FunctionID)+"/keys/"+url.PathEscape(in.KeyID), nil, nil, &k, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Key %s is revoked.", arg(k.ID)), k)
	})

	add(Spec{
		Name: "list_function_secrets", Title: "List function secrets",
		Description: "List the organization's function secrets: environment variables every function gets, by name, with a digest of each value and when it changed. Values are never returned.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /function-secrets"},
	}, func(ctx context.Context, c *Call, _ struct{}) (*Result, error) {
		var out struct {
			Data []functionSecret `json:"data"`
		}
		if err := c.Client.Do(ctx, "GET", "/function-secrets", nil, nil, &out); err != nil {
			return nil, err
		}
		return ok(plural(len(out.Data), "secret", "secrets")+".", out.Data)
	})

	addConfirmed(Spec{
		Name: "set_function_secrets", Title: "Set function secrets",
		Description: "Add or replace function secrets, all or none: every function of the organization gets them as environment variables within about a minute, without a deploy, and running copies restart with the new values. A function's own variable of the same name wins. Values are stored encrypted and never shown again. At most 100 secrets, 4 KiB each and 32 KiB in all.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"GET /function-secrets", "PUT /function-secrets"},
	}, func(ctx context.Context, c *Call, in setFunctionSecretsInput) (*Preview, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		var cur struct {
			Data []functionSecret `json:"data"`
		}
		if err := c.Client.Do(ctx, "GET", "/function-secrets", nil, nil, &cur); err != nil {
			return nil, err
		}
		have := map[string]bool{}
		for _, s := range cur.Data {
			have[s.Name] = true
		}
		var added, replaced []string
		for _, s := range in.Secrets {
			if have[s.Name] {
				replaced = append(replaced, s.Name)
			} else {
				added = append(added, s.Name)
			}
		}
		warnings := []string{"Every function gets the new values within about a minute; running copies restart."}
		if len(replaced) > 0 {
			warnings = append(warnings, "Replacing a secret's value cannot be undone: the old value is not kept.")
		}
		return &Preview{
			Action:   fmt.Sprintf("Set %d function secret(s): %d new, %d replaced.", len(in.Secrets), len(added), len(replaced)),
			Warnings: warnings,
			Data:     map[string]any{"new": added, "replaced": replaced},
		}, nil
	}, func(ctx context.Context, c *Call, in setFunctionSecretsInput) (*Result, error) {
		if err := in.check(); err != nil {
			return nil, err
		}
		var out struct {
			Data []functionSecret `json:"data"`
		}
		if err := c.Client.Do(ctx, "PUT", "/function-secrets", nil, map[string]any{"secrets": in.Secrets}, &out, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Set %d secret(s); the organization has %d. Functions get them within about a minute.", len(in.Secrets), len(out.Data)), out.Data)
	})

	addConfirmed(Spec{
		Name: "delete_function_secret", Title: "Delete a function secret",
		Description: "Remove a function secret: every function stops getting it within about a minute. The value cannot be recovered. Needs an AI app connected with Manage and delete access.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"DELETE /function-secrets/{name}"},
	}, func(ctx context.Context, c *Call, in deleteFunctionSecretInput) (*Preview, error) {
		if !secretName.MatchString(in.Name) {
			return nil, errorf("name must be a secret's name from list_function_secrets.")
		}
		return &Preview{
			Action:   "Remove a function secret: every function stops getting it within about a minute.",
			Warnings: []string{"The value cannot be recovered. Code that reads it will find it missing."},
			Data:     map[string]any{"name": in.Name},
		}, nil
	}, func(ctx context.Context, c *Call, in deleteFunctionSecretInput) (*Result, error) {
		if !secretName.MatchString(in.Name) {
			return nil, errorf("name must be a secret's name from list_function_secrets.")
		}
		if err := c.Client.Do(ctx, "DELETE", "/function-secrets/"+url.PathEscape(in.Name), nil, nil, nil, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok("The secret is removed.", map[string]any{"name": in.Name, "deleted": true})
	})

	add(Spec{
		Name: "invoke_function", Title: "Run a function with an event",
		Description: "Run a function once with an event and wait for its handler, up to 60 seconds. Returns what the handler returned, the outcome (ok, error, timeout, crashed), the version and the duration. Billed like a call to its URL; it runs the real code, with its real side effects.",
		Risk:        Write,
		Routes:      []string{"POST /functions/{function_id}/invocations"},
	}, func(ctx context.Context, c *Call, in invokeFunctionInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		event := in.Event
		if len(event) == 0 {
			event = json.RawMessage(`{}`)
		}
		if !json.Valid(event) || len(event) > 6<<20 {
			return nil, errorf("event must be JSON of at most 6 MiB.")
		}
		var out struct {
			RequestID  string          `json:"request_id"`
			Version    int             `json:"version"`
			Outcome    string          `json:"outcome"`
			DurationMS float64         `json:"duration_ms"`
			Response   json.RawMessage `json:"response"`
		}
		if err := c.Client.Do(ctx, "POST", functionPath(in.FunctionID)+"/invocations", nil, event, &out); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Version %d ran in %.0f ms: %s (request %s).", out.Version, out.DurationMS, arg(out.Outcome), arg(out.RequestID)), out)
	})

	add(Spec{
		Name: "invoke_function_async", Title: "Hand a function an event to run later",
		Description: "Hand a function an event and return at once with the invocation's id; the function runs it shortly. A failed handler (error, timeout, crash) is tried again after 1 and 2 minutes (max_retries), and the invocation expires after max_event_age_seconds; a failure is sent to the organization's webhooks as function.async_invocation_failed. Each attempt is billed and runs the real code, with its real side effects. Follow it with get_function_async_invocation.",
		Risk:        Write,
		Routes:      []string{"POST /functions/{function_id}/async-invocations"},
	}, func(ctx context.Context, c *Call, in invokeFunctionAsyncInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		event := in.Event
		if len(event) == 0 {
			event = json.RawMessage(`{}`)
		}
		if !json.Valid(event) || len(event) > 256<<10 {
			return nil, errorf("event must be JSON of at most 256 KiB.")
		}
		q := url.Values{}
		if in.MaxRetries != nil {
			if *in.MaxRetries < 0 || *in.MaxRetries > 2 {
				return nil, errorf("max_retries must be 0, 1 or 2.")
			}
			q.Set("max_retries", strconv.Itoa(*in.MaxRetries))
		}
		if in.MaxEventAgeSeconds != 0 {
			if in.MaxEventAgeSeconds < 60 || in.MaxEventAgeSeconds > 21600 {
				return nil, errorf("max_event_age_seconds must be 60 to 21600.")
			}
			q.Set("max_event_age_seconds", strconv.Itoa(in.MaxEventAgeSeconds))
		}
		var out functionAsync
		if err := c.Client.Do(ctx, "POST", functionPath(in.FunctionID)+"/async-invocations", q, event, &out, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Queued %s: the function runs it shortly.", arg(out.ID)), out)
	})

	add(Spec{
		Name: "get_function_async_invocation", Title: "Get an async invocation",
		Description: "Get an async invocation's status (queued, succeeded, failed, expired), how many attempts reached the handler, the last attempt's outcome and request id, and when it runs next or finished.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}/async-invocations/{invocation_id}"},
	}, func(ctx context.Context, c *Call, in functionAsyncInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		if !functionAsyncID.MatchString(in.InvocationID) {
			return nil, errorf("invocation_id must be an async invocation's id, e.g. fna_…, from invoke_function_async.")
		}
		var out functionAsync
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID)+"/async-invocations/"+url.PathEscape(in.InvocationID), nil, nil, &out); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("%s is %s after %d attempt(s).", arg(out.ID), arg(out.Status), out.Attempts), out)
	})

	add(Spec{
		Name: "list_function_async_invocations", Title: "List a function's async invocations",
		Description: "List a function's async invocations, newest first: those waiting and those finished in the last 7 days, optionally only one status.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}/async-invocations"},
	}, func(ctx context.Context, c *Call, in listFunctionAsyncInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		q := url.Values{"limit": {"50"}}
		switch in.Status {
		case "":
		case "queued", "succeeded", "failed", "expired":
			q.Set("status", in.Status)
		default:
			return nil, errorf("status must be queued, succeeded, failed or expired.")
		}
		var page struct {
			Data       []functionAsync `json:"data"`
			NextCursor *string         `json:"next_cursor"`
		}
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID)+"/async-invocations", q, nil, &page); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("%d async invocation(s).", len(page.Data)), page)
	})

	add(Spec{
		Name: "get_function_metrics", Title: "Get a function's metrics",
		Description: "Get a function's calls, errors, timeouts, crashes, throttled calls, cold starts and p50/p95/p99 durations over 1h, 6h, 24h, 7d or 14d, with this month's billed requests and GiB-seconds.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}/metrics"},
	}, func(ctx context.Context, c *Call, in functionMetricsInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		q := url.Values{}
		switch in.Period {
		case "":
		case "1h", "6h", "24h", "7d", "14d":
			q.Set("period", in.Period)
		default:
			return nil, errorf("period must be 1h, 6h, 24h, 7d or 14d.")
		}
		var m struct {
			Period string `json:"period"`
			Total  struct {
				Requests   int `json:"requests"`
				Errors     int `json:"errors"`
				ColdStarts int `json:"cold_starts"`
			} `json:"total"`
		}
		var raw json.RawMessage
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID)+"/metrics", q, nil, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Over %s: %d calls, %d errors, %d cold starts.", arg(m.Period), m.Total.Requests, m.Total.Errors, m.Total.ColdStarts), raw)
	})

	add(Spec{
		Name: "list_function_schedules", Title: "List a function's schedules",
		Description: "List the cron and rate schedules that call a function, with each one's state, next run and last result.",
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /functions/{function_id}/schedules"},
	}, func(ctx context.Context, c *Call, in functionInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		var out struct {
			Data []functionSchedule `json:"data"`
		}
		if err := c.Client.Do(ctx, "GET", functionPath(in.FunctionID)+"/schedules", nil, nil, &out); err != nil {
			return nil, err
		}
		return ok(plural(len(out.Data), "schedule", "schedules")+".", out.Data)
	})

	add(Spec{
		Name: "create_function_schedule", Title: "Schedule a function",
		Description: "Call a function on a cron or rate expression, read in a time zone, with optional JSON input. At most 10 per function. Runs are delivered at least once, with a stable event_id; each run is billed like a call.",
		Risk:        Write, Idempotent: true,
		Routes: []string{"POST /functions/{function_id}/schedules"},
	}, func(ctx context.Context, c *Call, in createFunctionScheduleInput) (*Result, error) {
		if err := checkFunctionID(in.FunctionID); err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.Expression) == "" {
			return nil, errorf("expression is required, e.g. 0 6 * * * or rate(5 minutes).")
		}
		if len(in.Input) > 0 && (!json.Valid(in.Input) || len(in.Input) > 8<<10) {
			return nil, errorf("input must be JSON of at most 8 KiB.")
		}
		body := map[string]any{"expression": in.Expression}
		setBody(body, "time_zone", in.TimeZone)
		setBody(body, "description", in.Description)
		if len(in.Input) > 0 {
			body["input"] = in.Input
		}
		var s functionSchedule
		if err := c.Client.Do(ctx, "POST", functionPath(in.FunctionID)+"/schedules", nil, body, &s, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(scheduleText(&s), s)
	})

	addConfirmed(Spec{
		Name: "update_function_schedule", Title: "Change, pause or resume a schedule",
		Description: "Change a function schedule's expression, time zone, note or input, or pause (state paused) and resume (state active) it. Changes when the customer's code runs, so it previews first.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"PATCH /functions/{function_id}/schedules/{schedule_id}"},
	}, func(ctx context.Context, c *Call, in updateFunctionScheduleInput) (*Preview, error) {
		body, err := in.body()
		if err != nil {
			return nil, err
		}
		return &Preview{
			Action: fmt.Sprintf("Change schedule %s of function %s.", in.ScheduleID, in.FunctionID),
			Data:   map[string]any{"changes": body},
		}, nil
	}, func(ctx context.Context, c *Call, in updateFunctionScheduleInput) (*Result, error) {
		body, err := in.body()
		if err != nil {
			return nil, err
		}
		var sc functionSchedule
		path := functionPath(in.FunctionID) + "/schedules/" + url.PathEscape(in.ScheduleID)
		if err := c.Client.Do(ctx, "PATCH", path, nil, body, &sc, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(scheduleText(&sc), sc)
	})

	addConfirmed(Spec{
		Name: "delete_function_schedule", Title: "Delete a function schedule",
		Description: "Delete a function's schedule: it stops calling the function. To stop it for a while instead, pause it with update_function_schedule. Needs an AI app connected with Manage and delete access.",
		Risk:        Destructive, Destructive: true, Idempotent: true,
		Routes: []string{"DELETE /functions/{function_id}/schedules/{schedule_id}"},
	}, func(ctx context.Context, c *Call, in deleteFunctionScheduleInput) (*Preview, error) {
		if err := checkSchedule(in.FunctionID, in.ScheduleID); err != nil {
			return nil, err
		}
		return &Preview{
			Action:   fmt.Sprintf("Delete schedule %s of function %s: it stops calling the function.", in.ScheduleID, in.FunctionID),
			Warnings: []string{"Pausing it (update_function_schedule with state paused) keeps it to resume later."},
			Data:     map[string]any{"request": in},
		}, nil
	}, func(ctx context.Context, c *Call, in deleteFunctionScheduleInput) (*Result, error) {
		if err := checkSchedule(in.FunctionID, in.ScheduleID); err != nil {
			return nil, err
		}
		path := functionPath(in.FunctionID) + "/schedules/" + url.PathEscape(in.ScheduleID)
		if err := c.Client.Do(ctx, "DELETE", path, nil, nil, nil, c.writeOpts()...); err != nil {
			return nil, err
		}
		return ok(fmt.Sprintf("Schedule %s is deleted.", arg(in.ScheduleID)), map[string]string{"schedule_id": in.ScheduleID})
	})
}

func setBody(b map[string]any, key, value string) {
	if value != "" {
		b[key] = value
	}
}

func scheduleText(s *functionSchedule) string {
	text := fmt.Sprintf("Schedule %s (%s, %s) is %s.", arg(s.ID), arg(s.Expression), arg(s.TimeZone), arg(s.State))
	if s.NextRunAt != nil {
		text += " Next run " + arg(*s.NextRunAt) + "."
	}
	return text
}
