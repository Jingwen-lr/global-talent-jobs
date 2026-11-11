package connectors

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

type Greenhouse struct {
	HTTP    Getter
	BaseURL string // default https://boards-api.greenhouse.io
}

type ghResponse struct {
	Jobs []struct {
		ID          int64  `json:"id"`
		Title       string `json:"title"`
		AbsoluteURL string `json:"absolute_url"`
		Location    struct {
			Name string `json:"name"`
		} `json:"location"`
		FirstPublished string `json:"first_published"`
		Content        string `json:"content"`
	} `json:"jobs"`
	Meta *struct {
		Total int `json:"total"`
	} `json:"meta"`
}

func (g *Greenhouse) Fetch(ctx context.Context, b model.Board) (model.Result, error) {
	base := g.BaseURL
	if base == "" {
		base = "https://boards-api.greenhouse.io"
	}
	var r ghResponse
	u := fmt.Sprintf("%s/v1/boards/%s/jobs?content=true", base, url.PathEscape(b.Token))
	if err := g.HTTP.GetJSON(ctx, u, &r); err != nil {
		return model.Result{}, err
	}
	res := model.Result{Complete: r.Meta == nil || r.Meta.Total <= len(r.Jobs)}
	for _, j := range r.Jobs {
		rj := model.RawJob{
			ExternalID:     strconv.FormatInt(j.ID, 10),
			Title:          strings.TrimSpace(j.Title),
			URL:            j.AbsoluteURL,
			Location:       strings.TrimSpace(j.Location.Name),
			Description:    HTMLToText(j.Content),
			PostedAtSource: "inferred",
		}
		if t, err := time.Parse(time.RFC3339, j.FirstPublished); err == nil {
			t = t.UTC()
			rj.PostedAt, rj.PostedAtSource = &t, "exact"
		}
		res.Jobs = append(res.Jobs, rj)
	}
	return res, nil
}
