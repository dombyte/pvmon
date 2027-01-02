package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"github.com/dombyte/pvmon/internal/auth"
	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/configstore"
	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/eventbus"
	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/http/handler"
	"github.com/dombyte/pvmon/internal/http/middleware"
	"github.com/dombyte/pvmon/internal/http/router"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/sitecalc"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
	"github.com/dombyte/pvmon/internal/ws"
)

// collectorPrefix names the supervised collectors ("collector:<device>+…"): /health is
// open, so the name carries no device address.
const collectorPrefix = "collector:"

// runtime owns what a change of the UI configuration rebuilds without restart (spec 3):
// the collectors, the site calculator, the backup job and the HTTP routes. It also
// implements handler.ConfigService. Changes are serialised by mu.
type runtime struct {
	heavy *middleware.Limiter // one for all route builds
	o     ServeOptions        // Loaded is the configuration at start; cur is the current one
	sup   *health.Supervisor
	d     liveDeps
	cs    *configstore.Service
	log   zerolog.Logger

	mu   sync.Mutex
	snap *configstore.Snapshot
	cur  util.Slot[*Loaded]
	mux  util.Slot[http.Handler]
	auth *auth.Service

	download *dbDownload
	buses    busRegistry   // transports of the running collectors, for the setup probe
	backups  chan struct{} // one backup of the directory at a time
	probeMu  sync.Mutex
}

// openConfig loads the UI configuration (creating secret.key on first start) and the
// effective configuration with it.
func openConfig(ctx context.Context, o ServeOptions, st *storage.Storage, log zerolog.Logger,
) (*configstore.Service, *configstore.Snapshot, *Loaded, error) {
	cs, err := CreateConfigStore(o.Loaded, st, o.Clock, true)
	if err != nil {
		return nil, nil, nil, err
	}
	snap, err := cs.Load(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("app: %w", err)
	}
	for k, obj := range snap.Objects {
		if len(obj.Unreadable) > 0 {
			log.Warn().Str("kind", k.Kind).Str("id", k.ID).Strs("secrets", obj.Unreadable).
				Msg("stored secrets cannot be decrypted (secret.key changed); enter them again")
		}
	}
	l, err := o.Loaded.WithDB(snap.Layer(), snap.Rev)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("app: with the UI configuration from the database: %w",
			err)
	}
	return cs, snap, l, nil
}

// CreateConfigStore builds the config service; create makes secret.key when missing
// (server), CLI jobs read without creating it.
func CreateConfigStore(l *Loaded, st *storage.Storage, clock util.Clock, create bool,
) (*configstore.Service, error) {
	key := filepath.Join(filepath.Dir(l.Result.Config.Storage.Path), "secret.key")
	c, err := configstore.LoadKey(key, create, rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	secrets := map[string][]string{}
	for sec, paths := range config.SecretPaths() {
		secrets[strings.TrimSuffix(sec, "s")] = paths
	}
	cs, err := configstore.New(configstore.Settings{
		Secrets: secrets, SettingKeys: config.UISettingKeys(),
	}, configstore.Deps{Store: st.Config(), Sealer: c, Clock: clock})
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	return cs, nil
}

// runtimeDeps are the parts the runtime is built from.
type runtimeDeps struct {
	o    ServeOptions
	sup  *health.Supervisor
	d    liveDeps
	cs   *configstore.Service
	snap *configstore.Snapshot
}

func newRuntime(rd runtimeDeps, log zerolog.Logger) *runtime {
	r := &runtime{
		backups: make(chan struct{}, 1),
		o:       rd.o, sup: rd.sup, d: rd.d, cs: rd.cs, snap: rd.snap, log: log,
		download: &dbDownload{dbPath: rd.o.Loaded.Result.Config.Storage.Path, clock: rd.o.Clock},
	}
	r.cur.Store(rd.o.Loaded)
	r.heavy = middleware.NewLimiter(
		rd.o.Loaded.Result.Config.App.RequestTimeout.D()/slotWaitShare, log)
	return r
}

// current returns the configuration in effect.
func (r *runtime) current() *Loaded {
	l, _ := r.cur.Load() // stored in newRuntime
	return l
}

// register adds every component for the configuration at start; Run starts them.
func (r *runtime) register() {
	l := r.current()
	r.setCollectors(nil, l)
	r.setSitecalc(l)
	r.setBackup(l)
	r.sup.Add("daily", r.newDailyJob, backupCheck*graceIntervals)
	r.setHub()
}

// setHub (re)builds the WebSocket hub; replacing it closes every connection.
func (r *runtime) setHub() {
	r.sup.Set("ws", func() (health.Component, error) {
		return ws.NewHub(r.current().Site, r.d.cache, r.d.bus, r.o.Clock, r.d.hub)
	}, graceIntervals*sitecalc.Refresh)
}

// apply puts a new configuration into effect: only what changed is rebuilt, the routes
// always (they carry the site and the settings), and clients get site_changed.
func (r *runtime) apply(prev, next *Loaded) {
	r.cur.Store(next)
	logNewWarnings(r.log, prev, next)
	if siteChanged(prev, next) {
		r.setCollectors(prev, next)
		r.setSitecalc(next)
	}
	r.mux.Store(r.routes(next))
	// After the new routes: a client that reconnects must log in.
	if prev.Result.Config.Auth.PublicRead && !next.Result.Config.Auth.PublicRead {
		r.setHub()
	}
	r.d.bus.Publish(eventbus.SiteChanged{Rev: next.Site.Rev, Keys: next.Site.LiveKeys()})
	r.log.Info().Int64("config_rev", next.Site.Rev).Msg("configuration applied")
}

// logNewWarnings logs the warnings of next that prev did not have.
func logNewWarnings(log zerolog.Logger, prev, next *Loaded) {
	for _, w := range next.Result.Warnings {
		if !slices.Contains(prev.Result.Warnings, w) {
			log.Warn().Msg(w)
		}
	}
}

// siteChanged reports whether anything the collectors or sitecalc use has changed.
func siteChanged(a, b *Loaded) bool {
	ca, cb := a.Result.Config, b.Result.Config
	return ca.Site.Interval != cb.Site.Interval ||
		!reflect.DeepEqual(ca.Connections, cb.Connections) ||
		!reflect.DeepEqual(ca.Devices, cb.Devices) || !reflect.DeepEqual(ca.Meters, cb.Meters) ||
		!reflect.DeepEqual(a.Site.Devices, b.Site.Devices) // an edited local profile
}

// setCollectors rebuilds one collector per connection of next that has devices; devices
// that left the site are forgotten by health. All old collectors stop first: a device
// that moved to another connection must not be polled by two of them.
func (r *runtime) setCollectors(prev, next *Loaded) {
	s := next.Site
	r.dropCollectors()
	if prev != nil {
		r.forgetDevices(prev, next)
	}
	r.retireSeries(s)
	o := r.o
	o.Loaded = next
	logOverrides(s, r.log)
	for _, conn := range s.Connections {
		if len(conn.Devices) == 0 {
			continue // a collector without devices has nothing to poll
		}
		name := collectorPrefix + strings.Join(conn.Devices, "+")
		r.sup.Set(name, collectorFactory(o, conn, r.collectorDeps(), &r.buses),
			collectorGrace(s, conn))
	}
}

// retireSeries ends the series of what left the configuration; no collector runs here. An
// empty site is the first start before the setup wizard and ends nothing.
func (r *runtime) retireSeries(s *site.Site) {
	var keys []storage.SeriesKey
	for _, si := range s.Series() {
		keys = append(keys, storage.SeriesKey{Meter: si.Meter, Channel: si.Channel})
	}
	if len(keys) == 0 {
		return
	}
	keys = append(keys, hiddenInputs(s)...)
	ctx, cancel := context.WithTimeout(context.Background(), retireTimeout)
	defer cancel()
	slot := r.o.Clock.Now().Unix() / storage.SlotSeconds
	if err := r.d.st.Collector().Retire(ctx, slot, keys); err != nil {
		r.log.Error().Err(err).Msg("removed meters not ended; their past totals can be wrong")
	}
}

// hiddenInputs names every block: a collector can read a counter of a block for the shares
// of a string, also of a block with a meter, and stores it under that name.
func hiddenInputs(s *site.Site) []storage.SeriesKey {
	var out []storage.SeriesKey
	for id, d := range s.Devices {
		for block := range d.Profile.Blocks {
			out = append(out, storage.SeriesKey{Meter: collector.HiddenMeter(id, block)})
		}
	}
	return out
}

const retireTimeout = 10 * time.Second

// minCollectorGrace covers the loop blocked on the database: a flush and a status write,
// 5 s each, on a slow disk. A restart there drops the buckets in memory.
const minCollectorGrace = 30 * time.Second

func collectorGrace(s *site.Site, c *site.Connection) time.Duration {
	return max(graceIntervals*longestInterval(s, c), minCollectorGrace)
}

// dropCollectors removes every collector.
func (r *runtime) dropCollectors() {
	for _, name := range r.sup.Names() {
		if strings.HasPrefix(name, collectorPrefix) {
			r.sup.Remove(name)
		}
	}
	r.buses.clear()
}

func logOverrides(s *site.Site, log zerolog.Logger) {
	for id, d := range s.Devices {
		if d.Profile.Overrides {
			log.Info().Str("device", id).Str("profile", d.Profile.Profile.ID).
				Str("path", d.Profile.Path).Msg("local profile replaces the built-in one")
		}
	}
}

func (r *runtime) forgetDevices(prev, next *Loaded) {
	for id := range prev.Site.Devices {
		if _, ok := next.Site.Devices[id]; !ok {
			r.sup.ForgetDevice(id)
		}
	}
}

func (r *runtime) setSitecalc(l *Loaded) {
	r.sup.Set("sitecalc", func() (health.Component, error) {
		return sitecalc.New(l.Site, r.d.cache, r.d.bus, r.o.Clock)
	}, graceIntervals*sitecalc.Refresh)
}

// setBackup registers the backup job once: it reads the settings at every run. A rebuild
// would have to wait for a running backup, and a stop that takes too long ends pvmon.
func (r *runtime) setBackup(l *Loaded) {
	r.sup.Set("backup", func() (health.Component, error) {
		return &backupJob{
			slot:   r.backups,
			hourly: hourly{clock: r.o.Clock}, dbPath: l.Result.Config.Storage.Path,
			current: r.current, log: r.log.With().Str("component", "backup").Logger(),
		}, nil
	}, backupCheck*graceIntervals)
}

// newDailyJob reads the configuration at every run, so a change needs no rebuild.
func (r *runtime) newDailyJob() (health.Component, error) {
	return &dailyJob{
		minKeep: config.MinRetention,
		hourly:  hourly{clock: r.o.Clock}, current: r.current, st: r.d.st, loc: r.o.Location,
		backup: r.backupNow, log: r.log.With().Str("component", "daily").Logger(),
	}, nil
}

// slotWaitShare: a heavy request waits half of the write timeout for a slot at most.
const slotWaitShare = 2

// recentBackup is how old a backup may be to still stand for the data due for a purge.
const recentBackup = 24 * time.Hour

// backupNow backs up unless a recent backup exists: a purge that keeps failing must not
// fill the disk. It does not prune; the backup job does that on its own schedule.
func (r *runtime) backupNow(ctx context.Context) error {
	l := r.current()
	s := jobBackupSettings(l)
	now := r.o.Clock.Now()
	if newest, err := database.Newest(s.Dir, now); err == nil && now.Sub(newest) < recentBackup {
		return nil
	}
	b := &backupJob{slot: r.backups, dbPath: l.Result.Config.Storage.Path, s: s}
	_, err := b.backup(ctx, now)
	return err
}

// routes builds the mux for a configuration; the middleware chain around it is fixed.
func (r *runtime) routes(l *Loaded) http.Handler {
	o := r.o
	o.Loaded = l
	cfg := l.Result.Config
	//nolint:errcheck // deps set
	ah, _ := handler.NewAuth(r.auth, cfg.Auth.PublicRead, o.Clock, o.Location, r.log)
	h := handlers(o, r.sup, r.d, authHandlers(ah, r.download), r.log)
	h.Config = r.configHandlers(l)
	h.Energy, h.Gauge = r.heavy.Wrap(h.Energy), r.heavy.Wrap(h.Gauge)
	h.Report = r.heavy.Wrap(h.Report)
	return router.New(h, router.Guards{
		Read: middleware.Read(cfg.Auth.PublicRead, r.log), Admin: middleware.Admin(r.log),
	})
}

// ServeHTTP dispatches to the routes of the current configuration.
func (r *runtime) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	h, _ := r.mux.Load() // stored before the server starts
	h.ServeHTTP(w, req)
}
