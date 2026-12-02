package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/dombyte/pvmon/internal/derive"
	"github.com/dombyte/pvmon/internal/util"
)

// QualityDeriver is the part of derive.Service the quality service needs.
type QualityDeriver interface {
	Quality(ctx context.Context, from, to time.Time) (derive.Quality, error)
}

// QualityModel is the body of GET /api/v1/quality (spec 9.1). Slots is what every series
// is expected to hold.
type QualityModel struct {
	Slots  int             `json:"slots"`
	Series []QualitySeries `json:"series"`
}

// QualitySeries counts the slots of one stored series.
type QualitySeries struct {
	Meter     string `json:"meter"`
	Channel   string `json:"channel"`
	Measured  int    `json:"measured"`
	Estimated int    `json:"estimated"`
	Missing   int    `json:"missing"`
}

// Quality answers data quality requests.
type Quality struct{ d QualityDeriver }

// NewQuality builds the service.
func NewQuality(d QualityDeriver) (*Quality, error) {
	if err := util.RequireAll("service", util.D("deriver", d)); err != nil {
		return nil, err
	}
	return &Quality{d: d}, nil
}

// Range returns the data quality of the local days from..to.
func (s *Quality) Range(ctx context.Context, from, to time.Time) (QualityModel, error) {
	q, err := s.d.Quality(ctx, from, to)
	if err != nil {
		return QualityModel{}, fmt.Errorf("service: quality: %w", err)
	}
	out := QualityModel{Slots: q.Slots, Series: make([]QualitySeries, len(q.Series))}
	for i, v := range q.Series {
		meter, channel, _ := strings.Cut(v.Name, "/")
		out.Series[i] = QualitySeries{
			Meter: meter, Channel: channel,
			Measured: v.Measured, Estimated: v.Estimated, Missing: v.Missing,
		}
	}
	return out, nil
}
