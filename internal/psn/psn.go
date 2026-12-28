// Package psn finds the PSN account number a PS4 needs for pairing. The person signs in on
// Sony's own page in their browser; this program only ever sees the address it ends on.
package psn

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Public identifiers of Sony's Remote Play client, as used by Chiaki and playactor.
const (
	clientID     = "ba495a24-818c-472b-b12d-ff231c1b5745"
	clientSecret = "mvaiZkRsAsI1IBkY"
	redirectURI  = "https://remoteplay.dl.playstation.net/remoteplay/redirect"
	LoginURL     = "https://auth.api.sonyentertainmentnetwork.com/2.0/oauth/authorize?service_entity=urn:service-entity:psn&response_type=code&client_id=" +
		clientID + "&redirect_uri=" + redirectURI + "&scope=psn:clientapp&request_locale=en_US&ui=pr&service_logo=ps&layout_type=popup&smcid=remoteplay&prompt=always&PlatformPrivacyWs1=minimal&"
)

var tokenURL = "https://auth.api.sonyentertainmentnetwork.com/2.0/oauth/token"

var (
	ErrLink    = errors.New("الرابط غير صحيح. انسخ عنوان الصفحة كاملاً بعد ظهور كلمة redirect")
	ErrExpired = errors.New("انتهت صلاحية الرابط. سجّل الدخول مرة ثانية وانسخ الرابط الجديد")
	ErrOffline = errors.New("لا يوجد إنترنت. هذه الخطوة وحدها تحتاج إنترنت")
)

type Account struct{ ID, Name string }

func FromRedirect(ctx context.Context, link string) (*Account, error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" || u.Host != "remoteplay.dl.playstation.net" || u.Query().Get("code") == "" {
		return nil, ErrLink
	}
	form := url.Values{"code": {u.Query().Get("code")}, "grant_type": {"authorization_code"}, "redirect_uri": {redirectURI}}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := call(ctx, "POST", tokenURL, form, &token); err != nil {
		return nil, err
	}
	var info struct {
		UserID   string `json:"user_id"`
		OnlineID string `json:"online_id"`
	}
	if err := call(ctx, "GET", tokenURL+"/"+url.PathEscape(token.AccessToken), nil, &info); err != nil {
		return nil, err
	}
	n, err := strconv.ParseUint(info.UserID, 10, 64)
	if err != nil {
		return nil, ErrExpired
	}
	return &Account{ID: base64.StdEncoding.EncodeToString(binary.LittleEndian.AppendUint64(nil, n)), Name: info.OnlineID}, nil
}

func call(ctx context.Context, method, address string, form url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.SetBasicAuth(clientID, clientSecret)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ErrOffline
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrExpired
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
