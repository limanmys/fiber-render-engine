package user_token

import (
	"errors"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Create a new token for user purpose of internal use
func Create(user_id string) (string, error) {
	// Define the JWT claims
	claims := jwt.MapClaims{
		"sub": user_id,
		"exp": time.Now().Add(time.Minute * 15).Unix(), // Token expiration time
	}

	// Create the JWT token
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	// Never sign with an empty key: anyone could forge such a token.
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		return "", errors.New("JWT_SECRET is not set")
	}

	tokenString, err := token.SignedString([]byte(secret))
	if err != nil {
		return "", err
	}

	return tokenString, nil
}
