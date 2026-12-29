package configstore

import (
	"context"
	"encoding/base64"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/configstore/mocks"
	"github.com/dombyte/pvmon/internal/storage"
)

func TestKeyWriteFailureLeavesNoKey(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("no /dev/full")
	}
	path := filepath.Join(t.TempDir(), "secret.key")
	require.NoError(t, os.Symlink("/dev/full", path+".part")) // every write: disk full
	_, err := LoadKey(path, true, testRand{})
	require.ErrorContains(t, err, "configstore: secret key: write")
	assert.NoFileExists(t, path)
	_, err = os.Lstat(path + ".part")
	assert.ErrorIs(t, err, os.ErrNotExist)
}

type testRand struct{}

func (testRand) Read(p []byte) (int, error) { return len(p), nil }

func TestKeyOfTheWrongSize(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "secret.key")
	short := base64.StdEncoding.EncodeToString(make([]byte, 16))
	require.NoError(t, os.WriteFile(path, []byte(short), keyMode))
	_, err := LoadKey(path, false, testRand{})
	require.ErrorContains(t, err, "secret key")
}

func TestLoadLeavesPlainAndAbsentSecrets(t *testing.T) {
	t.Parallel()
	st := mocks.NewMockStore(t)
	st.EXPECT().ConfigState(mock.Anything).Return(storage.ConfigState{
		Objects: []storage.ConfigObject{
			{Kind: KindDevice, ID: "plain", Body: `{"auth":{"password":"not sealed"}}`},
			{Kind: KindDevice, ID: "none", Body: `{"connection":"lan"}`},
		},
	}, nil)
	snap, err := newSvc(t, st, testCipher(t)).Load(context.Background())
	require.NoError(t, err)
	plain := snap.Objects[Key{KindDevice, "plain"}]
	assert.Equal(t, "not sealed", plain.Body["auth"].(map[string]any)["password"])
	assert.Empty(t, plain.Unreadable)
	assert.Equal(t, map[string]any{"connection": "lan"},
		snap.Objects[Key{KindDevice, "none"}].Body)
}

func TestWithObjectRejectsDottedKeys(t *testing.T) {
	t.Parallel()
	sv := newSvc(t, mocks.NewMockStore(t), testCipher(t))
	_, err := sv.WithObject(&Snapshot{Objects: map[Key]Object{}}, Key{KindDevice, "wr1"},
		map[string]any{"auth": map[string]any{"pass.word": "x"}}, "cli")
	var ve *ValidationError
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "devices.wr1.auth.pass.word", ve.Problems[0].Path)
}

// A value that cannot be stored fails the commit before anything is written: the mock
// store expects no call.
func TestCommitRefusesWhatCannotBeStored(t *testing.T) {
	t.Parallel()
	k := Key{KindDevice, "wr1"}
	nan := map[string]any{"unit": math.NaN()}
	ok := map[string]any{"unit": 1.0}
	secret := map[string]any{"auth": map[string]any{"password": "pw"}}
	other := Key{KindDevice, "wr2"}
	objs := func(m map[Key]Object) *Snapshot {
		return &Snapshot{Objects: m, Settings: map[string]any{}}
	}
	cases := []struct {
		name       string
		base, next *Snapshot
		noKey      bool
		want       string
	}{
		{
			name: "object body", base: objs(map[Key]Object{}),
			next: objs(map[Key]Object{k: {Body: nan}}), want: "device wr1",
		},
		{
			name: "old value in the audit detail", base: objs(map[Key]Object{k: {Body: nan}}),
			next: objs(map[Key]Object{k: {Body: ok}}), want: "audit",
		},
		{
			name: "setting", base: objs(nil),
			next: &Snapshot{Settings: map[string]any{"site.name": math.NaN()}},
			want: "setting site.name",
		},
		{
			name: "unchanged object without a key", noKey: true,
			base: objs(map[Key]Object{k: {Body: secret}}),
			next: objs(map[Key]Object{k: {Body: secret}, other: {Body: ok}}),
			want: "secret.key",
		},
		{
			name: "broken stored body",
			base: objs(map[Key]Object{k: {Body: ok, stored: "{"}}),
			next: objs(map[Key]Object{k: {Body: ok, stored: "{"}, other: {Body: ok}}),
			want: "snapshot",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sealer := testCipher(t)
			if tc.noKey {
				sealer = &Cipher{}
			}
			_, err := newSvc(t, mocks.NewMockStore(t), sealer).Commit(context.Background(),
				tc.base, tc.next, "cli")
			require.ErrorContains(t, err, tc.want)
		})
	}
}
