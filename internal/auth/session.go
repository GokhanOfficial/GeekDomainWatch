package auth

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/kratos"
)

func RequireAuth(r *http.Request, c *kratos.Client) (kratos.Session, error) {
	cookie, e := r.Cookie(kratos.Cookie)
	if e != nil {
		return kratos.Session{}, kratos.Unauthorized
	}
	return c.Validate(r.Context(), cookie.Value)
}

func RequireAdmin(admin bool) error {
	if !admin {
		return errors.New("forbidden")
	}
	return nil
}

// Challenge maps validation failures without including any upstream error text.
func Challenge(err error, portal, returnTo string) (status int, code, login string) {
	if !errors.Is(err, kratos.Unauthorized) && !errors.Is(err, kratos.AAL2) {
		return 503, "auth_unavailable", ""
	}
	u, e := url.Parse(portal)
	if e != nil {
		return 503, "auth_unavailable", ""
	}
	q := u.Query()
	q.Set("return_to", returnTo)
	q.Del("aal")
	u.RawQuery = q.Encode()
	if errors.Is(err, kratos.AAL2) {
		u.RawQuery += "&aal=aal2"
		return 403, "aal2_required", u.String()
	}
	return 401, "unauthorized", u.String()
}
