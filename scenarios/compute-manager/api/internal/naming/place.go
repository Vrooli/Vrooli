package naming

import (
	"regexp"
	"strings"
)

// named is one place in English, Japanese and Arabic.
type named [3]string

var countries = map[string]named{
	"US": {"United States", "アメリカ", "الولايات المتحدة"},
	"CA": {"Canada", "カナダ", "كندا"},
	"DE": {"Germany", "ドイツ", "ألمانيا"},
	"FI": {"Finland", "フィンランド", "فنلندا"},
	"SG": {"Singapore", "シンガポール", "سنغافورة"},
	"NL": {"Netherlands", "オランダ", "هولندا"},
	"GB": {"United Kingdom", "イギリス", "المملكة المتحدة"},
	"IN": {"India", "インド", "الهند"},
	"AU": {"Australia", "オーストラリア", "أستراليا"},
	"FR": {"France", "フランス", "فرنسا"},
	"RO": {"Romania", "ルーマニア", "رومانيا"},
	"SE": {"Sweden", "スウェーデン", "السويد"},
	"NO": {"Norway", "ノルウェー", "النرويج"},
	"IS": {"Iceland", "アイスランド", "آيسلندا"},
	"CZ": {"Czechia", "チェコ", "التشيك"},
}

// states are those a region code names inside the United States.
var states = map[string]named{
	"CA": {"California", "カリフォルニア", "كاليفورنيا"},
	"DE": {"Delaware", "デラウェア", "ديلاوير"},
	"GA": {"Georgia", "ジョージア", "جورجيا"},
	"IL": {"Illinois", "イリノイ", "إلينوي"},
	"KS": {"Kansas", "カンザス", "كانساس"},
	"NC": {"North Carolina", "ノースカロライナ", "كارولاينا الشمالية"},
	"TX": {"Texas", "テキサス", "تكساس"},
	"WA": {"Washington", "ワシントン州", "ولاية واشنطن"},
}

type city struct {
	name    named
	country string
	// only is set where the provider has one site and numbers it anyway.
	only bool
}

// cities are keyed by the letters of a region code, as in "nbg1" and "nyc3".
var cities = map[string]city{
	"nbg": {named{"Nuremberg", "ニュルンベルク", "نورنبرغ"}, "DE", true},
	"fsn": {named{"Falkenstein", "ファルケンシュタイン", "فالكنشتاين"}, "DE", true},
	"hel": {named{"Helsinki", "ヘルシンキ", "هلسنكي"}, "FI", true},
	"ash": {named{"Ashburn", "アッシュバーン", "آشبرن"}, "US", true},
	"hil": {named{"Hillsboro", "ヒルズボロ", "هيلزبرو"}, "US", true},
	"sin": {countries["SG"], "SG", true},
	"nyc": {named{"New York", "ニューヨーク", "نيويورك"}, "US", false},
	"sfo": {named{"San Francisco", "サンフランシスコ", "سان فرانسيسكو"}, "US", false},
	"atl": {named{"Atlanta", "アトランタ", "أتلانتا"}, "US", false},
	"ams": {named{"Amsterdam", "アムステルダム", "أمستردام"}, "NL", false},
	"fra": {named{"Frankfurt", "フランクフルト", "فرانكفورت"}, "DE", false},
	"lon": {named{"London", "ロンドン", "لندن"}, "GB", false},
	"tor": {named{"Toronto", "トロント", "تورنتو"}, "CA", false},
	"blr": {named{"Bangalore", "バンガロール", "بنغالور"}, "IN", false},
	"syd": {named{"Sydney", "シドニー", "سيدني"}, "AU", false},
	"sgp": {countries["SG"], "SG", false},
}

var montreal = named{"Montreal", "モントリオール", "مونتريال"}

var (
	cityCode = regexp.MustCompile(`^([a-z]{3})(\d*)$`)
	// "EU-RO-1", "US-KS-2", "CA-MTL-1".
	centreCode = regexp.MustCompile(`^(EU|EUR|US|CA|AP|OC|SEA)-([A-Z]{2,3})-(\d+)$`)
	// "canada-1", "us-east-1".
	areaCode = regexp.MustCompile(`^(canada|us-east|us-central|us-west)-(\d+)$`)
)

// Place is where a region code stands. A code that is not in these tables keeps
// the name the provider gives it, and without one the code itself.
func (l Language) Place(code, raw string) string {
	at := func(n named) string { return n[l.words.column] }
	join := func(first, country, number string) string {
		if number != "" && number != "1" {
			first += " " + l.digitsIn(number)
		}
		if country == "" || country == first {
			return first
		}
		return first + l.words.separator + country
	}
	if found := cityCode.FindStringSubmatch(code); found != nil {
		if c, ok := cities[found[1]]; ok {
			number := found[2]
			if c.only {
				number = ""
			}
			return join(at(c.name), at(countries[c.country]), number)
		}
	}
	if found := centreCode.FindStringSubmatch(code); found != nil {
		area, site, number := found[1], found[2], found[3]
		switch {
		case area == "US":
			if state, ok := states[site]; ok {
				return join(at(state), at(countries["US"]), number)
			}
		case area == "CA" && site == "MTL":
			return join(at(montreal), at(countries["CA"]), number)
		default:
			if country, ok := countries[site]; ok {
				return join(at(country), "", number)
			}
		}
	}
	if found := areaCode.FindStringSubmatch(code); found != nil {
		country := countries["US"]
		if found[1] == "canada" {
			country = countries["CA"]
		}
		return join(at(country), "", found[2])
	}
	if raw = strings.TrimSpace(raw); raw != "" {
		return raw
	}
	return code
}

func (l Language) digitsIn(number string) string {
	if l.digits == nil {
		return number
	}
	return strings.Map(func(r rune) rune { return l.digits[r-'0'] }, number)
}
