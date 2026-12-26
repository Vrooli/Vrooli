package naming

import "math"

type words struct {
	cores                           func(value float64, written string) string
	gigabytes, terabytes, megabytes string
	separator                       string
	// isolate keeps a name in Latin letters from swapping places with the
	// number after it in a right-to-left line.
	isolate func(string) string
	// column picks this language in the tables of places.
	column int
}

func asIs(name string) string { return name }

var english = words{
	cores: func(value float64, written string) string {
		if value == 1 {
			return written + " core"
		}
		return written + " cores"
	},
	gigabytes: "GB", terabytes: "TB", megabytes: "MB", separator: ", ", isolate: asIs, column: 0,
}

var japanese = words{
	cores:     func(_ float64, written string) string { return written + "コア" },
	gigabytes: "GB", terabytes: "TB", megabytes: "MB", separator: "、", isolate: asIs, column: 1,
}

var arabic = words{
	cores: func(value float64, written string) string {
		switch rest := math.Mod(value, 100); {
		case value == 1:
			return "نواة واحدة"
		case value == 2:
			return "نواتان"
		case rest >= 3 && rest <= 10:
			return written + " أنوية"
		}
		return written + " نواة"
	},
	gigabytes: "غ.ب", terabytes: "ت.ب", megabytes: "م.ب", separator: "، ",
	isolate: func(name string) string { return "\u2068" + name + "\u2069" }, column: 2,
}
