package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"netease-music-mygo/internal/netease"
)

func TestMobileNeteasePasswordLogin(t *testing.T) {
	_, srv, _, token := newTestServer(t)

	oldLogin, oldSave := neteaseLoginPassword, neteaseSaveSession
	t.Cleanup(func() { neteaseLoginPassword, neteaseSaveSession = oldLogin, oldSave })

	saved := false
	neteaseSaveSession = func() error { saved = true; return nil }
	var gotAccount, gotPassword string
	neteaseLoginPassword = func(account, password string) (*netease.Profile, error) {
		gotAccount, gotPassword = account, password
		return &netease.Profile{UserID: 42, Nickname: "小明", AvatarURL: "https://example.com/a.png"}, nil
	}

	// Missing fields are rejected before any upstream call.
	resp := doReq(t, srv, http.MethodPost, "/api/auth/netease/password", token, object{"account": "a@b.com"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing password status = %d, want 400", resp.StatusCode)
	}

	resp = doReq(t, srv, http.MethodPost, "/api/auth/netease/password", token, object{
		"account": "  a@b.com ", "password": "secret",
	})
	var st authStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("password login: status=%d err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
	if gotAccount != "a@b.com" || gotPassword != "secret" {
		t.Fatalf("credentials = %q/%q", gotAccount, gotPassword)
	}
	if !saved || !st.NeteaseSignedIn || st.NeteaseUID != 42 || st.NeteaseNickname != "小明" {
		t.Fatalf("password login state = saved:%v status:%+v", saved, st)
	}

	neteaseLoginPassword = func(string, string) (*netease.Profile, error) {
		return nil, errors.New("账号或密码错误")
	}
	resp = doReq(t, srv, http.MethodPost, "/api/auth/netease/password", token, object{
		"account": "a@b.com", "password": "wrong",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("failed password login status = %d, want 502", resp.StatusCode)
	}
}

func TestMobileNeteaseCaptchaLogin(t *testing.T) {
	_, srv, _, token := newTestServer(t)

	oldSend, oldLogin, oldSave := neteaseSendCaptcha, neteaseLoginCaptcha, neteaseSaveSession
	t.Cleanup(func() {
		neteaseSendCaptcha, neteaseLoginCaptcha, neteaseSaveSession = oldSend, oldLogin, oldSave
	})

	var sentPhone string
	neteaseSendCaptcha = func(phone string) error {
		sentPhone = phone
		return nil
	}
	resp := doReq(t, srv, http.MethodPost, "/api/auth/netease/captcha/send", token, object{"phone": " 13800138000 "})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("send captcha status = %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()
	if sentPhone != "13800138000" {
		t.Fatalf("sent phone = %q", sentPhone)
	}

	neteaseSendCaptcha = func(string) error { return errors.New("发送验证码间隔过短") }
	resp = doReq(t, srv, http.MethodPost, "/api/auth/netease/captcha/send", token, object{"phone": "13800138000"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("failed send captcha status = %d, want 502", resp.StatusCode)
	}
	resp = doReq(t, srv, http.MethodPost, "/api/auth/netease/captcha/send", token, object{"phone": "  "})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty phone status = %d, want 400", resp.StatusCode)
	}

	saved := false
	neteaseSaveSession = func() error { saved = true; return nil }
	var gotPhone, gotCode string
	neteaseLoginCaptcha = func(phone, code string) (*netease.Profile, error) {
		gotPhone, gotCode = phone, code
		return &netease.Profile{UserID: 7, Nickname: "验证码用户"}, nil
	}
	resp = doReq(t, srv, http.MethodPost, "/api/auth/netease/captcha/login", token, object{
		"phone": " 13800138000 ", "code": " 123456 ",
	})
	var st authStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("captcha login: status=%d err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
	if gotPhone != "13800138000" || gotCode != "123456" {
		t.Fatalf("captcha credentials = %q/%q", gotPhone, gotCode)
	}
	if !saved || !st.NeteaseSignedIn || st.NeteaseUID != 7 || st.NeteaseNickname != "验证码用户" {
		t.Fatalf("captcha login state = saved:%v status:%+v", saved, st)
	}

	resp = doReq(t, srv, http.MethodPost, "/api/auth/netease/captcha/login", token, object{"phone": "13800138000"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing code status = %d, want 400", resp.StatusCode)
	}
	neteaseLoginCaptcha = func(string, string) (*netease.Profile, error) {
		return nil, errors.New("验证码错误")
	}
	resp = doReq(t, srv, http.MethodPost, "/api/auth/netease/captcha/login", token, object{
		"phone": "13800138000", "code": "000000",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("failed captcha login status = %d, want 502", resp.StatusCode)
	}
}
