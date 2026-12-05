package planning

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
)

// PrepWorkload is a projection from the currently selected recipe revisions and
// kitchen. It is not part of saved plan state or a record of actual time.
type PrepWorkload struct {
	Days                  []PrepDay `json:"days"`
	ActiveMinutes         int       `json:"activeMinutes"`
	ElapsedMinutes        int       `json:"elapsedMinutes"`
	SeparateActiveMinutes int       `json:"separateActiveMinutes"`
	SavingsMinutes        int       `json:"savingsMinutes"`
	UnknownMeals          int       `json:"unknownMeals"`
}

type PrepDay struct {
	Date                  string     `json:"date"`
	ActiveMinutes         int        `json:"activeMinutes"`
	ElapsedMinutes        int        `json:"elapsedMinutes"`
	SeparateActiveMinutes int        `json:"separateActiveMinutes"`
	Meals                 []PrepMeal `json:"meals"`
	Tasks                 []PrepTask `json:"tasks,omitempty"`
}

type PrepMeal struct {
	SlotName          string     `json:"slotName"`
	RecipeName        string     `json:"recipeName"`
	RecipeID          string     `json:"recipeId"`
	Revision          int64      `json:"revision"`
	Portions          string     `json:"portions,omitempty"`
	HouseholdPortions string     `json:"householdPortions,omitempty"`
	BatchYield        string     `json:"batchYield,omitempty"`
	ServingUnit       string     `json:"servingUnit,omitempty"`
	MethodID          string     `json:"methodId,omitempty"`
	MethodName        string     `json:"methodName,omitempty"`
	PreparationMode   string     `json:"preparationMode,omitempty"`
	LeftoverFrom      *PrepSlot  `json:"leftoverFrom,omitempty"`
	LaterUses         []PrepSlot `json:"laterUses,omitempty"`
	ReuseOptions      []PrepSlot `json:"reuseOptions,omitempty"`
	Unknown           string     `json:"unknown,omitempty"`
}

type PrepSlot struct {
	Date     string `json:"date"`
	SlotName string `json:"slotName"`
}

type PrepTask struct {
	SlotName       string `json:"slotName"`
	Label          string `json:"label"`
	StartMinute    int    `json:"startMinute"`
	ActiveMinutes  int    `json:"activeMinutes"`
	PassiveMinutes int    `json:"passiveMinutes"`
}

const (
	// Allowance per cooking run. Reheating estimates include handling and
	// are counted as active when there is no evidence of unattended time.
	cleanupMinutes   = 2
	packMinutes      = 1
	maxEstimatedRuns = 32
)

type RecipeVersion struct {
	ID       string
	Revision int64
}

func (o Occurrence) RecipeVersion() RecipeVersion { return RecipeVersion{o.RecipeID, o.RecipeRevision} }

// PrepRecipe contains only methods that satisfy the active kitchen and rules.
type PrepRecipe struct {
	Recipe  recipe.Recipe
	Methods []recipe.Method
}

// SuggestLeftovers links repeats that fit one run of a compatible batch method.
func SuggestLeftovers(draft *Draft, existing []Occurrence, recipes map[RecipeVersion]PrepRecipe) {
	canonicalizeDraft(draft)
	type batch struct {
		source Occurrence
		yield  decimalx.Decimal
	}
	last := make(map[RecipeVersion]batch)
	yields, _ := BatchYields(existing)
	for i := range draft.Occurrences {
		meal := &draft.Occurrences[i]
		item := recipes[meal.RecipeVersion()]
		if meal.Locked || meal.WasSelected() || meal.LeftoverSource() != (MealSlotKey{}) {
			continue
		}
		amount, amountErr := positivePortions(meal.PrepQuantity())
		if amountErr != nil {
			continue
		}
		_, feedsAnotherMeal := yields[meal.Key()]
		if existing, ok := last[meal.RecipeVersion()]; ok && !feedsAnotherMeal && withinLeftoverWindow(existing.source.Date, meal.Date) {
			next, err := decimalx.Add(existing.yield, amount)
			if err == nil && item.BatchMethod(next) != nil {
				meal.LeftoverSourceDate, meal.LeftoverSourceSlot = existing.source.Date, existing.source.SlotName
				existing.yield = next
				last[meal.RecipeVersion()] = existing
				continue
			}
		}
		if existing, linked := yields[meal.Key()]; linked {
			amount = existing
		}
		last[meal.RecipeVersion()] = batch{source: *meal, yield: amount}
	}
}

func withinLeftoverWindow(source, meal string) bool {
	start, startErr := time.Parse(time.DateOnly, source)
	end, endErr := time.Parse(time.DateOnly, meal)
	return startErr == nil && endErr == nil && start.Before(end) && !end.After(start.AddDate(0, 0, LeftoverWindowDays))
}

func BuildPrepWorkload(occurrences []Occurrence, recipes map[RecipeVersion]PrepRecipe, devices []profile.KitchenDevice, from, to string) PrepWorkload {
	out := PrepWorkload{Days: []PrepDay{}}
	yields, err := BatchYields(occurrences)
	if err != nil {
		return out
	}
	uses := make(map[MealSlotKey][]PrepSlot)
	prior := make(map[RecipeVersion][]Occurrence)
	days := make(map[string]*PrepDay)
	dayTasks := make(map[string][]workTask)
	occurrences = slices.Clone(occurrences)
	slices.SortFunc(occurrences, func(a, b Occurrence) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.SlotName, b.SlotName))
	})
	for _, meal := range occurrences {
		if source := meal.LeftoverSource(); source != (MealSlotKey{}) {
			uses[source] = append(uses[source], PrepSlot{meal.Date, meal.Key().Slot})
		}
	}
	kitchen := equipmentResources(devices)
	for _, meal := range occurrences {
		if meal.RecipeID == "" {
			continue
		}
		item := recipes[meal.RecipeVersion()]
		source := meal.LeftoverSource()
		options := prior[meal.RecipeVersion()]
		if source == (MealSlotKey{}) {
			recent := slices.DeleteFunc(slices.Clone(options), func(previous Occurrence) bool {
				return previous.Date < meal.Date && !withinLeftoverWindow(previous.Date, meal.Date)
			})
			prior[meal.RecipeVersion()] = append(recent, meal)
		}
		if meal.Date < from || meal.Date > to {
			continue
		}
		day := days[meal.Date]
		if day == nil {
			day = &PrepDay{Date: meal.Date, Meals: []PrepMeal{}}
			days[meal.Date] = day
		}
		row := PrepMeal{SlotName: meal.Key().Slot, RecipeName: meal.RecipeName, RecipeID: meal.RecipeID, Revision: meal.RecipeRevision, Portions: meal.Quantity, HouseholdPortions: meal.HouseholdQuantity, ServingUnit: item.Recipe.ServingUnit, LaterUses: uses[meal.Key()]}
		if meal.RecipeRevision > 0 && !meal.Locked && len(row.LaterUses) == 0 {
			for _, candidate := range options {
				if withinLeftoverWindow(candidate.Date, meal.Date) {
					total, ok := yields[candidate.Key()]
					if !ok {
						total, _ = positivePortions(candidate.PrepQuantity())
					}
					if source != candidate.Key() {
						quantity, qtyErr := positivePortions(meal.PrepQuantity())
						if qtyErr != nil {
							continue
						}
						total, _ = decimalx.Add(total, quantity)
					}
					if item.BatchMethod(total) != nil {
						row.ReuseOptions = append(row.ReuseOptions, PrepSlot{candidate.Date, candidate.Key().Slot})
					}
				}
			}
		}
		if source != (MealSlotKey{}) {
			row.LeftoverFrom = &PrepSlot{source.Date, source.Slot}
		}
		target := meal.PrepQuantity()
		portion, _ := positivePortions(target)
		method := pickMethod(item.Methods, func(m recipe.Method) bool {
			return m.MaxBatchServings == "" || m.FitsOneRun(portion, item.Recipe.CanonicalYield)
		})
		if batch, ok := yields[meal.Key()]; ok {
			target, row.BatchYield = batch.String(), batch.String()
			method = item.BatchMethod(batch)
		} else if row.LeftoverFrom != nil {
			method = item.BatchMethod(yields[source])
		}
		if method != nil {
			row.MethodID, row.MethodName, row.PreparationMode = method.ID, method.Name, method.PreparationMode
		}
		baseline, problem := cookTasks(row.SlotName, item.Recipe, method, meal.PrepQuantity(), 0, true)
		if method == nil && (row.BatchYield != "" || row.LeftoverFrom != nil) {
			problem = "No compatible batch method can make the reserved portions in one run."
		}
		var tasks []workTask
		if problem == "" {
			if row.LeftoverFrom != nil {
				tasks = []workTask{{label: "Serve reserved portion", slot: row.SlotName, active: int(*method.ReheatMinutes)}}
				if *method.ReheatMinutes > 0 {
					tasks[0].label = "Reheat and serve reserved portion"
				}
			} else {
				tasks, problem = cookTasks(row.SlotName, item.Recipe, method, target, len(row.LaterUses), true)
			}
		}
		if problem != "" {
			row.Unknown = problem
			out.UnknownMeals++
		} else {
			for _, task := range baseline {
				day.SeparateActiveMinutes += task.active
			}
			appendTasks(dayTasks, day.Date, tasks)
		}
		day.Meals = append(day.Meals, row)
	}
	for _, day := range days {
		day.Tasks, day.ActiveMinutes, day.ElapsedMinutes = scheduleTasks(dayTasks[day.Date], kitchen)
		out.Days = append(out.Days, *day)
		out.ActiveMinutes += day.ActiveMinutes
		out.ElapsedMinutes += day.ElapsedMinutes
		out.SeparateActiveMinutes += day.SeparateActiveMinutes
	}
	slices.SortFunc(out.Days, func(a, b PrepDay) int { return cmp.Compare(a.Date, b.Date) })
	out.SavingsMinutes = out.SeparateActiveMinutes - out.ActiveMinutes
	return out
}

// BatchMethod selects a method that supports the full preparation in one run
// and documents how its reserved portions can be served later.
func (p PrepRecipe) BatchMethod(amount decimalx.Decimal) *recipe.Method {
	if _, err := positivePortions(p.Recipe.CanonicalYield); err != nil {
		return nil
	}
	return pickMethod(p.Methods, func(m recipe.Method) bool {
		return m.Batchable && m.ReheatMinutes != nil && *m.ReheatMinutes >= 0 &&
			m.FitsOneRun(amount, p.Recipe.CanonicalYield)
	})
}

func pickMethod(methods []recipe.Method, accepts func(recipe.Method) bool) *recipe.Method {
	var chosen *recipe.Method
	best := -1
	for i := range methods {
		m := &methods[i]
		if accepts != nil && !accepts(*m) {
			continue
		}
		score := methodActiveMinutes(*m)
		if chosen == nil || (score >= 0 && (best == -1 || score < best)) {
			chosen, best = m, score
		}
	}
	return chosen
}

func methodActiveMinutes(method recipe.Method) int {
	if len(method.Steps) == 0 {
		return -1
	}
	minutes := 0
	for _, step := range method.Steps {
		if step.ActiveMinutes == nil || step.PassiveMinutes == nil || *step.ActiveMinutes < 0 || *step.PassiveMinutes < 0 {
			return -1
		}
		minutes += int(*step.ActiveMinutes)
	}
	return minutes
}

// ActivePrepMinutes returns the shortest documented active time across the
// methods that meet the current kitchen and household rules.
func (p PrepRecipe) ActivePrepMinutes() (int, bool) {
	method := pickMethod(p.Methods, nil)
	if method == nil {
		return 0, false
	}
	minutes := methodActiveMinutes(*method)
	if minutes < 0 {
		return 0, false
	}
	return minutes, true
}

type workTask struct {
	label, slot     string
	active, passive int
	requires        []string
	dependencies    []int
}

// RecipeMethodTiming runs the shared scheduler for the recipe's stated
// yield without Week's added packing and cleanup tasks.
func RecipeMethodTiming(item recipe.Recipe, method recipe.Method, devices []profile.KitchenDevice) (active, elapsed int, known bool) {
	tasks, problem := cookTasks("", item, &method, item.CanonicalYield, 0, false)
	if problem != "" {
		return 0, 0, false
	}
	_, active, elapsed = scheduleTasks(tasks, equipmentResources(devices))
	return active, elapsed, true
}

func cookTasks(slot string, item recipe.Recipe, method *recipe.Method, target string, leftoverUses int, includeCleanup bool) ([]workTask, string) {
	if method == nil {
		return nil, "No compatible method with the saved kitchen equipment and rules."
	}
	if len(method.Steps) == 0 {
		return nil, "This method has no timed steps."
	}
	amount, amountErr := positivePortions(target)
	yield, yieldErr := positivePortions(item.CanonicalYield)
	if amountErr != nil || yieldErr != nil {
		return nil, "Recipe yield or planned portions are missing."
	}
	if method.MaxBatchServings != "" {
		var capacityErr error
		yield, capacityErr = positivePortions(method.MaxBatchServings)
		if capacityErr != nil {
			return nil, "This yield needs a capacity review."
		}
	}
	ratio, _ := decimalx.Div(amount, yield)
	runCount, _ := decimalx.Ceil(ratio)
	runs, err := strconv.Atoi(runCount.String())
	if err != nil || runs < 1 || runs > maxEstimatedRuns {
		return nil, "This yield needs a capacity review."
	}
	var tasks []workTask
	for run := 0; run < runs; run++ {
		byID := make(map[string]int, len(method.Steps))
		produced := make(map[string]int)
		first := len(tasks)
		for _, step := range method.Steps {
			if step.ActiveMinutes == nil || step.PassiveMinutes == nil || *step.ActiveMinutes < 0 || *step.PassiveMinutes < 0 {
				return nil, "This method has missing step durations."
			}
			label := step.Title
			if label == "" {
				label = step.Instruction
			}
			if runs > 1 {
				label = fmt.Sprintf("%s · run %d", label, run+1)
			}
			task := workTask{label: label, slot: slot, active: int(*step.ActiveMinutes), passive: int(*step.PassiveMinutes), requires: step.Equipment}
			if len(task.requires) == 0 && task.passive > 0 {
				task.requires = slices.Concat(method.RequiredAppliances, method.RequiredDeviceFunctions, method.RequiredCookware)
			}
			for _, dependency := range step.DependsOn {
				if index, ok := byID[dependency]; ok {
					task.dependencies = append(task.dependencies, index)
				}
			}
			for _, input := range step.Inputs {
				if index, ok := produced[input]; ok && !slices.Contains(task.dependencies, index) {
					task.dependencies = append(task.dependencies, index)
				}
			}
			idx := len(tasks)
			byID[step.ID] = idx
			for _, component := range step.Outputs {
				produced[component] = idx
			}
			tasks = append(tasks, task)
		}
		dependencies := make([]int, 0, len(method.Steps))
		for index := first; index < len(tasks); index++ {
			dependencies = append(dependencies, index)
		}
		if leftoverUses > 0 && run == runs-1 {
			allSteps := make([]int, len(tasks))
			for index := range allSteps {
				allSteps[index] = index
			}
			dependencies = append(dependencies, len(tasks))
			tasks = append(tasks, workTask{label: "Portion and label leftovers", slot: slot, active: leftoverUses * packMinutes, dependencies: allSteps})
		}
		cleanup := cleanupMinutes
		if method.PreparationMode == "ready_to_eat" {
			cleanup = 0
		}
		if includeCleanup && cleanup > 0 {
			tasks = append(tasks, workTask{label: "Clean up", slot: slot, active: cleanup, dependencies: dependencies})
		}
	}
	return tasks, ""
}

func appendTasks(days map[string][]workTask, date string, tasks []workTask) {
	offset := len(days[date])
	for i := range tasks {
		for j := range tasks[i].dependencies {
			tasks[i].dependencies[j] += offset
		}
	}
	days[date] = append(days[date], tasks...)
}

func (p PrepWorkload) FilterDays(dates map[string]bool) PrepWorkload {
	out := PrepWorkload{Days: []PrepDay{}}
	for _, day := range p.Days {
		if !dates[day.Date] {
			continue
		}
		out.Days = append(out.Days, day)
		out.ActiveMinutes += day.ActiveMinutes
		out.ElapsedMinutes += day.ElapsedMinutes
		out.SeparateActiveMinutes += day.SeparateActiveMinutes
		for _, meal := range day.Meals {
			if meal.Unknown != "" {
				out.UnknownMeals++
			}
		}
	}
	out.SavingsMinutes = out.SeparateActiveMinutes - out.ActiveMinutes
	return out
}
