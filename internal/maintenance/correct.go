package maintenance

import (
	"context"
	"encoding/json"
	"time"

	"github.com/dombyte/pvmon/internal/storage"
)

// Audit actions of the data corrections (spec 10).
const (
	actionExclude = "data_exclude"
	actionSwap    = "data_swap"
)

// ApplyCorrection writes a data correction with its audit entry; the CLI is the actor.
func ApplyCorrection(ctx context.Context, st storage.CorrectionStore, now time.Time,
	c storage.Correction,
) error {
	action := actionExclude
	if c.Swap {
		action = actionSwap
	}
	slotTime := func(slot int64) string {
		return time.Unix(slot*storage.SlotSeconds, 0).UTC().Format(time.RFC3339)
	}
	detail, _ := json.Marshal(map[string]string{ //nolint:errcheck // strings always encode
		"meter": c.Meter, "channel": c.Channel,
		"from": slotTime(c.From), "to": slotTime(c.To),
	})
	return st.Correct(ctx, c, storage.AuditEntry{
		At: now.UnixMilli(), Actor: "cli", Action: action, Detail: string(detail),
	})
}
