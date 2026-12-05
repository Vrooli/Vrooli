package planning

import (
	"fmt"
)

const generatedMealReason = "Ranked using the available planning evidence"

func Generate(in GenerateInput) Draft {
	result := Draft{
		Occurrences:      make([]Occurrence, 0, len(in.Slots)),
		Unresolved:       make([]Unresolved, 0),
		InputReferences:  append([]string{}, in.InputReferences...),
		Seed:             in.Seed,
		RunID:            fmt.Sprintf("seed-%d", in.Seed),
		ObjectiveVersion: ObjectiveVersion,
	}
	eligible := make([]Candidate, 0, len(in.Candidates))
	byID := map[string]Candidate{}
	for _, candidate := range in.Candidates {
		byID[candidate.ID] = candidate
		if candidate.Eligible && !candidate.NotSuggested {
			eligible = append(eligible, candidate)
		}
	}
	priorities := ObjectivePriorities{
		Default:   ObjectiveWeights{Cost: in.CostWeight, Effort: in.EffortWeight, Variety: in.RepetitionWeight},
		Temporary: in.TemporaryPriorities,
	}
	// An odd seed reverses the leading pair only when all ranking signals tie.
	reverseTie := in.Seed%2 != 0
	rankings := make(map[ObjectiveWeights][]ScoredCandidate)
	used := map[string]bool{}
	for _, slot := range in.Slots {
		if slot.Mode == "open" || slot.Mode == "social" {
			result.Occurrences = append(result.Occurrences, Occurrence{Date: slot.Date, SlotName: slot.SlotName, Mode: slot.Mode, Quantity: slot.Quantity, Reason: "Open slot remains user-controlled; no recipe was inferred"})
			continue
		}
		if slot.Locked || slot.RetainSelection {
			label := "Preserved your selected meal"
			if slot.Locked {
				label = "Preserved locked occurrence"
			}
			candidate, ok := byID[slot.RecipeID]
			if slot.RetainedEligible != nil {
				candidate.ID = slot.RecipeID
				candidate.Eligible = *slot.RetainedEligible
				ok = true
			}
			if !ok || !candidate.Eligible {
				name := ""
				if ok {
					name = candidate.Name
				}
				result.Occurrences = append(result.Occurrences, Occurrence{Date: slot.Date, SlotName: slot.SlotName, Mode: slot.Mode, Quantity: slot.Quantity, RecipeID: slot.RecipeID, RecipeName: name, Reason: label + ". Review eligibility before applying.", Locked: slot.Locked, UserSelected: slot.RetainSelection})
				code, message := "selected_recipe_ineligible", "Your selected meal is retained. Review current food rules and recipe evidence before applying."
				if slot.Locked {
					code, message = "locked_recipe_ineligible", "The locked meal is retained. Review current food rules and recipe evidence before applying."
				}
				result.Unresolved = append(result.Unresolved, Unresolved{Date: slot.Date, SlotName: slot.SlotName, Code: code, Message: message, CandidateIDs: []string{slot.RecipeID}})
				continue
			}
			result.Occurrences = append(result.Occurrences, Occurrence{Date: slot.Date, SlotName: slot.SlotName, Mode: slot.Mode, Quantity: slot.Quantity, RecipeID: candidate.ID, RecipeName: candidate.Name, Reason: label, Locked: slot.Locked, UserSelected: slot.RetainSelection})
			used[candidate.ID] = true
			continue
		}
		key := (Occurrence{Date: slot.Date, SlotName: slot.SlotName}).Key()
		weights := priorities.For(key)
		_, temporary := priorities.Temporary[key]
		ranked, ok := rankings[weights]
		if !ok {
			var err error
			ranked, err = RankCandidates(eligible, weights)
			if err != nil {
				return result
			}
			if len(ranked) > 1 && reverseTie && ranked[0].Score == ranked[1].Score && ranked[0].Candidate.PreferenceRank == ranked[1].Candidate.PreferenceRank {
				ranked[0], ranked[1] = ranked[1], ranked[0]
			}
			rankings[weights] = ranked
		}
		var chosen *Candidate
		var chosenScore float64
		var slotFit MealSlotAssessment
		matchedSlot := false
		for i := range ranked {
			candidate := &ranked[i].Candidate
			fit := AssessMealSlot(candidate.MealSlots, slot.SlotName)
			if !fit.Allowed {
				continue
			}
			matchedSlot = true
			if candidate.CooldownUntil != "" && slot.Date < candidate.CooldownUntil {
				continue
			}
			if temporary {
				score := ranked[i].Score
				if used[candidate.ID] {
					score += weights.repeatPenalty()
				}
				if chosen == nil || score < chosenScore || (score == chosenScore && candidate.PreferenceRank < chosen.PreferenceRank) {
					chosen, slotFit, chosenScore = candidate, fit, score
				}
			} else {
				if chosen == nil {
					chosen, slotFit = candidate, fit
				}
				if !used[candidate.ID] {
					chosen, slotFit = candidate, fit
					break
				}
			}
		}
		if chosen == nil {
			unresolved := Unresolved{Date: slot.Date, SlotName: slot.SlotName, Code: "no_eligible_meal", Message: "No eligible meal was found without relaxing required rules."}
			if matchedSlot {
				unresolved.Code = "meals_in_cooldown"
				unresolved.Message = "Eligible meals are on a rotation break for this date. Review meal preferences or choose a meal yourself."
			} else if len(eligible) > 0 {
				unresolved.Code = "no_meal_slot_match"
				unresolved.Message = fmt.Sprintf("No eligible saved meals are suggested for %s. Choose a meal yourself or add one to your collection.", slot.SlotName)
			}
			result.Unresolved = append(result.Unresolved, unresolved)
			continue
		}
		reason := generatedMealReason
		if temporary {
			reason += " · Temporary planning priorities"
		}
		if slotFit.Message != "" {
			reason = slotFit.Message + " " + reason
		}
		if chosen.PreferenceRank == RotationPreferenceRank {
			reason += " · Saved in your rotation"
		}
		result.Occurrences = append(result.Occurrences, Occurrence{Date: slot.Date, SlotName: slot.SlotName, Mode: slot.Mode, Quantity: slot.Quantity, RecipeID: chosen.ID, RecipeName: chosen.Name, Reason: reason, Locked: false})
		used[chosen.ID] = true
	}
	result.Evaluation = EvaluateGeneratedPlan(result, in.Candidates, priorities)
	return result
}

func EvaluateGeneratedPlan(draft Draft, candidates []Candidate, priorities ObjectivePriorities) PlanEvaluation {
	metrics := make(map[string]Losses, len(candidates))
	byID := make(map[string]Candidate, len(candidates))
	for _, candidate := range candidates {
		metrics[candidate.ID] = Losses{Cost: candidate.Cost, Effort: candidate.Effort, Repetition: candidate.Repetition}
		byID[candidate.ID] = candidate
	}
	evaluation, _ := evaluatePlan(draft, metrics, priorities)
	var missingCost, missingEffort bool
	for _, occurrence := range draft.Occurrences {
		candidate := byID[occurrence.RecipeID]
		weights := priorities.For(occurrence.Key())
		missingCost = missingCost || (candidate.CostUnknown && weights.Cost > 0)
		missingEffort = missingEffort || (candidate.EffortUnknown && weights.Effort > 0)
	}
	if missingCost {
		evaluation.Complete = false
		evaluation.EvidenceGaps = append(evaluation.EvidenceGaps, "Current comparable portion prices are missing for some meals.")
	}
	if missingEffort {
		evaluation.Complete = false
		evaluation.EvidenceGaps = append(evaluation.EvidenceGaps, "Active prep estimates are missing for some meals.")
	}
	return evaluation
}
