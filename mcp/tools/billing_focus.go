package tools

import (
	"context"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// The FOCUS export: a month's billed charges as FinOps FOCUS 1.2 rows. Read
// only. The rows go in the fenced data; the summary counts them and totals
// BilledCost per currency with exact decimal arithmetic.

type focusExportInput struct {
	Month string `json:"month" jsonschema:"The calendar month, YYYY-MM, in UTC; not in the future. The current month holds what has been billed so far, usually nothing until its invoice is issued."`
}

type focusExport struct {
	Month        string              `json:"month"`
	FocusVersion string              `json:"focus_version"`
	Columns      []string            `json:"columns"`
	Rows         []map[string]string `json:"rows"`
	// Truncated is ours: true when rows past focusRowLimit were left out.
	Truncated bool `json:"truncated,omitempty"`
	TotalRows int  `json:"total_rows"`
}

// focusRowLimit bounds how many rows a result carries; the CLI or the API
// gives the whole month as a file.
const focusRowLimit = 1000

var (
	focusMonth  = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
	focusAmount = regexp.MustCompile(`^-?[0-9]{1,15}(\.[0-9]{1,10})?$`)
)

// focusTotals sums BilledCost per BillingCurrency, exactly, as
// "USD 123.45"-style text sorted by currency. Values that are not plain
// decimals or currency codes are skipped, never guessed.
func focusTotals(rows []map[string]string) []string {
	sums := map[string]*big.Rat{}
	places := map[string]int{}
	for _, r := range rows {
		cur, amount := r["BillingCurrency"], r["BilledCost"]
		if !currencyCode.MatchString(cur) || !focusAmount.MatchString(amount) {
			continue
		}
		v, ok := new(big.Rat).SetString(amount)
		if !ok {
			continue
		}
		if sums[cur] == nil {
			sums[cur] = new(big.Rat)
		}
		sums[cur].Add(sums[cur], v)
		if _, frac, found := strings.Cut(amount, "."); found {
			places[cur] = max(places[cur], len(frac))
		}
	}
	out := make([]string, 0, len(sums))
	for cur, sum := range sums {
		// Every value has at most places[cur] decimals, so their sum does
		// too: FloatString with that many is exact.
		out = append(out, cur+" "+sum.FloatString(max(places[cur], 2)))
	}
	sort.Strings(out)
	return out
}

func init() {
	add(Spec{
		Name: "export_billing_focus", Title: "Export a month's billed costs as FOCUS",
		Description: "The organization's billed charges for one calendar month as FinOps FOCUS 1.2 rows, the open cost and usage format FOCUS-aware cost tools load: one row per invoice line, with credits, adjustments and each invoice's VAT as rows of their own, plus purchases paid from credit and refunds made in the month. Every value is a string; amounts are decimals in the major unit of the billing currency, exactly as billed. At most 1,000 rows are returned (truncated says when there were more); for the whole month as a CSV file, the user runs `pantech billing focus --month YYYY-MM` in the Pantech CLI. " + exactAmounts,
		Risk:        Read, Idempotent: true,
		Routes: []string{"GET /billing/focus"},
	}, func(ctx context.Context, c *Call, in focusExportInput) (*Result, error) {
		if !focusMonth.MatchString(in.Month) {
			return nil, errorf("month must be a calendar month as YYYY-MM, e.g. 2026-11.")
		}
		var out focusExport
		q := url.Values{"month": {in.Month}, "format": {"json"}}
		if err := c.Client.Do(ctx, "GET", "/billing/focus", q, nil, &out); err != nil {
			return nil, err
		}
		totals := focusTotals(out.Rows)
		out.TotalRows = len(out.Rows)
		if len(out.Rows) > focusRowLimit {
			out.Rows, out.Truncated = out.Rows[:focusRowLimit], true
		}
		if out.TotalRows == 0 {
			return ok(fmt.Sprintf("No billed charges for %s yet: a month holds invoices whose billing period starts in it, so the current month is usually empty until its invoice is issued.", in.Month), out)
		}
		text := fmt.Sprintf("%s for %s (FOCUS %s).", plural(out.TotalRows, "FOCUS row", "FOCUS rows"), in.Month, arg(out.FocusVersion))
		if len(totals) > 0 {
			text += " BilledCost totals " + strings.Join(totals, ", ") + " (credits and refunds included, as negative amounts)."
		}
		if out.Truncated {
			text += fmt.Sprintf(" Only the first %d rows are in the data; the totals cover every row. For the whole month as a file, the user runs `pantech billing focus --month %s`.", focusRowLimit, in.Month)
		}
		return ok(text+" "+exactAmounts, out)
	})
}
