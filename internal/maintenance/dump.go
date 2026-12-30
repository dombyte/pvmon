package maintenance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/rs/zerolog"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/util"
)

// SampleSource reads raw polls of one device (collector.Fetcher).
type SampleSource interface {
	FetchAll(ctx context.Context) (profile.Sample, error)
}

// DumpOptions controls a dump.
type DumpOptions struct {
	Count    int
	Interval time.Duration
}

// DumpJob bundles the dependencies of a dump.
type DumpJob struct {
	Source  SampleSource
	Profile *profile.Profile
	Clock   util.Clock
	Log     zerolog.Logger
}

var (
	// A MAC with separators, or 12 hex digits in a row (MACs and inverter serials).
	macAddress = regexp.MustCompile(`(?i)\b(([0-9a-f]{2}[:-]){5}[0-9a-f]{2}|[0-9a-f]{12})\b`)
	// Only strings are redacted: zeros in place of a number would break the JSON.
	jsonString = regexp.MustCompile(`"(\\.|[^"\\])*"`)
)

// Dump records opts.Count polls of a device and writes them as a profile.Fixture. Failed
// polls are recorded with their error. MAC addresses and serials are removed. A dump that
// is interrupted writes the samples it has.
func Dump(ctx context.Context, job DumpJob, opts DumpOptions, w io.Writer) error {
	src, p, clock, log := job.Source, job.Profile, job.Clock, job.Log
	fx := profile.Fixture{
		Profile: p.ID, Version: p.Version, Source: "dump",
		Interval: opts.Interval.String(), Created: clock.Now().UTC(),
	}
	var interrupted error
	for i := range opts.Count {
		if i > 0 {
			if interrupted = util.Sleep(ctx, clock, opts.Interval); interrupted != nil {
				break // keep what was recorded
			}
		}
		s := poll(ctx, src)
		log.Info().Int("sample", i+1).Int("of", opts.Count).Str("err", s.Err).Msg("dump")
		fx.Samples = append(fx.Samples, s)
	}
	redact(&fx)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(fx); err != nil {
		return fmt.Errorf("maintenance: write dump: %w", err)
	}
	if interrupted != nil {
		return fmt.Errorf("maintenance: dump interrupted: %w", interrupted)
	}
	return nil
}

func poll(ctx context.Context, src SampleSource) profile.Sample {
	s, err := src.FetchAll(ctx)
	if err != nil {
		return profile.Sample{At: s.At, Err: err.Error()}
	}
	return s
}

// redact removes every MAC address and serial from the JSON bodies of all samples and MAC
// addresses from errors, which name the URL (a Shelly host name ends in its MAC).
func redact(fx *profile.Fixture) {
	for i := range fx.Samples {
		fx.Samples[i].Err = macAddress.ReplaceAllString(fx.Samples[i].Err, "000000000000")
		for id, body := range fx.Samples[i].JSON {
			fx.Samples[i].JSON[id] = jsonString.ReplaceAllFunc(body, func(v []byte) []byte {
				return macAddress.ReplaceAll(v, []byte("000000000000"))
			})
		}
	}
}
