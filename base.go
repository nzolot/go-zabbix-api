package zabbix

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

type (
	// Params Zabbix request param
	Params map[string]interface{}
)

type request struct {
	Jsonrpc string      `json:"jsonrpc"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params"`
	Auth    string      `json:"auth,omitempty"`
	ID      int32       `json:"id"`
}

// Response format of zabbix api
type Response struct {
	Jsonrpc string      `json:"jsonrpc"`
	Error   *Error      `json:"error"`
	Result  interface{} `json:"result"`
	ID      int32       `json:"id"`
}

// RawResponse format of zabbix api
type RawResponse struct {
	Jsonrpc string          `json:"jsonrpc"`
	Error   *Error          `json:"error"`
	Result  json.RawMessage `json:"result"`
	ID      int32           `json:"id"`
}

// Error contains error data and code
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("%d (%s): %s", e.Code, e.Message, e.Data)
}

// ExpectedOneResult use to generate error when you expect one result
type ExpectedOneResult int

func (e *ExpectedOneResult) Error() string {
	return fmt.Sprintf("Expected exactly one result, got %d.", *e)
}

// ExpectedMore use to generate error when you expect more element
type ExpectedMore struct {
	Expected int
	Got      int
}

func (e *ExpectedMore) Error() string {
	return fmt.Sprintf("Expected %d, got %d.", e.Expected, e.Got)
}

// API use to store connection information
type API struct {
	Auth      string      // auth token, filled by Login()
	Logger    *log.Logger // request/response logger, nil by default
	UserAgent string
	url       string
	c         http.Client
	id        int32
	ver       *versionCache
}

// versionCache keeps the server version after the first successful lookup.
// It is a pointer so copies of API (see Version) share it.
type versionCache struct {
	mu sync.Mutex
	v  string
}

// NewAPI Creates new API access object.
// Typical URL is http://host/api_jsonrpc.php or http://host/zabbix/api_jsonrpc.php.
// It also may contain HTTP basic auth username and password like
// http://username:password@host/api_jsonrpc.php.
func NewAPI(url string) (api *API) {
	return &API{url: url, c: http.Client{}, UserAgent: "github.com/claranet/zabbix", ver: &versionCache{}}
}

// SetClient Allows one to use specific http.Client, for example with InsecureSkipVerify transport.
func (api *API) SetClient(c *http.Client) {
	api.c = *c
}

func (api *API) printf(format string, v ...interface{}) {
	if api.Logger != nil {
		api.Logger.Printf(format, v...)
	}
}

// bearerMinMajor and bearerMinMinor are the first Zabbix version (6.4) that accepts the
// "Authorization: Bearer" header. The "auth" request property is deprecated since 6.4
// and removed in 7.2, so from 6.4 on the header is used instead of the property.
const (
	bearerMinMajor = 6
	bearerMinMinor = 4
)

// authViaHeader reports whether the session token of this call goes into the
// "Authorization: Bearer" header instead of the "auth" request property.
// apiinfo.version and user.login are sent without a token, and apiinfo.version must
// not look up the version itself, because the lookup is what calls it.
func (api *API) authViaHeader(method string) (bool, error) {
	if api.Auth == "" {
		return false, nil
	}
	switch strings.ToLower(method) {
	case "apiinfo.version", "user.login":
		return false, nil
	}
	return api.VersionAtLeast(bearerMinMajor, bearerMinMinor)
}

func (api *API) callBytes(method string, params interface{}) (b []byte, err error) {
	header, err := api.authViaHeader(method)
	if err != nil {
		return
	}
	bodyAuth := api.Auth
	if header {
		bodyAuth = ""
	}
	id := atomic.AddInt32(&api.id, 1)
	jsonobj := request{"2.0", method, params, bodyAuth, id}
	b, err = json.Marshal(jsonobj)
	if err != nil {
		return
	}
	api.printf("Request (POST): %s", b)

	req, err := http.NewRequest("POST", api.url, bytes.NewReader(b))
	if err != nil {
		return
	}
	req.ContentLength = int64(len(b))
	req.Header.Add("Content-Type", "application/json-rpc")
	req.Header.Add("User-Agent", api.UserAgent)
	if header {
		req.Header.Add("Authorization", "Bearer "+api.Auth)
	}

	res, err := api.c.Do(req)
	if err != nil {
		api.printf("Error   : %s", err)
		return
	}
	defer res.Body.Close()

	b, err = ioutil.ReadAll(res.Body)
	api.printf("Response (%d): %s", res.StatusCode, b)
	return
}

// Call Calls specified API method. Uses api.Auth if not empty.
// err is something network or marshaling related. Caller should inspect response.Error to get API error.
func (api *API) Call(method string, params interface{}) (response Response, err error) {
	b, err := api.callBytes(method, params)
	if err == nil {
		err = json.Unmarshal(b, &response)
	}
	return
}

// CallWithError Uses Call() and then sets err to response.Error if former is nil and latter is not.
func (api *API) CallWithError(method string, params interface{}) (response Response, err error) {
	response, err = api.Call(method, params)
	if err == nil && response.Error != nil {
		err = response.Error
	}
	return
}

// CallWithErrorParse Calls specified API method.
// Parse the response of the api in the result variable.
func (api *API) CallWithErrorParse(method string, params interface{}, result interface{}) (err error) {
	var rawResult RawResponse

	response, err := api.callBytes(method, params)
	if err != nil {
		return
	}
	err = json.Unmarshal(response, &rawResult)
	if err != nil {
		return
	}
	if rawResult.Error != nil {
		return rawResult.Error
	}
	err = json.Unmarshal(rawResult.Result, &result)
	return
}

// Login Calls "user.login" API method and fills api.Auth field.
// This method modifies API structure and should not be called concurrently with other methods.
func (api *API) Login(user, password string) (auth string, err error) {
	params := map[string]string{"username": user, "password": password}
	response, err := api.CallWithError("user.login", params)
	if err != nil {
		return
	}

	auth = response.Result.(string)
	api.Auth = auth
	return
}

// Version Calls "APIInfo.version" API method.
// This method temporary modifies API structure and should not be called concurrently with other methods.
func (api *API) Version() (v string, err error) {
	// Remove auth from a temporary api clone for this method to succeed with Zabbix 2.4+
	// See https://www.zabbix.com/documentation/2.4/manual/appendix/api/apiinfo/version
	// And https://www.zabbix.com/documentation/4.4/manual/api/reference/apiinfo/version
	// And https://www.zabbix.com/documentation/5.0/manual/api/reference/apiinfo/version
	tempApi := *api
	tempApi.Auth = ""
	response, err := tempApi.CallWithError("APIInfo.version", Params{})

	// Despite what documentation says, Zabbix 2.2 requires auth, so we try again
	// See https://www.zabbix.com/documentation/2.2/manual/appendix/api/apiinfo/version
	if e, ok := err.(*Error); ok && e.Code == -32602 {
		response, err = api.CallWithError("APIInfo.version", Params{})
	}
	if err != nil {
		return
	}

	v = response.Result.(string)
	return
}

// VersionAtLeast reports whether the Zabbix server version is major.minor or newer.
// The server version is requested once and cached.
func (api *API) VersionAtLeast(major, minor int) (bool, error) {
	var v string
	if api.ver != nil {
		api.ver.mu.Lock()
		defer api.ver.mu.Unlock()
		v = api.ver.v
	}
	if v == "" {
		var err error
		if v, err = api.Version(); err != nil {
			return false, err
		}
		if api.ver != nil {
			api.ver.v = v
		}
	}

	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return false, fmt.Errorf("unexpected Zabbix version %q", v)
	}
	maj, err := strconv.Atoi(parts[0])
	if err != nil {
		return false, fmt.Errorf("unexpected Zabbix version %q", v)
	}
	min, err := strconv.Atoi(parts[1])
	if err != nil {
		return false, fmt.Errorf("unexpected Zabbix version %q", v)
	}
	return maj > major || (maj == major && min >= minor), nil
}
