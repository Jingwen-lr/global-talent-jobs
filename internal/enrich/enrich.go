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
		WorkMode:   WorkMode(j.Location, j.WorkModeHint),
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
	usStateRE  = regexp.MustCompile(`,\s*(AL|AK|AZ|AR|CA|CO|CT|DE|FL|GA|HI|ID|IL|IN|IA|KS|KY|LA|ME|MD|MA|MI|MN|MS|MO|MT|NE|NV|NH|NJ|NM|NY|NC|ND|OH|OK|OR|PA|RI|SC|SD|TN|TX|UT|VT|VA|WA|WV|WI|WY|DC)\b`)
	caProvRE   = regexp.MustCompile(`,\s*(ON|BC|QC|AB|MB|NS|NB|NL|PE|SK)\b`)
	usWordRE   = regexp.MustCompile(`(?i)\b(united states|usa)\b|\bu\.s\.`)
	usCodeRE   = regexp.MustCompile(`(?:^|[\s(-])US(?:$|[\s),])`) // case-sensitive: "join us" must not match
	caWordRE   = regexp.MustCompile(`(?i)\bcanada\b`)
	cnWordRE   = regexp.MustCompile(`(?i)\bchina\b|\bprc\b|中国`)
	citySepRE  = regexp.MustCompile(`\s*[,/|·(（]\s*|\s+-\s+`)
	countryMap = map[string]string{
		"united states": "US", "usa": "US", "us": "US",
		"canada": "CA", "ca": "CA",
		"china": "CN", "cn": "CN", "中国": "CN",
	}
	usCities = []string{"san francisco", "new york", "seattle", "austin", "boston", "chicago", "los angeles", "mountain view", "palo alto", "menlo park", "sunnyvale", "san jose", "redmond", "denver", "atlanta", "washington"}
	caCities = []string{"toronto", "vancouver", "montreal", "montréal", "ottawa", "calgary", "waterloo", "edmonton"}
	cnCities = []string{"beijing", "shanghai", "shenzhen", "hangzhou", "guangzhou", "chengdu", "nanjing", "wuhan", "北京", "上海", "深圳", "杭州", "广州", "成都", "南京", "武汉", "西安", "苏州"}
	notCity  = map[string]bool{"remote": true, "远程": true, "hybrid": true, "united states": true, "usa": true, "us": true, "canada": true, "china": true, "中国": true, "anywhere": true}
)

// Location returns an ISO alpha-2 country (or "") and a city (or "").
func Location(raw, countryHint string) (country, city string) {
	country = normCountry(countryHint)
	lower := strings.ToLower(raw)
	if country == "" {
		switch {
		case cnWordRE.MatchString(raw):
			country = "CN"
		case caWordRE.MatchString(raw):
			country = "CA"
		case usWordRE.MatchString(raw), usCodeRE.MatchString(raw):
			country = "US"
		case caProvRE.MatchString(raw):
			country = "CA"
		case usStateRE.MatchString(raw):
			country = "US"
		case containsAny(lower, cnCities):
			country = "CN"
		case containsAny(lower, caCities):
			country = "CA"
		case containsAny(lower, usCities):
			country = "US"
		}
	}
	first := strings.TrimSpace(citySepRE.Split(raw, 2)[0])
	if first != "" && !notCity[strings.ToLower(first)] && normCountry(first) == "" {
		city = first
	}
	return country, city
}

func normCountry(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 2 && strings.ToUpper(s) == s {
		return s // already ISO alpha-2
	}
	return countryMap[strings.ToLower(s)]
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
	case strings.TrimSpace(raw) != "":
		return "onsite"
	default:
		return "unknown"
	}
}

// ---- role family ----

var (
	otherRE = regexp.MustCompile(`(?i)\b(manager|recruit\w*|sales|marketing|designer|account executive|counsel|legal|support specialist)\b|产品经理|销售|市场|设计师|招聘`)
	aiRE    = regexp.MustCompile(`(?i)\b(machine learning|ml|ai|llm|deep learning|nlp|computer vision|applied scientist|research scientist|genai|generative)\b|算法|机器学习|大模型|人工智能|深度学习`)
	dsRE    = regexp.MustCompile(`(?i)data scien|data analyst|\banalytics\b|statistician|quantitative analyst|decision scien|数据分析|数据科学|商业分析`)
	sweRE   = regexp.MustCompile(`(?i)software|engineer|developer|\bsre\b|devops|back-?end|front-?end|full[ -]?stack|programmer|开发|工程师|后端|前端|测试`)
)

func RoleFamily(title string) string {
	switch {
	case otherRE.MatchString(title):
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
)

func HireType(title, desc string) string {
	switch {
	case internRE.MatchString(title):
		return "intern"
	case newGradTitle.MatchString(title) || newGradDescRE.MatchString(desc):
		return "new_grad"
	default:
		return "experienced"
	}
}

// ---- years of experience ----

var (
	yoeEnRE     = regexp.MustCompile(`(?i)(\d{1,2})\s*(?:\+|(?:-|–|to)\s*(\d{1,2}))?\s*\+?\s*(?:years?|yrs?)\b[^.\n]{0,60}?experience`)
	yoeZhRE     = regexp.MustCompile(`(\d{1,2})\s*(?:(?:-|~|～|至)\s*(\d{1,2}))?\s*年(?:以上)?[^。\n]{0,20}?经验`)
	seniorTitle = regexp.MustCompile(`(?i)\b(senior|sr\.?|staff|principal|lead)\b|高级|资深|专家`)
)

func YearsOfExperience(title, desc string) (min, max *int32) {
	for _, re := range []*regexp.Regexp{yoeEnRE, yoeZhRE} {
		if m := re.FindStringSubmatch(desc); m != nil {
			lo, _ := strconv.Atoi(m[1])
			if lo > 20 {
				continue
			}
			v := int32(lo)
			min = &v
			if m[2] != "" {
				if hi, _ := strconv.Atoi(m[2]); hi >= lo && hi <= 30 {
					h := int32(hi)
					max = &h
				}
			}
			return min, max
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
// numbers are ambiguous (neither clearly hourly nor clearly annual).
func ParseSalary(text, country string) *model.Salary {
	m := salaryRE.FindStringSubmatch(text)
	if m == nil || m[6] != "" { // "$300 - $400 million" is not pay
		return nil
	}
	lo, hi := num(m[2], m[3]), num(m[4], m[5])
	if lo <= 0 || hi < lo {
		return nil
	}
	cur := "USD"
	if p := strings.ToLower(m[1]); strings.HasPrefix(p, "c") || country == "CA" {
		cur = "CAD"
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
