package roborocksdk

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Login API servers, by region. Any of them can usually tell which one an
// account belongs to.
var regionURLs = []string{
	"https://usiot.roborock.com",
	"https://euiot.roborock.com",
	"https://cniot.roborock.com",
	"https://ruiot.roborock.com",
}

const (
	codeOK          = 200
	codeWrongRegion = 3030

	maxResponse = 16 << 20
)

// Client accesses Roborock's cloud. It is stateless and safe for concurrent use.
type Client struct {
	http    *http.Client
	regions []string
}

// ClientOption configures a [Client].
type ClientOption func(*Client)

// WithHTTPClient sets the HTTP client to use. The default has a 30 second timeout.
func WithHTTPClient(c *http.Client) ClientOption {
	return func(client *Client) { client.http = c }
}

// WithBaseURL sets the login API server, instead of finding the account's region.
func WithBaseURL(baseURL string) ClientOption {
	return func(client *Client) { client.regions = []string{baseURL} }
}

// NewClient returns a Client.
func NewClient(opts ...ClientOption) *Client {
	c := &Client{http: &http.Client{Timeout: 30 * time.Second}, regions: regionURLs}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Challenge is a login that is waiting for the code emailed to the user. It
// can be stored as JSON to complete the login later.
type Challenge struct {
	Email       string `json:"email"`
	BaseURL     string `json:"baseUrl"`
	ClientID    string `json:"clientId"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
}

// RequestCode starts a login by having Roborock email a code to the user.
// Pass the result and the code to [Client.Login].
func (c *Client) RequestCode(ctx context.Context, email string) (*Challenge, error) {
	clientID := rand.Text()
	for _, region := range c.regions {
		challenge, err := c.findAccount(ctx, region, email, clientID)
		if errors.Is(err, ErrAccountNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		err = c.iot(ctx, iotRequest{
			method: http.MethodPost, baseURL: challenge.BaseURL, path: "/api/v4/email/code/send",
			header: http.Header{"header_clientid": {headerClientID(email, clientID)}, "header_clientlang": {"en"}},
			form:   url.Values{"email": {email}, "type": {"login"}, "platform": {""}},
		}, nil)
		if apiErr, ok := errors.AsType[*APIError](err); ok && apiErr.Code == codeWrongRegion {
			continue
		}
		if err != nil {
			return nil, err
		}
		return challenge, nil
	}
	return nil, ErrAccountNotFound
}

// findAccount asks a region's server which region the account belongs to.
func (c *Client) findAccount(ctx context.Context, region, email, clientID string) (*Challenge, error) {
	var location struct {
		URL         string  `json:"url"`
		Country     string  `json:"country"`
		CountryCode flexStr `json:"countrycode"`
	}
	err := c.iot(ctx, iotRequest{
		method: http.MethodPost, baseURL: region, path: "/api/v1/getUrlByEmail",
		query: url.Values{"email": {email}, "needtwostepauth": {"false"}},
	}, &location)
	if err != nil {
		return nil, err
	}
	if location.URL == "" || location.Country == "" || location.CountryCode == "" {
		return nil, ErrAccountNotFound
	}
	return &Challenge{
		Email: email, BaseURL: location.URL, ClientID: clientID,
		Country: location.Country, CountryCode: string(location.CountryCode),
	}, nil
}

// Login completes a login with the code emailed to the user. As in the
// Roborock app, logging in accepts the current version of its user agreement.
func (c *Client) Login(ctx context.Context, challenge *Challenge, code string) (*Account, error) {
	clientID := headerClientID(challenge.Email, challenge.ClientID)

	// The server signs a random string, which then authenticates the login.
	nonce := rand.Text()[:16]
	var signed struct {
		Key string `json:"k"`
	}
	err := c.iot(ctx, iotRequest{
		method: http.MethodPost, baseURL: challenge.BaseURL, path: "/api/v3/key/sign",
		header: http.Header{"header_clientid": {clientID}},
		query:  url.Values{"s": {nonce}},
	}, &signed)
	if err != nil {
		return nil, err
	}

	var agreement struct {
		Major int `json:"majorVersion"`
		Minor int `json:"minorVersion"`
	}
	err = c.iot(ctx, iotRequest{
		method: http.MethodGet, baseURL: challenge.BaseURL, path: "/api/v3/app/agreement/latest",
		header: http.Header{"header_clientlang": {"en"}},
		query:  url.Values{"country": {challenge.Country}},
	}, &agreement)
	if _, ok := errors.AsType[*APIError](err); ok {
		// Not every region may have this endpoint. If the version is outdated,
		// the login fails with ErrAgreementRequired.
		agreement.Major, agreement.Minor = 14, 0
	} else if err != nil {
		return nil, err
	}

	var credentials struct {
		Token string `json:"token"`
		RRIOT RRIOT  `json:"rriot"`
	}
	err = c.iot(ctx, iotRequest{
		method: http.MethodPost, baseURL: challenge.BaseURL, path: "/api/v4/auth/email/login/code",
		header: http.Header{
			"header_clientid":   {clientID},
			"header_clientlang": {"en"},
			// The server expects to be talking to the app.
			"header_appversion":  {"4.54.02"},
			"header_phonesystem": {"iOS"},
			"header_phonemodel":  {"iPhone16,1"},
			"x-mercy-ks":         {nonce},
			"x-mercy-k":          {signed.Key},
		},
		form: url.Values{
			"country":      {challenge.Country},
			"countryCode":  {challenge.CountryCode},
			"email":        {challenge.Email},
			"code":         {strings.TrimSpace(code)},
			"majorVersion": {strconv.Itoa(agreement.Major)},
			"minorVersion": {strconv.Itoa(agreement.Minor)},
		},
	}, &credentials)
	if err != nil {
		return nil, err
	}
	if credentials.Token == "" || credentials.RRIOT.User == "" {
		return nil, errors.New("roborocksdk: login response has no credentials")
	}
	return &Account{
		Email: challenge.Email, BaseURL: challenge.BaseURL, ClientID: challenge.ClientID,
		Token: credentials.Token, RRIOT: credentials.RRIOT,
	}, nil
}

// Home returns the user's devices and rooms. Roborock allows only a few calls
// per hour, so store the result rather than calling this for every command.
func (c *Client) Home(ctx context.Context, account *Account) (*Home, error) {
	var detail struct {
		ID int64 `json:"rrHomeId"`
	}
	err := c.iot(ctx, iotRequest{
		method: http.MethodGet, baseURL: account.BaseURL, path: "/api/v1/getHomeDetail",
		header: http.Header{
			"header_clientid": {headerClientID(account.Email, account.ClientID)},
			"Authorization":   {account.Token},
		},
	}, &detail)
	if err != nil {
		return nil, err
	}

	var data homeData
	if err := c.signed(ctx, account, http.MethodGet, fmt.Sprintf("/v3/user/homes/%d", detail.ID), &data); err != nil {
		return nil, err
	}
	return data.home(), nil
}

// iotRequest is a call to the login API.
type iotRequest struct {
	method, baseURL, path string
	header                http.Header // set verbatim, since keys are lower case
	query, form           url.Values
}

func (c *Client) iot(ctx context.Context, r iotRequest, out any) error {
	target := strings.TrimSuffix(r.baseURL, "/") + r.path
	if len(r.query) > 0 {
		target += "?" + r.query.Encode()
	}
	var body io.Reader
	if r.form != nil {
		body = strings.NewReader(r.form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, r.method, target, body)
	if err != nil {
		return requestError(r.path, err)
	}
	for key, values := range r.header {
		req.Header[key] = values
	}
	if r.form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	var response struct {
		Code    int             `json:"code"`
		Message string          `json:"msg"`
		Data    json.RawMessage `json:"data"`
	}
	status, err := c.do(req, r.path, &response)
	if err != nil {
		return err
	}
	if response.Code != codeOK {
		return &APIError{Path: r.path, StatusCode: status, Code: response.Code, Message: response.Message}
	}
	return decodeData(r.path, response.Data, out)
}

// signed calls the device API, which authenticates requests by signature.
func (c *Client) signed(ctx context.Context, account *Account, method, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(account.RRIOT.Endpoints.API, "/")+path, nil)
	if err != nil {
		return requestError(path, err)
	}
	req.Header.Set("Authorization", hawkHeader(account.RRIOT, path, rand.Text()[:8], time.Now().Unix()))

	var response struct {
		Success bool            `json:"success"`
		Code    int             `json:"code"`
		Message string          `json:"msg"`
		Result  json.RawMessage `json:"result"`
	}
	status, err := c.do(req, path, &response)
	if err != nil {
		return err
	}
	if !response.Success {
		return &APIError{Path: path, StatusCode: status, Code: response.Code, Message: response.Message}
	}
	return decodeData(path, response.Result, out)
}

func (c *Client) do(req *http.Request, path string, out any) (status int, err error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, requestError(path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return 0, requestError(path, err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		if resp.StatusCode != http.StatusOK {
			return 0, &APIError{Path: path, StatusCode: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
		}
		return 0, fmt.Errorf("roborocksdk: %s: decode response: %w", path, err)
	}
	return resp.StatusCode, nil
}

// requestError describes a failed request without its URL, as the query may
// contain the user's email address.
func requestError(path string, err error) error {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		err = urlErr.Err
	}
	return fmt.Errorf("roborocksdk: %s: %w", path, err)
}

func decodeData(path string, data json.RawMessage, out any) error {
	if out == nil {
		return nil
	}
	if len(data) == 0 {
		return fmt.Errorf("roborocksdk: %s: response has no data", path)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("roborocksdk: %s: decode response: %w", path, err)
	}
	return nil
}

func headerClientID(email, clientID string) string {
	sum := md5.Sum([]byte(email + clientID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// hawkHeader signs a request that has neither a query nor a body; the last two
// fields of the signed string would otherwise hold their hashes.
func hawkHeader(r RRIOT, path, nonce string, timestamp int64) string {
	mac := hmac.New(sha256.New, []byte(r.HMACKey))
	fmt.Fprintf(mac, "%s:%s:%s:%d:%s::", r.User, r.Secret, nonce, timestamp, md5Hex(path))
	return fmt.Sprintf(`Hawk id="%s",s="%s",ts="%d",nonce="%s",mac="%s"`,
		r.User, r.Secret, timestamp, nonce, base64.StdEncoding.EncodeToString(mac.Sum(nil)))
}

// flexStr decodes a JSON string or number into a string.
type flexStr string

func (s *flexStr) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		return json.Unmarshal(b, (*string)(s))
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*s = flexStr(n)
	return nil
}
