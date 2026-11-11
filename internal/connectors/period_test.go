package connectors

import "testing"

func TestSalaryPeriodMappings(t *testing.T) {
	cases := []struct {
		name     string
		fn       func(string) (string, bool)
		interval string
		want     string
		ok       bool
	}{
		{"lever year", leverPeriod, "per-year-salary", "year", true},
		{"lever month", leverPeriod, "per-month-salary", "month", true},
		{"lever hour", leverPeriod, "per-hour-wage", "hour", true},
		{"lever week", leverPeriod, "per-week-salary", "", false},
		{"lever one-time bonus", leverPeriod, "one-time-bonus", "", false},
		{"lever unknown", leverPeriod, "", "", false},
		{"ashby year", ashbyPeriod, "1 YEAR", "year", true},
		{"ashby month", ashbyPeriod, "1 MONTH", "month", true},
		{"ashby hour", ashbyPeriod, "1 HOUR", "hour", true},
		{"ashby week", ashbyPeriod, "1 WEEK", "", false},
		{"ashby day", ashbyPeriod, "1 DAY", "", false},
		{"ashby unknown", ashbyPeriod, "", "", false},
	}
	for _, c := range cases {
		got, ok := c.fn(c.interval)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got (%q,%v) want (%q,%v)", c.name, got, ok, c.want, c.ok)
		}
	}
}
