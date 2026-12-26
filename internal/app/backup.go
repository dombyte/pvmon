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

// backupJob makes a verified online backup every interval, counted from the newest
// existing backup (spec 7.6). It is a supervised component.
type backupJob struct {
	dbPath   string
	s        database.BackupSettings
	interval time.Duration
	clock    util.Clock
	log      zerolog.Logger

	beat   health.Beat
	failed atomic.Bool
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func (b *backupJob) Start(ctx context.Context) error {
	b.beat.Set(b.clock.Now())
	ctx, b.cancel = context.WithCancel(ctx)
	b.wg.Add(1)
	go b.run(ctx)
	return nil
}

func (b *backupJob) run(ctx context.Context) {
	defer b.wg.Done()
	t := b.clock.NewTicker(backupCheck)
	defer t.Stop()
	for {
		b.beat.Set(b.clock.Now())
		b.maybeBackup(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C():
		}
	}
}

func (b *backupJob) maybeBackup(ctx context.Context) {
	now := b.clock.Now()
	newest, err := database.Newest(b.s.Dir)
	if err == nil && now.Sub(newest) < b.interval {
		return
	}
	path, err := b.backup(ctx, now)
	b.failed.Store(err != nil)
	if err != nil {
		b.log.Error().Err(err).Msg("backup failed")
		return
	}
	b.log.Info().Str("path", path).Msg("backup written")
}

// backup uses its own connection: on the shared one, every collector waits for the VACUUM.
func (b *backupJob) backup(ctx context.Context, now time.Time) (string, error) {
	db, err := database.Open(ctx, b.dbPath)
	if err != nil {
		return "", fmt.Errorf("app: %w", err)
	}
	path, err := database.Backup(ctx, db, b.s, now)
	return path, errors.Join(err, db.Close())
}

func (b *backupJob) Stop() error {
	if b.cancel != nil {
		b.cancel()
	}
	b.wg.Wait()
	return nil
}

func (b *backupJob) State() health.State {
	if b.failed.Load() {
		return health.Recovering
	}
	return health.Healthy
}

func (b *backupJob) LastBeat() time.Time { return b.beat.Last() }
