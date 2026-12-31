package server

// Posting to X: the club's own developer app, with the four OAuth 1.0a keys X's developer
// console gives for the club's account (API key and secret, access token and secret, with
// Read and Write). The API is pay per use (a post with pictures about $0.015 when this was
// written, $0.20 with a link in it), so the app never posts a link. Pictures go up first
// (POST /2/media/upload, one at a time, up to 4), then the post names them.

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	xAPI    = "https://api.x.com" // tests point it at a fake X
	xClient = &http.Client{Timeout: 60 * time.Second}
	xNow    = time.Now
	xNonce  = func() string {
		b := make([]byte, 16)
		rand.Read(b)
		return hex.EncodeToString(b)
	}
)

// oauthEscape is RFC 3986 percent-encoding, as OAuth 1.0a signs with.
func oauthEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// oauthHeader is the Authorization header for one request. params are the query and
// form-urlencoded body parameters (a JSON or multipart body isn't signed).
func oauthHeader(method, rawURL string, params url.Values, keys map[string]string, nonce string, ts int64) string {
	o := map[string]string{
		"oauth_consumer_key":     keys["x_api_key"],
		"oauth_nonce":            nonce,
		"oauth_signature_method": "HMAC-SHA1",
		"oauth_timestamp":        strconv.FormatInt(ts, 10),
		"oauth_token":            keys["x_access_token"],
		"oauth_version":          "1.0",
	}
	var pairs []string
	for k, vs := range params {
		for _, v := range vs {
			pairs = append(pairs, oauthEscape(k)+"="+oauthEscape(v))
		}
	}
	for k, v := range o {
		pairs = append(pairs, oauthEscape(k)+"="+oauthEscape(v))
	}
	sort.Strings(pairs)
	base := strings.ToUpper(method) + "&" + oauthEscape(rawURL) + "&" + oauthEscape(strings.Join(pairs, "&"))
	mac := hmac.New(sha1.New, []byte(oauthEscape(keys["x_api_secret"])+"&"+oauthEscape(keys["x_access_secret"])))
	mac.Write([]byte(base))
	o["oauth_signature"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	names := make([]string, 0, len(o))
	for k := range o {
		names = append(names, k)
	}
	sort.Strings(names)
	var h []string
	for _, k := range names {
		h = append(h, fmt.Sprintf(`%s="%s"`, k, oauthEscape(o[k])))
	}
	return "OAuth " + strings.Join(h, ", ")
}

// xDo sends one signed request to X and decodes its JSON answer.
func xDo(method, path, contentType string, body []byte, keys map[string]string) (M, error) {
	u := xAPI + path
	req, err := http.NewRequest(method, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", oauthHeader(method, u, url.Values{}, keys, xNonce(), xNow().Unix()))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := xClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("couldn't reach X (%v)", strings.ReplaceAll(err.Error(), xAPI, "X"))
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out M
	json.Unmarshal(raw, &out)
	if res.StatusCode >= 300 {
		return nil, xError(res.StatusCode, out)
	}
	return out, nil
}

// xError is X's refusal in words a club can act on.
func xError(code int, out M) error {
	detail := trim(gs(out, "detail", ""))
	if detail == "" {
		for _, e := range gl(out, "errors") {
			if m, ok := e.(map[string]any); ok {
				if detail = trim(gs(m, "message", "")); detail != "" {
					break
				}
			}
		}
	}
	switch code {
	case 401:
		return fmt.Errorf("X didn't accept the keys: check all four were copied exactly, from the same app")
	case 402:
		return fmt.Errorf("the X developer account has no credit left: add some in X's developer console")
	case 403:
		if detail == "" {
			detail = "the app may only have Read permission: give it Read and Write, then make new access keys"
		}
		return fmt.Errorf("X refused it: %s", detail)
	case 429:
		return fmt.Errorf("X says too many requests: try again in a few minutes")
	}
	if detail == "" {
		detail = fmt.Sprintf("error %d", code)
	}
	return fmt.Errorf("X: %s", detail)
}

// xCheck is the X account the keys belong to.
func xCheck() (string, error) {
	keys := socialConfig()
	if !xConfigured(keys) {
		return "", fmt.Errorf("all four keys are needed")
	}
	out, err := xDo("GET", "/2/users/me", "", nil, keys)
	if err != nil {
		return "", err
	}
	name := trim(gs(gm(out, "data"), "username", ""))
	if name == "" {
		return "", fmt.Errorf("X didn't say whose account it is")
	}
	return name, nil
}

// xPost posts text with pictures (JPEGs) to the club's X account and returns its address.
func xPost(text string, images [][]byte) (string, error) {
	keys := socialConfig()
	if !xConfigured(keys) {
		return "", fmt.Errorf("connect the club's X account first")
	}
	var ids []string
	for i, img := range images {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		w.WriteField("media_category", "tweet_image")
		fw, err := w.CreateFormFile("media", fmt.Sprintf("graphic-%d.jpg", i+1))
		if err != nil {
			return "", err
		}
		fw.Write(img)
		w.Close()
		out, err := xDo("POST", "/2/media/upload", w.FormDataContentType(), body.Bytes(), keys)
		if err != nil {
			return "", fmt.Errorf("picture %d: %v", i+1, err)
		}
		id := trim(anyStr(gm(out, "data"), "id", ""))
		if id == "" {
			return "", fmt.Errorf("picture %d: X didn't say it arrived", i+1)
		}
		ids = append(ids, id)
	}
	post := M{"text": text}
	if len(ids) > 0 {
		post["media"] = M{"media_ids": ids}
	}
	b, _ := json.Marshal(post)
	out, err := xDo("POST", "/2/tweets", "application/json", b, keys)
	if err != nil {
		return "", err
	}
	id := trim(anyStr(gm(out, "data"), "id", ""))
	if id == "" {
		return "", fmt.Errorf("X didn't say the post went up: check the account before trying again")
	}
	if name := keys["x_username"]; name != "" {
		return "https://x.com/" + name + "/status/" + id, nil
	}
	return "https://x.com/i/web/status/" + id, nil
}
