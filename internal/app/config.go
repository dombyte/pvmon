// Package app is the composition root: it loads the configuration, maps it onto the
// Settings and Specs of every package and builds all components (Create* factories).
// Together with cmd it is the only importer of internal/config.
package app

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
)

// Loaded is the validated configuration with the site built from it.
type Loaded struct {
	Result *config.Result
	Site   *site.Site

	src     config.Source // the layers it was loaded from, for WithDB
	builtin fs.FS
	loader  *profile.Loader
}

// LoadConfig loads the layered configuration and builds the site; the site rules run as
// config.Rules so every problem is reported at once with its path.
func LoadConfig(src config.Source, builtin fs.FS) (*Loaded, error) {
	dir := "."
	if src.File != "" {
		dir = filepath.Dir(src.File)
	}
	return loadConfig(src, builtin, func(string) string { return dir },
		func(string) bool { return false })
}

// loadConfig loads with profileDir giving the base directory of a device's relative
// profile path.
// managed reports a meter of the UI whose parent no file or variable sets.
func loadConfig(src config.Source, builtin fs.FS, profileDir func(device string) string,
	managed func(meter string) bool,
) (*Loaded, error) {
	loader, err := profile.NewLoader(builtin, os.ReadFile)
	if err != nil {
		return nil, fmt.Errorf("app: profiles: %w", err)
	}
	var built *site.Site
	rule := func(cfg *config.Config) config.Problems {
		s, probs := buildSite(cfg, profileDir, loader, managed)
		built = s
		return probs
	}
	res, err := config.Load(src, rule)
	if err != nil && src.DB == nil {
		// The file and env may complete an object of the UI: with a database, check only
		// the settings now and everything in WithDB.
		src.SettingsOnly = true
		if r, serr := config.Load(src, rule); serr == nil && exists(r.Config.Storage.Path) {
			res, err = r, nil
		}
		src.SettingsOnly = false
	}
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	res.Warnings = append(res.Warnings, siteWarnings(built)...)
	return &Loaded{
		Result: res, Site: built, src: src, builtin: builtin, loader: loader,
	}, nil
}

// siteWarnings are the warnings of the built site.
func siteWarnings(s *site.Site) []string {
	if s == nil {
		return nil
	}
	return append(slices.Clone(s.Warnings), powerWarnings(s)...)
}

// powerWarnings names the devices whose readings nothing checks for plausibility.
func powerWarnings(s *site.Site) []string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(s.Devices)) {
		if p := s.Devices[id].Profile; p != nil && p.MaxPower == 0 {
			out = append(out, fmt.Sprintf("devices.%s: profile %s has no max_power: "+
				"a garbled reading is stored as it is", id, p.ID))
		}
	}
	return out
}

// WithDB loads the same file and env layers again over the UI configuration layer of
// revision rev (spec 3: defaults → DB → file → env). Relative profile paths of devices
// from the UI layer are resolved against the data directory (spec 4.5).
func (l *Loaded) WithDB(layer map[string]any, rev int64) (*Loaded, error) {
	src := l.src
	src.DB = layer
	fileDir, dataDir := l.Result.Dir, filepath.Dir(l.Result.Config.Storage.Path)
	next, err := loadConfig(src, l.builtin, func(device string) string {
		if l.Result.Locked("devices." + device) {
			return fileDir
		}
		return dataDir
	}, func(meter string) bool {
		meters, ok := layer["meters"].(map[string]any)
		if !ok {
			return false
		}
		_, stored := meters[meter]
		return stored && !l.Result.Locked("meters."+meter+".parent")
	})
	if err != nil {
		return nil, err
	}
	next.Site.Rev = rev
	return next, nil
}

// defaultTimeout applies to devices with an inline address and no timeout (the default of
// a connection's timeout, spec 4.3).
const defaultTimeout = 2 * time.Second

// buildSite resolves profiles and builds the site; problems carry config paths.
func buildSite(cfg *config.Config, profileDir func(device string) string,
	loader *profile.Loader, managed func(meter string) bool,
) (*site.Site, config.Problems) {
	var probs config.Problems
	spec := site.Spec{
		Name:        cfg.Site.Name,
		Connections: map[string]site.ConnectionSpec{},
		Devices:     map[string]site.DeviceSpec{},
		Meters:      map[string]site.MeterSpec{},
	}
	for id, c := range cfg.Connections {
		spec.Connections[id] = connectionSpec(c)
	}
	for id, d := range cfg.Devices {
		p, err := loader.Load(d.Profile, profileDir(id))
		if err != nil {
			probs = append(probs, config.Problem{
				Path:    "devices." + id + ".profile",
				Message: err.Error(),
			})
		}
		spec.Devices[id] = deviceSpec(d, p, cfg.Site.Interval.D())
	}
	for id, m := range cfg.Meters {
		s := meterSpec(m)
		s.Adopt = managed(id)
		spec.Meters[id] = s
	}
	s, err := site.Build(spec)
	var se *site.Error
	if errors.As(err, &se) {
		for _, p := range se.Problems {
			probs = append(probs, config.Problem{Path: p.Path, Message: p.Message})
		}
	}
	return s, probs
}

func connectionSpec(c config.Connection) site.ConnectionSpec {
	return site.ConnectionSpec{
		Address: c.Address, Timeout: c.Timeout.D(),
		Serial: site.Serial{
			Speed: c.Speed, DataBits: c.DataBits, Parity: c.Parity,
			StopBits: c.StopBits,
		},
	}
}

// deviceSpec maps a device; it polls at the site interval unless it sets its own.
func deviceSpec(d config.Device, p *profile.Loaded, siteInterval time.Duration) site.DeviceSpec {
	interval := d.Interval.D()
	if interval == 0 {
		interval = siteInterval
	}
	timeout := d.Timeout.D()
	if d.Connection == "" && timeout == 0 {
		timeout = defaultTimeout
	}
	return site.DeviceSpec{
		Connection: d.Connection, Address: d.Address, Unit: d.Unit, Profile: p,
		Interval: interval, Timeout: timeout, Read: d.Read, Rollover: d.Rollover,
		Netting: d.Netting, History: d.History, User: d.Auth.User,
		Password: d.Auth.Password.Value(), Insecure: d.InsecureTLS,
	}
}

func meterSpec(m config.Meter) site.MeterSpec {
	return site.MeterSpec{
		Device: m.Device, Source: m.Source, Role: m.Role, Category: m.Category,
		Parent: m.Parent, Label: m.Label, KWp: m.KWp, CapacityWh: m.Capacity.Wh(),
		Critical: m.Critical, Reverse: m.Reverse,
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
