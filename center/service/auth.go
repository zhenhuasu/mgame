package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/repo"
	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/redis"
)

var (
	// ErrUnauthorized 账号不存在、密码错误或账号禁用。
	ErrUnauthorized = errors.New("unauthorized")
	// ErrTooManyAttempts 登录失败次数超过限制。
	ErrTooManyAttempts = errors.New("too many login attempts")
)

const adminIssuer = "mgame-center"

// AdminClaims 管理后台 JWT claims。
type AdminClaims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

// LoginResult 管理员登录结果。
type LoginResult struct {
	Token     string       `json:"token"`
	ExpiresAt time.Time    `json:"expires_at"`
	Admin     *model.Admin `json:"admin"`
}

// Auth 管理员认证：bcrypt 密码校验、JWT 签发/验证、Redis 登录失败限流。
type Auth struct {
	repo   repo.Repo
	kv     *redis.Client
	secret []byte
	ttl    time.Duration
	prefix string

	bootstrapUsername string
	bootstrapPassword string
}

var authLog = logx.New("center.auth")

// NewAuth 创建管理员认证服务。
func NewAuth(r repo.Repo, cfg config.CenterAdmin, kv *redis.Client, cachePrefix string) *Auth {
	return &Auth{
		repo:              r,
		kv:                kv,
		secret:            []byte(cfg.JWTSecret),
		ttl:               time.Duration(cfg.TokenTTLSeconds) * time.Second,
		prefix:            cachePrefix,
		bootstrapUsername: cfg.BootstrapUsername,
		bootstrapPassword: cfg.BootstrapPassword,
	}
}

// EnsureBootstrap 管理员表为空时按配置创建初始超级管理员。
func (a *Auth) EnsureBootstrap(ctx context.Context) error {
	n, err := a.repo.CountAdmins(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if a.bootstrapUsername == "" || a.bootstrapPassword == "" {
		return errors.New("no admin exists and bootstrap credentials are empty")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(a.bootstrapPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash bootstrap password: %w", err)
	}
	now := time.Now().UTC()
	admin := &model.Admin{
		Username:     a.bootstrapUsername,
		PasswordHash: string(hash),
		Role:         model.AdminRoleSuper,
		Enabled:      true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := a.repo.CreateAdmin(ctx, admin); err != nil {
		if errors.Is(err, repo.ErrConflict) {
			return nil
		}
		return err
	}
	authLog.Infof("bootstrap admin created username=%q; change the password before production", a.bootstrapUsername)
	return nil
}

// Login 校验管理员账号密码并签发 JWT。
func (a *Auth) Login(ctx context.Context, username, password, ip string) (*LoginResult, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, ErrUnauthorized
	}
	if a.tooManyFailures(ctx, ip) {
		return nil, ErrTooManyAttempts
	}

	admin, ok, err := a.repo.AdminByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	if !ok || !admin.Enabled {
		a.recordFailure(ctx, ip)
		return nil, ErrUnauthorized
	}
	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(password)); err != nil {
		a.recordFailure(ctx, ip)
		return nil, ErrUnauthorized
	}
	a.clearFailures(ctx, ip)

	now := time.Now().UTC()
	claims := AdminClaims{
		Role: admin.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    adminIssuer,
			Subject:   admin.ID,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ID:        randomTokenID(),
		},
	}
	expiresAt := time.Time{}
	if a.ttl > 0 {
		expiresAt = now.Add(a.ttl)
		claims.ExpiresAt = jwt.NewNumericDate(expiresAt)
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.secret)
	if err != nil {
		return nil, fmt.Errorf("sign admin token: %w", err)
	}
	if err := a.repo.TouchAdminLogin(ctx, admin.ID, now); err != nil {
		authLog.Warnf("touch admin login id=%s: %v", admin.ID, err)
	} else {
		admin.LastLoginAt = &now
	}
	authLog.Infof("admin login ok username=%q ip=%s", admin.Username, ip)
	return &LoginResult{Token: token, ExpiresAt: expiresAt, Admin: admin}, nil
}

// Authenticate 验证 JWT 并加载仍启用的管理员。
func (a *Auth) Authenticate(ctx context.Context, token string) (*model.Admin, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, ErrUnauthorized
	}
	claims := &AdminClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, ErrUnauthorized
		}
		return a.secret, nil
	}, jwt.WithIssuer(adminIssuer), jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithLeeway(30*time.Second))
	if err != nil || !parsed.Valid || claims.Subject == "" {
		return nil, ErrUnauthorized
	}
	admin, ok, err := a.repo.AdminByID(ctx, claims.Subject)
	if err != nil {
		return nil, err
	}
	if !ok || !admin.Enabled {
		return nil, ErrUnauthorized
	}
	return admin, nil
}

func randomTokenID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}
