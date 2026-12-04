// Package user models human users authenticated through Keycloak.
package user

import "time"

// User is a human principal. ID is the OIDC subject.
type User struct {
	ID        string
	Email     string
	Name      string
	CreatedAt time.Time
	LastLogin time.Time
}
