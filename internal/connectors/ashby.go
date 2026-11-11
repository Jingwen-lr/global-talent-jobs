package connectors

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

type Ashby struct {
	HTTP    Getter
	BaseURL string // default https://api.ashbyhq.com
}

type ashbyResponse struct {
	Jobs []struct {
		ID            string  `json:"id"`
		Title         string  `json:"title"`
		Location      string  `json:"location"`
		PublishedAt   string  `json:"publishedAt"`
		IsListed      *bool   `json:"isListed"`
		IsRemote      *bool   `json:"isRemote"`
		WorkplaceType *string `json:"workplaceType"`
		Address       *struct {
			PostalAddress struct {
				AddressCountry string `json:"addressCountry"`
			} `json:"postalAddress"`
		} `json:"address"`
		JobURL           string `json:"jobUrl"`
		DescriptionPlain string `json:"descriptionPlain"`
		Compensation     *struct {
			SummaryComponents []struct {
				CompensationType string   `json:"compensationType"`
				Interval         string   `json:"interval"`
				CurrencyCode     string   `json:"currencyCode"`
				MinValue         *float64 `json:"minValue"`
				MaxValue         *float64 `json:"maxValue"`
			} `json:"summaryComponents"`
		} `json:"compensation"`
	} `json:"jobs"`
}

func (a *Ashby) Fetch(ctx context.Context, b model.Board) (model.Result, error) {
	base := a.BaseURL
	if base == "" {
		base = "https://api.ashbyhq.com"
	}
	var r ashbyResponse
	u := fmt.Sprintf("%s/posting-api/job-board/%s?includeCompensation=true", base, url.PathEscape(b.Token))
	if err := a.HTTP.GetJSON(ctx, u, &r); err != nil {
		return model.Result{}, err
	}
	res := model.Result{Complete: true}
	for _, j := range r.Jobs {
		if j.IsListed != nil && !*j.IsListed {
			continue
		}
		rj := model.RawJob{
			ExternalID:     j.ID,
			Title:          strings.TrimSpace(j.Title),
			URL:            j.JobURL,
			Location:       strings.TrimSpace(j.Location),
			Description:    strings.TrimSpace(j.DescriptionPlain),
			PostedAtSource: "inferred",
		}
		if j.Address != nil {
			rj.CountryHint = j.Address.PostalAddress.AddressCountry
		}
		if j.WorkplaceType != nil {
			rj.WorkModeHint = normWorkMode(*j.WorkplaceType)
		}
		if rj.WorkModeHint == "" && j.IsRemote != nil && *j.IsRemote {
			rj.WorkModeHint = "remote"
		}
		if t, err := time.Parse(time.RFC3339Nano, j.PublishedAt); err == nil {
			t = t.UTC()
			rj.PostedAt, rj.PostedAtSource = &t, "exact"
		}
		if j.Compensation != nil {
			for _, c := range j.Compensation.SummaryComponents {
				if c.CompensationType == "Salary" && c.MinValue != nil && c.MaxValue != nil && *c.MaxValue >= *c.MinValue {
					if period, ok := ashbyPeriod(c.Interval); ok {
						rj.Salary = &model.Salary{Min: *c.MinValue, Max: *c.MaxValue, Currency: c.CurrencyCode, Period: period}
					}
					break
				}
			}
		}
		res.Jobs = append(res.Jobs, rj)
	}
	return res, nil
}

// ashbyPeriod maps an Ashby compensation interval to a model period
// (year|month|hour). Anything else (week, day, one-time, unknown) is not stored.
func ashbyPeriod(interval string) (string, bool) {
	switch interval {
	case "1 YEAR":
		return "year", true
	case "1 MONTH":
		return "month", true
	case "1 HOUR":
		return "hour", true
	default:
		return "", false
	}
}
