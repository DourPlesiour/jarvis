package finance

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"strings"
	"time"
)

// The Finance PIN is an access gate for the Finance pages while Jarvis is
// open (for example when someone else uses your PC). It is not encryption:
// the data stays in Jarvis's normal database, protected by your Windows
// account like the rest of Jarvis.

type lockState struct {
	unlockedUntil time.Time
	failures      int
	blockedUntil  time.Time
}

const pinIter = 210000

func hashPIN(pin string, salt []byte) string {
	k, _ := pbkdf2.Key(sha256.New, pin, salt, pinIter, 32)
	return hex.EncodeToString(k)
}

func validPIN(pin string) error {
	if len(pin) < 4 || len(pin) > 12 {
		return userErr("use a PIN of 4 to 12 digits")
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return userErr("the PIN can contain digits only")
		}
	}
	return nil
}

// LockStatus reports whether a PIN is set and whether Finance is unlocked.
func (s *Service) LockStatus() map[string]any {
	st := s.Settings()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]any{"pinSet": st.PINHash != "", "unlocked": st.PINHash == "" || time.Now().Before(s.lock.unlockedUntil), "idleMinutes": st.LockIdleMin}
	if time.Now().Before(s.lock.blockedUntil) {
		out["retryAfter"] = int(time.Until(s.lock.blockedUntil).Seconds()) + 1
	}
	return out
}

// Unlocked reports (and refreshes) the unlocked state. Every finance request
// counts as activity, so Finance locks only after the idle period.
func (s *Service) Unlocked() bool {
	st := s.Settings()
	if st.PINHash == "" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.lock.unlockedUntil) {
		s.lock.unlockedUntil = time.Now().Add(time.Duration(st.LockIdleMin) * time.Minute)
		return true
	}
	return false
}

// Unlock checks the PIN. After 5 wrong attempts further tries wait, doubling
// each time (30 s, 60 s, … up to 15 minutes).
func (s *Service) Unlock(pin string) error {
	st := s.Settings()
	if st.PINHash == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.lock.blockedUntil) {
		return userErr("too many wrong attempts — try again in %d seconds", int(time.Until(s.lock.blockedUntil).Seconds())+1)
	}
	salt, _ := hex.DecodeString(st.PINSalt)
	if subtle.ConstantTimeCompare([]byte(hashPIN(pin, salt)), []byte(st.PINHash)) != 1 {
		s.lock.failures++
		if s.lock.failures >= 5 {
			wait := 30 * time.Second << min(s.lock.failures-5, 5)
			if wait > 15*time.Minute {
				wait = 15 * time.Minute
			}
			s.lock.blockedUntil = time.Now().Add(wait)
		}
		s.audit(nil, "lock", "security", 0, "Wrong Finance PIN entered", nil, nil)
		return userErr("that PIN isn't right")
	}
	s.lock.failures = 0
	s.lock.unlockedUntil = time.Now().Add(time.Duration(st.LockIdleMin) * time.Minute)
	return nil
}

// Lock locks Finance now.
func (s *Service) Lock() {
	s.mu.Lock()
	s.lock.unlockedUntil = time.Time{}
	s.mu.Unlock()
}

// SetPIN sets or changes the PIN and returns a one-time recovery code. The
// current PIN is required to change or remove an existing one.
func (s *Service) SetPIN(current, pin string) (string, error) {
	st := s.Settings()
	if st.PINHash != "" {
		if err := s.Unlock(current); err != nil {
			return "", userErr("enter your current PIN first")
		}
	}
	if err := validPIN(pin); err != nil {
		return "", err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	code := recoveryCode()
	st.PINSalt = hex.EncodeToString(salt)
	st.PINHash = hashPIN(pin, salt)
	st.RecoveryHash = hashPIN(normaliseCode(code), salt)
	if err := s.saveSettingsRaw(st); err != nil {
		return "", err
	}
	s.mu.Lock()
	s.lock.unlockedUntil = time.Now().Add(time.Duration(st.LockIdleMin) * time.Minute)
	s.mu.Unlock()
	s.audit(nil, "update", "security", 0, "Finance PIN set", nil, nil)
	return code, nil
}

// RemovePIN turns the lock off (requires the PIN or the recovery code).
func (s *Service) RemovePIN(pinOrCode string) error {
	st := s.Settings()
	if st.PINHash == "" {
		return nil
	}
	if s.Unlock(pinOrCode) != nil && !s.checkRecovery(st, pinOrCode) {
		return userErr("enter your PIN or recovery code")
	}
	st.PINHash, st.PINSalt, st.RecoveryHash = "", "", ""
	if err := s.saveSettingsRaw(st); err != nil {
		return err
	}
	s.audit(nil, "update", "security", 0, "Finance PIN removed", nil, nil)
	return nil
}

// ResetPIN sets a new PIN using the recovery code.
func (s *Service) ResetPIN(code, newPIN string) (string, error) {
	st := s.Settings()
	s.mu.Lock()
	blocked := time.Now().Before(s.lock.blockedUntil)
	s.mu.Unlock()
	if blocked {
		return "", userErr("too many wrong attempts — wait a moment and try again")
	}
	if !s.checkRecovery(st, code) {
		s.mu.Lock()
		s.lock.failures++
		if s.lock.failures >= 5 {
			s.lock.blockedUntil = time.Now().Add(time.Minute)
		}
		s.mu.Unlock()
		return "", userErr("that recovery code isn't right")
	}
	st.PINHash = ""
	if err := s.saveSettingsRaw(st); err != nil {
		return "", err
	}
	return s.SetPIN("", newPIN)
}

func (s *Service) checkRecovery(st Settings, code string) bool {
	if st.RecoveryHash == "" {
		return false
	}
	salt, _ := hex.DecodeString(st.PINSalt)
	return subtle.ConstantTimeCompare([]byte(hashPIN(normaliseCode(code), salt)), []byte(st.RecoveryHash)) == 1
}

func recoveryCode() string {
	b := make([]byte, 10)
	rand.Read(b)
	c := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b) // 16 chars
	return c[0:4] + "-" + c[4:8] + "-" + c[8:12] + "-" + c[12:16]
}

func normaliseCode(c string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(c)))
}
