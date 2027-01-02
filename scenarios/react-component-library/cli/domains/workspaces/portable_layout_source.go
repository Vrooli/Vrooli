package workspaces

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	regionSourceIdentifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)
	regionSourceSlotID     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	regionSourceCSSName    = regexp.MustCompile(`^(--[A-Za-z0-9_-]{1,64}|[a-z][A-Za-z0-9]*(?:-[A-Za-z0-9]+)*)$`)
	unsafeRegionCSSValue   = regexp.MustCompile(`(?i)(url\s*\(|expression\s*\(|javascript:|[<>;{}])`)
)

type regionSourceNode struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Props    map[string]any     `json:"props"`
	Children []regionSourceNode `json:"children"`
}

type regionSourceOrigin struct {
	WorkspaceID string
	PageID      string
	DisplayID   string
	StateID     string
	Revision    int32
}

// generateWorkspaceRegionSource lowers the RCL workspace's declarative layout
// nodes into readable React source. Dynamic product behavior stays in named
// ReactNode slots owned by the receiving scenario. Interactive controls become
// disabled visual fallbacks and named slots; executable styles and images are
// refused until the target has an explicit media contract for them.
func generateWorkspaceRegionSource(raw string, origin regionSourceOrigin, regionID, componentName string, themeJSON ...string) ([]byte, error) {
	if strings.TrimSpace(origin.WorkspaceID) == "" || strings.TrimSpace(origin.PageID) == "" || strings.TrimSpace(origin.DisplayID) == "" || strings.TrimSpace(origin.StateID) == "" || origin.Revision < 1 {
		return nil, errors.New("source workspace, page, display, state identity and revision are required")
	}
	if !regionSourceSlotID.MatchString(regionID) {
		return nil, fmt.Errorf("region id %q must use lowercase letters, digits and hyphens", regionID)
	}
	if !regionSourceIdentifier.MatchString(componentName) {
		return nil, fmt.Errorf("component name %q is not a valid TypeScript identifier", componentName)
	}
	root, err := decodeRegionSourceNode(raw)
	if err != nil {
		return nil, err
	}
	slots := map[string]bool{}
	nodeCount := 0
	if err := validateRegionSourceNode(root, 0, &nodeCount, slots); err != nil {
		return nil, err
	}
	if nodeCount > 512 {
		return nil, errors.New("layout exceeds 512 nodes")
	}
	if len(slots) == 0 {
		return nil, errors.New("region layout must declare at least one named behavior slot")
	}
	palette := parseRegionPalette(firstString(themeJSON))
	children, err := lowerRegionSourceNode(root, "slots", regionID, palette)
	if err != nil {
		return nil, err
	}
	slotIDs := make([]string, 0, len(slots))
	for id := range slots {
		slotIDs = append(slotIDs, id)
	}
	sort.Strings(slotIDs)

	var source strings.Builder
	fmt.Fprintf(&source, "/**\n * Generated from RCL workspace %s page %s display %s state %s revision %d.\n * Update through RCL; behavior remains owned by the receiver's named slots.\n */\n", tsString(origin.WorkspaceID), tsString(origin.PageID), tsString(origin.DisplayID), tsString(origin.StateID), origin.Revision)
	source.WriteString("import type { CSSProperties, ReactNode } from 'react';\n\n")
	fmt.Fprintf(&source, "export const %sSource = { schema: 'rcl.workspace-region-source/v1', workspaceId: %s, pageId: %s, displayId: %s, stateId: %s, revision: %d, regionId: %s } as const;\n\n", componentName, tsString(origin.WorkspaceID), tsString(origin.PageID), tsString(origin.DisplayID), tsString(origin.StateID), origin.Revision, tsString(regionID))
	fmt.Fprintf(&source, "export type %sSlots = {\n", componentName)
	for _, id := range slotIDs {
		fmt.Fprintf(&source, "  %s?: ReactNode;\n", tsString(id))
	}
	source.WriteString("};\n\n")
	fmt.Fprintf(&source, "export function %s({ slots }: { slots: %sSlots }) {\n", componentName, componentName)
	fmt.Fprintf(&source, "  return (\n    <section data-rcl-region=%s data-rcl-region-version=\"1\" className=\"rcl-workspace-region\" style={{ display: 'grid', gap: %s, minWidth: 0 }}>\n      %s\n    </section>\n  );\n}\n\nexport default %s;\n", tsString(regionID), tsString(regionDimension(regionID, "gap", "var(--space-xs, 12px)")), children, componentName)
	return []byte(source.String()), nil
}

func decodeRegionSourceNode(raw string) (regionSourceNode, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return regionSourceNode{}, fmt.Errorf("decode workspace layout JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != nil && !errors.Is(err, io.EOF) {
		return regionSourceNode{}, fmt.Errorf("workspace layout JSON has trailing data: %w", err)
	} else if err == nil {
		return regionSourceNode{}, errors.New("workspace layout JSON contains trailing values")
	}
	object, ok := value.(map[string]any)
	if ok {
		if nested, found := object["spec"]; found {
			value = nested
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return regionSourceNode{}, fmt.Errorf("encode workspace layout node: %w", err)
	}
	var root regionSourceNode
	if err := json.Unmarshal(encoded, &root); err != nil {
		return regionSourceNode{}, fmt.Errorf("decode workspace layout node: %w", err)
	}
	return root, nil
}

func validateRegionSourceNode(node regionSourceNode, depth int, count *int, slots map[string]bool) error {
	if depth > 64 {
		return errors.New("layout exceeds 64 nested levels")
	}
	*count++
	if *count > 512 {
		return errors.New("layout exceeds 512 nodes")
	}
	if strings.TrimSpace(node.ID) == "" {
		return errors.New("layout node id is required")
	}
	switch node.Type {
	case "page", "stack", "row", "grid", "surface", "card", "text", "divider", "spacer", "slot", "button", "input":
	default:
		return fmt.Errorf("layout node %q uses unsupported source type %q; media and unknown nodes need an explicit export adapter", node.ID, node.Type)
	}
	if node.Type == "slot" || node.Type == "button" || node.Type == "input" {
		slotID := node.ID
		if node.Type != "slot" {
			slotID = regionBehaviorSlotID(node.ID)
			if err := validateRegionSourceControl(node); err != nil {
				return err
			}
		}
		if !regionSourceSlotID.MatchString(slotID) {
			return fmt.Errorf("slot id %q must use lowercase letters, digits and hyphens", slotID)
		}
		if slots[slotID] {
			return fmt.Errorf("layout repeats or collides with behavior slot id %q", slotID)
		}
		slots[slotID] = true
	}
	for _, child := range node.Children {
		if err := validateRegionSourceNode(child, depth+1, count, slots); err != nil {
			return err
		}
	}
	return nil
}

func lowerRegionSourceNode(node regionSourceNode, slotsName, regionID string, palette map[string]string) (string, error) {
	children := make([]string, 0, len(node.Children))
	for _, child := range node.Children {
		lowered, err := lowerRegionSourceNode(child, slotsName, regionID, palette)
		if err != nil {
			return "", err
		}
		children = append(children, lowered)
	}
	childMarkup := strings.Join(children, "\n")
	id := tsString(node.ID)
	style, err := regionNodeStyle(node, regionID, palette)
	if err != nil {
		return "", fmt.Errorf("layout node %q: %w", node.ID, err)
	}
	styleAttr := ""
	if len(style) > 0 {
		encoded, _ := json.Marshal(style)
		styleAttr = " style={" + string(encoded) + " as CSSProperties}"
	}
	indentChild := ""
	if childMarkup != "" {
		indentChild = "\n" + indentSource(childMarkup, 4) + "\n  "
	}
	switch node.Type {
	case "slot":
		return fmt.Sprintf("<div data-rcl-node=%s data-rcl-slot=%s className=\"rcl-workspace-slot\"%s>{%s[%s] ?? <>%s</>}</div>", id, id, styleAttr, slotsName, tsString(node.ID), childMarkup), nil
	case "button":
		return lowerRegionSourceButton(node, slotsName, styleAttr, childMarkup), nil
	case "input":
		return lowerRegionSourceInput(node, slotsName, styleAttr)
	case "text":
		text, _ := node.Props["text"].(string)
		tag := "p"
		if node.Props["variant"] == "heading" || node.Props["variant"] == "title" {
			tag = "h2"
		}
		return fmt.Sprintf("<%s data-rcl-node=%s className=\"rcl-workspace-text\"%s>%s%s</%s>", tag, id, styleAttr, tsString(text), indentChild, tag), nil
	case "divider":
		return fmt.Sprintf("<hr data-rcl-node=%s%s />", id, styleAttr), nil
	case "spacer":
		return fmt.Sprintf("<div data-rcl-node=%s aria-hidden=\"true\"%s />", id, styleAttr), nil
	case "page", "stack", "row", "grid", "surface", "card":
		className := "rcl-workspace-" + node.Type
		return fmt.Sprintf("<div data-rcl-node=%s className=%s%s>%s</div>", id, tsString(className), styleAttr, indentChild), nil
	default:
		return "", fmt.Errorf("unsupported layout type %q", node.Type)
	}
}

type regionSourceOption struct {
	Value    string `json:"value"`
	Label    string `json:"label"`
	Disabled bool   `json:"disabled"`
}

var (
	regionRadioGroupID = regexp.MustCompile(`^html-import-radio-[0-9]+$`)
	regionRadioValueID = regexp.MustCompile(`^radio-option-[0-9-]+$`)
	regionSelectValue  = regexp.MustCompile(`^option-[0-9]+$`)
)

func regionBehaviorSlotID(nodeID string) string {
	digest := sha256.Sum256([]byte(nodeID))
	var slug strings.Builder
	lastDash := true
	for _, char := range strings.ToLower(nodeID) {
		if char >= 'a' && char <= 'z' || char >= '0' && char <= '9' {
			if slug.Len() >= 32 {
				break
			}
			slug.WriteRune(char)
			lastDash = false
		} else if !lastDash && slug.Len() < 32 {
			slug.WriteByte('-')
			lastDash = true
		}
	}
	name := strings.Trim(slug.String(), "-")
	if name == "" {
		name = "field"
	}
	return fmt.Sprintf("control-%s-%x", name, digest[:6])
}

func validateRegionSourceControl(node regionSourceNode) error {
	if node.Type == "button" {
		if text, ok := node.Props["text"]; ok {
			if _, ok := text.(string); !ok {
				return fmt.Errorf("button node %q text must be a string", node.ID)
			}
		}
		if pressed, ok := node.Props["pressed"]; ok {
			if _, ok := pressed.(bool); !ok {
				return fmt.Errorf("button node %q pressed state must be boolean", node.ID)
			}
		}
		return nil
	}
	if typeValue, exists := node.Props["type"]; exists {
		if _, ok := typeValue.(string); !ok {
			return fmt.Errorf("input node %q type must be a string", node.ID)
		}
	}
	typeName := regionSourceControlType(node)
	if !oneOf(typeName, "text", "email", "number", "search", "tel", "url", "textarea", "select", "checkbox", "radio") {
		return fmt.Errorf("input node %q has unsupported control type %q", node.ID, typeName)
	}
	for _, key := range []string{"ariaLabel", "placeholder"} {
		if value, ok := node.Props[key]; ok {
			text, ok := value.(string)
			if !ok || len(text) > 512 {
				return fmt.Errorf("input node %q %s must be a string of at most 512 bytes", node.ID, key)
			}
		}
	}
	for _, key := range []string{"required", "disabled"} {
		if value, ok := node.Props[key]; ok {
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("input node %q %s must be boolean", node.ID, key)
			}
		}
	}
	switch typeName {
	case "textarea":
		if value, ok := node.Props["rows"]; ok {
			rows, valid := numericStyleValue(value)
			if !valid || rows < 1 || rows > 40 || rows != float64(int(rows)) {
				return fmt.Errorf("textarea node %q rows must be an integer from 1 to 40", node.ID)
			}
		}
	case "select":
		options, err := regionSourceSelectOptions(node)
		if err != nil {
			return err
		}
		if len(options) == 0 {
			return fmt.Errorf("select node %q needs at least one valid option", node.ID)
		}
	case "radio":
		group, _ := node.Props["radioGroup"].(string)
		value, _ := node.Props["radioValue"].(string)
		if !regionRadioGroupID.MatchString(group) || !regionRadioValueID.MatchString(value) {
			return fmt.Errorf("radio node %q must use generated group and option identities", node.ID)
		}
	}
	return nil
}

func regionSourceControlType(node regionSourceNode) string {
	typeName, ok := node.Props["type"].(string)
	if !ok || strings.TrimSpace(typeName) == "" {
		return "text"
	}
	return strings.ToLower(strings.TrimSpace(typeName))
}

func regionSourceSelectOptions(node regionSourceNode) ([]regionSourceOption, error) {
	raw, ok := node.Props["optionsJson"].(string)
	if !ok || len(raw) > 256<<10 {
		return nil, fmt.Errorf("select node %q options must be bounded JSON", node.ID)
	}
	var options []regionSourceOption
	if err := json.Unmarshal([]byte(raw), &options); err != nil {
		return nil, fmt.Errorf("select node %q options are invalid: %w", node.ID, err)
	}
	if len(options) > 2000 {
		return nil, fmt.Errorf("select node %q exceeds the 2000-option export limit", node.ID)
	}
	seen := map[string]bool{}
	for _, option := range options {
		if !regionSelectValue.MatchString(option.Value) || len(option.Label) > 512 || seen[option.Value] {
			return nil, fmt.Errorf("select node %q contains an invalid or duplicate receiver-local option", node.ID)
		}
		seen[option.Value] = true
	}
	return options, nil
}

func lowerRegionSourceButton(node regionSourceNode, slotsName, styleAttr, childMarkup string) string {
	slotID := regionBehaviorSlotID(node.ID)
	text, _ := node.Props["text"].(string)
	pressed, hasPressed := node.Props["pressed"].(bool)
	pressedAttr := ""
	if hasPressed {
		pressedAttr = fmt.Sprintf(" aria-pressed=%s", tsString(strconv.FormatBool(pressed)))
	}
	content := ""
	if text != "" {
		content = "{" + tsString(text) + "}"
	}
	if childMarkup != "" {
		content += "\n" + indentSource(childMarkup, 6) + "\n    "
	}
	fallback := fmt.Sprintf("<button type=\"button\" disabled%s%s>%s</button>", pressedAttr, styleAttr, content)
	return lowerRegionSourceControlSlot(node.ID, slotID, slotsName, styleAttr, fallback)
}

func lowerRegionSourceInput(node regionSourceNode, slotsName, styleAttr string) (string, error) {
	if err := validateRegionSourceControl(node); err != nil {
		return "", err
	}
	typeName := regionSourceControlType(node)
	label, _ := node.Props["ariaLabel"].(string)
	if label == "" {
		label = map[string]string{"checkbox": "Checkbox", "radio": "Option", "select": "Choose an option", "textarea": "Text area"}[typeName]
		if label == "" {
			label = "Field"
		}
	}
	placeholder, _ := node.Props["placeholder"].(string)
	required := node.Props["required"] == true
	attrs := ""
	if required {
		attrs += " required"
	}
	var fallback string
	switch typeName {
	case "checkbox", "radio":
		controlAttrs := " disabled"
		if required {
			controlAttrs += " required"
		}
		if typeName == "radio" {
			group, _ := node.Props["radioGroup"].(string)
			value, _ := node.Props["radioValue"].(string)
			controlAttrs += " name=" + tsString(group) + " value=" + tsString(value)
		}
		fallback = fmt.Sprintf("<label className=\"rcl-workspace-choice\"%s><input type=%s%s /><span>%s</span></label>", styleAttr, tsString(typeName), controlAttrs, tsString(label))
	case "textarea":
		rows := ""
		if value, ok := node.Props["rows"]; ok {
			rows = fmt.Sprintf(" rows={%d}", int(sourceNumber(value, 0)))
		}
		placeholderAttr := ""
		if placeholder != "" {
			placeholderAttr = " placeholder=" + tsString(placeholder)
		}
		fallback = fmt.Sprintf("<textarea aria-label=%s%s%s%s disabled%s />", tsString(label), placeholderAttr, rows, attrs, styleAttr)
	case "select":
		options, _ := regionSourceSelectOptions(node)
		optionMarkup := make([]string, 0, len(options)+1)
		defaultValue := ""
		if placeholder != "" {
			optionMarkup = append(optionMarkup, fmt.Sprintf("<option value=\"\" disabled>{%s}</option>", tsString(placeholder)))
		}
		for _, option := range options {
			optionAttrs := " value=" + tsString(option.Value)
			if option.Disabled {
				optionAttrs += " disabled"
			} else if defaultValue == "" && placeholder == "" {
				defaultValue = option.Value
			}
			optionMarkup = append(optionMarkup, fmt.Sprintf("<option%s>{%s}</option>", optionAttrs, tsString(option.Label)))
		}
		fallback = fmt.Sprintf("<select aria-label=%s defaultValue=%s%s disabled%s>%s</select>", tsString(label), tsString(defaultValue), attrs, styleAttr, strings.Join(optionMarkup, ""))
	default:
		inputType := typeName
		inputAttrs := fmt.Sprintf("type=%s aria-label=%s", tsString(inputType), tsString(label))
		if placeholder != "" {
			inputAttrs += " placeholder=" + tsString(placeholder)
		}
		fallback = fmt.Sprintf("<input %s%s disabled%s />", inputAttrs, attrs, styleAttr)
	}
	slotID := regionBehaviorSlotID(node.ID)
	return lowerRegionSourceControlSlot(node.ID, slotID, slotsName, styleAttr, fallback), nil
}

func lowerRegionSourceControlSlot(nodeID, slotID, slotsName, styleAttr, fallback string) string {
	provided := fmt.Sprintf("%s[%s]", slotsName, tsString(slotID))
	if styleAttr != "" {
		provided = fmt.Sprintf("<div className=\"rcl-workspace-control-content\"%s>{%s[%s]}</div>", styleAttr, slotsName, tsString(slotID))
	}
	return fmt.Sprintf("<div data-rcl-node=%s data-rcl-slot=%s className=\"rcl-workspace-control\">{%s[%s] != null ? %s : %s}</div>", tsString(nodeID), tsString(slotID), slotsName, tsString(slotID), provided, fallback)
}

func regionNodeStyle(node regionSourceNode, regionID string, palette map[string]string) (map[string]any, error) {
	style := map[string]any{}
	for _, property := range []string{"gap", "pad", "h", "radius", "cols"} {
		if value, ok := node.Props[property]; ok {
			px, valid := numericStyleValue(value)
			if !valid || px < 0 || px > 10000 {
				return nil, fmt.Errorf("dimension %q must be a number from 0 to 10000", property)
			}
		}
	}
	switch node.Type {
	case "page", "stack":
		style["display"] = "flex"
		style["flexDirection"] = "column"
	case "row":
		style["display"] = "flex"
		style["flexWrap"] = "wrap"
	case "grid":
		style["display"] = "grid"
		columns := sourceNumber(node.Props["cols"], 2)
		style["gridTemplateColumns"] = regionDimension(regionID, "node-"+node.ID+"-columns", "repeat("+strconv.Itoa(max(1, min(12, int(columns))))+", minmax(0, 1fr))")
	case "surface", "card":
		style["display"] = "grid"
		style["gap"] = sourceDimension(regionID, node.ID, "gap", sourceNumber(node.Props["gap"], 12))
		style["padding"] = sourceDimension(regionID, node.ID, "padding", sourceNumber(node.Props["pad"], 16))
		style["borderRadius"] = sourceRadius(regionID, node.ID, sourceNumber(node.Props["radius"], 12))
		style["background"] = regionColor(regionID, node.ID, "background", "surface", palette["surface"], "#ffffff")
		style["color"] = regionColor(regionID, node.ID, "color", "foreground", palette["ink"], "#0f172a")
		style["position"] = "relative"
		style["overflow"] = "hidden"
		style["backgroundImage"] = "none"
		style["border"] = "none"
		style["boxShadow"] = "none"
		if node.Props["bg"] == "surfaceAlt" {
			style["background"] = regionColor(regionID, node.ID, "background", "surface-muted", palette["surfaceAlt"], "#f1f5f9")
		} else if node.Props["bg"] == "accent" {
			style["background"] = regionColor(regionID, node.ID, "background", "primary", palette["accent"], "#2563eb")
			style["color"] = regionColor(regionID, node.ID, "color", "primary-foreground", palette["accentInk"], "#ffffff")
		}
	}
	if node.Type != "divider" && node.Type != "spacer" {
		if gap, ok := node.Props["gap"]; ok {
			style["gap"] = sourceDimension(regionID, node.ID, "gap", sourceNumber(gap, 12))
		}
		if pad, ok := node.Props["pad"]; ok {
			style["padding"] = sourceDimension(regionID, node.ID, "padding", sourceNumber(pad, 16))
		}
		if height, ok := node.Props["h"]; ok {
			style["minHeight"] = sourceDimension(regionID, node.ID, "min-height", sourceNumber(height, 0))
		}
		if node.Props["grow"] == true {
			style["flexGrow"] = 1
		}
		if align, ok := node.Props["align"].(string); ok {
			if node.Type == "text" {
				if !oneOf(align, "start", "center", "end", "left", "right", "justify") {
					return nil, fmt.Errorf("text alignment %q is unsupported", align)
				}
				style["textAlign"] = align
			} else {
				if !oneOf(align, "start", "center", "end", "stretch", "baseline", "flex-start", "flex-end") {
					return nil, fmt.Errorf("alignment %q is unsupported", align)
				}
				style["alignItems"] = map[string]string{"start": "flex-start", "end": "flex-end"}[align]
				if style["alignItems"] == "" {
					style["alignItems"] = align
				}
			}
		}
		if justify, ok := node.Props["justify"].(string); ok {
			if !oneOf(justify, "start", "center", "end", "flex-start", "flex-end", "between", "around", "evenly") {
				return nil, fmt.Errorf("justification %q is unsupported", justify)
			}
			style["justifyContent"] = map[string]string{
				"start": "flex-start", "center": "center", "end": "flex-end", "flex-start": "flex-start", "flex-end": "flex-end",
				"between": "space-between", "around": "space-around", "evenly": "space-evenly",
			}[justify]
		}
	}
	if node.Type == "row" && node.Props["wrap"] == true {
		style["flexWrap"] = "wrap"
	}
	if node.Type == "spacer" {
		style["blockSize"] = sourceDimension(regionID, node.ID, "block-size", sourceNumber(node.Props["h"], 16))
		style["flexShrink"] = 0
	}
	source, _ := node.Props["sourceStyle"].(string)
	if strings.TrimSpace(source) == "" {
		source, _ = node.Props["css"].(string)
	}
	if strings.TrimSpace(source) != "" {
		var imported map[string]any
		if err := json.Unmarshal([]byte(source), &imported); err != nil {
			return nil, errors.New("sourceStyle or css must contain a JSON object")
		}
		for name, value := range imported {
			if !regionSourceCSSName.MatchString(name) || !safeRegionStyleValue(value) {
				return nil, fmt.Errorf("sourceStyle property %q is not a safe CSS value", name)
			}
			style[regionSourceCSSProperty(name)] = value
		}
	}
	for property, value := range style {
		px, ok := numericStyleValue(value)
		if !ok {
			continue
		}
		key := map[string]string{"gap": "gap", "padding": "padding", "minHeight": "min-height", "blockSize": "block-size", "borderRadius": "radius"}[property]
		if key == "" {
			continue
		}
		if key == "radius" {
			style[property] = sourceRadius(regionID, node.ID, px)
		} else {
			style[property] = sourceDimension(regionID, node.ID, key, px)
		}
	}
	for name, value := range style {
		if name == "color" || name == "background" || strings.HasSuffix(name, "Color") {
			if text, ok := value.(string); ok && !safeColorStyleValue(text) {
				return nil, fmt.Errorf("style property %q uses an unsupported color value", name)
			}
		}
		if !safeRegionStyleValue(value) {
			return nil, fmt.Errorf("style property %q is not a safe CSS value", name)
		}
	}
	return style, nil
}

func regionSourceCSSProperty(property string) string {
	if strings.HasPrefix(property, "--") || !strings.Contains(property, "-") {
		return property
	}
	var result strings.Builder
	capitalizeNext := false
	for _, char := range property {
		if char == '-' {
			capitalizeNext = true
			continue
		}
		if capitalizeNext {
			if char >= 'a' && char <= 'z' {
				char -= 'a' - 'A'
			}
			capitalizeNext = false
		}
		result.WriteRune(char)
	}
	return result.String()
}

func numericStyleValue(value any) (float64, bool) {
	switch number := value.(type) {
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	case float64:
		return number, true
	case int:
		return float64(number), true
	default:
		return 0, false
	}
}

func safeColorStyleValue(value string) bool {
	value = strings.TrimSpace(value)
	if validRegionColor(value) {
		return true
	}
	return strings.HasPrefix(value, "var(--") && strings.HasSuffix(value, ")")
}

func sourceDimension(regionID, nodeID, property string, px float64) string {
	fallback := strconv.FormatFloat(px, 'f', -1, 64) + "px"
	token := spacingToken(px)
	if token != "" {
		fallback = "var(" + token + ", " + fallback + ")"
	}
	return regionDimension(regionID, "node-"+nodeID+"-"+property, fallback)
}

func sourceRadius(regionID, nodeID string, px float64) string {
	fallback := strconv.FormatFloat(px, 'f', -1, 64) + "px"
	token := map[float64]string{6: "--radius-control", 8: "--radius-panel", 16: "--radius-overlay", 9999: "--radius-pill"}[px]
	if token != "" {
		fallback = "var(" + token + ", " + fallback + ")"
	}
	return regionDimension(regionID, "node-"+nodeID+"-radius", fallback)
}

func spacingToken(px float64) string {
	return map[float64]string{4: "--space-3xs", 8: "--space-2xs", 12: "--space-xs", 16: "--space-sm", 24: "--space-md", 32: "--space-lg", 40: "--space-xl", 48: "--space-2xl"}[px]
}

func regionDimension(regionID, key, fallback string) string {
	return "var(--rcl-region-" + cssTokenPart(regionID) + "-" + cssTokenPart(key) + ", " + fallback + ")"
}

func regionColor(regionID, nodeID, property, semantic, preview, fallback string) string {
	if !validRegionColor(preview) {
		preview = fallback
	}
	inner := "var(--color-" + semantic + ", " + preview + ")"
	return "var(--rcl-region-" + cssTokenPart(regionID) + "-node-" + cssTokenPart(nodeID) + "-" + property + ", " + inner + ")"
}

func parseRegionPalette(raw string) map[string]string {
	out := map[string]string{}
	var root map[string]any
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &root) != nil {
		return out
	}
	values, _ := root["tokens"].(map[string]any)
	if values == nil {
		values = root
	}
	for _, key := range []string{"surface", "surfaceAlt", "accent", "ink", "accentInk"} {
		if value, ok := values[key].(string); ok && validRegionColor(value) {
			out[key] = value
		}
	}
	return out
}

func validRegionColor(value string) bool {
	value = strings.TrimSpace(value)
	return regexp.MustCompile(`(?i)^#(?:[0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$`).MatchString(value) || regexp.MustCompile(`(?i)^(?:rgb|rgba|hsl|hsla)\([0-9.,%\s+-]+\)$`).MatchString(value)
}

func cssTokenPart(value string) string {
	return value
}

func firstString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}

func sourceNumber(value any, fallback float64) float64 {
	switch value := value.(type) {
	case json.Number:
		if parsed, err := value.Float64(); err == nil && parsed >= 0 && parsed <= 10000 {
			return parsed
		}
	case float64:
		if value >= 0 && value <= 10000 {
			return value
		}
	}
	return fallback
}

func safeRegionStyleValue(value any) bool {
	switch value := value.(type) {
	case string:
		return len(value) <= 160 && !unsafeRegionCSSValue.MatchString(value)
	case json.Number:
		return true
	case float64:
		return value >= -10000 && value <= 10000
	case int:
		return value >= -10000 && value <= 10000
	default:
		return false
	}
}

func indentSource(source string, spaces int) string {
	prefix := strings.Repeat(" ", spaces)
	lines := strings.Split(source, "\n")
	for index := range lines {
		lines[index] = prefix + lines[index]
	}
	return strings.Join(lines, "\n")
}

func tsString(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
