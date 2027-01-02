package resources

// managedDataCheck says whether data that has its bootstrap marker can be
// served. It reads only.
type managedDataCheck func(marker string) error

var managedDataChecks = map[string]managedDataCheck{}

func registerManagedDataCheck(resource string, check managedDataCheck) {
	if _, exists := managedDataChecks[resource]; exists || resource == "" || check == nil {
		panic("managed data check requires one implementation per resource: " + resource)
	}
	managedDataChecks[resource] = check
}
