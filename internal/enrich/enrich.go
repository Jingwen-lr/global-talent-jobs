// Package enrich derives structured fields from a raw posting. Pure functions:
// no I/O, no LLM. Unknown is always better than wrong.
package enrich

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

type Fields struct {
	Country, City  *string
	WorkMode       string
	RoleFamily     string
	HireType       string
	YoeMin, YoeMax *int32
	Salary         *model.Salary
	GroupKey       string
}

func Enrich(employerID int64, j model.RawJob) Fields {
	country, city := Location(j.Location, j.CountryHint)
	f := Fields{
		WorkMode:   WorkMode(j.Title+" | "+j.Location, j.WorkModeHint),
		RoleFamily: RoleFamily(j.Title),
		HireType:   HireType(j.Title, j.Description),
		Salary:     j.Salary,
		GroupKey:   GroupKey(employerID, j.Title, country),
	}
	if country != "" {
		f.Country = &country
	}
	if city != "" {
		f.City = &city
	}
	f.YoeMin, f.YoeMax = YearsOfExperience(j.Title, j.Description)
	if f.Salary == nil {
		f.Salary = ParseSalary(j.Description, country)
	}
	return f
}

// ---- location ----

var (
	// Codes that are both a US state / CA province and an ISO country code
	// (DE=Germany, IN=India, IL=Israel, NL=Netherlands, ...). They only count
	// as US/CA when a known city or an explicit country name corroborates.
	ambiguousUS = map[string]bool{"AL": true, "AR": true, "AZ": true, "CO": true, "DE": true, "GA": true, "ID": true, "IL": true, "IN": true, "KY": true, "LA": true, "MA": true, "MD": true, "ME": true, "MN": true, "MO": true, "MS": true, "MT": true, "NE": true, "PA": true, "SC": true, "SD": true, "TN": true, "VA": true}
	ambiguousCA = map[string]bool{"NL": true, "PE": true, "SK": true, "NU": true}
	usStateRE   = regexp.MustCompile(`,\s*(AL|AK|AZ|AR|CA|CO|CT|DE|FL|GA|HI|ID|IL|IN|IA|KS|KY|LA|ME|MD|MA|MI|MN|MS|MO|MT|NE|NV|NH|NJ|NM|NY|NC|ND|OH|OK|OR|PA|RI|SC|SD|TN|TX|UT|VT|VA|WA|WV|WI|WY|DC)\b`)
	caProvRE    = regexp.MustCompile(`,\s*(ON|BC|QC|AB|MB|NS|NB|NL|PE|SK|NU)\b`)
	usWordRE    = regexp.MustCompile(`(?i)\b(united states|usa)\b|\bu\.s\.`)
	usCodeRE    = regexp.MustCompile(`(?:^|[\s(-])US(?:$|[\s),/-])`) // case-sensitive: "join us" must not match; "US-Remote" must
	usPrefixRE  = regexp.MustCompile(`^(?:US|USA)-`)                 // "US-Remote", "USA-NYC", "US-SF-HQ"
	usAbbrRE    = regexp.MustCompile(`\b(?:SF|NYC|SEA)\b`)           // case-sensitive tokens, never substrings
	caWordRE    = regexp.MustCompile(`(?i)\bcanada\b`)
	cnWordRE    = regexp.MustCompile(`(?i)\bchina\b|\bprc\b|中国`)
	// Full state / province names. "Georgia" is left out: it is also a country.
	usStateNameRE = regexp.MustCompile(`(?i)\b(alabama|alaska|arizona|arkansas|california|colorado|connecticut|delaware|florida|hawaii|idaho|illinois|indiana|iowa|kansas|kentucky|louisiana|maine|maryland|massachusetts|michigan|minnesota|mississippi|missouri|montana|nebraska|nevada|new hampshire|new jersey|new mexico|new york|north carolina|north dakota|ohio|oklahoma|oregon|pennsylvania|rhode island|south carolina|south dakota|tennessee|texas|utah|vermont|virginia|washington|west virginia|wisconsin|wyoming|district of columbia)\b`)
	caProvNameRE  = regexp.MustCompile(`(?i)\b(ontario|british columbia|quebec|québec|alberta|manitoba|nova scotia|new brunswick|saskatchewan|newfoundland)\b`)
	citySepRE     = regexp.MustCompile(`\s*[,/|·(（]\s*|\s+-\s+`)
	countryMap    = map[string]string{
		"united states": "US", "united states of america": "US", "usa": "US", "us": "US",
		"canada": "CA", "ca": "CA",
		"china": "CN", "cn": "CN", "中国": "CN",
	}
	// countryNames maps full country names that ATS hints carry (e.g. Ashby's
	// addressCountry) to ISO alpha-2, so non-target countries are stored as
	// codes rather than dropped. Hints only: raw location text is not scanned
	// for these ("New Mexico", "Georgia" would be wrong).
	countryNames = map[string]string{
		"germany": "DE", "united kingdom": "GB", "uk": "GB", "england": "GB", "scotland": "GB", "ireland": "IE",
		"france": "FR", "netherlands": "NL", "the netherlands": "NL", "spain": "ES", "italy": "IT", "portugal": "PT",
		"poland": "PL", "sweden": "SE", "switzerland": "CH", "austria": "AT", "belgium": "BE", "denmark": "DK",
		"norway": "NO", "finland": "FI", "czech republic": "CZ", "czechia": "CZ", "romania": "RO", "hungary": "HU",
		"greece": "GR", "estonia": "EE", "lithuania": "LT", "latvia": "LV", "luxembourg": "LU", "ukraine": "UA",
		"serbia": "RS", "bulgaria": "BG", "croatia": "HR", "turkey": "TR", "türkiye": "TR", "israel": "IL",
		"united arab emirates": "AE", "uae": "AE", "saudi arabia": "SA", "egypt": "EG", "south africa": "ZA",
		"nigeria": "NG", "kenya": "KE", "india": "IN", "pakistan": "PK", "japan": "JP", "south korea": "KR",
		"korea": "KR", "republic of korea": "KR", "singapore": "SG", "hong kong": "HK", "taiwan": "TW",
		"philippines": "PH", "vietnam": "VN", "indonesia": "ID", "malaysia": "MY", "thailand": "TH",
		"australia": "AU", "new zealand": "NZ", "brazil": "BR", "mexico": "MX", "argentina": "AR",
		"colombia": "CO", "chile": "CL", "peru": "PE", "uruguay": "UY", "costa rica": "CR",
	}
	// cityStates share their name with their country and are valid cities.
	cityStates = map[string]bool{"singapore": true, "hong kong": true, "luxembourg": true, "monaco": true}
	usCities   = []string{"san francisco", "new york", "seattle", "austin", "boston", "chicago", "los angeles", "mountain view", "palo alto", "menlo park", "sunnyvale", "san jose", "redmond", "denver", "atlanta", "washington"}
	caCities   = []string{"toronto", "vancouver", "montreal", "montréal", "ottawa", "calgary", "waterloo", "edmonton"}
	cnCities   = []string{"beijing", "shanghai", "shenzhen", "hangzhou", "guangzhou", "chengdu", "nanjing", "wuhan", "北京", "上海", "深圳", "杭州", "广州", "成都", "南京", "武汉", "西安", "苏州"}
	notCity    = map[string]bool{"remote": true, "远程": true, "hybrid": true, "united states": true, "usa": true, "us": true, "canada": true, "china": true, "中国": true, "anywhere": true}
)

// Location returns an ISO alpha-2 country (or "") and a city (or "").
//
// Explicit country words decide first; when a string names several target
// countries ("US / Canada", "Remote in the US, Canada") the first one
// mentioned wins. Then state/province codes and names, then known cities.
func Location(raw, countryHint string) (country, city string) {
	country = normCountry(countryHint)
	lower := strings.ToLower(raw)
	if country == "" {
		switch {
		case firstCountryWord(raw) != "":
			country = firstCountryWord(raw)
		case usPrefixRE.MatchString(raw):
			country = "US"
		case containsAny(lower, caCities) && hasSuffixCode(usStateRE, raw, "CA"):
			country = "CA" // "Toronto, CA": CA is Canada here, not California
		case suffixCode(caProvRE, ambiguousCA, raw):
			country = "CA"
		case suffixCode(usStateRE, ambiguousUS, raw):
			country = "US"
		case usStateNameRE.MatchString(raw): // before provinces: "Ontario, California"
			country = "US"
		case caProvNameRE.MatchString(raw):
			country = "CA"
		case containsAny(lower, cnCities):
			country = "CN"
		case containsAny(lower, caCities):
			country = "CA"
		case containsAny(lower, usCities), usAbbrRE.MatchString(raw):
			country = "US"
		}
	}
	rest := usPrefixRE.ReplaceAllString(raw, "")
	first := strings.TrimSpace(citySepRE.Split(rest, 2)[0])
	if rest != raw { // "US-SF-HQ": the city is the first dash-separated part
		first = strings.TrimSpace(strings.SplitN(first, "-", 2)[0])
	}
	if first != "" && !notCity[strings.ToLower(first)] && (normCountry(first) == "" || cityStates[strings.ToLower(first)]) {
		city = first
	}
	return country, city
}

// firstCountryWord returns the target country whose explicit name or code
// occurs earliest in raw, or "".
func firstCountryWord(raw string) string {
	best, bestAt := "", len(raw)+1
	for _, c := range []struct {
		code string
		res  []*regexp.Regexp
	}{
		{"CN", []*regexp.Regexp{cnWordRE}},
		{"CA", []*regexp.Regexp{caWordRE}},
		{"US", []*regexp.Regexp{usWordRE, usCodeRE}},
	} {
		for _, re := range c.res {
			if loc := re.FindStringIndex(raw); loc != nil && loc[0] < bestAt {
				best, bestAt = c.code, loc[0]
			}
		}
	}
	return best
}

// hasSuffixCode reports whether re matches code as a ", XX" suffix in raw.
func hasSuffixCode(re *regexp.Regexp, raw, code string) bool {
	for _, m := range re.FindAllStringSubmatch(raw, -1) {
		if m[1] == code {
			return true
		}
	}
	return false
}

// suffixCode reports whether raw ends a segment with an unambiguous state or
// province code matched by re.
func suffixCode(re *regexp.Regexp, ambiguous map[string]bool, raw string) bool {
	for _, m := range re.FindAllStringSubmatch(raw, -1) {
		if !ambiguous[m[1]] {
			return true
		}
	}
	return false
}

func normCountry(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 2 && strings.ToUpper(s) == s {
		return s // already ISO alpha-2
	}
	l := strings.ToLower(s)
	if c, ok := countryMap[l]; ok {
		return c
	}
	return countryNames[l]
}

func containsAny(s string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

// ---- work mode ----

var onsiteRE = regexp.MustCompile(`\bon-?site\b|\bon site\b|\bin[- ]office\b|现场办公`)

// WorkMode reads remote/hybrid/onsite from the hint, else from explicit words
// in raw (callers pass title and location). No evidence means "unknown".
func WorkMode(raw, hint string) string {
	if hint == "remote" || hint == "hybrid" || hint == "onsite" {
		return hint
	}
	l := strings.ToLower(raw)
	switch {
	case strings.Contains(l, "hybrid") || strings.Contains(l, "混合"):
		return "hybrid"
	case strings.Contains(l, "remote") || strings.Contains(l, "远程"):
		return "remote"
	case onsiteRE.MatchString(l):
		return "onsite"
	default:
		return "unknown"
	}
}

// ---- role family ----

var (
	otherRE = regexp.MustCompile(`(?i)\b(manager|recruit\w*|sales|marketing|designer|account executive|counsel|legal|support specialist)\b|产品经理|销售|市场|设计师|招聘`)
	// Non-software "engineer" titles: the qualifier comes before "engineer".
	nonSWEEngRE = regexp.MustCompile(`(?i)\b(it|support|help ?desk|mechanical|electrical|data cent(?:er|re)|hardware test)\b[^,|(/]*\bengineer`)
	aiRE        = regexp.MustCompile(`(?i)\b(machine learning|ml|ai|llm|deep learning|nlp|computer vision|applied scientist|research scientist|genai|generative)\b|算法|机器学习|大模型|人工智能|深度学习`)
	dsRE        = regexp.MustCompile(`(?i)data scien|data analyst|\banalytics\b|statistician|quantitative analyst|decision scien|数据分析|数据科学|商业分析`)
	sweRE       = regexp.MustCompile(`(?i)software|engineer|developer|\bsre\b|devops|back-?end|front-?end|full[ -]?stack|programmer|开发|工程师|后端|前端|测试`)
)

func RoleFamily(title string) string {
	switch {
	case otherRE.MatchString(title), nonSWEEngRE.MatchString(title):
		return "other"
	case aiRE.MatchString(title):
		return "ai"
	case dsRE.MatchString(title):
		return "ds"
	case sweRE.MatchString(title):
		return "swe"
	default:
		return "other"
	}
}

// ---- hire type ----

var (
	internRE      = regexp.MustCompile(`(?i)\bintern(ship)?\b|\bco-?op\b|实习`)
	newGradTitle  = regexp.MustCompile(`(?i)new grad|new graduate|university grad|recent grad|\bcampus\b|entry[- ]level|early career|校招|校园招聘|应届|毕业生`)
	newGradDescRE = regexp.MustCompile(`(?i)\bnew grads?\b|new graduates?|校招|应届`)
	// Titles whose description must never make them new_grad: senior roles and
	// roles that talk about new grads without being one (recruiters, sales).
	noDescNewGrad = regexp.MustCompile(`(?i)\b(senior|sr\.?|staff|lead|principal|manager|director|head|vp|recruit\w*|sales|account executive|representative)\b|高级|资深|专家|经理|总监|招聘`)
	negationRE    = regexp.MustCompile(`(?i)\b(not|no|nor|never|don'?t|do not|doesn'?t|does not|isn'?t|is not|aren'?t|are not|won'?t|cannot|can'?t|excluding|exclude[sd]?|except|ineligible)\b|不接受|不招|非应届|谢绝`)
	sentenceEndRE = regexp.MustCompile(`[.!?;。！？；\n]`)
)

// negationWindow is how far before a new-grad mention a negation still counts.
const negationWindow = 60

func HireType(title, desc string) string {
	switch {
	case internRE.MatchString(title):
		return "intern"
	case newGradTitle.MatchString(title):
		return "new_grad"
	case !noDescNewGrad.MatchString(title) && affirmedNewGrad(desc):
		return "new_grad"
	default:
		return "experienced"
	}
}

// affirmedNewGrad reports whether desc mentions new grads at least once
// without a negation in the preceding negationWindow bytes or later in the
// same sentence ("if you are a new grad, please do not apply").
func affirmedNewGrad(desc string) bool {
	for _, loc := range newGradDescRE.FindAllStringIndex(desc, -1) {
		before := desc[max(0, loc[0]-negationWindow):loc[0]]
		if i := lastIndexRE(sentenceEndRE, before); i >= 0 {
			before = before[i+1:]
		}
		after := desc[loc[1]:]
		if i := sentenceEndRE.FindStringIndex(after); i != nil {
			after = after[:i[0]]
		}
		if !negationRE.MatchString(before) && !negationRE.MatchString(after) {
			return true
		}
	}
	return false
}

func lastIndexRE(re *regexp.Regexp, s string) int {
	all := re.FindAllStringIndex(s, -1)
	if len(all) == 0 {
		return -1
	}
	return all[len(all)-1][0]
}

// ---- years of experience ----

var (
	yoeEnRE     = regexp.MustCompile(`(?i)(\d{1,2})\s*(?:\+|(?:-|–|to)\s*(\d{1,2}))?\s*\+?\s*(?:years?|yrs?)\b[^.\n]{0,60}?experience`)
	yoeZhRE     = regexp.MustCompile(`(\d{1,2})\s*(?:(?:-|~|～|至)\s*(\d{1,2}))?\s*年(?:以上)?[^。\n]{0,20}?经验`)
	seniorTitle = regexp.MustCompile(`(?i)\b(senior|sr\.?|staff|principal|lead)\b|高级|资深|专家`)
)

func YearsOfExperience(title, desc string) (lo, hi *int32) {
	for _, re := range []*regexp.Regexp{yoeEnRE, yoeZhRE} {
		if m := re.FindStringSubmatch(desc); m != nil {
			loV, _ := strconv.ParseInt(m[1], 10, 32)
			if loV > 20 {
				continue
			}
			v := int32(loV)
			lo = &v
			if m[2] != "" {
				if hiV, _ := strconv.ParseInt(m[2], 10, 32); hiV >= loV && hiV <= 30 {
					h := int32(hiV)
					hi = &h
				}
			}
			return lo, hi
		}
	}
	if seniorTitle.MatchString(title) {
		v := int32(5)
		return &v, nil
	}
	return nil, nil
}

// ---- salary ----

var salaryRE = regexp.MustCompile(`(?i)(c\$|ca\$|cad\s?|usd\s?|us\$|\$)\s?(\d{1,3}(?:,\d{3})+|\d+(?:\.\d+)?)\s?(k)?\s*(?:-|–|—|to)\s*(?:c\$|ca\$|cad\s?|usd\s?|us\$|\$)?\s?(\d{1,3}(?:,\d{3})+|\d+(?:\.\d+)?)\s?(k)?(\s*(?:million|billion|m\b|bn\b))?`)

// ParseSalary extracts a USD/CAD range from posting text. Returns nil when the
// numbers are ambiguous (neither clearly hourly nor clearly annual), or when
// there is no explicit currency and the country is neither US nor CA.
func ParseSalary(text, country string) *model.Salary {
	idx := salaryRE.FindStringSubmatchIndex(text)
	if idx == nil {
		return nil
	}
	m := make([]string, len(idx)/2)
	for i := range m {
		if idx[2*i] >= 0 {
			m[i] = text[idx[2*i]:idx[2*i+1]]
		}
	}
	if m[6] != "" { // "$300 - $400 million" is not pay
		return nil
	}
	lo, hi := num(m[2], m[3]), num(m[4], m[5])
	if lo <= 0 || hi < lo {
		return nil
	}
	cur := currencyMarker(strings.ToLower(m[1]), text[:idx[0]], text[idx[1]:])
	if cur == "" {
		switch country {
		case "US":
			cur = "USD"
		case "CA":
			cur = "CAD"
		default: // "$" alone with unknown country: could be AUD, SGD, ...
			return nil
		}
	}
	switch {
	case hi < 300:
		return &model.Salary{Min: lo, Max: hi, Currency: cur, Period: "hour"}
	case lo >= 10000:
		return &model.Salary{Min: lo, Max: hi, Currency: cur, Period: "year"}
	default:
		return nil
	}
}

var (
	curSuffixRE = regexp.MustCompile(`(?i)^\s*(usd|cad)\b`)
	curPrefixRE = regexp.MustCompile(`(?i)\b(usd|cad)\s*$`)
)

// currencyMarker returns an explicit currency adjacent to the matched span
// (its own prefix, a trailing code, or a code just before it), or "".
func currencyMarker(prefix, before, after string) string {
	switch {
	case strings.HasPrefix(prefix, "c"):
		return "CAD"
	case strings.HasPrefix(prefix, "us"):
		return "USD"
	}
	if m := curSuffixRE.FindStringSubmatch(after); m != nil {
		return strings.ToUpper(m[1])
	}
	if m := curPrefixRE.FindStringSubmatch(before); m != nil {
		return strings.ToUpper(m[1])
	}
	return ""
}

func num(digits, k string) float64 {
	v, err := strconv.ParseFloat(strings.ReplaceAll(digits, ",", ""), 64)
	if err != nil {
		return 0
	}
	if k != "" {
		v *= 1000
	}
	return v
}

// ---- grouping ----

var parenRE = regexp.MustCompile(`\s*[(（][^)）]*[)）]\s*`)
var wsRE = regexp.MustCompile(`\s+`)

// GroupKey folds one employer's repeated requisitions for the same role in the
// same country (different cities) into one display group.
func GroupKey(employerID int64, title, country string) string {
	t := strings.ToLower(parenRE.ReplaceAllString(title, " "))
	t = strings.TrimSpace(wsRE.ReplaceAllString(t, " "))
	return fmt.Sprintf("%d|%s|%s", employerID, t, country)
}
