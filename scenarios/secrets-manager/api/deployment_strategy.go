package main

import (
	"encoding/json"
	"slices"
	"strings"
)

var handlingStrategies = [...]string{"strip", "generate", "prompt", "delegate"}

var handlingStrategySQLValues = "('" + strings.Join(handlingStrategies[:], "', '") + "')"

func validHandlingStrategy(strategy string) bool {
	return slices.Contains(handlingStrategies[:], strategy)
}

func strategyJSON(value map[string]any) (any, error) {
	if value == nil {
		return nil, nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return string(data), nil
}

// Both the effective strategies API and the bundle manifest use this join
// and projection. Bind the tier first and the scenario second.
const effectiveStrategyJoin = `
	FROM resource_secrets rs
	LEFT JOIN secret_deployment_strategies sds
		ON sds.resource_secret_id = rs.id AND sds.tier = $1
	LEFT JOIN scenario_secret_strategy_overrides sso
		ON sso.resource_secret_id = rs.id AND sso.tier = $1 AND sso.scenario_name = $2`

// The column order matches the effective strategy scan in both readers.
const unspecifiedDeploymentStrategy = "unspecified"

var resolvedStrategyFields = [...]struct {
	name, missingSQL string
}{
	{"handling_strategy", "'" + unspecifiedDeploymentStrategy + "'"},
	{"fallback_strategy", "''"},
	{"requires_user_input", "false"},
	{"prompt_label", "''"},
	{"prompt_description", "''"},
}

// Structured values use the same inheritance rule without a scalar fallback.
var structuredStrategyFields = [...]string{"generator_template", "bundle_hints"}

var (
	strategyFields, strategyAssignments, overrideStrategyColumns = strategyColumnLists()
	effectiveStrategyColumns                                     = strategyProjection()
	manifestStrategyColumns                                      = effectiveStrategyColumns + ", " + strings.Join(structuredStrategyProjection(), ", ")
	strategyChanges                                              = strategyChangeProjection()
)

func strategyColumnLists() (fields, conflictAssignments, overrideFields string) {
	names := make([]string, 0, len(resolvedStrategyFields)+len(structuredStrategyFields))
	for _, field := range resolvedStrategyFields {
		names = append(names, field.name)
	}
	names = append(names, structuredStrategyFields[:]...)
	assignments := make([]string, len(names))
	overrideColumns := make([]string, len(names))
	for i, name := range names {
		assignments[i] = name + " = EXCLUDED." + name
		overrideColumns[i] = "sso." + name
	}
	return strings.Join(names, ", "), strings.Join(assignments, ", "), strings.Join(overrideColumns, ", ")
}

func inheritedStrategyColumn(name string) string {
	return "COALESCE(sso." + name + ", sds." + name + ")"
}

func strategyProjection() string {
	var columns [len(resolvedStrategyFields)]string
	for i, field := range resolvedStrategyFields {
		value := inheritedStrategyColumn(field.name)
		if field.name == "handling_strategy" {
			columns[i] = "CASE WHEN " + value + " IN " + handlingStrategySQLValues + " THEN " + value + " ELSE " + field.missingSQL + " END"
			continue
		}
		columns[i] = "COALESCE(" + value + ", " + field.missingSQL + ")"
	}
	return strings.Join(columns[:], ", ")
}

func structuredStrategyProjection() []string {
	columns := make([]string, len(structuredStrategyFields))
	for i, name := range structuredStrategyFields {
		columns[i] = inheritedStrategyColumn(name)
	}
	return columns
}

func strategyChangeProjection() string {
	var columns [len(resolvedStrategyFields)]string
	for i, field := range resolvedStrategyFields {
		override := "sso." + field.name
		columns[i] = override + " IS NOT NULL AND " + override + " IS DISTINCT FROM sds." + field.name
	}
	return strings.Join(columns[:], ", ")
}
