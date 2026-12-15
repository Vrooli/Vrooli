package consumercontract

import "testing"

func TestLibraryReviewRequiresRuntimeLoad(t *testing.T) {
	const module = `"@vrooli/react-component-library/Button/2"`
	for source, want := range map[string]int{
		"import {type Props, type Variant as V} from " + module:                               0,
		"import {type Props, Button} from " + module:                                          1,
		"const actual = await importOriginal<typeof import(" + module + ")>()":                0,
		"vi.mock(" + module + ", () => ({}))":                                                 0,
		"import type { ButtonProps } from " + module:                                          0,
		"expect(source).toContain('import { Button } from " + module + "')":                   0,
		"const example = 'require(" + module + ")'":                                           0,
		"/*\nimport { Button } from " + module + "\n*/\nimport {\n  Button\n} from " + module: 4,
		"// import " + module + "\nimport * as UI from " + module:                             2,
		"import " + module:                                      1,
		"const ui = await import(" + module + ")":               1,
		"const ui = require(" + module + ")":                    1,
		"vi.mock(" + module + ")\nimport Button from " + module: 2,
	} {
		if got := testLibraryImportLine(source); got != want {
			t.Errorf("%q line %d, want %d", source, got, want)
		}
	}
}
