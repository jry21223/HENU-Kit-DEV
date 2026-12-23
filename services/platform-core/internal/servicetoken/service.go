package servicetoken

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	TokenPrefix        = "hkst_"
	TokenRandomBytes   = 32
	DisplaySuffixChars = 6

	DefaultTTLDays = 90
	MinTTLDays     = 1
	MaxTTLDays     = 365

	ScopeQuizcraftWorkshopRead    = "quizcraft.workshop.read"
	ScopeQuizcraftWorkshopWrite   = "quizcraft.workshop.write"
	ScopeQuizcraftWorkshopPublish = "quizcraft.workshop.publish"
)

var (
	ErrInvalid       = errors.New("platform service token request is invalid")
	ErrTokenInvalid  = errors.New("platform service token is invalid, expired, or revoked")
	ErrForbidden     = errors.New("platform service token scope or actor permission denied")
	ErrScopeDisabled = fmt.Errorf("scope is not enabled for platform service tokens: %w", ErrForbidden)
	ErrNotFound      = errors.New("platform service token not found")
	ErrConflict      = errors.New("platform service token already exists")
	ErrActorNotFound = errors.New("target actor user was not found or is not active")

	namePattern        = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$`)
	scopeFormatPattern = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)
	productCodePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)
)

// ScopeSpec declares a platform-wide service token scope and binds it to an
// owning product, Platform Core permission code, optional resource type, and
// rollout gate (Enabled). Adding or enabling future products requires no schema
// migration — only updating this registry and opting in the corresponding
// gateway routes.
type ScopeSpec struct {
	Scope         string `json:"scope"`
	ProductKey    string `json:"product_key"`
	PermissionKey string `json:"permission_key"`
	ResourceType  string `json:"resource_type,omitempty"`
	Enabled       bool   `json:"enabled"`
	Description   string `json:"description"`
}

// scopeRegistry is the single source of truth for multi-product Service Token
// capabilities. Only QuizCraft Workshop scopes are enabled in the initial
// rollout; all other product slots stay explicitly disabled until opted in.
var scopeRegistry = []ScopeSpec{
	{
		Scope:         ScopeQuizcraftWorkshopRead,
		ProductKey:    "quizcraft",
		PermissionKey: "quizcraft.workshop.read",
		ResourceType:  "bank",
		Enabled:       true,
		Description:   "Read QuizCraft Workshop catalog, banks, versions, and precheck reports",
	},
	{
		Scope:         ScopeQuizcraftWorkshopWrite,
		ProductKey:    "quizcraft",
		PermissionKey: "quizcraft.workshop.write",
		ResourceType:  "bank",
		Enabled:       true,
		Description:   "Create QuizCraft banks, import draft versions, and validate drafts",
	},
	{
		Scope:         ScopeQuizcraftWorkshopPublish,
		ProductKey:    "quizcraft",
		PermissionKey: "quizcraft.workshop.publish",
		ResourceType:  "bank",
		Enabled:       true,
		Description:   "Publish, unpublish, and roll back validated QuizCraft bank versions",
	},
	// Extension slots for future products (explicitly disabled in this rollout).
	{
		Scope:         "library.read",
		ProductKey:    "library",
		PermissionKey: "library.read",
		Enabled:       false,
		Description:   "Read Library Console workspace and submissions (reserved, not yet enabled)",
	},
	{
		Scope:         "library.manage",
		ProductKey:    "library",
		PermissionKey: "library.manage",
		Enabled:       false,
		Description:   "Manage Library Console operations (reserved, not yet enabled)",
	},
	{
		Scope:         "food.read",
		ProductKey:    "food",
		PermissionKey: "food.read",
		Enabled:       false,
		Description:   "Read Food Console workspace (reserved, not yet enabled)",
	},
	{
		Scope:         "food.review",
		ProductKey:    "food",
		PermissionKey: "food.review",
		Enabled:       false,
		Description:   "Review Food submissions (reserved, not yet enabled)",
	},
	{
		Scope:         "notice.read",
		ProductKey:    "notice",
		PermissionKey: "notice.read",
		Enabled:       false,
		Description:   "Read Notice Console snapshot and sources (reserved, not yet enabled)",
	},
	{
		Scope:         "notice.manage",
		ProductKey:    "notice",
		PermissionKey: "notice.manage",
		Enabled:       false,
		Description:   "Create Notice sources and versions (reserved, not yet enabled)",
	},
	{
		Scope:         "career.read",
		ProductKey:    "career",
		PermissionKey: "career.read",
		Enabled:       false,
		Description:   "Read Career Console opportunities (reserved, not yet enabled)",
	},
	{
		Scope:         "career.manage",
		ProductKey:    "career",
		PermissionKey: "career.manage",
		Enabled:       false,
		Description:   "Manage Career Console opportunities (reserved, not yet enabled)",
	},
}

var scopeRegistryIndex = func() map[string]ScopeSpec {
	m := make(map[string]ScopeSpec, len(scopeRegistry))
	for _, spec := range scopeRegistry {
		m[spec.Scope] = spec
	}
	return m
}()

func RegisteredScopes(enabledOnly bool) []ScopeSpec {
	out := make([]ScopeSpec, 0, len(scopeRegistry))
	for _, spec := range scopeRegistry {
		if enabledOnly && !spec.Enabled {
			continue
		}
		out = append(out, spec)
	}
	return out
}

func LookupScope(scope string) (ScopeSpec, bool) {
	spec, ok := scopeRegistryIndex[scope]
	return spec, ok
}

func EnabledScopesForProduct(product string) []ScopeSpec {
	out := make([]ScopeSpec, 0)
	for _, spec := range scopeRegistry {
		if spec.Enabled && spec.ProductKey == product {
			out = append(out, spec)
		}
	}
	return out
}

func ScopesForProduct(product string) []string {
	out := make([]string, 0)
	for _, spec := range scopeRegistry {
		if spec.ProductKey == product {
			out = append(out, spec.Scope)
		}
	}
	return out
}

type Metadata struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	TokenPrefix   string     `json:"token_prefix"`
	ActorUserID   string     `json:"actor_user_id"`
	OperatorLabel string     `json:"operator_label"`
	Scopes        []string   `json:"scopes"`
	ExpiresAt     time.Time  `json:"expires_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	RevokedReason *string    `json:"revoked_reason,omitempty"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

type MintInput struct {
	Name          string
	ActorUserID   string
	OperatorLabel string
	Scopes        []string
	TTLDays       int
}

type MintResult struct {
	Token     Metadata `json:"token"`
	Plaintext string   `json:"plaintext_token"`
}

type ListFilter struct {
	Product        string
	IncludeRevoked bool
}

type RevokeInput struct {
	ID     string
	Name   string
	Reason string
}

type RevokeResult struct {
	Token   Metadata `json:"token"`
	Changed bool     `json:"changed"`
}

type VerifyInput struct {
	Token          string
	Product        string // owning product key, e.g. "quizcraft"
	PermissionCode string // empty means product-scoped whoami introspection
	ScopeKind      string // "product" or "resource"
	ResourceType   string // e.g. "bank" when ScopeKind == "resource"
	ResourceID     string // resource UUID when ScopeKind == "resource"
	ServiceID      string
	RequestID      string
}

type Decision struct {
	TokenID              string    `json:"token_id"`
	TokenName            string    `json:"token_name"`
	OperatorLabel        string    `json:"operator_label"`
	ActorUserID          string    `json:"actor_user_id"`
	Product              string    `json:"product"`
	Scopes               []string  `json:"scopes"`
	EffectivePermissions []string  `json:"effective_permissions"`
	ExpiresAt            time.Time `json:"expires_at"`
	CheckedAt            time.Time `json:"checked_at"`
}

func NormalizeEnabledScopes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: at least one scope is required", ErrInvalid)
	}
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		code := strings.TrimSpace(item)
		if !scopeFormatPattern.MatchString(code) {
			return nil, fmt.Errorf("%w: invalid scope format %q", ErrInvalid, code)
		}
		spec, ok := LookupScope(code)
		if !ok {
			return nil, fmt.Errorf("%w: unregistered scope %q", ErrForbidden, code)
		}
		if !spec.Enabled {
			return nil, fmt.Errorf("%w: %s (product=%s)", ErrScopeDisabled, code, spec.ProductKey)
		}
		seen[code] = true
	}
	out := make([]string, 0, len(seen))
	for _, spec := range scopeRegistry {
		if seen[spec.Scope] {
			out = append(out, spec.Scope)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: at least one scope is required", ErrInvalid)
	}
	return out, nil
}

func ValidName(name string) bool {
	return namePattern.MatchString(name)
}

func ValidTokenFormat(raw string) bool {
	if !strings.HasPrefix(raw, TokenPrefix) || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	suffix := strings.TrimPrefix(raw, TokenPrefix)
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(suffix)
	return err == nil && len(decoded) == TokenRandomBytes
}

func HashToken(raw string) [32]byte {
	return sha256.Sum256([]byte(raw))
}

func GeneratePlaintext() (plaintext string, prefix string, hash [32]byte, err error) {
	buf := make([]byte, TokenRandomBytes)
	if _, err = rand.Read(buf); err != nil {
		return "", "", [32]byte{}, err
	}
	encoded := base64.RawURLEncoding.EncodeToString(buf)
	plaintext = TokenPrefix + encoded
	prefix = TokenPrefix + encoded[:DisplaySuffixChars]
	hash = HashToken(plaintext)
	return plaintext, prefix, hash, nil
}

func Mint(ctx context.Context, db *pgxpool.Pool, input MintInput) (MintResult, error) {
	if db == nil {
		return MintResult{}, ErrInvalid
	}
	name := strings.TrimSpace(input.Name)
	if !ValidName(name) {
		return MintResult{}, fmt.Errorf("%w: name must match %s", ErrInvalid, namePattern.String())
	}
	actorID, err := uuid.Parse(strings.TrimSpace(input.ActorUserID))
	if err != nil || actorID == uuid.Nil || actorID.String() != strings.TrimSpace(input.ActorUserID) {
		return MintResult{}, fmt.Errorf("%w: actor_user_id must be a valid UUID", ErrInvalid)
	}
	label := strings.TrimSpace(input.OperatorLabel)
	if label == "" {
		label = name
	}
	if utf8.RuneCountInString(label) < 1 || utf8.RuneCountInString(label) > 120 || strings.ContainsAny(label, "\r\n\x00") {
		return MintResult{}, fmt.Errorf("%w: operator_label must be 1..120 single-line characters", ErrInvalid)
	}
	scopes, err := NormalizeEnabledScopes(input.Scopes)
	if err != nil {
		return MintResult{}, err
	}
	ttlDays := input.TTLDays
	if ttlDays == 0 {
		ttlDays = DefaultTTLDays
	}
	if ttlDays < MinTTLDays || ttlDays > MaxTTLDays {
		return MintResult{}, fmt.Errorf("%w: ttl-days must be between %d and %d", ErrInvalid, MinTTLDays, MaxTTLDays)
	}

	plaintext, prefix, hash, err := GeneratePlaintext()
	if err != nil {
		return MintResult{}, err
	}

	tx, err := db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return MintResult{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var userStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM users WHERE id = $1`, actorID).Scan(&userStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MintResult{}, ErrActorNotFound
		}
		return MintResult{}, err
	}
	if userStatus != "active" {
		return MintResult{}, ErrActorNotFound
	}

	// Ensure the bound operator holds active Platform Core RBAC grants for every requested scope.
	byProduct := make(map[string][]ScopeSpec)
	for _, code := range scopes {
		spec, _ := LookupScope(code)
		byProduct[spec.ProductKey] = append(byProduct[spec.ProductKey], spec)
	}
	for productKey, specs := range byProduct {
		granted, grantErr := actorEffectiveProductPermissions(ctx, tx, actorID, productKey, specs)
		if grantErr != nil {
			return MintResult{}, grantErr
		}
		for _, spec := range specs {
			if !slices.Contains(granted, spec.PermissionKey) {
				return MintResult{}, fmt.Errorf("%w: actor user does not hold active grant for %s (%s)", ErrForbidden, spec.Scope, productKey)
			}
		}
	}

	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(ttlDays) * 24 * time.Hour)
	var meta Metadata
	var id, storedActor uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO platform_service_tokens (
			name, token_prefix, token_hash, actor_user_id, operator_label, scopes, expires_at, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, name, token_prefix, actor_user_id, operator_label, scopes, expires_at, created_at
	`, name, prefix, hash[:], actorID, label, scopes, expiresAt, now).Scan(
		&id, &meta.Name, &meta.TokenPrefix, &storedActor, &meta.OperatorLabel, &meta.Scopes, &meta.ExpiresAt, &meta.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return MintResult{}, ErrConflict
		}
		return MintResult{}, err
	}
	meta.ID = id.String()
	meta.ActorUserID = storedActor.String()
	meta.ExpiresAt = meta.ExpiresAt.UTC()
	meta.CreatedAt = meta.CreatedAt.UTC()

	if err := tx.Commit(ctx); err != nil {
		return MintResult{}, err
	}
	return MintResult{Token: meta, Plaintext: plaintext}, nil
}

func List(ctx context.Context, db *pgxpool.Pool, filter ListFilter) ([]Metadata, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	product := strings.TrimSpace(filter.Product)
	var productScopes []string
	if product != "" {
		if !productCodePattern.MatchString(product) {
			return nil, fmt.Errorf("%w: invalid product filter %q", ErrInvalid, product)
		}
		productScopes = ScopesForProduct(product)
		if len(productScopes) == 0 {
			return []Metadata{}, nil
		}
	}

	clauses := make([]string, 0, 2)
	args := make([]any, 0, 1)
	if !filter.IncludeRevoked {
		clauses = append(clauses, "revoked_at IS NULL")
	}
	if len(productScopes) > 0 {
		args = append(args, productScopes)
		clauses = append(clauses, fmt.Sprintf("scopes && $%d::text[]", len(args)))
	}
	query := `
		SELECT id, name, token_prefix, actor_user_id, operator_label, scopes,
		       expires_at, revoked_at, revoked_reason, last_used_at, created_at
		FROM platform_service_tokens
	`
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY created_at DESC, id DESC"

	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Metadata, 0)
	for rows.Next() {
		var id, actorID uuid.UUID
		var meta Metadata
		if err := rows.Scan(
			&id, &meta.Name, &meta.TokenPrefix, &actorID, &meta.OperatorLabel, &meta.Scopes,
			&meta.ExpiresAt, &meta.RevokedAt, &meta.RevokedReason, &meta.LastUsedAt, &meta.CreatedAt,
		); err != nil {
			return nil, err
		}
		meta.ID = id.String()
		meta.ActorUserID = actorID.String()
		meta.ExpiresAt = meta.ExpiresAt.UTC()
		meta.CreatedAt = meta.CreatedAt.UTC()
		if meta.RevokedAt != nil {
			t := meta.RevokedAt.UTC()
			meta.RevokedAt = &t
		}
		if meta.LastUsedAt != nil {
			t := meta.LastUsedAt.UTC()
			meta.LastUsedAt = &t
		}
		out = append(out, meta)
	}
	return out, rows.Err()
}

func Revoke(ctx context.Context, db *pgxpool.Pool, input RevokeInput) (RevokeResult, error) {
	if db == nil {
		return RevokeResult{}, ErrInvalid
	}
	idRaw := strings.TrimSpace(input.ID)
	name := strings.TrimSpace(input.Name)
	if (idRaw == "" && name == "") || (idRaw != "" && name != "") {
		return RevokeResult{}, fmt.Errorf("%w: specify exactly one of id or name", ErrInvalid)
	}
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		reason = "operator_revoked"
	}
	if utf8.RuneCountInString(reason) > 300 || strings.ContainsAny(reason, "\r\n\x00") {
		return RevokeResult{}, fmt.Errorf("%w: revoked_reason is invalid", ErrInvalid)
	}

	var whereClause string
	var arg any
	if idRaw != "" {
		parsed, err := uuid.Parse(idRaw)
		if err != nil || parsed == uuid.Nil || parsed.String() != idRaw {
			return RevokeResult{}, fmt.Errorf("%w: id must be a valid UUID", ErrInvalid)
		}
		whereClause = "id = $1"
		arg = parsed
	} else {
		if !ValidName(name) {
			return RevokeResult{}, fmt.Errorf("%w: name is invalid", ErrInvalid)
		}
		whereClause = "name = $1"
		arg = name
	}

	tx, err := db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return RevokeResult{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var id, actorID uuid.UUID
	var meta Metadata
	err = tx.QueryRow(ctx, `
		SELECT id, name, token_prefix, actor_user_id, operator_label, scopes,
		       expires_at, revoked_at, revoked_reason, last_used_at, created_at
		FROM platform_service_tokens
		WHERE `+whereClause+`
		FOR UPDATE
	`, arg).Scan(
		&id, &meta.Name, &meta.TokenPrefix, &actorID, &meta.OperatorLabel, &meta.Scopes,
		&meta.ExpiresAt, &meta.RevokedAt, &meta.RevokedReason, &meta.LastUsedAt, &meta.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RevokeResult{}, ErrNotFound
		}
		return RevokeResult{}, err
	}
	changed := false
	if meta.RevokedAt == nil {
		var revokedAt time.Time
		if err := tx.QueryRow(ctx, `
			UPDATE platform_service_tokens
			SET revoked_at = now(), revoked_reason = $2
			WHERE id = $1 AND revoked_at IS NULL
			RETURNING revoked_at
		`, id, reason).Scan(&revokedAt); err != nil {
			return RevokeResult{}, err
		}
		t := revokedAt.UTC()
		meta.RevokedAt = &t
		meta.RevokedReason = &reason
		changed = true
	}
	meta.ID = id.String()
	meta.ActorUserID = actorID.String()
	meta.ExpiresAt = meta.ExpiresAt.UTC()
	meta.CreatedAt = meta.CreatedAt.UTC()
	if meta.LastUsedAt != nil {
		t := meta.LastUsedAt.UTC()
		meta.LastUsedAt = &t
	}
	if err := tx.Commit(ctx); err != nil {
		return RevokeResult{}, err
	}
	return RevokeResult{Token: meta, Changed: changed}, nil
}

func Verify(ctx context.Context, db *pgxpool.Pool, input VerifyInput) (Decision, error) {
	if db == nil || input.ServiceID == "" || input.RequestID == "" {
		return Decision{}, ErrInvalid
	}
	if !ValidTokenFormat(input.Token) {
		return Decision{}, ErrTokenInvalid
	}
	if !productCodePattern.MatchString(input.Product) {
		return Decision{}, ErrForbidden
	}

	// Validate requested product/scope against the declarative Scope Registry
	// before touching any grants. Unregistered, disabled, or cross-product
	// requests fail closed immediately.
	enabledForProduct := EnabledScopesForProduct(input.Product)
	if len(enabledForProduct) == 0 {
		return Decision{}, ErrScopeDisabled
	}

	var requestedSpec ScopeSpec
	if input.PermissionCode != "" {
		spec, ok := LookupScope(input.PermissionCode)
		if !ok {
			return Decision{}, ErrForbidden
		}
		if !spec.Enabled {
			return Decision{}, ErrScopeDisabled
		}
		if spec.ProductKey != input.Product {
			return Decision{}, ErrForbidden
		}
		requestedSpec = spec
	}

	switch input.ScopeKind {
	case "product":
		if input.ResourceType != "" || input.ResourceID != "" {
			return Decision{}, ErrInvalid
		}
	case "resource":
		if input.PermissionCode == "" {
			return Decision{}, ErrInvalid
		}
		if requestedSpec.ResourceType == "" || input.ResourceType != requestedSpec.ResourceType {
			return Decision{}, ErrForbidden
		}
		parsedRes, err := uuid.Parse(input.ResourceID)
		if err != nil || parsedRes == uuid.Nil || parsedRes.String() != input.ResourceID {
			return Decision{}, ErrInvalid
		}
	default:
		return Decision{}, ErrForbidden
	}

	hash := HashToken(input.Token)
	tx, err := db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Decision{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var (
		tokenID       uuid.UUID
		tokenName     string
		storedHash    []byte
		actorUserID   uuid.UUID
		operatorLabel string
		scopes        []string
		expiresAt     time.Time
		revokedAt     *time.Time
		userStatus    string
	)
	err = tx.QueryRow(ctx, `
		SELECT t.id, t.name, t.token_hash, t.actor_user_id, t.operator_label,
		       t.scopes, t.expires_at, t.revoked_at, u.status
		FROM platform_service_tokens t
		JOIN users u ON u.id = t.actor_user_id
		WHERE t.token_hash = $1
	`, hash[:]).Scan(
		&tokenID, &tokenName, &storedHash, &actorUserID, &operatorLabel,
		&scopes, &expiresAt, &revokedAt, &userStatus,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Decision{}, ErrTokenInvalid
		}
		return Decision{}, err
	}
	if subtle.ConstantTimeCompare(storedHash, hash[:]) != 1 {
		return Decision{}, ErrTokenInvalid
	}

	auditPerm := input.PermissionCode
	if auditPerm == "" {
		auditPerm = input.Product + ".whoami"
	}
	recordAudit := func(decision, reason string) error {
		var resType, resID any
		if input.ScopeKind == "resource" {
			resType = input.ResourceType
			resID = input.ResourceID
		}
		_, execErr := tx.Exec(ctx, `
			INSERT INTO platform_service_token_audit_events (
				token_id, actor_user_id, request_id, service_id, product_code, permission_code,
				target_kind, target_product_code, target_resource_type, target_resource_id,
				decision, reason_code
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		`, tokenID, actorUserID, input.RequestID, input.ServiceID, input.Product, auditPerm,
			input.ScopeKind, input.Product, resType, resID, decision, reason)
		return execErr
	}

	now := time.Now().UTC()
	switch {
	case revokedAt != nil:
		if err := recordAudit("denied", "TOKEN_REVOKED"); err != nil {
			return Decision{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return Decision{}, err
		}
		return Decision{}, ErrTokenInvalid
	case !now.Before(expiresAt):
		if err := recordAudit("denied", "TOKEN_EXPIRED"); err != nil {
			return Decision{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return Decision{}, err
		}
		return Decision{}, ErrTokenInvalid
	case userStatus != "active":
		if err := recordAudit("denied", "ACCOUNT_NOT_ACTIVE"); err != nil {
			return Decision{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return Decision{}, err
		}
		return Decision{}, ErrTokenInvalid
	}

	// Candidate scopes = enabled registered scopes for this product ∩ token.scopes.
	candidateSpecs := make([]ScopeSpec, 0, len(enabledForProduct))
	tokenProductScopes := make([]string, 0, len(enabledForProduct))
	for _, spec := range enabledForProduct {
		if slices.Contains(scopes, spec.Scope) {
			candidateSpecs = append(candidateSpecs, spec)
			tokenProductScopes = append(tokenProductScopes, spec.Scope)
		}
	}

	effective, err := actorEffectiveProductPermissions(ctx, tx, actorUserID, input.Product, candidateSpecs)
	if err != nil {
		return Decision{}, err
	}

	if input.PermissionCode == "" {
		if len(effective) == 0 {
			if err := recordAudit("denied", "PERMISSION_OR_SCOPE_MISSING"); err != nil {
				return Decision{}, err
			}
			if err := tx.Commit(ctx); err != nil {
				return Decision{}, err
			}
			return Decision{}, ErrForbidden
		}
		if _, err := tx.Exec(ctx, `UPDATE platform_service_tokens SET last_used_at = now() WHERE id = $1`, tokenID); err != nil {
			return Decision{}, err
		}
		if err := recordAudit("allowed", "GRANTED"); err != nil {
			return Decision{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return Decision{}, err
		}
		return Decision{
			TokenID:              tokenID.String(),
			TokenName:            tokenName,
			OperatorLabel:        operatorLabel,
			ActorUserID:          actorUserID.String(),
			Product:              input.Product,
			Scopes:               tokenProductScopes,
			EffectivePermissions: effective,
			ExpiresAt:            expiresAt.UTC(),
			CheckedAt:            now,
		}, nil
	}

	if !slices.Contains(scopes, requestedSpec.Scope) {
		if err := recordAudit("denied", "TOKEN_SCOPE_MISSING"); err != nil {
			return Decision{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return Decision{}, err
		}
		return Decision{}, ErrForbidden
	}

	hasGrant, err := actorHasProductGrant(ctx, tx, actorUserID, input.Product, requestedSpec.PermissionKey, input.ScopeKind, input.ResourceType, input.ResourceID)
	if err != nil {
		return Decision{}, err
	}
	if !hasGrant {
		if err := recordAudit("denied", "PERMISSION_OR_SCOPE_MISSING"); err != nil {
			return Decision{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return Decision{}, err
		}
		return Decision{}, ErrForbidden
	}

	if _, err := tx.Exec(ctx, `UPDATE platform_service_tokens SET last_used_at = now() WHERE id = $1`, tokenID); err != nil {
		return Decision{}, err
	}
	if err := recordAudit("allowed", "GRANTED"); err != nil {
		return Decision{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Decision{}, err
	}
	return Decision{
		TokenID:              tokenID.String(),
		TokenName:            tokenName,
		OperatorLabel:        operatorLabel,
		ActorUserID:          actorUserID.String(),
		Product:              input.Product,
		Scopes:               tokenProductScopes,
		EffectivePermissions: effective,
		ExpiresAt:            expiresAt.UTC(),
		CheckedAt:            now,
	}, nil
}

func actorEffectiveProductPermissions(ctx context.Context, tx pgx.Tx, actorID uuid.UUID, productCode string, specs []ScopeSpec) ([]string, error) {
	if len(specs) == 0 {
		return []string{}, nil
	}
	permCodes := make([]string, 0, len(specs))
	for _, spec := range specs {
		permCodes = append(permCodes, spec.PermissionKey)
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT rp.permission_code
		FROM user_role_grants g
		JOIN authorization_roles r ON r.id = g.role_id AND r.status = 'active'
		JOIN role_permissions rp ON rp.role_id = r.id
		JOIN permission_codes p ON p.code = rp.permission_code AND p.status = 'active'
		WHERE g.user_id = $1
		  AND g.status = 'active'
		  AND rp.permission_code = ANY($2::text[])
		  AND (
			  g.scope_kind = 'platform'
			  OR (g.scope_kind IN ('product', 'resource') AND g.product_code = $3)
		  )
	`, actorID, permCodes, productCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	granted := make(map[string]bool, len(permCodes))
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		granted[code] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(granted))
	for _, spec := range specs {
		if granted[spec.PermissionKey] && !slices.Contains(out, spec.PermissionKey) {
			out = append(out, spec.PermissionKey)
		}
	}
	return out, nil
}

func actorHasProductGrant(ctx context.Context, tx pgx.Tx, actorID uuid.UUID, productCode, permissionCode, scopeKind, resourceType, resourceID string) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM user_role_grants g
			JOIN authorization_roles r ON r.id = g.role_id AND r.status = 'active'
			JOIN role_permissions rp ON rp.role_id = r.id
			JOIN permission_codes p ON p.code = rp.permission_code AND p.status = 'active'
			WHERE g.user_id = $1
			  AND g.status = 'active'
			  AND rp.permission_code = $2
			  AND (
				  g.scope_kind = 'platform'
				  OR (g.scope_kind = 'product' AND $4::text IN ('product', 'resource') AND g.product_code = $3)
				  OR (g.scope_kind = 'resource' AND $4::text = 'resource' AND g.product_code = $3
				      AND g.resource_type = $5::text AND g.resource_id = $6::text)
			  )
		)
	`, actorID, permissionCode, productCode, scopeKind, resourceType, resourceID).Scan(&exists)
	return exists, err
}
