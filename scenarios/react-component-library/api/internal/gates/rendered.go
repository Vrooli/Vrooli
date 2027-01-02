package gates

func ValidateRendered(scope Scope) (Result, error) {
	result, err := loadStoryEvidence(scope)
	if err != nil {
		return Result{}, err
	}
	return nonEmpty(result, "rendered"), nil
}
