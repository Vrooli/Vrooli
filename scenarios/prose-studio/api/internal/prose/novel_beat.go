package prose

import "strings"

// normalizeNovelBeat enforces the final-line boundary for one beat. For the
// final beat it returns only the model's lead-in prose: any exact copy of the
// program-owned closing line is accepted only as a terminal duplicate and
// stripped, while the program appends the literal slot exactly once. It trims
// only an incomplete trailing fragment at a natural sentence boundary; it never
// cuts good prose to a word count.
func normalizeNovelBeat(raw string, contract novelContract, final bool) (string, string) {
	text, reason := novelBeatClean(raw)
	if reason != "" {
		return "", reason
	}
	if !final {
		text, reason = novelNormalizeNonFinalBeat(text, contract)
		if reason != "" {
			return "", reason
		}
		return text, ""
	}
	text, reason = novelNormalizeFinalDelimiter(text, contract)
	if reason != "" {
		return "", reason
	}
	text, reason = novelNormalizeFinalEnding(text, contract)
	if reason != "" {
		return "", reason
	}
	text, reason = novelNormalizeBeatTail(text)
	if reason != "" {
		return "", reason
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "was empty"
	}
	return text, ""
}

func novelBeatClean(raw string) (string, string) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", "was empty"
	}
	if strings.Contains(text, "```") {
		return "", "contained a code fence"
	}
	if novelHasMarkdownHeading(text) {
		return "", "contained a markdown heading"
	}
	text = novelCleanMarkdown(text)
	if strings.TrimSpace(text) == "" {
		return "", "was empty"
	}
	return text, ""
}

func novelNormalizeNonFinalBeat(text string, contract novelContract) (string, string) {
	if contract.ending != "" && strings.Contains(text, contract.ending) {
		return "", "included the fixed closing line before the final beat"
	}
	if strings.Contains(text, "[[END ") {
		return "", "included the transport delimiter before the final beat"
	}
	text, reason := novelNormalizeBeatTail(text)
	if reason != "" {
		return "", reason
	}
	return strings.TrimSpace(text), ""
}

func novelNormalizeFinalDelimiter(text string, contract novelContract) (string, string) {
	if contract.delimiter != "" {
		count := strings.Count(text, "[[END ")
		if count > 1 {
			return "", "included more than one transport delimiter"
		}
		if i := strings.Index(text, contract.delimiter); i >= 0 {
			before := strings.TrimSpace(text[:i])
			after := strings.TrimSpace(text[i+len(contract.delimiter):])
			if after != "" {
				return "", "continued after the transport delimiter"
			}
			text = before
		} else if count > 0 {
			return "", "used the wrong transport delimiter"
		}
	} else if strings.Contains(text, "[[END ") {
		return "", "included an unrequested transport delimiter"
	}
	return text, ""
}

func novelNormalizeFinalEnding(text string, contract novelContract) (string, string) {
	if contract.ending == "" {
		return text, ""
	}
	count := strings.Count(text, contract.ending)
	if count > 1 {
		return "", "repeated the fixed closing line"
	}
	if count == 1 {
		i := strings.Index(text, contract.ending)
		before := strings.TrimSpace(text[:i])
		after := strings.TrimSpace(text[i+len(contract.ending):])
		if after != "" {
			return "", "continued after the fixed closing line"
		}
		if before == "" {
			return "", "wrote only the fixed closing line with no lead-in"
		}
		if !novelEndsWithPunctuation(before) {
			return "", "merged the fixed closing line into another sentence"
		}
		text = before
	}
	return text, ""
}

func novelNormalizeBeatTail(text string) (string, string) {
	if reason := novelIncompleteTailReason(text); reason != "" {
		trimmed, ok := novelTrimToCompleteSentence(text)
		if !ok {
			return "", reason
		}
		return trimmed, ""
	}
	return text, ""
}
