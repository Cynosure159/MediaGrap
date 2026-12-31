package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const SessionCookieName = "mediagrap_session"

var ErrCurrentPasswordIncorrect = errors.New("current password is incorrect")

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type Session struct {
	ID        string
	Token     string
	CSRFToken string
	User      User
	ExpiresAt time.Time
}

type Service struct {
	db             *sql.DB
	setupTokenPath string
}

// NewService accepts an optional setup-token path. Existing embedded callers
// and tests may omit it, while the application always supplies the persistent
// path under /config.
func NewService(db *sql.DB, setupTokenPath ...string) *Service {
	path := ""
	if len(setupTokenPath) > 0 {
		path = strings.TrimSpace(setupTokenPath[0])
		if path != "" {
			if absolute, err := filepath.Abs(filepath.Clean(path)); err == nil {
				path = absolute
			}
		}
	}
	return &Service{db: db, setupTokenPath: path}
}

func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return false, err
	}
	return count == 0, nil
}

// EnsureSetupToken creates the one-time credential on a fresh instance. The
// token is stored with owner-only permissions in the config directory and is
// removed after a successful setup.
func (s *Service) EnsureSetupToken(ctx context.Context) (string, error) {
	if s.setupTokenPath == "" {
		return "", nil
	}
	needs, err := s.NeedsSetup(ctx)
	if err != nil {
		return "", err
	}
	if !needs {
		_ = os.Remove(s.setupTokenPath)
		return "", nil
	}
	if err := os.MkdirAll(filepath.Dir(s.setupTokenPath), 0o750); err != nil {
		return "", fmt.Errorf("create setup token directory: %w", err)
	}
	if info, statErr := os.Lstat(s.setupTokenPath); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return "", errors.New("setup token must be an owner-only regular file")
		}
		if info.Mode().Perm() != 0o600 {
			if err := os.Chmod(s.setupTokenPath, 0o600); err != nil {
				return "", fmt.Errorf("secure setup token: %w", err)
			}
		}
		data, err := os.ReadFile(s.setupTokenPath)
		if err != nil {
			return "", fmt.Errorf("read setup token: %w", err)
		}
		token := strings.TrimSpace(string(data))
		if token != "" {
			return token, nil
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return "", fmt.Errorf("inspect setup token: %w", statErr)
	}
	token, err := randomToken(24)
	if err != nil {
		return "", err
	}
	temporary, err := os.CreateTemp(filepath.Dir(s.setupTokenPath), ".mediagrap-setup-token-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create setup token: %w", err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return "", fmt.Errorf("secure setup token: %w", err)
	}
	_, err = temporary.WriteString(token + "\n")
	if err == nil {
		err = temporary.Sync()
	}
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", fmt.Errorf("write setup token: %w", err)
	}
	if err := os.Rename(temporaryName, s.setupTokenPath); err != nil {
		return "", fmt.Errorf("publish setup token: %w", err)
	}
	return token, nil
}

func (s *Service) BootstrapRequired(ctx context.Context) (bool, error) {
	if s.setupTokenPath == "" {
		return false, nil
	}
	needs, err := s.NeedsSetup(ctx)
	if err != nil || !needs {
		return false, err
	}
	data, err := os.ReadFile(s.setupTokenPath)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(data)) != "", nil
}

func (s *Service) Setup(ctx context.Context, username, password string, bootstrapToken ...string) (*Session, error) {
	if err := validateCredentials(username, password); err != nil {
		return nil, err
	}
	if err := s.validateBootstrapToken(bootstrapToken...); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&existing); err != nil {
		return nil, err
	}
	if existing > 0 {
		return nil, errors.New("setup has already been completed")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO users(username, password_hash) VALUES(?, ?)`, strings.TrimSpace(username), string(hash))
	if err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}
	session, err := newSession(ctx, tx, User{ID: mustLastID(result), Username: strings.TrimSpace(username)})
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if s.setupTokenPath != "" {
		_ = os.Remove(s.setupTokenPath)
	}
	return session, nil
}

func (s *Service) validateBootstrapToken(candidate ...string) error {
	if s.setupTokenPath == "" {
		return nil
	}
	if len(candidate) == 0 || strings.TrimSpace(candidate[0]) == "" {
		return errors.New("one-time setup credential is required")
	}
	data, err := os.ReadFile(s.setupTokenPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("one-time setup credential is unavailable")
		}
		return fmt.Errorf("read setup token: %w", err)
	}
	want := sha256.Sum256([]byte(strings.TrimSpace(string(data))))
	got := sha256.Sum256([]byte(strings.TrimSpace(candidate[0])))
	if subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
		return errors.New("invalid one-time setup credential")
	}
	return nil
}

func (s *Service) Login(ctx context.Context, username, password string) (*Session, error) {
	var user User
	var passwordHash string
	err := s.db.QueryRowContext(ctx, `SELECT id, username, password_hash FROM users WHERE username = ?`, strings.TrimSpace(username)).Scan(&user.ID, &user.Username, &passwordHash)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) != nil {
		return nil, errors.New("invalid username or password")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	session, err := newSession(ctx, tx, user)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return session, nil
}

// ChangePassword updates the authenticated user's password and invalidates
// every other session for that user. The current session remains usable.
func (s *Service) ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword, currentSessionID string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	var passwordHash string
	if err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&passwordHash); err != nil {
		return errors.New("user not found")
	}
	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(currentPassword)) != nil {
		return ErrCurrentPasswordIncorrect
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, string(hash), userID); err != nil {
		return err
	}
	if currentSessionID != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id <> ?`, userID, currentSessionID); err != nil {
			return err
		}
	} else if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) Authenticate(ctx context.Context, token string) (*Session, error) {
	if token == "" {
		return nil, errors.New("missing session")
	}
	hash := sha256.Sum256([]byte(token))
	session := &Session{Token: token}
	var expires string
	err := s.db.QueryRowContext(ctx, `SELECT s.id, s.csrf_token, s.expires_at, u.id, u.username FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND s.expires_at > datetime('now')`, hash[:]).Scan(&session.ID, &session.CSRFToken, &expires, &session.User.ID, &session.User.Username)
	if err != nil {
		return nil, errors.New("invalid session")
	}
	session.ExpiresAt, _ = time.Parse("2006-01-02 15:04:05", expires)
	return session, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	hash := sha256.Sum256([]byte(token))
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hash[:])
	return err
}

func newSession(ctx context.Context, tx *sql.Tx, user User) (*Session, error) {
	id, err := randomToken(24)
	if err != nil {
		return nil, err
	}
	token, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	csrf, err := randomToken(24)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(token))
	expires := time.Now().UTC().Add(14 * 24 * time.Hour)
	_, err = tx.ExecContext(ctx, `INSERT INTO sessions(id, user_id, token_hash, csrf_token, expires_at) VALUES(?, ?, ?, ?, ?)`, id, user.ID, hash[:], csrf, expires.Format("2006-01-02 15:04:05"))
	if err != nil {
		return nil, err
	}
	return &Session{ID: id, Token: token, CSRFToken: csrf, User: user, ExpiresAt: expires}, nil
}

func randomToken(bytes int) (string, error) {
	buffer := make([]byte, bytes)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}

func validateCredentials(username, password string) error {
	if len(strings.TrimSpace(username)) < 3 || len(strings.TrimSpace(username)) > 64 {
		return errors.New("username must be 3 to 64 characters")
	}
	return validatePassword(password)
}

func validatePassword(password string) error {
	if len(password) < 12 || len(password) > 256 {
		return errors.New("password must be 12 to 256 characters")
	}
	return nil
}

func mustLastID(result sql.Result) int64 { id, _ := result.LastInsertId(); return id }
