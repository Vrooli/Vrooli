// Package designvalue compares authored CSS tokens with browser-computed values.
package designvalue

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	numericDesignValue = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)(px|rem|em)?$`)
	rgbDesignValue     = regexp.MustCompile(`^rgba?\((.+)\)$`)
)

// Normalize returns a comparison key. Fully transparent paint has no visible
// color. Preserve nonzero alpha so a translucent fill never matches opaque ink.
func Normalize(value string) (string, bool) {
	value = strings.Join(strings.Fields(strings.ToLower(value)), " ")
	if value == "" || value == "transparent" || value == "normal" || value == "auto" {
		return "", false
	}
	if strings.HasPrefix(value, "#") {
		if len(value) == 4 {
			return "#" + string([]byte{value[1], value[1], value[2], value[2], value[3], value[3]}), true
		}
		return value, true
	}
	if raw, ok := strings.CutPrefix(value, "color(srgb "); ok && strings.HasSuffix(raw, ")") {
		return srgb(value, strings.TrimSuffix(raw, ")"))
	}
	if match := rgbDesignValue.FindStringSubmatch(value); len(match) == 2 {
		parts := strings.Fields(strings.NewReplacer(",", " ", "/", " ").Replace(match[1]))
		if len(parts) >= 3 {
			channels := make([]int, 3)
			valid := true
			for i := 0; i < 3; i++ {
				part := strings.TrimSuffix(parts[i], "%")
				channel, err := strconv.ParseFloat(part, 64)
				if err != nil {
					valid = false
					break
				}
				if strings.HasSuffix(parts[i], "%") {
					channel *= 2.55
				}
				channels[i] = int(channel + 0.5)
			}
			if valid {
				normalized := fmt.Sprintf("#%02x%02x%02x", channels[0], channels[1], channels[2])
				// Alpha changes the rendered color. A fully transparent color paints
				// nothing and must not be reported as an opaque token mismatch;
				// partially transparent colors remain distinct from opaque tokens.
				if len(parts) >= 4 {
					alphaText := strings.TrimSuffix(parts[3], "%")
					alpha, err := strconv.ParseFloat(alphaText, 64)
					if err == nil {
						if strings.HasSuffix(parts[3], "%") {
							alpha /= 100
						}
						if alpha <= 0 {
							return "", false
						}
						if alpha < 1 {
							return fmt.Sprintf("%s@%.3f", normalized, alpha), true
						}
					}
				}
				return normalized, true
			}
		}
	}
	match := numericDesignValue.FindStringSubmatch(value)
	if len(match) == 0 {
		return value, true
	}
	n, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return "", false
	}
	switch match[2] {
	case "rem", "em":
		n *= 16
	}
	return fmt.Sprintf("%.3fpx", n), true
}

// CSS color(srgb) uses unit channels. Only collapse values representable as
// eight-bit colors within the precision of browser serialization.
func srgb(original, raw string) (string, bool) {
	parts := strings.Fields(strings.ReplaceAll(raw, "/", " "))
	if len(parts) != 3 && len(parts) != 4 {
		return original, true
	}
	for i := 0; i < 3; i++ {
		n, err := strconv.ParseFloat(parts[i], 64)
		if err != nil || math.IsNaN(n) || n < 0 || n > 1 || math.Abs(n*255-math.Round(n*255)) > 0.0002 {
			return original, true
		}
		parts[i] = strconv.Itoa(int(math.Round(n * 255)))
	}
	return Normalize("rgb(" + strings.Join(parts, " ") + ")")
}
