package agent

import "strings"

// modelPrice is a list-price estimate in USD per million tokens.
type modelPrice struct {
	in  float64
	out float64
}

// List-price estimates for common hosted models. Unknown models (including
// local OpenAI-compatible servers) are estimated at zero cost. Values are
// estimates for telemetry, never invoices.
var modelPrices = []struct {
	prefix string
	price  modelPrice
}{
	{"gpt-4o-mini", modelPrice{0.15, 0.60}},
	{"gpt-4o", modelPrice{2.50, 10.00}},
	{"gpt-4.1-nano", modelPrice{0.10, 0.40}},
	{"gpt-4.1-mini", modelPrice{0.40, 1.60}},
	{"gpt-4.1", modelPrice{2.00, 8.00}},
	{"claude-opus-4", modelPrice{15.00, 75.00}},
	{"claude-sonnet-4", modelPrice{3.00, 15.00}},
	{"claude-haiku-4", modelPrice{1.00, 5.00}},
	{"claude-3-5-haiku", modelPrice{0.80, 4.00}},
	{"claude-3-5-sonnet", modelPrice{3.00, 15.00}},
}

// EstimateCost returns the estimated USD cost for a model call.
func EstimateCost(model string, tokensIn, tokensOut int) float64 {
	name := strings.ToLower(strings.TrimSpace(model))
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		name = name[idx+1:]
	}
	for _, entry := range modelPrices {
		if strings.HasPrefix(name, entry.prefix) {
			return (float64(tokensIn)/1_000_000)*entry.price.in + (float64(tokensOut)/1_000_000)*entry.price.out
		}
	}
	return 0
}
