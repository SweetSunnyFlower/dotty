package models

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
)

type User struct {
	ID            string    `json:"id" db:",uuid"`
	Name          string    `json:"name"`
	Email         string    `json:"email"`
	EmailVerified bool      `json:"email_verified" db:",default"`
	Password      string    `json:"-" db:"-"`
	RememberToken *string   `json:"-"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (User) TableName() string { return "user" }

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

func (u User) MailAddress() mail.Address {
	return mail.Address{Name: u.Name, Email: u.Email}
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}

type Users struct{}

func (Users) Find(ctx context.Context, id string) (*User, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil
	}
	user, err := model.Query[User]().Find(ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	password, err := credentialPassword(ctx, id)
	if err != nil {
		return nil, err
	}
	user.Password = password
	return &user, nil
}

func (Users) FindForLogin(ctx context.Context, login string) (*User, error) {
	login = strings.ToLower(strings.TrimSpace(login))
	if login == "" {
		return nil, nil
	}
	user, err := model.Query[User]().WhereLike("email", login, false).First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	password, err := credentialPassword(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	user.Password = password
	return &user, nil
}

func (Users) UpdatePassword(ctx context.Context, user *User, hash string) error {
	updated, err := model.Query[Account]().
		WhereEq("user_id", user.ID).
		WhereEq("provider_id", "credential").
		Update(ctx, db.Values{"password": hash})
	if err != nil {
		return err
	}
	if updated == 0 {
		if err := model.Create(ctx, &Account{
			AccountID: user.ID, ProviderID: "credential", UserID: user.ID, Password: &hash,
		}); err != nil {
			return err
		}
	}
	user.Password = hash
	return nil
}

func (Users) UpdateRememberToken(ctx context.Context, user *User, token string) error {
	var stored any
	if token != "" {
		stored = token
	}
	return model.Update(ctx, user, db.Values{"remember_token": stored})
}

func (Users) MarkEmailAsVerified(ctx context.Context, user *User) error {
	return model.Update(ctx, user, db.Values{"email_verified": true})
}

func credentialPassword(ctx context.Context, userID string) (string, error) {
	account, err := model.Query[Account]().
		WhereEq("user_id", userID).
		WhereEq("provider_id", "credential").
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return "", nil
		}
		return "", err
	}
	if account.Password == nil {
		return "", nil
	}
	return *account.Password, nil
}
