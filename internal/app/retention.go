package app

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog"

	"github.com/dombyte/pvmon/internal/derive"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
)

// backupAbove is how much history due for the purge asks for a backup first: more than
// the daily step, as after the first start or a shorter retention.
const backupAbove = 48 * time.Hour

// dailyJob purges what is older than storage.retention and warms the derived cache for
// yesterday (spec 7.3, 7.4). It runs every hour; a repeat on the same day changes nothing.
type dailyJob struct {
	hourly
	current func() *Loaded
	st      *storage.Storage
	loc     *time.Location
	backup  func(ctx context.Context) error
	log     zerolog.Logger
	minKeep time.Duration // config.MinRetention
}

func (j *dailyJob) Start(ctx context.Context) error {
	j.start(ctx, j.tick)
	return nil
}

func (j *dailyJob) tick(ctx context.Context) {
	l := j.current()
	now := j.clock.Now()
	err := j.purge(ctx, l, now)
	if err == nil {
		err = j.warmUp(ctx, l, now)
	}
	j.failed.Store(err != nil)
	if err != nil && ctx.Err() == nil {
		j.log.Error().Err(err).Msg("daily job failed")
	}
}

// purge applies storage.retention, one month per transaction so that the only database
// connection is never held for long.
func (j *dailyJob) purge(ctx context.Context, l *Loaded, now time.Time) error {
	keep := l.Result.Config.Storage.Retention.D()
	if keep < j.minKeep {
		j.log.Warn().Dur("retention", keep).Msg("storage.retention is too short, keeping 1y")
		keep = j.minKeep
	}
	cut := util.Midnight(now.Add(-keep), j.loc)
	first, ok, err := j.oldest(ctx, now)
	if err != nil || !ok {
		return err
	}
	if cut.Sub(first) > backupAbove {
		if err := j.backup(ctx); err != nil {
			return fmt.Errorf("app: backup before the purge: %w", err)
		}
	}
	rows, err := j.purgeMonths(ctx, first, cut)
	if rows > 0 {
		j.log.Info().Int64("rows", rows).Str("before", cut.Format(time.DateOnly)).
			Msg("old data purged")
	}
	return err
}

// oldest returns the time of the first stored bucket. ok is false without data, and
// unless there is data from yesterday and from about a month ago: a clock that jumped
// ahead must not delete everything, also when it stayed wrong for some days.
func (j *dailyJob) oldest(ctx context.Context, now time.Time) (time.Time, bool, error) {
	today := util.Midnight(now, j.loc)
	yesterday := util.Midnight(today.Add(-time.Hour), j.loc)
	// Two weeks around "a month ago", so that an outage does not stop the purge for long.
	const monthFrom, monthTo = -37, -23
	for _, w := range [][2]time.Time{
		{yesterday, today},
		{today.AddDate(0, 0, monthFrom), today.AddDate(0, 0, monthTo)},
	} {
		found, err := j.st.Retention().HasData(ctx, w[0].Unix()/storage.SlotSeconds,
			w[1].Unix()/storage.SlotSeconds)
		if err != nil || !found {
			return time.Time{}, false, err
		}
	}
	slot, ok, err := j.st.Retention().OldestSlot(ctx)
	return time.Unix(slot*storage.SlotSeconds, 0).In(j.loc), ok, err
}

// purgeMonths purges up to each month start after first and then up to cut.
func (j *dailyJob) purgeMonths(ctx context.Context, first, cut time.Time) (rows int64, err error) {
	for step := nextMonth(first); ; step = nextMonth(step) {
		if step.After(cut) {
			step = cut
		}
		n, err := j.st.Retention().Purge(ctx, step)
		rows += n
		if err != nil || !step.Before(cut) {
			return rows, err
		}
	}
}

func nextMonth(t time.Time) time.Time {
	// Not time.Date: where DST skips midnight, it returns the day before.
	return util.Day(t.Year(), t.Month()+1, 1, t.Location())
}

// warmUp computes yesterday's day, month and year, which fills the derived cache. It
// first drops what a wrong clock cached for periods that are not over.
func (j *dailyJob) warmUp(ctx context.Context, l *Loaded, now time.Time) error {
	dv, err := derive.New(l.Site, j.st.Read(), j.st.Derive(), j.clock, j.loc)
	if err != nil {
		return fmt.Errorf("app: %w", err)
	}
	today := now.In(j.loc).Format(time.DateOnly)
	if err := j.st.Derive().CacheDropOpen(ctx, today); err != nil {
		return fmt.Errorf("app: warm up: %w", err)
	}
	day := util.Midnight(now, j.loc).Add(-time.Hour)
	for _, level := range []derive.Level{derive.LevelDay, derive.LevelMonth, derive.LevelYear} {
		if _, err := dv.Energy(ctx, dv.Names(), level, day, day); err != nil {
			return fmt.Errorf("app: warm up: %w", err)
		}
	}
	return nil
}
