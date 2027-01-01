package storage

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// SlotSeconds is the length of a bucket (spec 5.2): slot = unix seconds / 900.
const SlotSeconds = 900

// Domain is a write domain (spec 7.5).
type Domain int

// Write domains.
const (
	DomainCollector Domain = iota + 1
	DomainDerive
	DomainConfig
	DomainAuth
	DomainCLI
	DomainRetention
)

func (d Domain) String() string {
	return [...]string{"none", "collector", "derive", "config", "auth", "cli", "retention"}[d]
}

// DomainError is returned for a write outside the caller's domain.
type DomainError struct {
	Domain Domain
	Table  string
}

func (e *DomainError) Error() string {
	return fmt.Sprintf("storage: %s may not write %s", e.Domain, e.Table)
}

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("storage: not found")

// Bucket flags (spec 7.1).
const (
	FlagEstimated = 1
	FlagGap       = 2
	FlagResetSeen = 4
	FlagImported  = 8
	// FlagUnplaced marks a slot of a Span: its stored Wh is not all that flowed in it.
	FlagUnplaced = 16
)

// SeriesKey identifies a series by meter and channel.
type SeriesKey struct {
	Meter   string
	Channel string
}

// SeriesDef describes a series to ensure.
type SeriesDef struct {
	SeriesKey
	Kind   int
	Origin int
	Hidden bool
	Unit   string
	Source string // what the series is read from and how; "" = not recorded
	Class  SeriesClass
}

// SeriesClass is what a series counts as in the site totals; Role "" = unknown.
type SeriesClass struct {
	Role     string
	Category string
	Nested   bool
}

// StoredSeries is a series with what it counted as and where its data ends.
type StoredSeries struct {
	ID int64
	SeriesKey
	Class  SeriesClass
	Closed bool  // replaced by a series of another class
	Last   int64 // slot of its newest data
	Until  int64 // slot its meter stopped writing it at, 0 while it is active
}

// CounterState is the persisted state of one counter input (spec 5.3).
type CounterState struct {
	SeriesID int64
	Raw      *float64 // last raw value; nil before the first reading
	At       int64    // unix ms of Raw
	Seen     int64    // unix ms of the last poll that read the counter (restart point)
	ResetAt  int64    // unix ms of the last confirmed daily reset of its group; 0 = none
	GapFrom  int64    // unix ms of the first outage since Raw changed; 0 = none
	Reversed *bool    // the meter was reversed when it was read; nil = not known
	Source   string   // the register that was read and how; "" = not known
}

// GaugeBucket is a (partial) 15-minute gauge aggregate; partials of a slot are merged.
type GaugeBucket struct {
	SeriesID int64
	Slot     int64
	Avg      float64
	Min      float64
	Max      float64
	Cover    int // covered seconds
}

// EnergyBucket is energy booked into a slot; Wh of a flush is added to the stored value.
type EnergyBucket struct {
	SeriesID int64
	Slot     int64
	Wh       float64
	Counter  *float64 // raw counter at the end of the slot part, nil when integrated
	Flags    int
}

// Span is energy that flowed somewhere in the slots First..Last, at times that nothing
// measured (spec 5.3). It is in no bucket.
type Span struct {
	SeriesID    int64
	First, Last int64
	Wh          float64
}

// Batch is everything one collector writes in one transaction.
type Batch struct {
	Progress func() // optional: called while a large batch is written
	Gauges   []GaugeBucket
	Energy   []EnergyBucket
	Counters []CounterState
	Spans    []Span
	// TodayStart is the first slot of the current local day; writes to earlier slots
	// invalidate the derived cache of their periods in the same transaction.
	TodayStart int64
	// Replayed removes the waiting readings that this batch books.
	Replayed []Replayed
}

// PendingPoll is a reading that waits until the server clock is confirmed (spec 5.2).
type PendingPoll struct {
	ID     int64
	Device string
	Boot   string // boot of the machine it was taken in
	Up     int64  // ms since that boot
	At     int64  // unix ms of the unconfirmed clock
	Source string // what was read and how; another one cannot decode Raw
	Raw    []byte
}

// Replayed names the waiting readings of a device up to and including ID UpTo.
type Replayed struct {
	Device string
	UpTo   int64
}

// ConnectionRegister is the status register that holds the connection of a device; it
// never clashes with a profile status name (those are identifiers).
const ConnectionRegister = "@connection"

// Codes of ConnectionRegister.
const (
	ConnectionOnline  int64 = 0
	ConnectionOffline int64 = 1
	ConnectionStopped int64 = 2 // pvmon stopped polling: no data until the next change
	ConnectionStale   int64 = 3 // the device answers, but a PV counter is frozen
	// ConnectionStoppedDown is a stop while the last reading was already older than the
	// stop: the next run must not bridge from it.
	ConnectionStoppedDown int64 = 4
)

// StatusEvent is a status change of a device register.
type StatusEvent struct {
	Device   string
	Register string
	At       int64 // unix ms
	Code     int64 // raw code; level and texts come from the profile (spec 12)
}

// CollectorStore is the write interface of collectors.
type CollectorStore interface {
	EnsureSeries(ctx context.Context, slot int64, defs []SeriesDef) (map[SeriesKey]int64, error)
	CounterStates(ctx context.Context, ids []int64) (map[int64]CounterState, error)
	// Retire ends at slot what the configuration no longer has: current names every series
	// of it.
	Retire(ctx context.Context, slot int64, current []SeriesKey) error
	// SeriesID returns the active series of a meter channel, or ErrNotFound.
	SeriesID(ctx context.Context, key SeriesKey) (int64, error)
	Flush(ctx context.Context, b Batch) error
	AddPending(ctx context.Context, p PendingPoll) error
	// Pending returns the waiting readings of a device, oldest first.
	Pending(ctx context.Context, device string) ([]PendingPoll, error)
	AddStatus(ctx context.Context, events []StatusEvent) error
	LastStatus(ctx context.Context, device string) (map[string]StatusEvent, error)
}

// ReadStore is the read interface for services and replay tests.
type ReadStore interface {
	EnergyBuckets(ctx context.Context, seriesID, from, to int64) ([]EnergyBucket, error)
	GaugeBuckets(ctx context.Context, seriesID, from, to int64) ([]GaugeBucket, error)
	SeriesID(ctx context.Context, key SeriesKey) (int64, error)
	// ClassedSeries returns the series with a known class and data.
	ClassedSeries(ctx context.Context) ([]StoredSeries, error)
	// ActiveFrom returns the slot each series begins at.
	ActiveFrom(ctx context.Context, ids []int64) (map[int64]int64, error)
	// FirstSlot returns the earliest stored slot, without the buckets of an unset clock;
	// ok is false without data.
	FirstSlot(ctx context.Context) (slot int64, ok bool, err error)
	// SumEnergyMany sums several series over slots [from, to) in one grouped query.
	// Closed counts only the buckets before closedBefore without the gap flag, so a
	// caller can compare it with the number of closed slots. Series without buckets are
	// absent from the map.
	SumEnergyMany(ctx context.Context, ids []int64, from, to, closedBefore int64,
	) (map[int64]EnergySum, error)
	// CountSlots counts the measured and estimated slots of several series in [from, to),
	// one grouped query per chunk. Series without buckets are absent from the map.
	CountSlots(ctx context.Context, ids []int64, from, to int64) (map[int64]SlotCount, error)
	// Spans returns the spans of several series that overlap the slots [from, to).
	Spans(ctx context.Context, ids []int64, from, to int64) ([]Span, error)
	// Carry returns the carried energy (spec 7.4) per series ID; absent = 0.
	Carry(ctx context.Context, ids []int64) (map[int64]float64, error)
	// StatusEvents returns a device's status changes in [from, to) (unix ms), newest first
	// and at most limit. Below the limit, the change of each register active at from follows.
	StatusEvents(ctx context.Context, device string, from, to int64, limit int,
	) ([]StatusEvent, error)
	// EachStatus calls f, oldest first, for the change of each register active at from and
	// then for every change in [from, to). It keeps no list, so it has no limit. f must not
	// call the store.
	EachStatus(ctx context.Context, device string, from, to int64, f func(StatusEvent)) error
}

// EnergySum is the grouped sum of one series over a slot range.
type EnergySum struct {
	Wh        float64
	Buckets   int  // buckets in the range
	Closed    int  // buckets before closedBefore without FlagGap
	Estimated bool // any bucket flagged FlagEstimated or FlagGap
	Imported  bool // any bucket flagged FlagImported: one bucket holds a whole day (7.8)
}

// SlotCount counts the slots of one series by quality. A slot with a gap, or whose
// energy is partly in a span, is neither.
type SlotCount struct {
	Measured  int
	Estimated int
}

// DeriveStore is the write interface of derive: the derived cache only (spec 7.3).
type DeriveStore interface {
	// CacheGet returns the cached values of keys.
	CacheGet(ctx context.Context, keys []string) (map[string]string, error)
	// CacheGen returns the cache generation, taken before the buckets are read.
	CacheGen() int64
	// CachePut stores values (JSON), replacing older entries, unless a past
	// slot was written since gen (the values may be stale then).
	CachePut(ctx context.Context, gen int64, entries map[string]string) error
	// CacheDropOpen deletes the entries of the periods that are not over on today
	// ("2006-01-02"): a clock that ran ahead stored them.
	CacheDropOpen(ctx context.Context, today string) error
}

// RetentionStore is the write interface of the retention job (spec 7.4).
type RetentionStore interface {
	// HasData reports whether any bucket lies in the slots [from, to).
	HasData(ctx context.Context, from, to int64) (bool, error)
	// OldestSlot returns the earliest slot of any bucket; ok is false without data.
	OldestSlot(ctx context.Context) (slot int64, ok bool, err error)
	// Purge deletes everything before cut, adds the energy to carry and returns the
	// number of rows deleted.
	Purge(ctx context.Context, cut time.Time) (int64, error)
}

// ErrPurged means the retention has already deleted data: an import could book again what
// is in carry.
var ErrPurged = errors.New("storage: the retention has purged data, import is not possible")

// ErrAlreadyImported means the database already holds an import; a second one would book
// the same history twice.
var ErrAlreadyImported = errors.New("storage: database already holds an import")

// ImportSeries is the history of one energy series written by an import.
type ImportSeries struct {
	Def     SeriesDef
	Buckets []EnergyBucket // SeriesID is ignored; slots must be free
	Carry   float64        // Wh before the first bucket (spec 7.4); 0 = none
	Before  int64          // the carry ends at this slot when there is no bucket
}

// ImportBatch is everything an import writes in one transaction.
type ImportBatch struct {
	Source string // recorded as meta import_source
	Series []ImportSeries
	Status []StatusEvent
	Audit  AuditEntry
}

// ImportStore is the write interface of the import CLI job (domain cli).
type ImportStore interface {
	// ImportSource returns the recorded import source, "" when nothing was imported.
	ImportSource(ctx context.Context) (string, error)
	// FirstSlot is ReadStore.FirstSlot.
	FirstSlot(ctx context.Context) (slot int64, ok bool, err error)
	// Import writes the batch in one transaction and drops the derived cache.
	Import(ctx context.Context, b ImportBatch) error
}

// ErrConflict is returned when a write collides with an existing row (duplicate name).
var ErrConflict = errors.New("storage: conflict")

// ErrLastUser is returned when the last user would be deleted (spec 10).
var ErrLastUser = errors.New("storage: the last user cannot be deleted")

// User is an admin account (spec 10).
type User struct {
	ID        int64
	Name      string
	PwHash    string
	Lang      string
	CreatedAt int64 // unix ms
	LastLogin int64 // unix ms; 0 = never
}

// Session is a login session; only the SHA-256 of its token is stored.
type Session struct {
	TokenHash []byte
	UserID    int64
	CreatedAt int64 // unix ms
	LastSeen  int64 // unix ms
}

// APIToken is an API token; only the SHA-256 of its secret is stored.
type APIToken struct {
	ID         string
	SecretHash []byte
	Name       string
	Scope      string
	UserID     int64 // 0 = created by a CLI job
	CreatedAt  int64 // unix ms
	ExpiresAt  int64 // unix ms; 0 = never
	LastUsed   int64 // unix ms; 0 = never
}

// AuditEntry is one row of the audit log (spec 10).
type AuditEntry struct {
	ID     int64
	At     int64 // unix ms
	Actor  string
	Action string
	Detail string // JSON, never secrets
}

// LoginRecord is what a successful login writes in one transaction.
type LoginRecord struct {
	UserID int64
	At     int64  // unix ms
	PwHash string // upgraded hash; "" keeps the stored one
	// Verified is the hash the password was checked against. The login fails with
	// ErrNotFound when the stored one is another by now.
	Verified string
	Session  Session
	Audit    AuditEntry
}

// AuthStore is the write interface of the auth service and the user/token CLI jobs. Every
// change writes its audit entry in the same transaction.
type AuthStore interface {
	CountUsers(ctx context.Context) (int, error)
	// CreateUser inserts u; onlyFirst refuses with ErrConflict once any user exists.
	CreateUser(ctx context.Context, u User, onlyFirst bool, a AuditEntry) (int64, error)
	UserByName(ctx context.Context, name string) (User, error)
	UserByID(ctx context.Context, id int64) (User, error)
	Users(ctx context.Context) ([]User, error)
	// DeleteUser removes a user with its sessions and tokens; ErrLastUser for the last one.
	DeleteUser(ctx context.Context, id int64, a AuditEntry) error
	// SetPassword replaces the hash and deletes every session of the user.
	SetPassword(ctx context.Context, id int64, hash string, a AuditEntry) error
	RecordLogin(ctx context.Context, r LoginRecord) error
	Session(ctx context.Context, tokenHash []byte) (Session, error)
	TouchSession(ctx context.Context, tokenHash []byte, at int64) error
	DeleteSession(ctx context.Context, tokenHash []byte, a AuditEntry) error
	// PurgeSessions deletes sessions last seen before idleBefore or created before
	// createdBefore (unix ms).
	PurgeSessions(ctx context.Context, idleBefore, createdBefore int64) error
	CreateToken(ctx context.Context, t APIToken, a AuditEntry) error
	Token(ctx context.Context, id string) (APIToken, error)
	Tokens(ctx context.Context) ([]APIToken, error)
	DeleteToken(ctx context.Context, id string, a AuditEntry) error
	TouchToken(ctx context.Context, id string, at int64) error
	AddAudit(ctx context.Context, a AuditEntry) error
	// AuditLog returns the entries in [from, to) (unix ms), newest first, at most limit.
	AuditLog(ctx context.Context, from, to int64, limit int) ([]AuditEntry, error)
}

// ConfigObject is one object of the UI configuration (spec 7.1).
type ConfigObject struct {
	Kind      string // connection | device | meter
	ID        string
	Body      string // JSON; secrets as enc:v1:<base64>
	UpdatedAt int64  // unix ms
	UpdatedBy string
}

// ConfigKey names one object of the UI configuration.
type ConfigKey struct{ Kind, ID string }

// ConfigState is the stored UI configuration with its revision (0 = never saved).
type ConfigState struct {
	Rev      int64
	Objects  []ConfigObject
	Settings map[string]string // key → JSON value
}

// ConfigChange is one saved UI change. It is written with revision BaseRev+1, its history
// snapshot and its audit entry in one transaction.
type ConfigChange struct {
	BaseRev  int64 // ErrConflict when the stored revision differs
	Put      []ConfigObject
	Delete   []ConfigKey
	Set      map[string]string // setting key → JSON value
	Unset    []string
	At       int64 // unix ms
	By       string
	Snapshot string // JSON of the whole UI configuration after the change
	Audit    AuditEntry
}

// ConfigStore is the interface of the config service and the config CLI jobs.
type ConfigStore interface {
	ConfigState(ctx context.Context) (ConfigState, error)
	// ApplyConfig writes c and returns the new revision.
	ApplyConfig(ctx context.Context, c ConfigChange) (int64, error)
}

// Errors of a data correction.
var (
	ErrNoSeries     = errors.New("storage: no such series")
	ErrManySeries   = errors.New("storage: the channel has more than one series")
	ErrSpanCrosses  = errors.New("storage: a span of unplaced energy crosses the range edge")
	ErrCarried      = errors.New("storage: energy before is one carried sum without times")
	ErrImportedDay  = errors.New("storage: a range edge splits an imported day")
	ErrGridClass    = errors.New("storage: the grid history keeps its class")
	ErrMeterChanged = errors.New("storage: a meter of this role was removed or renamed; " +
		"import before you change meters")
)

// Correction names a data correction (spec 13). Slots From (included) to To (excluded).
type Correction struct {
	Meter    string
	Channel  string // exclude only
	Swap     bool   // swap energy_in and energy_out and turn the power around
	From, To int64
}

// ChannelSum is what a correction touches of one channel.
type ChannelSum struct {
	Channel string
	Buckets int
	Wh      float64
	Spans   int
	SpanWh  float64
	Gauges  int
}

// CorrectionStore is the write interface of the data correction CLI jobs.
type CorrectionStore interface {
	Preview(ctx context.Context, c Correction) ([]ChannelSum, error)
	Correct(ctx context.Context, c Correction, audit AuditEntry) error
	// Reclassify returns the series of a meter that count as something else than class, and
	// with an audit entry gives them that class.
	Reclassify(ctx context.Context, meter string, class SeriesClass, audit *AuditEntry,
	) ([]StoredSeries, error)
}
