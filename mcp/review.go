package mcp

import (
	"context"
	"fmt"
	"time"

	"github.com/doganarif/govisual/v3/review"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// WithReview enables verify_behavior for developer-provided, isolated
// scenarios on a local MCP endpoint. Disabled by WithAllowRemote.
func WithReview(s *review.Suite) Option { return func(c *config) { c.suite = s } }

type verification struct {
	Passed      bool            `json:"passed"`
	Exploratory bool            `json:"exploratory"`
	Report      string          `json:"report"`
	Runs        []review.Result `json:"runs,omitempty"`
}

func registerReview(srv *sdk.Server, cfg *config) {
	if cfg.suite == nil || cfg.allowRemote {
		return
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "verify_behavior",
		Description: "Run registered local test fixtures against isolated Go handlers. Omit variant/case to compare all, or select both for call details. Fault (500, 429, timeout, delay) is exploratory. Writes are simulated. Inspect passed and report before claiming success.",
	}, recorded(cfg, "verify_behavior", true, func(ctx context.Context, _ *sdk.CallToolRequest, q review.Query) (*sdk.CallToolResult, verification, error) {
		if len(q.Case) > 63 || len(q.Variant) > 63 || len(q.Fault) > 10 {
			return nil, verification{}, fmt.Errorf("invalid selector")
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		r, err := cfg.suite.Run(ctx, q)
		if err != nil {
			return nil, verification{}, err
		}
		v := verification{Passed: r.Passed(), Exploratory: q.Fault != "", Report: truncateField(r.Markdown(), maxReportBytes)}
		if len(r.Runs) == 1 {
			v.Runs = r.Runs
		}
		return nil, v, nil
	}))
}
