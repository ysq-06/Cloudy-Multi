package qq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	testQRPNG  = "\x89PNG\r\n\x1a\nimage"
	testQRCode = "0123456789abcdef0123456789abcdef"
)

func qrTestServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	for target, value := range map[*string]string{
		&qrPtloginHost: s.URL, &qrCheckSigHost: s.Listener.Addr().String(),
		&qrLoginJumpURL: s.URL + "/jump", &qrAuthorizeURL: s.URL + "/authorize",
		&qrRedirectURL: s.URL + "/redirect", &qrMusicuURL: s.URL + "/music",
		&qrWechatConnectURL: s.URL + "/connect", &qrWechatImagePrefix: s.URL + "/image/",
		&qrWechatPollURL: s.URL + "/poll", &qrWechatRedirectURI: s.URL + "/wx",
	} {
		old := *target
		*target = value
		t.Cleanup(func() { *target = old })
	}
}

func checkQRBody(t *testing.T, r *http.Request, expected string) {
	t.Helper()
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Cookie") != "" {
		t.Errorf("unexpected music request: %s %v", r.Method, r.Header)
	}
	var got, want any
	if json.NewDecoder(r.Body).Decode(&got) != nil || json.Unmarshal([]byte(expected), &want) != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("music body = %v, want %s", got, expected)
	}
}

// QQ confirmation must exchange a validated callback and send only the required cookies at each step.
func TestQRLoginQQ(t *testing.T) {
	const cookie = "p_uin=o42; p_skey=abc; pt_oauth_token=token"
	qrTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/ssl/ptqrshow":
			if q.Get("appid") != "716027609" || q.Get("pt_3rd_aid") != "100497308" || q.Get("u1") != qrLoginJumpURL || q.Get("t") == "" {
				t.Errorf("show query = %v", q)
			}
			w.Header().Add("Set-Cookie", "qrsig=abc; Domain=.ptlogin2.qq.com")
			w.Header().Add("Set-Cookie", "qrsig=wrong; Domain=badptlogin2.qq.com")
			fmt.Fprint(w, testQRPNG)
		case "/ssl/ptqrlogin":
			if q.Get("ptqrtoken") != "108966" || q.Get("u1") != qrLoginJumpURL || r.Header.Get("Cookie") != "qrsig=abc" {
				t.Errorf("poll query = %v, cookie = %s", q, r.Header.Get("Cookie"))
			}
			fmt.Fprintf(w, "ptuiCB('0','0','%s/check_sig?ticket=xyz','0','ok','name');", qrPtloginHost)
		case "/check_sig":
			if q.Get("ticket") != "xyz" || r.Header.Get("Cookie") != "" {
				t.Error("unexpected signature request")
			}
			for _, c := range strings.Split(cookie+"; extra=unused", "; ") {
				w.Header().Add("Set-Cookie", c+"; Path=/; HttpOnly")
			}
			http.Redirect(w, r, qrLoginJumpURL+"?from=qq", 302)
		case "/jump":
			if q.Get("from") != "qq" || r.Header.Get("Cookie") != cookie {
				t.Error("missing jump query or cookies")
			}
		case "/authorize":
			if r.Method != "POST" || r.Header.Get("Cookie") != cookie || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Error("invalid OAuth request")
			}
			state := r.PostFormValue("state")
			f := r.PostForm
			if !qrOAuthCode.MatchString(state) || f.Get("g_tk") != "193485963" || len(f.Get("ui")) != 36 || !f.Has("switch") ||
				f.Get("redirect_uri") != qrRedirectURL+"?login_type=1&surl=https://y.qq.com/" || f.Get("scope") != "get_user_info,get_app_friends" {
				t.Errorf("OAuth form = %v", f)
			}
			http.Redirect(w, r, qrRedirectURL+"?code="+testQRCode+"&state="+state, 302)
		case "/music":
			checkQRBody(t, r, `{"comm":{"ct":24,"cv":0,"g_tk":5381,"platform":"yqq"},"req":{"module":"QQConnectLogin.LoginServer","method":"QQLogin","param":{"code":"`+testQRCode+`"}}}`)
			fmt.Fprint(w, `{"code":0,"req":{"code":0,"data":{"musicid":9007199254740993,"musickey":"key","nick":"Alice","expiredAt":1900000000}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	s, err := StartQRLogin(t.Context(), QRChannelQQ)
	if err != nil || s.Token != "abc" || string(s.ImagePNG) != testQRPNG || s.ExpiresIn != 120 || s.PollInterval != 1500*time.Millisecond {
		t.Fatalf("start = %+v, %v", s, err)
	}
	got, err := PollQRLogin(t.Context(), s)
	if err != nil || got.Status != QRConfirmed || got.Account != "Alice" || got.Session.ExpiresAt.Unix() != 1900000000 ||
		got.Session.Cookie != "uin=9007199254740993; qm_keyst=key; qqmusic_key=key; tmeLoginType=0" {
		t.Fatalf("confirmation = %+v, %v", got, err)
	}
}

// WeChat accepts JPEG, carries the scanned state to the next poll and falls back to the account ID.
func TestQRLoginWeChat(t *testing.T) {
	const jpeg = "\xff\xd8\xffimage"
	qrTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/connect":
			if q.Get("appid") != "wx48db31d50e334801" || q.Get("redirect_uri") != qrWechatRedirectURI || q.Get("scope") != "snsapi_login" {
				t.Errorf("connect query = %v", q)
			}
			fmt.Fprint(w, `<img src="?uuid=wx_1-2">`)
		case "/image/wx_1-2":
			if r.Referer() != qrWechatConnectURL {
				t.Errorf("image referer = %s", r.Referer())
			}
			fmt.Fprint(w, jpeg)
		case "/poll":
			if q.Get("uuid") != "wx_1-2" || q.Get("_") == "" || r.Referer() != "https://open.weixin.qq.com/" {
				t.Errorf("poll query = %v, referer = %s", q, r.Referer())
			}
			if !q.Has("last") {
				fmt.Fprint(w, "window.wx_errcode=404;window.wx_code='';")
			} else if q.Get("last") == "404" {
				fmt.Fprint(w, "window.wx_errcode=405;window.wx_code='wx-code';")
			}
		case "/music":
			checkQRBody(t, r, `{"comm":{"ct":24,"cv":0,"tmeLoginType":1},"req":{"module":"music.login.LoginServer","method":"Login","param":{"code":"wx-code","strAppid":"wx48db31d50e334801"}}}`)
			fmt.Fprint(w, `{"req":{"data":{"uin":"42","musickey":"wx-key","expires_in":3600}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	s, err := StartQRLogin(t.Context(), QRChannelWeChat)
	if err != nil || s.Token != "wx_1-2" || string(s.ImagePNG) != jpeg || s.ExpiresIn != 180 || s.PollInterval != 1500*time.Millisecond {
		t.Fatalf("start = %+v, %v", s, err)
	}
	if got, err := PollQRLogin(t.Context(), s); err != nil || got.Status != QRScanned || s.Last != "404" {
		t.Fatalf("scan = %+v, %v", got, err)
	}
	got, err := PollQRLogin(t.Context(), s)
	if err != nil || got.Status != QRConfirmed || got.Account != "42" || got.Session.ExpiresAt.IsZero() ||
		got.Session.Cookie != "uin=42; qm_keyst=wx-key; qqmusic_key=wx-key; tmeLoginType=1" {
		t.Fatalf("confirmation = %+v, %v", got, err)
	}
}

// Intermediate and terminal callbacks must not create a logged-in session.
func TestQRPollStatuses(t *testing.T) {
	for _, tc := range []struct {
		channel QRChannel
		code    string
		want    QRPollStatus
	}{
		{QRChannelQQ, "66", QRWaiting}, {QRChannelQQ, "67", QRScanned}, {QRChannelQQ, "65", QRExpired},
		{QRChannelWeChat, "408", QRWaiting}, {QRChannelWeChat, "402", QRExpired}, {QRChannelWeChat, "403", QRRefused},
		{QRChannelQQ, "999", ""}, {QRChannelWeChat, "405", ""}, {QRChannelWeChat, "bad", ""},
	} {
		t.Run(tc.code, func(t *testing.T) {
			qrTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/ssl/ptqrlogin":
					fmt.Fprintf(w, "ptuiCB('%s','0','','0','','')", tc.code)
				case "/poll":
					fmt.Fprintf(w, "window.wx_errcode=%s;window.wx_code='';", tc.code)
				default:
					t.Error("unexpected exchange")
				}
			})
			got, err := PollQRLogin(t.Context(), &QRSession{Channel: tc.channel, Token: "sig"})
			if tc.want == "" {
				if err == nil || got != nil {
					t.Fatal("accepted invalid callback")
				}
			} else if err != nil || *got != (QRPollResult{Status: tc.want}) {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

// Stop at the first invalid redirect, missing credential or mismatched OAuth response.
func TestQRLoginRejectsInvalidAuthorization(t *testing.T) {
	for _, problem := range []string{"host", "path", "jump", "cookie", "redirect", "state", "code"} {
		t.Run(problem, func(t *testing.T) {
			qrTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/ssl/ptqrlogin":
					sig := qrPtloginHost + "/check_sig"
					if problem == "host" {
						sig = strings.Replace(sig, "127.0.0.1", "localhost", 1)
					} else if problem == "path" {
						sig += "/other"
					}
					fmt.Fprintf(w, "ptuiCB('0','','%s','')", sig)
				case "/check_sig":
					if problem == "host" {
						t.Error("followed invalid host")
					}
					w.Header().Add("Set-Cookie", "p_uin=42")
					w.Header().Add("Set-Cookie", "p_skey=key")
					if problem != "cookie" {
						w.Header().Add("Set-Cookie", "pt_oauth_token=token")
					}
					jump := qrLoginJumpURL
					if problem == "jump" {
						jump += "-other"
					}
					http.Redirect(w, r, jump, 302)
				case "/jump":
					if problem == "cookie" {
						t.Error("sent incomplete cookies")
					}
				case "/authorize":
					dest, code, state := qrRedirectURL, testQRCode, r.PostFormValue("state")
					switch problem {
					case "redirect":
						dest += "-other"
					case "state":
						state = "wrong"
					case "code":
						code = strings.Repeat("x", 32)
					}
					http.Redirect(w, r, dest+"?code="+code+"&state="+state, 302)
				default:
					t.Errorf("unexpected request to %s", r.URL.Path)
				}
			})
			if _, err := PollQRLogin(t.Context(), &QRSession{Channel: QRChannelQQ, Token: "abc"}); err == nil {
				t.Fatal("accepted invalid authorization")
			}
		})
	}
}

// Broken images, untrusted signatures and missing UUIDs cannot start polling.
func TestQRLoginRejectsInvalidStart(t *testing.T) {
	for _, tc := range []struct {
		channel QRChannel
		cookie  string
		body    string
	}{
		{QRChannelQQ, "qrsig=abc; Domain=other.qq.com", testQRPNG},
		{QRChannelQQ, "qrsig=abc", "\x89PNG"},
		{QRChannelWeChat, "", "missing"},
		{QRChannelWeChat, "", `uuid=abc"`},
	} {
		t.Run(string(tc.channel), func(t *testing.T) {
			qrTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Set-Cookie", tc.cookie)
				fmt.Fprint(w, tc.body)
			})
			if _, err := StartQRLogin(t.Context(), tc.channel); err == nil {
				t.Fatal("accepted invalid QR response")
			}
		})
	}
}

// Cancelling a login interrupts an outstanding WeChat long poll.
func TestQRPollCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	qrTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	})
	if _, err := PollQRLogin(ctx, &QRSession{Channel: QRChannelWeChat, Token: "abc"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("poll error = %v", err)
	}
}

func TestQRLoginQQIgnoresOtherDomainClearingCookies(t *testing.T) {
	const wantCookie = "p_uin=o42; p_skey=key; pt_oauth_token=token"
	qrTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ssl/ptqrlogin":
			fmt.Fprintf(w, "ptuiCB('0','0','%s/check_sig?ticket=xyz','0','ok','name');", qrPtloginHost)
		case "/check_sig":
			// Valid graph.qq.com credentials followed by trailing clearing Set-Cookies on sibling domains.
			w.Header().Add("Set-Cookie", "p_uin=o42; Path=/; Domain=.graph.qq.com; HttpOnly")
			w.Header().Add("Set-Cookie", "p_skey=key; Path=/; Domain=graph.qq.com; HttpOnly")
			w.Header().Add("Set-Cookie", "pt_oauth_token=token; Path=/; Domain=graph.qq.com; HttpOnly")
			w.Header().Add("Set-Cookie", "p_uin=; Path=/; Domain=qq.com; Expires=Thu, 01 Jan 1970 00:00:00 GMT")
			w.Header().Add("Set-Cookie", "p_skey=; Path=/; Domain=ptlogin2.graph.qq.com; Max-Age=-1")
			w.Header().Add("Set-Cookie", "pt_oauth_token=; Path=/; Domain=qq.com")
			http.Redirect(w, r, qrLoginJumpURL+"?from=qq", 302)
		case "/jump":
			if got := r.Header.Get("Cookie"); got != wantCookie {
				t.Errorf("jump cookie = %q, want %q", got, wantCookie)
			}
		case "/authorize":
			if got := r.Header.Get("Cookie"); got != wantCookie {
				t.Errorf("authorize cookie = %q, want %q", got, wantCookie)
			}
			state := r.PostFormValue("state")
			http.Redirect(w, r, qrRedirectURL+"?code="+testQRCode+"&state="+state, 302)
		case "/music":
			fmt.Fprint(w, `{"code":0,"req":{"code":0,"data":{"musicid":123456,"musickey":"qmkey","nick":"Alice","expiredAt":1900000000}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	res, err := PollQRLogin(t.Context(), &QRSession{Channel: QRChannelQQ, Token: "abc"})
	if err != nil {
		t.Fatalf("PollQRLogin failed: %v", err)
	}
	if res == nil || res.Status != QRConfirmed || !strings.Contains(res.Session.Cookie, "qm_keyst=qmkey") {
		t.Fatalf("unexpected PollQRLogin result: %+v", res)
	}
}
