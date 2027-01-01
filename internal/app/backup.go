package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/util"
)

// backupCheck is how often the backup job checks whether a backup is due.
const backupCheck = time.Hour

// hourly is the loop of a supervised job that runs once an hour.
type hourly struct {
	clock util.Clock

	beat   health.Beat
	failed atomic.Bool
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func (h *hourly) start(ctx context.Context, tick func(context.Context)) {
	h.beat.Set(h.clock.Now())
	ctx, h.cancel = context.WithCancel(ctx)
	h.wg.Add(1)
	go h.run(ctx, tick)
}

func (h *hourly) run(ctx context.Context, tick func(context.Context)) {
	defer h.wg.Done()
	t := h.clock.NewTicker(backupCheck)
	defer t.Stop()
	for {
		h.beat.Set(h.clock.Now())
		tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C():
		}
	}
}

// Stop ends the loop; it is idempotent.
func (h *hourly) Stop() error {
	if h.cancel != nil {
		h.cancel()
	}
	h.wg.Wait()
	return nil
}

// State implements health.Component.
func (h *hourly) State() health.State {
	if h.failed.Load() {
		return health.Recovering
	}
	return health.Healthy
}

// LastBeat implements health.Component.
func (h *hourly) LastBeat() time.Time { return h.beat.Last() }

// backupJob makes a verified online backup every interval, counted from the newest
// existing backup (spec 7.6). It is a supervised component.
type backupJob struct {
	slot chan struct{} // size 1, shared by all jobs of one directory
	hourly
	dbPath  string
	current func() *Loaded          // the configuration of a scheduled run
	s       database.BackupSettings // of this run
	log     zerolog.Logger
}

func (b *backupJob) Start(ctx context.Context) error {
	b.start(ctx, b.maybeBackup)
	return nil
}

func (b *backupJob) maybeBackup(ctx context.Context) {
	now, l := b.clock.Now(), b.current()
	b.s = backupSettings(l)
	newest, err := database.Newest(b.s.Dir, now)
	if err == nil && now.Sub(newest) < l.Result.Config.Storage.BackupInterval.D() {
		return
	}
	path, err := b.backup(ctx, now)
	if err != nil && ctx.Err() != nil {
		return // stopped meanwhile: nothing failed
	}
	b.failed.Store(err != nil)
	if err != nil {
		b.log.Error().Err(err).Msg("backup failed")
		return
	}
	b.log.Info().Str("path", path).Msg("backup written")
}

// backup uses its own connection: on the shared one, every collector waits for the VACUUM.
func (b *backupJob) backup(ctx context.Context, now time.Time) (string, error) {
	// A backup removes unfinished files, also the one another job is writing.
	// Not a mutex: a stopped job must not wait for the other one's backup.
	select {
	case b.slot <- struct{}{}:
		defer func() { <-b.slot }()
	case <-ctx.Done():
		return "", fmt.Errorf("app: wait for the running backup: %w", ctx.Err())
	}
	db, err := database.Open(ctx, b.dbPath)
	if err != nil {
		return "", fmt.Errorf("app: %w", err)
	}
	path, err := database.Backup(ctx, db, b.s, now)
	return path, errors.Join(err, db.Close())
}
