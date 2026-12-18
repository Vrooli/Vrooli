package surfaces

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	accounts "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"portal/handlers/voice"
	"portal/internal/server"
	"portal/internal/voicesession"
)

func TestOperatorSignInAuthorizesStrictBrowserVoiceAndReconnect(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	now := time.Now()
	writer := operatorVoiceJWT(t, key, voicesession.Audience, now.Add(10*time.Minute), "portal:write")
	rotated := operatorVoiceJWT(t, key, voicesession.Audience, now.Add(11*time.Minute), "portal:write")
	reader := operatorVoiceJWT(t, key, voicesession.Audience, now.Add(10*time.Minute), "portal:read")
	foreign := operatorVoiceJWT(t, key, "scenario-authenticator:other", now.Add(10*time.Minute), "portal:write")
	fixture := &voiceAuthenticatorFixture{writer: writer, rotated: rotated, reader: reader, expires: now.Add(10 * time.Minute)}
	_, ownerHandler := accounts_v1connect.NewAccountsServiceHandler(fixture)
	authenticator := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jwks.json" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
				"kty": "RSA", "kid": "fixture", "alg": "RS256",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB",
			}}})
			return
		}
		ownerHandler.ServeHTTP(w, r)
	}))
	defer authenticator.Close()

	var upgrades atomic.Int32
	audio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("Portal session credential reached Audio Tools")
		}
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		upgrades.Add(1)
		kind, payload, err := conn.ReadMessage()
		if err == nil {
			_ = conn.WriteMessage(kind, payload)
		}
	}))
	defer audio.Close()
	t.Setenv("AUDIO_TOOLS_API_URL", audio.URL)

	verifier := authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{Audience: voicesession.Audience, JWKSURL: authenticator.URL + "/.well-known/jwks.json"})
	owner := accounts_v1connect.NewAccountsServiceClient(authenticator.Client(), authenticator.URL)
	cfg := voicesession.WithCookie(authn.Config{Providers: []authn.Provider{verifier}}, owner)
	mode := "local_multi_user"
	portal := httptest.NewTLSServer(server.New(server.Deps{Clock: schedule.System()}, voice.Module(mode, cfg),
		operatorModule(&OperatorHandler{voiceMode: mode, client: authenticator.Client(), resolve: func(_ context.Context, name string) (string, error) {
			if name != "scenario-authenticator" {
				return "", errors.New("unexpected owner")
			}
			return authenticator.URL, nil
		}}),
	).Handler())
	defer portal.Close()

	portableClient := *portal.Client()
	portableClient.Jar, err = cookiejar.New(nil)
	require.NoError(t, err)
	account := surfacesv1connect.NewOperatorSessionServiceClient(&portableClient, portal.URL)
	voiceURL, err := url.Parse(portal.URL + voice.StreamPath)
	require.NoError(t, err)
	signInURL, err := url.Parse(portal.URL + surfacesv1connect.OperatorSessionServiceLoginProcedure)
	require.NoError(t, err)
	dial := websocket.Dialer{TLSClientConfig: portal.Client().Transport.(*http.Transport).TLSClientConfig}
	upgrade := func(origin, cookie string, status int) {
		t.Helper()
		headers := http.Header{"Origin": {origin}}
		if cookie != "" {
			headers.Set("Cookie", cookie)
		} else {
			for _, c := range portableClient.Jar.Cookies(voiceURL) {
				headers.Add("Cookie", c.String())
			}
		}
		// Browsers send the cookie and never put the bearer in their URL.
		conn, response, err := dial.Dial(strings.Replace(voiceURL.String(), "https:", "wss:", 1), headers)
		require.NotNil(t, response)
		require.Equal(t, status, response.StatusCode)
		if status == http.StatusSwitchingProtocols {
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte{1}))
			_, echoed, err := conn.ReadMessage()
			require.NoError(t, err)
			require.Equal(t, []byte{1}, echoed)
		} else {
			require.Error(t, err)
			defer response.Body.Close()
		}
	}
	login := func(email, otp, origin string) *connect.Response[accounts.LoginResponse] {
		t.Helper()
		req := connect.NewRequest(&accounts.LoginRequest{Email: email, Password: "fixture-password", TotpCode: otp})
		if origin != "" {
			req.Header().Set("Origin", origin)
		}
		if email != "native@example.test" {
			req.Header().Set(voiceSessionHeader, "1")
		}
		response, err := account.Login(context.Background(), req)
		require.NoError(t, err)
		return response
	}

	upgrade(portal.URL, "", http.StatusUnauthorized)
	for _, origin := range []string{"", "https://foreign.example"} {
		foreignSignIn := connect.NewRequest(&accounts.LoginRequest{Email: "writer@example.test", Password: "fixture-password"})
		foreignSignIn.Header().Set(voiceSessionHeader, "1")
		if origin != "" {
			foreignSignIn.Header().Set("Origin", origin)
		}
		_, err := account.Login(context.Background(), foreignSignIn)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	}
	require.Empty(t, portableClient.Jar.Cookies(voiceURL))
	native := login("native@example.test", "", portal.URL)
	require.Equal(t, "native-access", native.Msg.GetTokens().GetAccessToken())
	require.Empty(t, native.Header().Values("Set-Cookie"))
	challenge := login("writer@example.test", "", portal.URL)
	require.True(t, challenge.Msg.GetMfaRequired())
	require.Empty(t, portableClient.Jar.Cookies(voiceURL))
	loggedIn := login("writer@example.test", "fixture-otp", portal.URL)
	require.Equal(t, voicesession.Audience, loggedIn.Msg.GetTokens().GetAudience())
	loginCookie := (&http.Response{Header: loggedIn.Header()}).Cookies()
	require.Len(t, loginCookie, 1)
	require.True(t, loginCookie[0].HttpOnly)
	require.True(t, loginCookie[0].Secure)
	require.Equal(t, http.SameSiteStrictMode, loginCookie[0].SameSite)
	require.Equal(t, voicesession.Path, loginCookie[0].Path)
	require.Empty(t, loginCookie[0].Domain)
	require.Empty(t, portableClient.Jar.Cookies(signInURL))
	require.Len(t, portableClient.Jar.Cookies(voiceURL), 1)
	upgrade(portal.URL, "", http.StatusSwitchingProtocols)
	upgrade(portal.URL, "", http.StatusSwitchingProtocols)
	upgrade("https://foreign.example", "", http.StatusForbidden)
	upgrade(portal.URL, loginCookie[0].Name+"="+foreign, http.StatusUnauthorized)

	refreshReq := connect.NewRequest(&accounts.RefreshRequest{RefreshToken: "fixture-refresh"})
	refreshReq.Header().Set("Origin", portal.URL)
	refreshReq.Header().Set(voiceSessionHeader, "1")
	refresh, err := account.Refresh(context.Background(), refreshReq)
	require.NoError(t, err)
	require.Equal(t, rotated, refresh.Msg.GetTokens().GetAccessToken())
	require.Equal(t, rotated, portableClient.Jar.Cookies(voiceURL)[0].Value)
	upgrade(portal.URL, "", http.StatusSwitchingProtocols)

	logout := connect.NewRequest(&accounts.LogoutRequest{AccessToken: rotated})
	logout.Header().Set("Origin", portal.URL)
	logout.Header().Set(voiceSessionHeader, "1")
	_, err = account.Logout(context.Background(), logout)
	require.NoError(t, err)
	require.Empty(t, portableClient.Jar.Cookies(voiceURL))
	upgrade(portal.URL, loginCookie[0].Name+"="+rotated, http.StatusUnauthorized)
	login("reader@example.test", "fixture-otp", portal.URL)
	upgrade(portal.URL, "", http.StatusForbidden)
	require.Equal(t, int32(3), upgrades.Load())
}

type voiceAuthenticatorFixture struct {
	accounts_v1connect.UnimplementedAccountsServiceHandler
	writer, rotated, reader string
	expires                 time.Time
	revoked                 atomic.Bool
}

func (f *voiceAuthenticatorFixture) tokens(token string) *accounts.TokenPair {
	return &accounts.TokenPair{AccessToken: token, AccessTokenExpiresAt: timestamppb.New(f.expires), RefreshToken: "fixture-refresh", Audience: voicesession.Audience}
}

func (f *voiceAuthenticatorFixture) Login(_ context.Context, req *connect.Request[accounts.LoginRequest]) (*connect.Response[accounts.LoginResponse], error) {
	if req.Header().Get("Cookie") != "" || req.Header().Get("Authorization") != "" || req.Header().Get("Origin") != "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("unexpected forwarded browser identity"))
	}
	if req.Msg.GetEmail() == "native@example.test" && req.Msg.GetResource() == "" {
		return connect.NewResponse(&accounts.LoginResponse{Tokens: &accounts.TokenPair{AccessToken: "native-access"}}), nil
	}
	if req.Msg.GetResource() != voicesession.Resource || req.Msg.GetPassword() != "fixture-password" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("fixture login denied"))
	}
	if req.Msg.GetTotpCode() == "" {
		return connect.NewResponse(&accounts.LoginResponse{MfaRequired: true, MfaChallenge: "fixture-challenge"}), nil
	}
	token := f.writer
	if req.Msg.GetEmail() == "reader@example.test" {
		token = f.reader
	}
	res := connect.NewResponse(&accounts.LoginResponse{Tokens: f.tokens(token)})
	res.Header().Add("Set-Cookie", "upstream_refresh=private")
	return res, nil
}

func (f *voiceAuthenticatorFixture) Refresh(_ context.Context, req *connect.Request[accounts.RefreshRequest]) (*connect.Response[accounts.RefreshResponse], error) {
	if req.Msg.GetRefreshToken() != "fixture-refresh" || f.revoked.Load() {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("fixture refresh denied"))
	}
	return connect.NewResponse(&accounts.RefreshResponse{Tokens: f.tokens(f.rotated)}), nil
}

func (f *voiceAuthenticatorFixture) Logout(_ context.Context, req *connect.Request[accounts.LogoutRequest]) (*connect.Response[accounts.LogoutResponse], error) {
	if req.Msg.GetAccessToken() != f.rotated {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("fixture logout denied"))
	}
	f.revoked.Store(true)
	return connect.NewResponse(&accounts.LogoutResponse{}), nil
}

func (f *voiceAuthenticatorFixture) Validate(_ context.Context, req *connect.Request[accounts.ValidateRequest]) (*connect.Response[accounts.ValidateResponse], error) {
	token := req.Msg.GetAccessToken()
	active := token == f.reader || (!f.revoked.Load() && (token == f.writer || token == f.rotated))
	return connect.NewResponse(&accounts.ValidateResponse{Valid: active, Audience: voicesession.Audience, UserId: "fixture-user"}), nil
}

func operatorVoiceJWT(t *testing.T, key *rsa.PrivateKey, audience string, expires time.Time, scope string) string {
	t.Helper()
	claims, err := json.Marshal(map[string]any{"iss": "scenario-authenticator", "aud": audience, "sub": "fixture-user", "exp": expires.Unix(), "scope": []string{scope}})
	require.NoError(t, err)
	encode := base64.RawURLEncoding.EncodeToString
	input := encode([]byte(`{"alg":"RS256","kid":"fixture"}`)) + "." + encode(claims)
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return input + "." + encode(signature)
}
