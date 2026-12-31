package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dombyte/pvmon/internal/app"
	"github.com/dombyte/pvmon/internal/maintenance"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
)

const dataUsage = "data exclude --series meter/channel | data swap --meter id, both with " +
	"--from t --to t [--yes] [-config path] | data reclass --meter id [--yes] [-config path]"

type dataArgs struct {
	config string
	yes    bool
	cor    storage.Correction
}

// parseData reads "data exclude" and "data swap"; times are local (spec 13).
func parseData(e env, loc *time.Location) (dataArgs, error) {
	var a dataArgs
	usageErr := fmt.Errorf("%s: %w", dataUsage, errUsage)
	if len(e.args) == 0 || !slices.Contains([]string{"exclude", "swap"}, e.args[0]) {
		return a, usageErr
	}
	a.cor.Swap = e.args[0] == "swap"
	fs, cfg := newFlags("data "+e.args[0], e.stderr)
	name := "series"
	if a.cor.Swap {
		name = "meter"
	}
	target := fs.String(name, "", "meter/channel to exclude, or the meter to swap")
	from := fs.String("from", "", "first quarter hour (2006-01-02 or 2006-01-02T15:04)")
	to := fs.String("to", "", "end, not included (same formats)")
	fs.BoolVar(&a.yes, "yes", false, "write the change")
	if err := fs.Parse(e.args[1:]); err != nil || fs.NArg() > 0 || !a.setTarget(*target) {
		return a, usageErr
	}
	a.config = *cfg
	return a, a.setRange(*from, *to, loc)
}

// setTarget takes "meter/channel" to exclude and a meter ID to swap.
func (a *dataArgs) setTarget(s string) bool {
	var hasChannel bool
	a.cor.Meter, a.cor.Channel, hasChannel = strings.Cut(s, "/")
	return hasChannel != a.cor.Swap && a.cor.Meter != ""
}

func (a *dataArgs) setRange(from, to string, loc *time.Location) error {
	var errFrom, errTo error
	a.cor.From, errFrom = parseSlot(from, loc)
	a.cor.To, errTo = parseSlot(to, loc)
	if err := errors.Join(errFrom, errTo); err != nil {
		return fmt.Errorf("%w: %w", err, errUsage)
	}
	if a.cor.From >= a.cor.To {
		return fmt.Errorf("--from must be before --to: %w", errUsage)
	}
	return nil
}

// parseSlot reads a local date or time on a quarter hour.
func parseSlot(s string, loc *time.Location) (int64, error) {
	t, err := util.ParseDay(s, loc)
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02T15:04", s, loc)
	}
	if err != nil {
		return 0, fmt.Errorf("time %q: %w", s, err)
	}
	if t.Unix()%storage.SlotSeconds != 0 {
		return 0, fmt.Errorf("time %q is not on a quarter hour", s)
	}
	return t.Unix() / storage.SlotSeconds, nil
}

// runData implements "pvmon data exclude|swap" (spec 13): stopped server, exclusive lock,
// a summary, and with --yes a verified backup before the one transaction.
func runData(e env) (err error) {
	if len(e.args) > 0 && e.args[0] == "reclass" {
		return runReclass(e)
	}
	loc := app.LocalLocation()
	a, err := parseData(e, loc)
	if err != nil {
		return err
	}
	l, err := loadConfig(a.config)
	if err != nil {
		return err
	}
	lock, err := lockDB(l.Result.Config.Storage.Path)
	if err != nil {
		return err
	}
	defer releaseLock(lock, e.stderr)
	now := util.NewRealClock().Now()
	db, st, err := openJob(e.ctx, l, now, loc)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	return correct(e, a, st.Correction(), func() (string, error) {
		return app.BackupJobDB(e.ctx, l, db, now)
	}, now)
}

// correct prints the summary and, with --yes and something to change, backs up and writes.
func correct(e env, a dataArgs, st storage.CorrectionStore, backup func() (string, error),
	now time.Time,
) error {
	writeRange(e, a.cor)
	sums, err := st.Preview(e.ctx, a.cor)
	if err != nil {
		return err
	}
	switch {
	case !writeSummary(e, a.cor, sums):
		writeLine(e.stdout, "nothing to change in this range")
		return nil
	case !a.yes:
		writeLine(e.stdout, "nothing written; add --yes to write")
		return nil
	}
	path, err := backup()
	if err != nil {
		return err
	}
	writeLine(e.stdout, "backup: "+path)
	if err := maintenance.ApplyCorrection(e.ctx, st, now, a.cor); err != nil {
		return err
	}
	writeLine(e.stdout, "done")
	return nil
}

// writeRange prints the range with offsets: a local time around a DST change can mean
// another instant.
func writeRange(e env, c storage.Correction) {
	at := func(slot int64) string {
		return time.Unix(slot*storage.SlotSeconds, 0).Format(time.RFC3339)
	}
	writeLine(e.stdout, "range: "+at(c.From)+" to "+at(c.To))
}

// writeSummary prints the energy before and after and reports whether anything changes.
func writeSummary(e env, c storage.Correction, sums []storage.ChannelSum) bool {
	const whPerKWh = 1000
	rows := 0
	for i, s := range sums {
		rows += s.Buckets + s.Spans + s.Gauges
		line := fmt.Sprintf("%s/%s: %d quarter hours, %d outage spans", c.Meter, s.Channel,
			s.Buckets+s.Gauges, s.Spans)
		var after float64
		if c.Swap {
			if i > 1 { // the power has no energy; its sign turns
				writeLine(e.stdout, line+", sign turns")
				continue
			}
			after = sums[1-i].Wh + sums[1-i].SpanWh
		}
		writeLine(e.stdout, fmt.Sprintf("%s, %.3f kWh -> %.3f kWh", line,
			(s.Wh+s.SpanWh)/whPerKWh, after/whPerKWh))
	}
	return rows > 0
}
