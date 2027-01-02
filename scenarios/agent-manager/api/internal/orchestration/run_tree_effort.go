// This file reports additive active effort across a run tree and bounded time window.
package orchestration

import (
	"context"
	"errors"
	"time"

	"agent-manager/internal/outcomeledger"
	"github.com/google/uuid"
)

const maxRunTreeEffortWindow = 90 * 24 * time.Hour

// GetRunTreeEffortWindow returns additive active effort for each run and the
// hierarchy in [from,to). It reuses GetRunTree's exact run ledger read and
// 500-node bound. Wall time is intentionally not aggregated.
func (o *Orchestrator) GetRunTreeEffortWindow(ctx context.Context, id uuid.UUID, from, to time.Time) (*RunTree, error) {
	if err := validateRunTreeEffortWindow(from, to); err != nil {
		return nil, err
	}
	from, to = from.UTC(), to.UTC()
	tree, err := o.GetRunTree(ctx, id)
	if err != nil {
		return nil, err
	}
	reader, ok := o.runTreeFacts.(outcomeledger.HierarchyWindowReader)
	if ok {
		ids := make([]string, 0, tree.NodeCount)
		var collect func(*RunTreeNode)
		collect = func(node *RunTreeNode) {
			if node == nil || node.Run == nil {
				return
			}
			ids = append(ids, node.Run.ID.String())
			for _, child := range node.Children {
				collect(child)
			}
		}
		collect(tree.Root)
		reports, reportErr := reader.HierarchyReports(ctx, ids, from.UTC(), to.UTC())
		if reportErr != nil {
			markRunTreeReportsUnavailable(tree.Root)
		} else {
			var assign func(*RunTreeNode)
			assign = func(node *RunTreeNode) {
				if node == nil || node.Run == nil {
					return
				}
				node.usageReports = reports[node.Run.ID.String()]
				for _, child := range node.Children {
					assign(child)
				}
			}
			assign(tree.Root)
		}
	} else {
		markRunTreeReportsUnavailable(tree.Root)
	}
	return applyRunTreeEffortWindow(tree, from, to), nil
}

func markRunTreeReportsUnavailable(node *RunTreeNode) {
	if node == nil {
		return
	}
	node.usageReportsUnavailable = true
	for _, child := range node.Children {
		markRunTreeReportsUnavailable(child)
	}
}

func validateRunTreeEffortWindow(from, to time.Time) error {
	if from.IsZero() || to.IsZero() || !from.Before(to) {
		return errors.New("effort window must have from before to")
	}
	if to.Sub(from) > maxRunTreeEffortWindow {
		return errors.New("effort window cannot exceed 90 days")
	}
	return nil
}

func applyRunTreeEffortWindow(tree *RunTree, from, to time.Time) *RunTree {
	tree.EffortFrom, tree.EffortTo = &from, &to
	var observed int64
	known, complete := 0, true
	partialCoverage := false
	states := make(map[string]int)
	var visit func(*RunTreeNode)
	visit = func(node *RunTreeNode) {
		if node == nil {
			return
		}
		node.EffortFreshness = node.LedgerFreshness
		if node.usageReportsUnavailable {
			node.EffortFreshness = "unavailable"
		}
		states[node.EffortFreshness]++
		if !node.usageReportsUnavailable && node.LedgerFreshness == "fresh" && len(node.usageReports) >= 2 {
			if effort, ok := hierarchyActiveEffort(node.usageReports, from, to); ok {
				ms := effort.Milliseconds()
				node.EffortActiveMS = &ms
				observed += ms
				known++
				if node.MeasurementCoverage != "complete" {
					node.EffortCoverage = "partial"
					node.EffortReason = node.MeasurementReason
					if node.EffortReason == "" {
						node.EffortReason = "measurement_coverage_unknown"
					}
					complete = false
				} else {
					node.EffortCoverage = "complete"
				}
			}
		} else {
			complete = false
			node.EffortCoverage = "unknown"
			switch {
			case node.usageReportsUnavailable:
				node.EffortReason = "usage_reports_unavailable"
			case node.LedgerFreshness != "fresh":
				node.EffortReason = "ledger_" + node.LedgerFreshness
			case node.MeasurementCoverage == "partial":
				node.EffortCoverage = "partial"
				partialCoverage = true
				node.EffortReason = node.MeasurementReason
			case len(node.usageReports) == 0:
				node.EffortReason = "usage_reports_missing"
			default:
				node.EffortReason = "insufficient_usage_reports"
			}
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	visit(tree.Root)
	if tree.Truncated {
		complete = false
	}
	if known > 0 {
		tree.EffortActiveMS = &observed
		if complete {
			tree.EffortCoverage = "complete"
		} else {
			tree.EffortCoverage = "partial"
		}
	} else if tree.Truncated || partialCoverage {
		tree.EffortCoverage = "partial"
	} else {
		tree.EffortCoverage = "unknown"
	}
	tree.EffortFreshness = aggregateEffortFreshness(states)
	if tree.Truncated {
		tree.EffortReason = "tree_truncated"
	} else if known == 0 {
		tree.EffortReason = "no_measured_run_effort"
	} else if !complete {
		tree.EffortReason = "incomplete_hierarchy_coverage"
	}
	return tree
}

func hierarchyActiveEffort(reports []time.Time, from, to time.Time) (time.Duration, bool) {
	return outcomeledger.ActiveEffortBetween(reports, from, to)
}

func aggregateEffortFreshness(states map[string]int) string {
	count := 0
	for _, n := range states {
		count += n
	}
	if count == 0 {
		return "unavailable"
	}
	if states["unavailable"] > 0 || states["stale"] > 0 || states["missing"] > 0 {
		if states["fresh"] > 0 || states["unavailable"]+states["stale"]+states["missing"] < count {
			return "mixed"
		}
		if states["unavailable"] > 0 {
			return "unavailable"
		}
		if states["stale"] > 0 {
			return "stale"
		}
		return "missing"
	}
	return "fresh"
}
