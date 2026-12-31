package main

import (
	"errors"
	"fmt"
	"time"

	"github.com/dombyte/pvmon/internal/app"
	"github.com/dombyte/pvmon/internal/maintenance"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
)

type reclassArgs struct {
	config, meter string
	yes           bool
	class         storage.SeriesClass // from the configuration
	now           time.Time
}

func parseReclass(e env) (reclassArgs, error) {
	var a reclassArgs
	fs, cfg := newFlags("data reclass", e.stderr)
	fs.StringVar(&a.meter, "meter", "", "the meter whose history takes its current settings")
	fs.BoolVar(&a.yes, "yes", false, "write the change")
	if err := fs.Parse(e.args[1:]); err != nil || fs.NArg() > 0 || a.meter == "" {
		return a, fmt.Errorf("%s: %w", dataUsage, errUsage)
	}
	a.config = *cfg
	return a, nil
}

// runReclass implements "pvmon data reclass" (spec 13): the whole history of a meter counts
// as what the configuration says the meter is now. Same safety as the other corrections.
func runReclass(e env) (err error) {
	a, err := parseReclass(e)
	if err != nil {
		return err
	}
	l, err := loadStoredConfig(e, a.config)
	if err != nil {
		return err
	}
	m, ok := l.Site.Meters[a.meter]
	if !ok {
		return fmt.Errorf("meter %q is not configured: %w", a.meter, errUsage)
	}
	lock, err := lockDB(l.Result.Config.Storage.Path)
	if err != nil {
		return err
	}
	defer releaseLock(lock, e.stderr)
	now := util.NewRealClock().Now()
	db, st, err := openJob(e.ctx, l, now, app.LocalLocation())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	a.class = storage.SeriesClass{Role: m.Role, Category: m.Category, Nested: m.Nested()}
	a.now = now
	return reclass(e, a, st.Correction(), func() (string, error) {
		return app.BackupJobDB(e.ctx, l, db, now)
	})
}

// reclass prints what changes and, with --yes and something to change, backs up and writes.
func reclass(e env, a reclassArgs, st storage.CorrectionStore,
	backup func() (string, error),
) error {
	found, err := st.Reclassify(e.ctx, a.meter, a.class, nil)
	if err != nil {
		return err
	}
	for _, v := range found {
		writeLine(e.stdout, fmt.Sprintf("%s/%s: %s -> %s", v.Meter, v.Channel,
			className(v.Class), className(a.class)))
	}
	switch {
	case len(found) == 0:
		writeLine(e.stdout, "nothing to change")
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
	if err := maintenance.ApplyReclass(e.ctx, st, a.now, a.meter, a.class); err != nil {
		return err
	}
	writeLine(e.stdout, "done")
	return nil
}

func className(c storage.SeriesClass) string {
	out := c.Role
	if out == "" {
		return "unknown"
	}
	if c.Category != "" {
		out += "/" + c.Category
	}
	if c.Nested {
		out += " (part of another meter)"
	}
	return out
}
