package models

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
)

type User struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Email         string    `json:"email"`
	EmailVerified bool      `json:"email_verified"`
	Password      string    `json:"-"`
	RememberToken *string   `json:"-"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (u User) AuthIdentifier() string {
	return u.ID
}

func (u User) AuthPassword() string {
	return u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}
	return *u.RememberToken
}

func (u User) HasVerifiedEmail() bool {
	return u.EmailVerified
}

func (u User) EmailForVerification() string {
	return u.Email
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}

type userRow struct {
	ID            string    `db:"id"`
	Name          string    `db:"name"`
	Email         string    `db:"email"`
	EmailVerified bool      `db:"email_verified"`
	Password      string    `db:"password"`
	RememberToken *string   `db:"remember_token"`
	CreatedAt     time.Time `db:"created_at"`
	UpdatedAt     time.Time `db:"updated_at"`
}

type Users struct{}

func (Users) Find(ctx context.Context, id string) (*User, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil
	}
	rows, err := db.Select[userRow](ctx,
		`select u.id::text, u.name, u.email, u.email_verified,
		        coalesce(a.password, '') as password, null::text as remember_token,
		        u.created_at, u.updated_at
		 from public."user" u
		 left join public.account a
		   on a.user_id = u.id and a.provider_id = 'credential'
		 where u.id = cast(? as uuid)
		 limit 1`,
		id,
	)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return fromRow(rows[0]), nil
}

func (Users) FindForLogin(ctx context.Context, login string) (*User, error) {
	login = strings.ToLower(strings.TrimSpace(login))
	if login == "" {
		return nil, nil
	}
	rows, err := db.Select[userRow](ctx,
		`select u.id::text, u.name, u.email, u.email_verified,
		        coalesce(a.password, '') as password, null::text as remember_token,
		        u.created_at, u.updated_at
		 from public."user" u
		 left join public.account a
		   on a.user_id = u.id and a.provider_id = 'credential'
		 where lower(u.email) = ?
		 limit 1`,
		login,
	)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return fromRow(rows[0]), nil
}

func (Users) UpdatePassword(ctx context.Context, user *User, hash string) error {
	result, err := db.Exec(ctx,
		`update public.account set password = ?, updated_at = now()
		 where user_id = cast(? as uuid) and provider_id = 'credential'`,
		hash, user.ID,
	)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if updated == 0 {
		_, err = db.Exec(ctx,
			`insert into public.account (account_id, provider_id, user_id, password)
			 values (?, 'credential', cast(? as uuid), ?)`,
			user.ID, user.ID, hash,
		)
		if err != nil {
			return err
		}
	}
	user.Password = hash
	return nil
}

func (Users) UpdateRememberToken(context.Context, *User, string) error {
	return nil
}

func (Users) MarkEmailAsVerified(ctx context.Context, user *User) error {
	_, err := db.Exec(ctx,
		`update public."user" set email_verified = true, updated_at = ? where id = cast(? as uuid)`,
		date.Now(ctx), user.ID,
	)
	if err != nil {
		return err
	}
	user.EmailVerified = true
	return nil
}

func fromRow(row userRow) *User {
	return &User{
		ID:            row.ID,
		Name:          row.Name,
		Email:         row.Email,
		EmailVerified: row.EmailVerified,
		Password:      row.Password,
		RememberToken: row.RememberToken,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}
}
