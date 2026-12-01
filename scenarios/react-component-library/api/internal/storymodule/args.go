package storymodule

import (
	"regexp"
	"strings"
)

var (
	specimenArgsWordRE      = regexp.MustCompile(`\bargs\b`)
	specimenArgsMemberRE    = regexp.MustCompile(`^\s*\??\.\s*([A-Za-z_$][\w$]*)`)
	specimenArgsIndexRE     = regexp.MustCompile(`^\s*\??\.?\s*\[\s*["']([^"']+)["']\s*\]`)
	specimenArgsNestedRE    = regexp.MustCompile(`^\s*:\s*\{([^{}]*)\}`)
	specimenArgsAssignedRE  = regexp.MustCompile(`\{([^{}]*)\}\s*=\s*$`)
	specimenParamBindingRE  = regexp.MustCompile(`\(\s*\{[^{}]*$`)
	specimenArgsBindingTail = regexp.MustCompile(`^\s*[,}]`)
)

// ArgReads names the story args a specimen export reads. A specimen
// receives `{ args, environment, fixtures, log }`, so an arg only matters if the
// specimen (or a component of story.tsx it renders) reads it as `args.name`,
// `args["name"]` or a destructuring of `args`. all is true when it uses the args
// object whole (spread, passed on, assigned, used with a rest element), where
// nothing can be said about which names it reaches.
func (m Module) ArgReads(export string) (names map[string]bool, all bool) {
	names = map[string]bool{}
	source := StripComments(m.ReachableSource(export))
	addDestructured := func(list string) {
		for _, item := range strings.Split(list, ",") {
			item = strings.TrimSpace(item)
			switch {
			case item == "":
			case strings.HasPrefix(item, "..."):
				all = true
			default:
				name := strings.TrimSpace(strings.SplitN(strings.SplitN(item, ":", 2)[0], "=", 2)[0])
				names[name] = true
			}
		}
	}
	for _, location := range specimenArgsWordRE.FindAllStringIndex(source, -1) {
		before, after := source[:location[0]], source[location[1]:]
		switch {
		case specimenArgsMemberRE.MatchString(after):
			names[specimenArgsMemberRE.FindStringSubmatch(after)[1]] = true
		case specimenArgsIndexRE.MatchString(after):
			names[specimenArgsIndexRE.FindStringSubmatch(after)[1]] = true
		case specimenArgsNestedRE.MatchString(after):
			addDestructured(specimenArgsNestedRE.FindStringSubmatch(after)[1])
		case specimenArgsAssignedRE.MatchString(before) && !specimenArgsMemberRE.MatchString(after):
			addDestructured(specimenArgsAssignedRE.FindStringSubmatch(before)[1])
		case specimenArgsBindingTail.MatchString(after) && specimenParamBindingRE.MatchString(before):
			// `({ environment, args })`: the parameter binding, not a read.
		default:
			all = true
		}
	}
	return names, all
}
