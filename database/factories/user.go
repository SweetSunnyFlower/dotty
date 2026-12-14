package factories

import (
	"github.com/google/uuid"
	"go.laravel.com/factory"

	"app/models"
)

var User = factory.New(func(fake *factory.Faker) models.User {
	return models.User{
		ID:            uuid.NewString(),
		Name:          fake.Name(),
		Email:         fake.Unique().Email(),
		EmailVerified: true,
		Password:      fake.Password(),
	}
})

func Unverified(_ *factory.Faker, user *models.User) {
	user.EmailVerified = false
}
