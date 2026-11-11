package enrich

import (
	"testing"

	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

func TestLocation(t *testing.T) {
	cases := []struct{ raw, hint, country, city string }{
		{"San Francisco, CA", "", "US", "San Francisco"},
		{"New York, NY", "US", "US", "New York"},
		{"Toronto, ON", "", "CA", "Toronto"},
		{"Vancouver, British Columbia, Canada", "", "CA", "Vancouver"},
		{"Remote - US", "", "US", ""},
		{"San Francisco", "United States", "US", "San Francisco"},
		{"上海", "", "CN", "上海"},
		{"Beijing, China", "", "CN", "Beijing"},
		{"Singapore, Singapore", "SG", "SG", "Singapore"},
		{"Dublin", "", "", "Dublin"},
		{"Come join us in Dublin", "", "", "Come join us in Dublin"},
		{"", "", "", ""},
		{"Berlin, DE", "", "", "Berlin"},
		{"Amsterdam, NL", "", "", "Amsterdam"},
		{"Pune, IN", "", "", "Pune"},
		{"Wilmington, DE, United States", "", "US", "Wilmington"},
		{"Austin, TX", "", "US", "Austin"},
		{"Toronto, ON", "", "CA", "Toronto"},
		// Canadian city beats ", CA" read as California; a US city keeps it.
		{"Toronto, CA", "", "CA", "Toronto"},
		{"Vancouver, CA", "", "CA", "Vancouver"},
		{"Los Angeles, CA", "", "US", "Los Angeles"},
		{"Vancouver, WA", "", "US", "Vancouver"},
		// full US state names (and province names)
		{"Remote - California", "", "US", ""},
		{"Dallas, Texas", "", "US", "Dallas"},
		{"Philadelphia, Pennsylvania", "", "US", "Philadelphia"},
		{"McLean, Virginia", "", "US", "McLean"},
		{"Ontario, California", "", "US", "Ontario"},
		{"London, Ontario", "", "CA", "London"},
		{"Tbilisi, Georgia", "", "", "Tbilisi"},
		{"Indianapolis", "", "", "Indianapolis"},
		// US-/USA- prefixes and SF/NYC/SEA tokens
		{"US-Remote", "", "US", ""},
		{"US-NYC", "", "US", "NYC"},
		{"US-SF-HQ", "", "US", ""}, // a bare 2-letter token is never taken as a city
		{"USA-Austin", "", "US", "Austin"},
		{"NYC", "", "US", "NYC"},
		{"SF Bay Area", "", "US", "SF Bay Area"},
		{"SEA (Hybrid)", "", "US", "SEA"},
		{"Seaside Office", "", "", "Seaside Office"},
		{"Lisbon, PT", "", "", "Lisbon"},
		// full country names in ATS hints become ISO codes
		{"Berlin", "Germany", "DE", "Berlin"},
		{"Sydney", "Australia", "AU", "Sydney"},
		{"Tokyo", "japan", "JP", "Tokyo"},
		{"London", "United Kingdom", "GB", "London"},
		{"Somewhere", "Atlantis", "", "Somewhere"},
		{"Hong Kong", "Hong Kong", "HK", "Hong Kong"},
		// several target countries: the first one mentioned wins
		{"US / Canada", "", "US", ""},
		{"Remote in the US, Canada", "", "US", "Remote in the US"},
		{"Canada / US", "", "CA", ""},
		{"Remote - Canada or United States", "", "CA", ""},
	}
	for _, c := range cases {
		country, city := Location(c.raw, c.hint)
		if country != c.country || city != c.city {
			t.Errorf("Location(%q,%q) = (%q,%q), want (%q,%q)", c.raw, c.hint, country, city, c.country, c.city)
		}
	}
}

func TestWorkMode(t *testing.T) {
	cases := []struct{ raw, hint, want string }{
		{"Remote - US", "", "remote"},
		{"New York (Hybrid)", "", "hybrid"},
		{"Seattle, WA", "", "unknown"},
		{"Seattle, WA (On-site)", "", "onsite"},
		{"Software Engineer (Remote) | Austin, TX", "", "remote"},
		{"Seattle, WA", "remote", "remote"},
		{"北京（远程）", "", "remote"},
		{"", "", "unknown"},
	}
	for _, c := range cases {
		if got := WorkMode(c.raw, c.hint); got != c.want {
			t.Errorf("WorkMode(%q,%q) = %q, want %q", c.raw, c.hint, got, c.want)
		}
	}
}

func TestRoleFamily(t *testing.T) {
	cases := map[string]string{
		"Machine Learning Engineer":            "ai",
		"Applied Scientist, LLM":               "ai",
		"Senior Software Engineer, Backend":    "swe",
		"Full-Stack Developer":                 "swe",
		"Data Scientist, Product Analytics":    "ds",
		"Data Engineer":                        "swe",
		"Product Manager, AI":                  "other",
		"Engineering Manager":                  "other",
		"大模型算法工程师":                             "ai",
		"后端开发工程师":                              "swe",
		"数据分析师":                                "ds",
		"Account Executive":                    "other",
		"IT Support Engineer":                  "other",
		"Support Engineer":                     "other",
		"Mechanical Engineer":                  "other",
		"Electrical Engineer, Power":           "other",
		"Data Center Operations Engineer":      "other",
		"Hardware Test Engineer":               "other",
		"Software Engineer, Developer Support": "swe",
		"Site Reliability Engineer":            "swe",
	}
	for title, want := range cases {
		if got := RoleFamily(title); got != want {
			t.Errorf("RoleFamily(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestHireType(t *testing.T) {
	cases := []struct{ title, desc, want string }{
		{"Software Engineering Intern (Summer 2027)", "", "intern"},
		{"Software Engineer, New Grad", "", "new_grad"},
		// description-only new_grad: allowed for a plain title with an affirmative mention
		{"Software Engineer", "This role is for new grads graduating in 2027.", "new_grad"},
		{"Software Engineer", "We do not sponsor visas. New grads are welcome to apply.", "new_grad"},
		// ...but never when negated (live Stripe / Databricks postings)
		{"Backend/API Engineer", "This is a role for experienced engineers. If you are an intern, new grad, or student, please do not apply to this posting.", "experienced"},
		{"AI FDE", "This role is not intended for internship, new graduate, or entry-level applicants.", "experienced"},
		{"Software Engineer", "We are not hiring new grads for this position.", "experienced"},
		{"Software Engineer", "This role isn't open to new graduates.", "experienced"},
		// ...and never for titles that merely talk about new grads
		{"University Recruiter", "You will recruit new grads across our campus programs.", "experienced"},
		{"Sales Development Representative", "A great first role for new grads.", "experienced"},
		{"Senior Software Engineer", "You will mentor new grads.", "experienced"},
		{"Engineering Manager", "Grow a team of new grads.", "experienced"},
		{"University Recruiter", "", "experienced"},
		{"2027届校招-后端开发", "", "new_grad"},
		{"后端开发实习生", "", "intern"},
		{"Senior Software Engineer", "", "experienced"},
	}
	for _, c := range cases {
		if got := HireType(c.title, c.desc); got != c.want {
			t.Errorf("HireType(%q) = %q, want %q", c.title, got, c.want)
		}
	}
}

func TestYearsOfExperience(t *testing.T) {
	i := func(v int32) *int32 { return &v }
	cases := []struct {
		title, desc string
		min, max    *int32
	}{
		{"Engineer", "You have 3+ years of professional experience.", i(3), nil},
		{"Engineer", "2-4 years of experience with Go", i(2), i(4)},
		{"Engineer", "1 to 3 years relevant industry experience", i(1), i(3)},
		{"工程师", "3年以上后端开发经验", i(3), nil},
		{"工程师", "1-3年工作经验", i(1), i(3)},
		{"Staff Engineer", "", i(5), nil},
		{"Engineer", "Founded 25 years ago.", nil, nil},
		{"Engineer", "", nil, nil},
	}
	for _, c := range cases {
		mn, mx := YearsOfExperience(c.title, c.desc)
		if !eq(mn, c.min) || !eq(mx, c.max) {
			t.Errorf("YOE(%q) = (%v,%v), want (%v,%v)", c.desc, deref(mn), deref(mx), deref(c.min), deref(c.max))
		}
	}
}

func TestParseSalary(t *testing.T) {
	cases := []struct {
		text, country string
		want          *model.Salary
	}{
		{"The base pay range is $152,000 - $210,000 per year.", "US", &model.Salary{Min: 152000, Max: 210000, Currency: "USD", Period: "year"}},
		{"Salary: $120k–$150k", "US", &model.Salary{Min: 120000, Max: 150000, Currency: "USD", Period: "year"}},
		{"Hourly rate: $45 - $60", "US", &model.Salary{Min: 45, Max: 60, Currency: "USD", Period: "hour"}},
		{"CA$110,000 to CA$140,000", "", &model.Salary{Min: 110000, Max: 140000, Currency: "CAD", Period: "year"}},
		{"$95,000 - $120,000", "CA", &model.Salary{Min: 95000, Max: 120000, Currency: "CAD", Period: "year"}},
		{"$140,000 - $180,000 CAD", "", &model.Salary{Min: 140000, Max: 180000, Currency: "CAD", Period: "year"}},
		{"USD $100,000 - $120,000", "CA", &model.Salary{Min: 100000, Max: 120000, Currency: "USD", Period: "year"}},
		{"We raised $300 - $400 million.", "US", nil},
		{"no pay info", "US", nil},
		// no explicit currency and the country is unknown / not US or CA: no guess
		{"$95,000 - $120,000", "", nil},
		{"$95,000 - $120,000", "AU", nil},
		{"$95,000 - $120,000 USD", "", &model.Salary{Min: 95000, Max: 120000, Currency: "USD", Period: "year"}},
		{"US$95,000 - US$120,000", "SG", &model.Salary{Min: 95000, Max: 120000, Currency: "USD", Period: "year"}},
	}
	for _, c := range cases {
		got := ParseSalary(c.text, c.country)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("ParseSalary(%q) = %+v, want %+v", c.text, got, c.want)
		}
	}
}

func TestEnrichUsesConnectorSalaryAndGroupKey(t *testing.T) {
	j := model.RawJob{Title: "Software Engineer (Remote)", Location: "Austin, TX",
		Description: "$1 - $2", Salary: &model.Salary{Min: 1e5, Max: 2e5, Currency: "USD", Period: "year"}}
	f := Enrich(42, j)
	if f.Salary.Min != 1e5 {
		t.Fatalf("connector salary must win: %+v", f.Salary)
	}
	if f.GroupKey != "42|software engineer|US" {
		t.Fatalf("group key = %q", f.GroupKey)
	}
	if f.WorkMode != "remote" {
		t.Fatalf("work mode = %q, want remote", f.WorkMode)
	}
	if *f.Country != "US" || *f.City != "Austin" || f.RoleFamily != "swe" {
		t.Fatalf("fields = %+v", f)
	}
}

func eq(a, b *int32) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
func deref(p *int32) any {
	if p == nil {
		return nil
	}
	return *p
}
