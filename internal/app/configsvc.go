package app

import (
	"context"
	"errors"
	"slices"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/configstore"
	"github.com/dombyte/pvmon/internal/http/handler"
	"github.com/dombyte/pvmon/internal/http/router"
	"github.com/dombyte/pvmon/internal/service"
	"github.com/dombyte/pvmon/internal/site"
)

func (r *runtime) collectorDeps() collector.Deps {
	return collector.Deps{
		Store: r.d.st.Collector(), Cache: r.d.cache, Bus: r.d.bus, Reporter: r.sup,
		Clock: r.o.Clock, Log: r.log,
	}
}

func (r *runtime) configHandlers(l *Loaded) router.ConfigHandlers {
	h := handler.NewConfig(r, service.NewProfiles(l.loader), r.log)
	return router.ConfigHandlers{
		Overview: h.Overview, Settings: h.Settings, PutSettings: h.PutSettings,
		Export: h.Export, Object: h.Object, PutObject: h.PutObject,
		DeleteObject: h.DeleteObject, Profiles: h.Profiles, PutObjects: h.PutObjects,
		Probe: h.Probe,
	}
}

// Overview implements handler.ConfigService: objects of the UI layer and the objects
// defined in config.yaml or env (locked), plus every UI setting.
func (r *runtime) Overview(context.Context) (configstore.Overview, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.current()
	ov := configstore.Overview{
		Rev: r.snap.Rev, Objects: []configstore.ObjectView{},
		Settings: map[string]configstore.SettingView{},
	}
	for _, kind := range []string{
		configstore.KindConnection, configstore.KindDevice, configstore.KindMeter,
	} {
		sec, _ := configstore.Section(kind) //nolint:errcheck // known kinds
		for _, id := range l.Result.ObjectIDs(sec) {
			if v, err := r.view(l, kind, id); err == nil {
				ov.Objects = append(ov.Objects, v)
			}
		}
	}
	for _, k := range config.UISettingKeys() {
		_, stored := r.snap.Settings[k]
		ov.Settings[k] = configstore.SettingView{
			Value: l.Result.Value(k), Locked: l.Result.Locked(k), Stored: stored,
		}
	}
	return ov, nil
}

// view returns one object: from the file/env layer when locked, else from the UI layer.
func (r *runtime) view(l *Loaded, kind, id string) (configstore.ObjectView, error) {
	sec, err := configstore.Section(kind)
	if err != nil {
		return configstore.ObjectView{}, err
	}
	if l.Result.Locked(sec + "." + id) {
		body, _ := l.Result.Object(sec, id)
		return configstore.ObjectView{Kind: kind, ID: id, Locked: true, Body: body}, nil
	}
	k := configstore.Key{Kind: kind, ID: id}
	o, ok := r.snap.Objects[k]
	if !ok {
		return configstore.ObjectView{}, configstore.ErrNotFound
	}
	return r.cs.View(k, o), nil
}

// Object implements handler.ConfigService.
func (r *runtime) Object(_ context.Context, kind, id string) (configstore.ObjectView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.view(r.current(), kind, id)
}

// PutObject implements handler.ConfigService.
func (r *runtime) PutObject(ctx context.Context, by, kind, id string, body map[string]any,
) (configstore.ObjectView, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.editable(kind, id); err != nil {
		return configstore.ObjectView{}, 0, err
	}
	k := configstore.Key{Kind: kind, ID: id}
	next, err := r.cs.WithObject(r.snap, k, body, by)
	if err != nil {
		return configstore.ObjectView{}, 0, err
	}
	change := configstore.Change{Kind: kind, ID: id, Body: body}
	if err := r.commit(ctx, next, by, change); err != nil {
		return configstore.ObjectView{}, 0, err
	}
	v, err := r.view(r.current(), kind, id)
	return v, r.snap.Rev, err
}

// DeleteObject implements handler.ConfigService.
func (r *runtime) DeleteObject(ctx context.Context, by, kind, id string) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.editable(kind, id); err != nil {
		return 0, err
	}
	next, err := r.cs.WithoutObject(r.snap, configstore.Key{Kind: kind, ID: id})
	if err != nil {
		return 0, err
	}
	if err := r.commit(ctx, next, by); err != nil {
		return 0, err
	}
	return r.snap.Rev, nil
}

// editable checks kind and ID and refuses objects owned by the file or env layer.
func (r *runtime) editable(kind, id string) error {
	sec, err := configstore.Section(kind)
	if err != nil {
		return err
	}
	if !config.IDPattern.MatchString(id) {
		return &configstore.ValidationError{Problems: []configstore.Problem{{
			Path: sec + "." + id, Message: "ID must match " + config.IDPattern.String(),
		}}}
	}
	if r.current().Result.Locked(sec + "." + id) {
		return configstore.ErrLocked
	}
	return nil
}

// PutSettings implements handler.ConfigService.
func (r *runtime) PutSettings(ctx context.Context, by string, set map[string]any,
) (configstore.Overview, error) {
	if err := r.putSettings(ctx, by, set); err != nil {
		return configstore.Overview{}, err
	}
	return r.Overview(ctx)
}

func (r *runtime) putSettings(ctx context.Context, by string, set map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range set {
		if r.current().Result.Locked(k) {
			return configstore.ErrLocked
		}
	}
	if err := checkRetention(set); err != nil {
		return err
	}
	next, err := r.cs.WithSettings(r.snap, set)
	if err != nil {
		return err
	}
	return r.commit(ctx, next, by)
}

// checkRetention refuses a new retention below config.MinRetention. A value that does not
// parse is reported by the validation of the whole configuration.
func checkRetention(set map[string]any) error {
	const key = "storage.retention"
	v, ok := set[key].(string)
	if !ok {
		return nil
	}
	if d, err := config.ParseDuration(v); err != nil || d.D() >= config.MinRetention {
		return nil
	}
	return &configstore.ValidationError{Problems: []configstore.Problem{{
		Path: key, Message: "must be >= 1y",
	}}}
}

// Export implements handler.ConfigService.
func (r *runtime) Export(context.Context) ([]byte, error) {
	return config.Export(r.current().Result) //nolint:wrapcheck // config errors carry their prefix
}

// commit validates next as a whole, stores it and applies it; the caller holds mu.
func (r *runtime) commit(ctx context.Context, next *configstore.Snapshot, by string,
	cs ...configstore.Change,
) error {
	prev := r.current()
	l, err := r.validated(next, cs)
	if err != nil {
		return err
	}
	rev, err := r.cs.Commit(ctx, r.snap, next, by)
	if err != nil || rev == r.snap.Rev {
		return err //nolint:wrapcheck // configstore errors carry their prefix
	}
	// The change is stored: a client that leaves now must not leave r.snap behind, or
	// every later save is a conflict.
	snap, err := r.cs.Load(context.WithoutCancel(ctx))
	if err != nil {
		// next is what was stored: apply it, else the change stays without effect.
		r.log.Warn().Err(err).Msg("read back the stored configuration")
		next.Rev = rev
		snap = next
	}
	r.snap = snap
	l.Site.Rev = rev
	r.apply(prev, l)
	return nil
}

// validated is the effective configuration over the UI layer of next, or every problem
// of it; cs are the object changes that made next. The caller holds mu.
func (r *runtime) validated(next *configstore.Snapshot, cs []configstore.Change,
) (*Loaded, error) {
	layer := next.Layer()
	probs := config.CheckLayer(layer)
	l, err := r.current().WithDB(layer, 0)
	var ve *config.ValidationError
	if errors.As(err, &ve) {
		probs = append(probs, ve.Problems...)
	} else if err != nil {
		return nil, err
	} else {
		// The database stays open until a restart: backups must copy that one.
		l.Result.Config.Storage.Path = r.o.Loaded.Result.Config.Storage.Path
		probs = append(probs, movedSecrets(r.current().Site, l, cs)...)
		probs = append(probs, newLooseStrings(r.current().Site, l.Site)...)
	}
	if len(probs) > 0 {
		return nil, problemsError(probs)
	}
	return l, nil
}

// newLooseStrings refuses a change that leaves a string without its total. One that is
// stored so already does not block other changes.
func newLooseStrings(prev, next *site.Site) config.Problems {
	var probs config.Problems
	for _, id := range next.Loose {
		if !slices.Contains(prev.Loose, id) {
			m := next.Meters[id]
			probs = append(probs, config.Problem{
				Path: "meters." + id + ".parent", Message: site.LooseString(m),
			})
		}
	}
	return probs
}

// movedSecrets refuses a password that was not entered for the address it would now be
// sent to: a device or a shared connection moved, and the stored secret would follow.
func movedSecrets(prev *site.Site, next *Loaded, cs []configstore.Change) config.Problems {
	var probs config.Problems
	for id, d := range next.Site.Devices {
		old, ok := prev.Devices[id]
		if ok && d.Password != "" && d.Connection != old.Connection && !enteredSecret(cs, id) {
			msg := "enter the secret again"
			if next.Result.Locked("devices." + id) {
				msg = "the password comes from config.yaml or env: set the address there too"
			}
			probs = append(probs, config.Problem{
				Path: "devices." + id + ".auth.password", Message: msg,
			})
		}
	}
	return probs
}

// enteredSecret reports whether the last change of device id carries a new password.
func enteredSecret(cs []configstore.Change, id string) bool {
	entered := false
	for _, c := range cs {
		if c.Kind == configstore.KindDevice && c.ID == id {
			auth, ok := c.Body["auth"].(map[string]any)
			entered = ok && auth["password"] != "" && auth["password"] != configstore.Masked &&
				auth["password"] != nil
		}
	}
	return entered
}

// PutObjects implements handler.ConfigService: several object changes as one revision, so
// the setup wizard can save a site that is only valid as a whole.
func (r *runtime) PutObjects(ctx context.Context, by string, base *int64,
	cs []configstore.Change,
) (configstore.Overview, error) {
	if err := r.putObjects(ctx, by, base, cs); err != nil {
		return configstore.Overview{}, err
	}
	return r.Overview(ctx)
}

func (r *runtime) putObjects(ctx context.Context, by string, base *int64,
	cs []configstore.Change,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if base != nil && *base != r.snap.Rev {
		return configstore.ErrConflict
	}
	next, err := r.withChanges(r.snap, cs, by)
	if err != nil {
		return err
	}
	return r.commit(ctx, next, by, cs...)
}

// withChanges applies the changes in order to a copy of base; the caller holds mu.
func (r *runtime) withChanges(base *configstore.Snapshot, cs []configstore.Change, by string,
) (*configstore.Snapshot, error) {
	next := base
	for _, c := range cs {
		if err := r.editable(c.Kind, c.ID); err != nil {
			return nil, err
		}
		k := configstore.Key{Kind: c.Kind, ID: c.ID}
		var err error
		if c.Body == nil {
			next, err = r.cs.WithoutObject(next, k)
		} else {
			next, err = r.cs.WithObject(next, k, c.Body, by)
		}
		if err != nil {
			return nil, err //nolint:wrapcheck // configstore errors carry their prefix
		}
	}
	return next, nil
}

func problemsError(ps config.Problems) error {
	var ve *config.ValidationError
	errors.As(ps.Err(), &ve) // sorted and without duplicates
	out := make([]configstore.Problem, len(ve.Problems))
	for i, p := range ve.Problems {
		out[i] = configstore.Problem{Path: p.Path, Message: p.Message}
	}
	return &configstore.ValidationError{Problems: out}
}
