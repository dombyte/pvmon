package auth_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/argon2"

	"github.com/dombyte/pvmon/internal/auth"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/storage/mocks"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

var errStore = errors.New("store failed")

// New takes 5 random bytes for the setup code and 16 for the salt of the dummy hash.
const usedByNew = 5 + 16

// newMocked builds a service on a mock store with exactly random spare random bytes
// (all zero) after New.
func newMocked(t *testing.T, random int, logs io.Writer) (*auth.Service, *mocks.MockAuthStore) {
	t.Helper()
	st := mocks.NewMockAuthStore(t)
	svc, err := auth.New(defaults(), auth.Deps{
		Store: st, Clock: clocktest.New(start), Log: zerolog.New(logs),
		Rand: bytes.NewReader(make([]byte, usedByNew+random)),
	})
	require.NoError(t, err)
	return svc, st
}

func TestNewNeedsRandomness(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, usedByNew - 16} {
		_, err := auth.New(defaults(), auth.Deps{
			Store: mocks.NewMockAuthStore(t), Clock: clocktest.New(start),
			Rand: bytes.NewReader(make([]byte, n)),
		})
		require.ErrorIs(t, err, io.EOF, "%d bytes", n)
	}
}

// Every failure of the store reaches the caller.
func TestStoreErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	by := auth.Principal{UserID: 1, Name: "root", Via: auth.ViaSession}
	cases := []struct {
		name   string
		expect func(*mocks.MockAuthStore_Expecter)
		call   func(*auth.Service) error
	}{
		{"setup required", func(e *mocks.MockAuthStore_Expecter) {
			e.CountUsers(mock.Anything).Return(0, errStore)
		}, func(s *auth.Service) error { _, err := s.SetupRequired(ctx); return err }},
		{"setup count", func(e *mocks.MockAuthStore_Expecter) {
			e.CountUsers(mock.Anything).Return(0, errStore)
		}, func(s *auth.Service) error { _, err := s.Setup(ctx, auth.SetupRequest{}); return err }},
		{"setup create", func(e *mocks.MockAuthStore_Expecter) {
			e.CountUsers(mock.Anything).Return(0, nil)
			e.CreateUser(mock.Anything, mock.Anything, true, mock.Anything).Return(0, errStore)
		}, nil},
		{"login lookup", func(e *mocks.MockAuthStore_Expecter) {
			e.UserByName(mock.Anything, "a").Return(storage.User{}, errStore)
		}, func(s *auth.Service) error { _, err := s.Login(ctx, "a", testPW, ""); return err }},
		{"confirm lookup", func(e *mocks.MockAuthStore_Expecter) {
			e.UserByName(mock.Anything, "root").Return(storage.User{}, errStore)
		}, func(s *auth.Service) error { return s.ConfirmBackup(ctx, by, testPW, "") }},
		{"logout", func(e *mocks.MockAuthStore_Expecter) {
			e.DeleteSession(mock.Anything, mock.Anything, mock.Anything).Return(errStore)
		}, func(s *auth.Service) error { return s.Logout(ctx, by) }},
		{"session", func(e *mocks.MockAuthStore_Expecter) {
			e.Session(mock.Anything, mock.Anything).Return(storage.Session{}, errStore)
		}, func(s *auth.Service) error { _, err := s.Authenticate(ctx, "t"); return err }},
		{"users", func(e *mocks.MockAuthStore_Expecter) {
			e.Users(mock.Anything).Return(nil, errStore)
		}, func(s *auth.Service) error { _, err := s.Users(ctx); return err }},
		{"tokens", func(e *mocks.MockAuthStore_Expecter) {
			e.Tokens(mock.Anything).Return(nil, errStore)
		}, func(s *auth.Service) error { _, err := s.Tokens(ctx); return err }},
		{"audit", func(e *mocks.MockAuthStore_Expecter) {
			e.AuditLog(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, errStore)
		}, func(s *auth.Service) error { _, err := s.Audit(ctx, start, start); return err }},
		{"token by id", func(e *mocks.MockAuthStore_Expecter) {
			e.Token(mock.Anything, "abcdefgh").Return(storage.APIToken{}, errStore)
		}, func(s *auth.Service) error {
			_, err := s.AuthenticateToken(ctx, "pvm_abcdefgh_0123456789abcdef0123456789abcdef")
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, st := newMocked(t, 1024, io.Discard)
			tc.expect(st.EXPECT())
			call := tc.call
			if call == nil { // setup with the right code
				call = func(s *auth.Service) error {
					_, err := s.Setup(ctx, auth.SetupRequest{
						Code: s.SetupCode(), Name: "a", Password: testPW,
					})
					return err
				}
			}
			require.ErrorIs(t, call(svc), errStore)
		})
	}
}

// A second setup that lost the race against another first user answers "done".
func TestSetupLostRace(t *testing.T) {
	t.Parallel()
	svc, st := newMocked(t, 16, io.Discard)
	st.EXPECT().CountUsers(mock.Anything).Return(0, nil)
	st.EXPECT().CreateUser(mock.Anything, mock.Anything, true, mock.Anything).
		Return(0, storage.ErrConflict)
	_, err := svc.Setup(context.Background(), auth.SetupRequest{
		Code: svc.SetupCode(), Name: "a", Password: testPW,
	})
	require.ErrorIs(t, err, auth.ErrSetupDone)
}

// Random bytes that run out fail the action before anything is stored.
func TestRandomRunsOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	by := auth.CLI()
	cases := []struct {
		name   string
		random int
		expect func(*mocks.MockAuthStore_Expecter)
		call   func(*auth.Service) error
	}{
		{"add user salt", 0, func(*mocks.MockAuthStore_Expecter) {}, func(s *auth.Service) error {
			_, err := s.AddUser(ctx, by, "a", testPW, "")
			return err
		}},
		{"new password salt", 0, func(e *mocks.MockAuthStore_Expecter) {
			e.UserByID(mock.Anything, int64(1)).Return(storage.User{ID: 1}, nil)
		}, func(s *auth.Service) error { return s.SetPassword(ctx, by, 1, testPW) }},
		{"token id", 0, func(*mocks.MockAuthStore_Expecter) {}, func(s *auth.Service) error {
			_, err := s.CreateToken(ctx, by, "a", time.Hour)
			return err
		}},
		{"token secret", 8, func(*mocks.MockAuthStore_Expecter) {}, func(s *auth.Service) error {
			_, err := s.CreateToken(ctx, by, "a", 0)
			return err
		}},
		{"session token", 0, func(e *mocks.MockAuthStore_Expecter) {
			e.UserByName(mock.Anything, "a").Return(storage.User{PwHash: hashOf(t, testPW)}, nil)
		}, func(s *auth.Service) error { _, err := s.Login(ctx, "a", testPW, ""); return err }},
		{"upgrade salt", 0, func(e *mocks.MockAuthStore_Expecter) {
			e.UserByName(mock.Anything, "a").Return(storage.User{PwHash: oldHashOf(testPW)}, nil)
		}, func(s *auth.Service) error { _, err := s.Login(ctx, "a", testPW, ""); return err }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, st := newMocked(t, tc.random, io.Discard)
			tc.expect(st.EXPECT())
			require.ErrorIs(t, tc.call(svc), io.EOF)
		})
	}
}

// hashOf is a current password hash of pw.
func hashOf(t *testing.T, pw string) string {
	t.Helper()
	salt := make([]byte, 16)
	key := argon2.IDKey([]byte(pw), salt, 2, 19*1024, 1, 32)
	return phc(19*1024, 2, salt, key)
}

// oldHashOf is a hash of pw with outdated parameters.
func oldHashOf(pw string) string {
	salt := make([]byte, 16)
	return phc(8, 1, salt, argon2.IDKey([]byte(pw), salt, 1, 8, 1, 32))
}

func phc(memory, time int, salt, key []byte) string {
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=1$%s$%s", memory, time,
		enc.EncodeToString(salt), enc.EncodeToString(key))
}

func TestCheckPasswordWithoutService(t *testing.T) {
	t.Parallel()
	require.NoError(t, auth.CheckPassword(testPW))
	var pe *auth.PasswordError
	require.ErrorAs(t, auth.CheckPassword("short"), &pe)
}

// With the only password check slot taken, a caller that gives up gets its context error.
func TestWaitForTheGate(t *testing.T) {
	t.Parallel()
	svc, st := newMocked(t, 0, io.Discard)
	entered, release := make(chan struct{}), make(chan struct{})
	st.EXPECT().UserByName(mock.Anything, "a").RunAndReturn(
		func(context.Context, string) (storage.User, error) {
			close(entered)
			<-release
			return storage.User{}, errStore
		})
	done := make(chan error)
	go func() {
		_, err := svc.Login(context.Background(), "a", testPW, "")
		done <- err
	}()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := svc.Setup(ctx, auth.SetupRequest{})
	require.ErrorIs(t, err, context.Canceled)
	_, err = svc.Login(ctx, "a", testPW, "")
	require.ErrorIs(t, err, context.Canceled)
	by := auth.Principal{Via: auth.ViaSession}
	require.ErrorIs(t, svc.ConfirmBackup(ctx, by, testPW, ""), context.Canceled)
	close(release)
	require.ErrorIs(t, <-done, errStore)
}

// Failures of the bookkeeping are logged or returned; which one depends on whether the
// caller can act on it.
func TestBookkeepingErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	admin := auth.Principal{UserID: 1, Name: "a", Via: auth.ViaSession}
	user := storage.User{ID: 1, Name: "a", PwHash: hashOf(t, testPW)}
	sess := storage.Session{UserID: 1, CreatedAt: start.UnixMilli()}
	sess.LastSeen = start.Add(-2 * time.Minute).UnixMilli()

	var logs bytes.Buffer
	svc, st := newMocked(t, 1024, &logs)
	e := st.EXPECT()
	e.UserByName(mock.Anything, "a").Return(user, nil)
	e.AddAudit(mock.Anything, mock.Anything).Return(errStore)
	e.RecordLogin(mock.Anything, mock.Anything).Return(nil).Once()
	e.RecordLogin(mock.Anything, mock.Anything).Return(errStore).Once()
	e.PurgeSessions(mock.Anything, mock.Anything, mock.Anything).Return(errStore)

	_, err := svc.Login(ctx, "a", "wrong password!", "1.1.1.1")
	require.ErrorIs(t, err, auth.ErrBadCredential, "a failed audit does not change the answer")
	assert.Contains(t, logs.String(), "audit a wrong password")

	require.ErrorIs(t, svc.ConfirmBackup(ctx, admin, testPW, ""), errStore,
		"no database without its audit entry")

	_, err = svc.Login(ctx, "a", testPW, "")
	require.NoError(t, err)
	assert.Contains(t, logs.String(), "purge sessions")
	_, err = svc.Login(ctx, "a", testPW, "")
	require.ErrorIs(t, err, errStore)

	e.Session(mock.Anything, mock.Anything).Return(sess, nil)
	e.UserByID(mock.Anything, int64(1)).Return(user, nil).Once()
	e.UserByID(mock.Anything, int64(1)).Return(storage.User{}, errStore).Once()
	e.TouchSession(mock.Anything, mock.Anything, mock.Anything).Return(errStore)
	_, err = svc.Authenticate(ctx, "t")
	require.NoError(t, err, "a failed touch keeps the session")
	assert.Contains(t, logs.String(), "touch session")
	_, err = svc.Authenticate(ctx, "t")
	require.ErrorIs(t, err, errStore)

	e.CreateToken(mock.Anything, mock.Anything, mock.Anything).Return(errStore)
	_, err = svc.CreateToken(ctx, admin, "ci", 0)
	require.ErrorIs(t, err, errStore)
}

func TestTouchTokenFailureKeepsTheToken(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	svc, st := newMocked(t, 1024, &logs)
	var stored storage.APIToken
	st.EXPECT().CreateToken(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, tok storage.APIToken, _ storage.AuditEntry) error {
			stored = tok
			return nil
		})
	nt, err := svc.CreateToken(context.Background(), auth.CLI(), "ci", 0)
	require.NoError(t, err)
	st.EXPECT().Token(mock.Anything, nt.ID).Return(stored, nil)
	st.EXPECT().TouchToken(mock.Anything, nt.ID, mock.Anything).Return(errStore)
	p, err := svc.AuthenticateToken(context.Background(), nt.Token)
	require.NoError(t, err)
	assert.Equal(t, "ci", p.Name)
	assert.Contains(t, logs.String(), "touch token")
}

// Regression: a login that was checked before a password change stored its session after it.
func TestLoginLosesAgainstAPasswordChange(t *testing.T) {
	t.Parallel()
	svc, st := newMocked(t, 1024, io.Discard)
	u := storage.User{ID: 1, Name: "a", PwHash: hashOf(t, testPW)}
	st.EXPECT().UserByName(mock.Anything, "a").Return(u, nil)
	st.EXPECT().RecordLogin(mock.Anything, mock.MatchedBy(func(r storage.LoginRecord) bool {
		return r.Verified == u.PwHash
	})).Return(storage.ErrNotFound)
	_, err := svc.Login(context.Background(), "a", testPW, "")
	require.ErrorIs(t, err, auth.ErrBadCredential)
}
