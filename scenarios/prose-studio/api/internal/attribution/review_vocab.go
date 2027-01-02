package attribution

import "strings"

var unitAliases = makeUnitAliases()
var directionWords = makeDirectionWords()

var degreeWords = map[string]bool{"degree": true, "degrees": true}
var degreeUnits = map[string]string{"celsius": "celsius", "c": "celsius", "fahrenheit": "fahrenheit", "f": "fahrenheit"}
var unitPrefixes = map[string]string{"square": "square-", "cubic": "cubic-"}

func makeUnitAliases() map[string]string {
	m := map[string]string{}
	add := func(canonical string, names ...string) {
		for _, name := range names {
			m[name] = canonical
		}
	}
	add("nanosecond", "ns", "nanosecond", "nanoseconds")
	add("microsecond", "us", "µs", "μs", "microsecond", "microseconds")
	add("millisecond", "ms", "millisecond", "milliseconds")
	add("second", "s", "sec", "secs", "second", "seconds")
	add("minute", "min", "mins", "minute", "minutes")
	add("hour", "h", "hr", "hrs", "hour", "hours")
	add("day", "d", "day", "days")
	add("week", "wk", "wks", "week", "weeks")
	add("month", "mo", "mos", "month", "months")
	add("year", "yr", "yrs", "year", "years")
	add("decade", "decade", "decades")
	add("millimeter", "mm", "millimeter", "millimeters", "millimetre", "millimetres")
	add("centimeter", "cm", "centimeter", "centimeters", "centimetre", "centimetres")
	add("meter", "m", "meter", "meters", "metre", "metres")
	add("kilometer", "km", "kilometer", "kilometers", "kilometre", "kilometres")
	add("micrometer", "μm", "µm", "micrometer", "micrometers", "micrometre", "micrometres")
	add("inch", "inch", "inches")
	add("foot", "ft", "foot", "feet")
	add("yard", "yd", "yard", "yards")
	add("mile", "mi", "mile", "miles")
	add("milligram", "mg", "milligram", "milligrams")
	add("gram", "g", "gram", "grams")
	add("kilogram", "kg", "kilogram", "kilograms")
	add("tonne", "t", "tonne", "tonnes", "ton", "tons")
	add("pound", "lb", "lbs", "pound", "pounds")
	add("ounce", "oz", "ounce", "ounces")
	add("milliliter", "ml", "milliliter", "milliliters", "millilitre", "millilitres")
	add("liter", "l", "liter", "liters", "litre", "litres")
	add("gallon", "gal", "gallon", "gallons")
	add("bit", "bit", "bits")
	add("byte", "byte", "bytes")
	add("kilobyte", "kb", "kilobyte", "kilobytes")
	add("megabyte", "mb", "megabyte", "megabytes")
	add("gigabyte", "gb", "gigabyte", "gigabytes")
	add("terabyte", "tb", "terabyte", "terabytes")
	add("kibibyte", "kib", "kibibyte", "kibibytes")
	add("mebibyte", "mib", "mebibyte", "mebibytes")
	add("gibibyte", "gib", "gibibyte", "gibibytes")
	add("tebibyte", "tib", "tebibyte", "tebibytes")
	add("percent", "%", "percent", "pct")
	add("percentage-point", "pp")
	add("celsius", "°c", "℃", "celsius")
	add("fahrenheit", "°f", "℉", "fahrenheit")
	add("kelvin", "kelvin")
	add("mile/hour", "mph")
	add("kilometer/hour", "kph", "kmh")
	return m
}

func makeDirectionWords() map[string]string {
	m := map[string]string{}
	add := func(canonical string, words ...string) {
		for _, word := range words {
			m[word] = canonical
		}
	}
	add("up", "rise", "rises", "rising", "rose", "risen", "raise", "raises", "raised", "raising",
		"increase", "increases", "increased", "increasing", "grow", "grows", "grew", "grown", "growing", "growth",
		"climb", "climbs", "climbed", "climbing", "surge", "surges", "surged", "surging", "gain", "gains", "gained", "gaining",
		"improve", "improves", "improved", "improving", "higher", "up", "upward", "upwards", "jump", "jumps", "jumped",
		"spike", "spikes", "spiked", "expand", "expands", "expanded", "expanding", "boost", "boosts", "boosted", "boosting")
	add("down", "fall", "falls", "falling", "fell", "fallen", "lower", "lowers", "lowered", "lowering",
		"decrease", "decreases", "decreased", "decreasing", "decline", "declines", "declined", "declining",
		"drop", "drops", "dropped", "dropping", "reduce", "reduces", "reduced", "reducing", "reduction",
		"shrink", "shrinks", "shrank", "shrinking", "dip", "dips", "dipped", "dipping", "slide", "slides", "slid", "sliding",
		"down", "downward", "downwards", "cut", "cuts")
	add("up", "↑")
	add("down", "↓")
	return m
}

func normalizeSymbols(text string) string {
	text = strings.ReplaceAll(text, "％", "%")
	text = strings.ReplaceAll(text, "٪", "%")
	text = strings.ReplaceAll(text, "−", "-")
	return text
}

func normalizeUnitToken(s string) string {
	s = strings.ReplaceAll(s, "µ", "μ")
	s = strings.ReplaceAll(s, " ", "")
	return strings.ToLower(s)
}
