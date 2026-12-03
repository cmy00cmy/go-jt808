package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const (
	AuthTypeJWT    = "jwt"
	AuthTypeAPIKey = "api_key"
)

// Principal represents the authenticated user or organization API key caller.
type Principal struct {
	UserID       int64
	Username     string
	DisplayName  string
	OrgID        int64
	OrgName      string
	OrgPath      string
	IsSuperAdmin bool
	Roles        []string
	Permissions  map[string]bool
	AuthType     string
}

func (p *Principal) HasPerm(perm string) bool {
	if p == nil {
		return false
	}
	if p.IsSuperAdmin {
		return true
	}
	return p.Permissions[perm]
}

// CanAccessOrgPath enforces subtree isolation: targetPath must start with caller's OrgPath.
func (p *Principal) CanAccessOrgPath(targetPath string) bool {
	if p == nil || p.OrgPath == "" || targetPath == "" {
		return false
	}
	if p.IsSuperAdmin {
		return true
	}
	return strings.HasPrefix(targetPath, p.OrgPath)
}

type jwtClaims struct {
	UserID   int64  `json:"uid"`
	Username string `json:"usr"`
	OrgID    int64  `json:"oid"`
	jwt.RegisteredClaims
}

type Service struct {
	pool      *pgxpool.Pool
	secret    []byte
	expireTTL time.Duration
}

func NewService(pool *pgxpool.Pool, cfg config.AuthConfig) *Service {
	return &Service{
		pool:      pool,
		secret:    []byte(cfg.JWTSecret),
		expireTTL: time.Duration(cfg.JWTExpireHours) * time.Hour,
	}
}

func HashPassword(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

func GenerateAPIKey() (rawKey string, prefix string, hash string, err error) {
	buf := make([]byte, 20)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", err
	}
	rawKey = "ylg_" + hex.EncodeToString(buf)
	prefix = rawKey[:12]
	hash = HashAPIKey(rawKey)
	return rawKey, prefix, hash, nil
}

func HashAPIKey(rawKey string) string {
	sum := sha256.Sum256([]byte(rawKey))
	return hex.EncodeToString(sum[:])
}

func (s *Service) IssueToken(userID int64, username string, orgID int64) (string, time.Time, error) {
	now := time.Now()
	exp := now.Add(s.expireTTL)
	claims := jwtClaims{
		UserID:   userID,
		Username: username,
		OrgID:    orgID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   fmt.Sprintf("%d", userID),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString(s.secret)
	return signed, exp, err
}

func (s *Service) ParseToken(tokenStr string) (int64, error) {
	tok, err := jwt.ParseWithClaims(tokenStr, &jwtClaims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.secret, nil
	})
	if err != nil {
		return 0, err
	}
	claims, ok := tok.Claims.(*jwtClaims)
	if !ok || !tok.Valid {
		return 0, errors.New("invalid jwt token")
	}
	return claims.UserID, nil
}

// Login validates credentials and returns Principal + JWT token.
func (s *Service) Login(ctx context.Context, username, password string) (*Principal, string, time.Time, error) {
	var (
		userID       int64
		passwordHash string
		status       int16
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, password_hash, status
		FROM users
		WHERE username = $1
	`, username).Scan(&userID, &passwordHash, &status)
	if err != nil {
		return nil, "", time.Time{}, errors.New("用户名或密码错误")
	}
	if status != 1 {
		return nil, "", time.Time{}, errors.New("账号已被禁用")
	}
	if !CheckPassword(passwordHash, password) {
		return nil, "", time.Time{}, errors.New("用户名或密码错误")
	}

	p, err := s.LoadUserPrincipal(ctx, userID)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	tok, exp, err := s.IssueToken(p.UserID, p.Username, p.OrgID)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	return p, tok, exp, nil
}

// LoadUserPrincipal loads user org hierarchy, roles, and permission codes from PostgreSQL.
func (s *Service) LoadUserPrincipal(ctx context.Context, userID int64) (*Principal, error) {
	p := &Principal{
		Permissions: make(map[string]bool),
		AuthType:    AuthTypeJWT,
	}
	var status int16
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.display_name, u.status, o.id, o.name, o.path
		FROM users u
		JOIN organizations o ON o.id = u.org_id
		WHERE u.id = $1
	`, userID).Scan(&p.UserID, &p.Username, &p.DisplayName, &status, &p.OrgID, &p.OrgName, &p.OrgPath)
	if err != nil {
		return nil, errors.New("用户不存在")
	}
	if status != 1 {
		return nil, errors.New("账号已被禁用")
	}

	roleRows, err := s.pool.Query(ctx, `
		SELECT r.code
		FROM user_roles ur
		JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id = $1
	`, userID)
	if err != nil {
		return nil, err
	}
	defer roleRows.Close()
	for roleRows.Next() {
		var code string
		if err := roleRows.Scan(&code); err != nil {
			return nil, err
		}
		p.Roles = append(p.Roles, code)
		if code == "super_admin" {
			p.IsSuperAdmin = true
		}
	}

	permRows, err := s.pool.Query(ctx, `
		SELECT DISTINCT perm.code
		FROM user_roles ur
		JOIN role_permissions rp ON rp.role_id = ur.role_id
		JOIN permissions perm ON perm.id = rp.permission_id
		WHERE ur.user_id = $1
	`, userID)
	if err != nil {
		return nil, err
	}
	defer permRows.Close()
	for permRows.Next() {
		var code string
		if err := permRows.Scan(&code); err != nil {
			return nil, err
		}
		p.Permissions[code] = true
	}

	return p, nil
}

// ResolveAPIKey authenticates an organization API key.
func (s *Service) ResolveAPIKey(ctx context.Context, rawKey string) (*Principal, error) {
	hash := HashAPIKey(rawKey)
	var (
		keyID     int64
		name      string
		orgID     int64
		orgName   string
		orgPath   string
		scopes    []string
		enabled   bool
		expiresAt *time.Time
	)
	err := s.pool.QueryRow(ctx, `
		SELECT k.id, k.name, k.org_id, o.name, o.path, k.scopes, k.enabled, k.expires_at
		FROM org_api_keys k
		JOIN organizations o ON o.id = k.org_id
		WHERE k.key_hash = $1
	`, hash).Scan(&keyID, &name, &orgID, &orgName, &orgPath, &scopes, &enabled, &expiresAt)
	if err != nil {
		return nil, errors.New("无效的 API Key")
	}
	if !enabled {
		return nil, errors.New("API Key 已停用")
	}
	if expiresAt != nil && time.Now().After(*expiresAt) {
		return nil, errors.New("API Key 已过期")
	}

	_, _ = s.pool.Exec(ctx, `UPDATE org_api_keys SET last_used_at = NOW() WHERE id = $1`, keyID)

	perms := make(map[string]bool, len(scopes))
	for _, sc := range scopes {
		perms[sc] = true
	}
	return &Principal{
		UserID:      0,
		Username:    "apikey:" + name,
		DisplayName: name,
		OrgID:       orgID,
		OrgName:     orgName,
		OrgPath:     orgPath,
		Roles:       []string{"api_key"},
		Permissions: perms,
		AuthType:    AuthTypeAPIKey,
	}, nil
}
