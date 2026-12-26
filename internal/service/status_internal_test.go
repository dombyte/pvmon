package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/storage"
)

// A register of the previous profile must not keep the device on "notice".
func TestLevelChangesSkipUnknownRegisters(t *testing.T) {
	t.Parallel()
	s := &Devices{loc: time.UTC}
	got := s.levelChanges(&profile.Profile{}, []storage.StatusEvent{
		{Register: "l1_valid", At: 1, Code: 1},
		{Register: storage.ConnectionRegister, At: 2, Code: storage.ConnectionOnline},
	})
	assert.Equal(t, []LevelChange{{At: time.UnixMilli(2).In(time.UTC), Level: profile.LevelOK}}, got)
}
