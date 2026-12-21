package qq

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mathrand "math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"netease-music-mygo/internal/netproxy"
)

type QRChannel string

const (
	QRChannelQQ     QRChannel = "qq"
	QRChannelWeChat QRChannel = "wechat"
)

type QRPollStatus string

const (
	QRWaiting   QRPollStatus = "waiting"
	QRScanned   QRPollStatus = "scanned"
	QRConfirmed QRPollStatus = "confirmed"
	QRExpired   QRPollStatus = "expired"
	QRRefused   QRPollStatus = "refused"
)

type QRSession struct {
	Channel      QRChannel
	ImagePNG     []byte // 微信也可能返回 JPEG。
	Token        string
	Last         string
	ExpiresIn    int
	PollInterval time.Duration
}

type QRPollResult struct {
	Status  QRPollStatus
	Session Session
	Account string
}

const (
	qrWechatAppID = "wx48db31d50e334801"
	qrQQAppID     = "100497308"
)

var (
	qrPtloginHost       = "https://xui.ptlogin2.qq.com"
	qrCheckSigHost      = "ssl.ptlogin2.graph.qq.com"
	qrLoginJumpURL      = "https://graph.qq.com/oauth2.0/login_jump"
	qrAuthorizeURL      = "https://graph.qq.com/oauth2.0/authorize"
	qrRedirectURL       = "https://y.qq.com/portal/wx_redirect.html"
	qrWechatConnectURL  = "https://open.weixin.qq.com/connect/qrconnect"
	qrWechatImagePrefix = "https://open.weixin.qq.com/connect/qrcode/"
	qrWechatPollURL     = "https://lp.open.weixin.qq.com/connect/l/qrconnect"
	qrWechatRedirectURI = "https://y.qq.com/portal/wx_redirect.html?login_type=2&surl=https://y.qq.com/"
	qrMusicuURL         = "https://u.y.qq.com/cgi-bin/musicu.fcg"

	qrHTTP = &http.Client{
		Transport: netproxy.RegisterTransport(&http.Transport{IdleConnTimeout: 90 * time.Second}),
		Timeout:   15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	qrUUID      = regexp.MustCompile(`uuid=([a-zA-Z0-9_-]+)"`)
	qrWechatCB  = regexp.MustCompile(`window\.wx_errcode=(\d+);\s*window\.wx_code='([^']*)'`)
	qrPtCB      = regexp.MustCompile(`^\s*ptuiCB\(\s*'(\d+)'\s*,\s*'[^']*'\s*,\s*'([^']*)'`)
	qrOAuthCode = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
)

// 登录的每次跳转都由调用方检查。错误中不带含临时凭据的 URL。
func qrRequest(ctx context.Context, target, referer, cookie string, form url.Values, status int) ([]byte, *http.Response, error) {
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method, body = http.MethodPost, strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, nil, errors.New("qq: 登录地址无效")
	}
	req.Header.Set("User-Agent", userAgent)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	res, err := qrHTTP.Do(req)
	if err != nil {
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		return nil, nil, fmt.Errorf("qq: 登录请求失败: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != status {
		return nil, nil, fmt.Errorf("qq: 登录 HTTP %d", res.StatusCode)
	}
	const limit = 2 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if len(b) > limit {
		return nil, nil, errors.New("qq: 登录响应过大")
	}
	return b, res, err
}

// StartQRLogin 取得二维码和轮询所需的临时令牌。
func StartQRLogin(ctx context.Context, channel QRChannel) (*QRSession, error) {
	s := &QRSession{Channel: channel, PollInterval: 1500 * time.Millisecond}
	switch channel {
	case QRChannelQQ:
		q := url.Values{
			"appid": {"716027609"}, "e": {"2"}, "l": {"M"}, "s": {"3"}, "d": {"72"}, "v": {"4"},
			"t": {strconv.FormatFloat(mathrand.Float64(), 'f', -1, 64)}, "daid": {"383"}, "pt_3rd_aid": {qrQQAppID}, "u1": {qrLoginJumpURL},
		}
		img, res, err := qrRequest(ctx, qrPtloginHost+"/ssl/ptqrshow?"+q.Encode(), "", "", nil, 200)
		if err != nil {
			return nil, err
		}
		for _, c := range res.Cookies() {
			domain := strings.TrimPrefix(strings.ToLower(c.Domain), ".")
			if c.Name == "qrsig" && (domain == "" || domain == "ptlogin2.qq.com" || domain == res.Request.URL.Hostname()) {
				s.Token = c.Value
			}
		}
		if s.Token == "" || !bytes.HasPrefix(img, []byte("\x89PNG\r\n\x1a\n")) {
			return nil, errors.New("qq: QQ 登录二维码或签名无效")
		}
		s.ImagePNG, s.ExpiresIn = img, 120
	case QRChannelWeChat:
		q := url.Values{
			"appid": {qrWechatAppID}, "redirect_uri": {qrWechatRedirectURI}, "response_type": {"code"},
			"scope": {"snsapi_login"}, "state": {"STATE"}, "href": {"https://y.qq.com/mediastyle/music_v17/src/css/popup_wechat.css"},
		}
		page, _, err := qrRequest(ctx, qrWechatConnectURL+"?"+q.Encode()+"#wechat_redirect", "", "", nil, 200)
		if err != nil {
			return nil, err
		}
		m := qrUUID.FindSubmatch(page)
		if m == nil {
			return nil, errors.New("qq: 微信登录缺少 uuid")
		}
		s.Token = string(m[1])
		img, _, err := qrRequest(ctx, qrWechatImagePrefix+s.Token, qrWechatConnectURL, "", nil, 200)
		if err != nil {
			return nil, err
		}
		if !bytes.HasPrefix(img, []byte("\x89PNG")) && !bytes.HasPrefix(img, []byte("\xff\xd8\xff")) {
			return nil, errors.New("qq: 微信登录二维码无效")
		}
		s.ImagePNG, s.ExpiresIn = img, 180
	default:
		return nil, errors.New("qq: 未知扫码登录方式")
	}
	return s, nil
}

func hash33(s string, seed int) int {
	for i := range len(s) {
		seed = (seed*33 + int(s[i])) & 0x7fffffff
	}
	return seed
}

// PollQRLogin 轮询一次。微信扫码后会更新 sess.Last，同一会话应串行调用。
func PollQRLogin(ctx context.Context, sess *QRSession) (*QRPollResult, error) {
	if sess == nil || sess.Token == "" {
		return nil, errors.New("qq: 扫码会话无效")
	}
	switch sess.Channel {
	case QRChannelQQ:
		q := url.Values{
			"u1": {qrLoginJumpURL}, "from_ui": {"1"}, "aid": {"716027609"}, "daid": {"383"},
			"pt_3rd_aid": {qrQQAppID}, "ptqrtoken": {strconv.Itoa(hash33(sess.Token, 0))},
		}
		b, _, err := qrRequest(ctx, qrPtloginHost+"/ssl/ptqrlogin?"+q.Encode(), "", "qrsig="+sess.Token, nil, 200)
		if err != nil {
			return nil, err
		}
		m := qrPtCB.FindStringSubmatch(string(b))
		if m == nil {
			return nil, errors.New("qq: QQ 扫码响应无效")
		}
		switch m[1] {
		case "66":
			return &QRPollResult{Status: QRWaiting}, nil
		case "67":
			return &QRPollResult{Status: QRScanned}, nil
		case "65":
			return &QRPollResult{Status: QRExpired}, nil
		case "0":
			code, err := qrAuthorize(ctx, m[2])
			if err != nil {
				return nil, err
			}
			return qrExchange(ctx, sess.Channel, code)
		}
	case QRChannelWeChat:
		q := url.Values{"uuid": {sess.Token}, "_": {strconv.FormatInt(time.Now().UnixMilli(), 10)}}
		if sess.Last != "" {
			q.Set("last", sess.Last)
		}
		b, _, err := qrRequest(ctx, qrWechatPollURL+"?"+q.Encode(), "https://open.weixin.qq.com/", "", nil, 200)
		if err != nil {
			return nil, err
		}
		m := qrWechatCB.FindStringSubmatch(string(b))
		if m == nil {
			return nil, errors.New("qq: 微信扫码响应无效")
		}
		switch m[1] {
		case "408":
			return &QRPollResult{Status: QRWaiting}, nil
		case "404":
			sess.Last = "404"
			return &QRPollResult{Status: QRScanned}, nil
		case "402":
			return &QRPollResult{Status: QRExpired}, nil
		case "403":
			return &QRPollResult{Status: QRRefused}, nil
		case "405":
			return qrExchange(ctx, sess.Channel, m[2])
		}
	}
	return nil, errors.New("qq: 未知扫码登录状态")
}

func qrTarget(raw, expected string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" || u.Scheme+"://"+u.Host+u.EscapedPath() != expected {
		return nil, errors.New("qq: 登录跳转地址无效")
	}
	return u, nil
}

func qrGraphCookies(res *http.Response, now time.Time) map[string]string {
	values := make(map[string]string)
	hasExplicit := make(map[string]bool)
	for _, c := range res.Cookies() {
		domain := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(c.Domain)), ".")
		expired := c.MaxAge < 0 || (!c.Expires.IsZero() && !c.Expires.After(now))
		switch domain {
		case "graph.qq.com":
			hasExplicit[c.Name] = true
			if expired || strings.TrimSpace(c.Value) == "" {
				delete(values, c.Name)
			} else {
				values[c.Name] = c.Value
			}
		case "":
			if !expired && strings.TrimSpace(c.Value) != "" && !hasExplicit[c.Name] {
				values[c.Name] = c.Value
			}
		}
	}
	return values
}

func qrAuthorize(ctx context.Context, sig string) (string, error) {
	pt, err := url.Parse(qrPtloginHost)
	if err != nil {
		return "", err
	}
	if _, err := qrTarget(sig, pt.Scheme+"://"+qrCheckSigHost+"/check_sig"); err != nil {
		return "", errors.New("qq: 登录跳转地址无效 (check_sig)")
	}
	_, res, err := qrRequest(ctx, sig, "", "", nil, 302)
	if err != nil {
		return "", err
	}
	jump, err := qrTarget(res.Header.Get("Location"), qrLoginJumpURL)
	if err != nil {
		return "", errors.New("qq: 登录跳转地址无效 (login_jump)")
	}
	values := qrGraphCookies(res, time.Now())
	uin, key, token := values["p_uin"], values["p_skey"], values["pt_oauth_token"]
	if uin == "" || key == "" || token == "" {
		var missing []string
		for _, name := range []string{"p_uin", "p_skey", "pt_oauth_token"} {
			if values[name] == "" {
				missing = append(missing, name)
			}
		}
		return "", fmt.Errorf("qq: QQ 授权缺少登录凭据 (%s)", strings.Join(missing, ","))
	}
	cookie := fmt.Sprintf("p_uin=%s; p_skey=%s; pt_oauth_token=%s", uin, key, token)
	if _, _, err := qrRequest(ctx, jump.String(), "", cookie, nil, 200); err != nil {
		return "", err
	}
	var nonce, id [16]byte
	rand.Read(nonce[:])
	rand.Read(id[:])
	id[6], id[8] = id[6]&0x0f|0x40, id[8]&0x3f|0x80
	state := fmt.Sprintf("%x", nonce)
	form := url.Values{
		"response_type": {"code"}, "client_id": {qrQQAppID},
		"redirect_uri": {qrRedirectURL + "?login_type=1&surl=https://y.qq.com/"},
		"scope":        {"get_user_info,get_app_friends"}, "state": {state}, "switch": {""},
		"from_ptlogin": {"1"}, "src": {"1"}, "update_auth": {"1"}, "openapi": {"1010_1030"},
		"g_tk": {strconv.Itoa(hash33(key, 5381))}, "auth_time": {strconv.FormatInt(time.Now().UnixMilli(), 10)},
		"ui": {fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])},
	}
	_, res, err = qrRequest(ctx, qrAuthorizeURL, "", cookie, form, 302)
	if err != nil {
		return "", err
	}
	redirect, err := qrTarget(res.Header.Get("Location"), qrRedirectURL)
	if err != nil {
		return "", errors.New("qq: 登录跳转地址无效 (authorize)")
	}
	q, err := url.ParseQuery(redirect.RawQuery)
	if err != nil || len(q["state"]) != 1 || q.Get("state") != state || len(q["code"]) != 1 || !qrOAuthCode.MatchString(q.Get("code")) {
		return "", errors.New("qq: QQ 授权码或状态无效")
	}
	return q.Get("code"), nil
}

func qrExchange(ctx context.Context, channel QRChannel, code string) (*QRPollResult, error) {
	if code == "" {
		return nil, errors.New("qq: 缺少登录授权码")
	}
	comm := map[string]any{"ct": 24, "cv": 0}
	param := map[string]any{"code": code}
	req := map[string]any{"param": param}
	loginType := 0
	if channel == QRChannelWeChat {
		loginType = 1
		comm["tmeLoginType"], param["strAppid"] = loginType, qrWechatAppID
		req["module"], req["method"] = "music.login.LoginServer", "Login"
	} else {
		comm["g_tk"], comm["platform"] = 5381, "yqq"
		req["module"], req["method"] = "QQConnectLogin.LoginServer", "QQLogin"
	}
	var out struct {
		Code int
		Req  struct {
			Code int
			Data struct {
				MusicID   json.Number
				UIN       json.Number
				MusicKey  string
				Nick      string
				Nickname  string `json:"nickname"`
				StrNick   string `json:"str_nick"`
				HeadURL   string `json:"headurl"`
				HeadPic   string `json:"headpic"`
				Logo      string `json:"logo"`
				LoginType *int
				ExpiredAt int64
				ExpiresIn int64 `json:"expires_in"`
			}
		}
	}
	c := Client{HTTP: qrHTTP}
	if err := c.postJSON(ctx, qrMusicuURL, map[string]any{"comm": comm, "req": req}, &out); err != nil {
		return nil, err
	}
	if out.Code != 0 || out.Req.Code != 0 {
		return nil, fmt.Errorf("qq: 扫码登录失败 (%d/%d)", out.Code, out.Req.Code)
	}
	d := out.Req.Data
	id := d.MusicID.String()
	if id == "" || id == "0" {
		id = d.UIN.String()
	}
	n, err := strconv.ParseUint(id, 10, 64)
	key := http.Cookie{Name: "qm_keyst", Value: d.MusicKey}
	if err != nil || n == 0 || d.MusicKey == "" || key.Valid() != nil {
		return nil, errors.New("qq: 登录返回的账号或音乐密钥无效")
	}
	if d.LoginType != nil {
		loginType = *d.LoginType
	}
	nick := firstNonEmpty(d.Nick, d.Nickname, d.StrNick)
	avatar := normalizeQQAvatar(firstNonEmpty(d.HeadURL, d.HeadPic, d.Logo))
	if avatar == "" {
		avatar = DefaultAvatarURL(id)
	}
	s := Session{
		Cookie:    fmt.Sprintf("uin=%s; qm_keyst=%s; qqmusic_key=%s; tmeLoginType=%d", id, d.MusicKey, d.MusicKey, loginType),
		Nick:      nick,
		AvatarURL: avatar,
	}
	switch {
	case d.ExpiredAt >= 1e12:
		s.ExpiresAt = time.UnixMilli(d.ExpiredAt)
	case d.ExpiredAt > 0:
		s.ExpiresAt = time.Unix(d.ExpiredAt, 0)
	case d.ExpiresIn > 0:
		s.ExpiresAt = time.Now().Add(time.Duration(d.ExpiresIn) * time.Second)
	}
	account := nick
	if account == "" {
		account = id
	}
	return &QRPollResult{Status: QRConfirmed, Session: s, Account: account}, nil
}
