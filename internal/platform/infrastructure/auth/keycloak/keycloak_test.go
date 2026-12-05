package keycloak

import "testing"

func TestInternalURL(t *testing.T) {
	const issuer = "https://sso.example.com/realms/observepilot"
	const internal = "http://keycloak:8080/realms/observepilot"
	cases := []struct{ in, disc, want string }{
		{issuer + "/protocol/openid-connect/certs", internal, internal + "/protocol/openid-connect/certs"},
		{issuer + "/protocol/openid-connect/certs", internal + "/", internal + "/protocol/openid-connect/certs"},
		{issuer + "/protocol/openid-connect/certs", "", issuer + "/protocol/openid-connect/certs"},
		{"https://other.example.com/certs", internal, "https://other.example.com/certs"},
		{"https://sso.example.com/realms/observepilot-other/certs", internal, "https://sso.example.com/realms/observepilot-other/certs"},
	}
	for _, c := range cases {
		if got := InternalURL(c.in, issuer, c.disc); got != c.want {
			t.Errorf("InternalURL(%q, %q) = %q, want %q", c.in, c.disc, got, c.want)
		}
	}
}
