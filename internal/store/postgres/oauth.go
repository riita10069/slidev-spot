package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/oauth"
)

// jsonStrings encodes a list as a JSON array, [] for none.
func jsonStrings(list []string) string {
	if list == nil {
		list = []string{}
	}
	b, _ := json.Marshal(list) // a []string always encodes
	return string(b)
}

func fromJSONStrings(s string) ([]string, error) {
	var list []string
	err := json.Unmarshal([]byte(s), &list)
	return list, err
}

// notFoundOnForeignKey turns a broken reference into identity.ErrNotFound.
func notFoundOnForeignKey(err error) error {
	if errorCode(err) == foreignKeyViolation {
		return identity.ErrNotFound
	}
	return err
}

// CreateClient implements oauth.Repository.
func (s *Store) CreateClient(ctx context.Context, c oauth.Client, secretHash string) error {
	secret := sql.NullString{String: secretHash, Valid: secretHash != ""}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_clients (client_id, name, redirect_uris, grant_types, auth_method, secret_hash, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		c.ID, c.Name, jsonStrings(c.RedirectURIs), jsonStrings(c.GrantTypes), string(c.AuthMethod), secret, millis(c.CreatedAt))
	return err
}

// GetClient implements oauth.Repository.
func (s *Store) GetClient(ctx context.Context, id string) (oauth.Client, string, error) {
	var (
		c                 oauth.Client
		redirects, grants string
		method            string
		secret            sql.NullString
		created           int64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT client_id, name, redirect_uris, grant_types, auth_method, secret_hash, created_at
		FROM oauth_clients WHERE client_id = $1`, id).
		Scan(&c.ID, &c.Name, &redirects, &grants, &method, &secret, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return oauth.Client{}, "", identity.ErrNotFound
	}
	if err != nil {
		return oauth.Client{}, "", err
	}
	if c.RedirectURIs, err = fromJSONStrings(redirects); err != nil {
		return oauth.Client{}, "", err
	}
	if c.GrantTypes, err = fromJSONStrings(grants); err != nil {
		return oauth.Client{}, "", err
	}
	c.AuthMethod, c.CreatedAt = oauth.AuthMethod(method), fromMillis(created)
	return c, secret.String, nil
}

// UpsertConsent implements oauth.Repository.
func (s *Store) UpsertConsent(ctx context.Context, userID int64, clientID string, at time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_consents (user_id, client_id, approved_at) VALUES ($1, $2, $3)
		ON CONFLICT (user_id, client_id) DO UPDATE SET approved_at = excluded.approved_at`,
		userID, clientID, millis(at))
	return notFoundOnForeignKey(err)
}

// ListConsents implements oauth.Repository.
func (s *Store) ListConsents(ctx context.Context, userID int64) ([]oauth.Consent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.client_id, k.name, c.approved_at FROM oauth_consents c
		JOIN oauth_clients k ON k.client_id = c.client_id
		WHERE c.user_id = $1 ORDER BY c.approved_at DESC, c.client_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []oauth.Consent{}
	for rows.Next() {
		var (
			c        oauth.Consent
			approved int64
		)
		if err := rows.Scan(&c.ClientID, &c.ClientName, &approved); err != nil {
			return nil, err
		}
		c.ApprovedAt = fromMillis(approved)
		list = append(list, c)
	}
	return list, rows.Err()
}

// DeleteConsent implements oauth.Repository. The foreign keys remove the
// consent's codes and tokens.
func (s *Store) DeleteConsent(ctx context.Context, userID int64, clientID string) error {
	return s.execOne(ctx, `DELETE FROM oauth_consents WHERE user_id = $1 AND client_id = $2`, userID, clientID)
}

// CreateCode implements oauth.Repository.
func (s *Store) CreateCode(ctx context.Context, c oauth.Code, codeHash string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, scope, audience, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		codeHash, c.ClientID, c.UserID, c.RedirectURI, c.CodeChallenge, c.Scope, jsonStrings(c.Audience), millis(c.ExpiresAt))
	return notFoundOnForeignKey(err)
}

// TakeCode implements oauth.Repository. One DELETE ... RETURNING both
// finds and removes the code, so of two concurrent exchanges only one
// gets it.
func (s *Store) TakeCode(ctx context.Context, codeHash string) (oauth.Code, error) {
	var (
		c       oauth.Code
		aud     string
		expires int64
	)
	err := s.db.QueryRowContext(ctx,
		`DELETE FROM oauth_codes WHERE code_hash = $1
		RETURNING client_id, user_id, redirect_uri, code_challenge, scope, audience, expires_at`, codeHash).
		Scan(&c.ClientID, &c.UserID, &c.RedirectURI, &c.CodeChallenge, &c.Scope, &aud, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return oauth.Code{}, identity.ErrNotFound
	}
	if err != nil {
		return oauth.Code{}, err
	}
	if c.Audience, err = fromJSONStrings(aud); err != nil {
		return oauth.Code{}, err
	}
	c.ExpiresAt = fromMillis(expires)
	return c, nil
}

// CreateTokens implements oauth.Repository. One INSERT of every row makes
// them all or none.
func (s *Store) CreateTokens(ctx context.Context, tokens []oauth.Token, hashes []string) error {
	if len(tokens) == 0 || len(tokens) != len(hashes) {
		return errors.New("postgres: CreateTokens needs one hash per token")
	}
	var (
		values []string
		args   []any
	)
	for i, t := range tokens {
		p := make([]string, 8)
		for j := range p {
			p[j] = "$" + strconv.Itoa(len(args)+j+1)
		}
		values = append(values, "("+strings.Join(p, ", ")+")")
		args = append(args, hashes[i], t.Kind, t.ClientID, t.UserID, t.Scope, jsonStrings(t.Audience), millis(t.ExpiresAt), millis(t.CreatedAt))
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_tokens (token_hash, kind, client_id, user_id, scope, audience, expires_at, created_at)
		VALUES `+strings.Join(values, ", "), args...)
	return notFoundOnForeignKey(err)
}

const tokenColumns = `kind, client_id, user_id, scope, audience, expires_at, created_at`

func scanToken(row *sql.Row) (oauth.Token, error) {
	var (
		t                oauth.Token
		aud              string
		expires, created int64
	)
	err := row.Scan(&t.Kind, &t.ClientID, &t.UserID, &t.Scope, &aud, &expires, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return oauth.Token{}, identity.ErrNotFound
	}
	if err != nil {
		return oauth.Token{}, err
	}
	if t.Audience, err = fromJSONStrings(aud); err != nil {
		return oauth.Token{}, err
	}
	t.ExpiresAt, t.CreatedAt = fromMillis(expires), fromMillis(created)
	return t, nil
}

// RotateRefreshToken implements oauth.Repository.
func (s *Store) RotateRefreshToken(ctx context.Context, oldHash, clientID string, now time.Time, tokens []oauth.Token, hashes []string) error {
	return s.InTx(ctx, func(r auth.Repository) error {
		tx := r.(*Store)
		if err := tx.execOne(ctx,
			`DELETE FROM oauth_tokens WHERE token_hash = $1 AND kind = 'refresh' AND client_id = $2 AND expires_at > $3`,
			oldHash, clientID, millis(now)); err != nil {
			return err
		}
		return tx.CreateTokens(ctx, tokens, hashes)
	})
}

// GetToken implements oauth.Repository.
func (s *Store) GetToken(ctx context.Context, tokenHash string) (oauth.Token, error) {
	return scanToken(s.db.QueryRowContext(ctx,
		`SELECT `+tokenColumns+` FROM oauth_tokens WHERE token_hash = $1`, tokenHash))
}

// DeleteExpired implements oauth.Repository.
func (s *Store) DeleteExpired(ctx context.Context, now, clientsBefore time.Time) (int64, error) {
	var total int64
	for _, q := range []struct {
		query string
		at    time.Time
	}{
		{`DELETE FROM oauth_codes WHERE expires_at <= $1`, now},
		{`DELETE FROM oauth_tokens WHERE expires_at <= $1`, now},
		{`DELETE FROM oauth_clients WHERE created_at <= $1
			AND NOT EXISTS (SELECT 1 FROM oauth_consents c WHERE c.client_id = oauth_clients.client_id)`, clientsBefore},
	} {
		res, err := s.db.ExecContext(ctx, q.query, millis(q.at))
		if err != nil {
			return total, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}
