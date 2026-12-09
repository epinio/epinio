// Copyright © 2021 - 2026 KRUMWARE LLC
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//     http://www.apache.org/licenses/LICENSE-2.0
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package docs

//go:generate swagger generate spec

import (
	apierrors "github.com/epinio/epinio/pkg/api/core/v1/errors"
	"github.com/epinio/epinio/pkg/api/core/v1/models"
)

// swagger:route GET /authtoken Auth AuthToken
// Return a JWT token for the authenticated user, for use by subsequent logins.
// responses:
//   200: AuthTokenResponse

// swagger:parameters AuthToken
type AuthTokenParam struct{}

// swagger:response AuthTokenResponse
type AuthTokenResponse struct {
	// in: body
	Body models.AuthTokenResponse
}

// swagger:route GET /me Auth Me
// Return the authenticated user.
// responses:
//   200: MeResponse

// swagger:parameters Me
type MeParam struct{}

// swagger:response MeResponse
type MeResponse struct {
	// in: body
	Body models.MeResponse
}

// swagger:route POST /auth/login Auth AuthLogin
// Log in with a local username and password. On success the server sets the
// HttpOnly EPINIO_SESSION cookie and the readable EPINIO_CSRF cookie. Mutating
// requests made with the session cookie must send the CSRF value in the
// X-Api-Csrf header. The request body may be JSON or form-encoded.
// responses:
//   200: AuthLoginResponse
//   400: AuthErrorResponse
//   401: AuthErrorResponse

// swagger:parameters AuthLogin
type AuthLoginParam struct {
	// in: body
	Body models.LoginRequest
}

// swagger:response AuthLoginResponse
type AuthLoginResponse struct {
	// in: body
	Body models.LoginResponse
}

// swagger:route POST /auth/logout Auth AuthLogout
// Log out by clearing the session, CSRF and OIDC flow cookies. Sessions are
// signed tokens with no server-side store, so clearing the cookies revokes them.
// responses:
//   200: AuthLogoutResponse

// swagger:parameters AuthLogout
type AuthLogoutParam struct{}

// swagger:response AuthLogoutResponse
type AuthLogoutResponse struct {
	// in: body
	Body models.LogoutResponse
}

// swagger:route GET /auth/oidc/start Auth AuthOIDCStart
// Start the OIDC login flow with PKCE. Sets a short-lived flow cookie that holds
// the PKCE verifier, state and nonce, then redirects the browser to the Dex
// authorize URL.
// responses:
//   302: AuthOIDCRedirectResponse
//   500: AuthErrorResponse

// swagger:parameters AuthOIDCStart
type AuthOIDCStartParam struct{}

// swagger:response AuthOIDCRedirectResponse
// Redirect (302) to the Dex authorize URL, given in the Location header.
type AuthOIDCRedirectResponse struct{}

// swagger:route GET /auth/oidc/callback Auth AuthOIDCCallback
// Complete the OIDC login flow. Dex redirects the browser here with the code and
// state. The server checks the state and nonce, requires a verified email, exchanges
// the code, creates or updates the user, sets the session and CSRF cookies, and
// redirects to /.
// responses:
//   302: AuthOIDCCallbackRedirectResponse
//   400: AuthErrorResponse
//   401: AuthErrorResponse

// swagger:parameters AuthOIDCCallback
type AuthOIDCCallbackParam struct {
	// Authorization code returned by Dex
	// in: query
	Code string `json:"code"`
	// State value that must match the flow cookie
	// in: query
	State string `json:"state"`
	// Error code returned by Dex, if the login failed
	// in: query
	Error string `json:"error"`
	// Human-readable error description returned by Dex
	// in: query
	ErrorDescription string `json:"error_description"`
}

// swagger:response AuthOIDCCallbackRedirectResponse
// Redirect (302) to / on success, given in the Location header.
type AuthOIDCCallbackRedirectResponse struct{}

// swagger:response AuthErrorResponse
type AuthErrorResponse struct {
	// in: body
	Body apierrors.ErrorResponse
}
