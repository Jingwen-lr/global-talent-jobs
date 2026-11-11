package connectors

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

type Lever struct {
	HTTP    Getter
	BaseURL string // default https://api.lever.co
}

type leverPosting struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	HostedURL  string `json:"hostedUrl"`
	Categories struct {
		Location string `json:"location"`
	} `json:"categories"`
	Country          string `json:"country"`
	WorkplaceType    string `json:"workplaceType"`
	CreatedAt        int64  `json:"createdAt"`
	DescriptionPlain string `json:"descriptionPlain"`
	AdditionalPlain  string `json:"additionalPlain"`
	SalaryRange      *struct {
		Min      float64 `json:"min"`
		Max      float64 `json:"max"`
		Currency string  `json:"currency"`
		Interval string  `json:"interval"`
	} `json:"salaryRange"`
}

func (l *Lever) Fetch(ctx context.Context, b model.Board) (model.Result, error) {
	base := l.BaseURL
	if base == "" {
		base = "https://api.lever.co"
	}
	var ps []leverPosting
	if err := l.HTTP.GetJSON(ctx, fmt.Sprintf("%s/v0/postings/%s?mode=json", base, url.PathEscape(b.Token)), &ps); err != nil {
		return model.Result{}, err
	}
	res := model.Result{Complete: true} // v0 returns every posting when no limit is given
	for _, p := range ps {
		rj := model.RawJob{
			ExternalID:     p.ID,
			Title:          strings.TrimSpace(p.Text),
			URL:            p.HostedURL,
			Location:       strings.TrimSpace(p.Categories.Location),
			CountryHint:    p.Country,
			WorkModeHint:   normWorkMode(p.WorkplaceType),
			Description:    joinNonEmpty(p.DescriptionPlain, p.AdditionalPlain),
			PostedAtSource: "inferred",
		}
		if p.CreatedAt > 0 {
			t := time.UnixMilli(p.CreatedAt).UTC()
			rj.PostedAt, rj.PostedAtSource = &t, "exact"
		}
		if s := p.SalaryRange; s != nil && s.Max >= s.Min && s.Min > 0 {
			if period, ok := leverPeriod(s.Interval); ok {
				rj.Salary = &model.Salary{Min: s.Min, Max: s.Max, Currency: strings.ToUpper(s.Currency), Period: period}
			}
		}
		res.Jobs = append(res.Jobs, rj)
	}
	return res, nil
}

// leverPeriod maps a Lever salary interval to a model period (year|month|hour).
// Anything else (weekly, one-time bonus, unknown) is not stored.
func leverPeriod(interval string) (string, bool) {
	switch interval {
	case "per-year-salary":
		return "year", true
	case "per-month-salary":
		return "month", true
	case "per-hour-wage":
		return "hour", true
	default:
		return "", false
	}
}

// normWorkMode maps ATS workplace values to remote|hybrid|onsite, or "" if unknown.
func normWorkMode(s string) string {
	switch strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(s, "-", ""), " ", "")) {
	case "remote":
		return "remote"
	case "hybrid":
		return "hybrid"
	case "onsite", "inoffice":
		return "onsite"
	default:
		return ""
	}
}

func joinNonEmpty(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n")
}
