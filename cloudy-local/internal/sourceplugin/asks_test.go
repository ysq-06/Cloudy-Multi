package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A host only the listener knows is reached once they type it in, and no
// longer once they take it out, with no restart between.
func TestNetworkOfASetting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`["ok"]`)) }))
	defer srv.Close()
	p := loadTest(t, `{"id":"x","settings":[{"key":"server","label":"Server"}],
  "permissions":{"network":["{setting:server}"]},
  "requestHeaders":[{"hosts":["{setting:server}"],"headers":{"X-Key":"k"}}]}`, `
export const suggest = async ({query}) => (await fetch(query)).json();`)
	ask := func() error { _, err := p.Suggest(t.Context(), srv.URL); return err }
	if ask() == nil {
		t.Fatal("reached a server nobody named")
	}
	for _, server := range []string{srv.URL, "nas.local:5666, 127.0.0.1", "nas.local\n127.0.0.1"} {
		if err := p.SetSetting("server", server); err != nil {
			t.Fatal(err)
		}
		if err := ask(); err != nil {
			t.Errorf("%q: %v", server, err)
		}
		if h := p.HeadersFor(mustURL(srv.URL), KindImage); h["X-Key"] != "k" {
			t.Errorf("%q: headers %v", server, h)
		}
	}
	for _, server := range []string{"", "*", "http://*", "*.0.0.1", "nas.local"} {
		if err := p.SetSetting("server", server); err != nil {
			t.Fatal(err)
		}
		if ask() == nil {
			t.Errorf("%q reached 127.0.0.1", server)
		}
	}
}

// The permission names a setting the listener types: not one a click sets,
// or that isn't there.
func TestNetworkNamesASetting(t *testing.T) {
	for _, m := range []string{
		`{"id":"x","permissions":{"network":["{setting:server}"]}}`,
		`{"id":"x","settings":[{"key":"server","type":"boolean"}],"permissions":{"network":["{setting:server}"]}}`,
		`{"id":"x","settings":[{"key":"server"}],"permissions":{"network":["{storage:server}"]}}`,
		`{"id":"x","settings":[{"key":"server"}],"permissions":{"network":["*.{setting:server}"]}}`,
	} {
		dir, data := write(t, m, "export const account = () => null;")
		if _, err := Load(dir, data, Host{}); err == nil || !strings.Contains(err.Error(), "network") {
			t.Errorf("%s loads: %v", m, err)
		}
	}
}

// A sign-in that answers with a redirect and cookies can be read as it is,
// and followed by hand: what a QQ sign-in takes.
func TestRedirectByHand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "p_uin=1; Path=/")
		w.Header().Add("Set-Cookie", "p_skey=2; Path=/; HttpOnly")
		w.Header().Set("Location", "https://elsewhere.example/?code=3")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()
	p := loadTest(t, `{"id":"x","permissions":{"network":["127.0.0.1"]}}`, `
export async function suggest({query}) {
  const r = await fetch(query, {redirect: "manual"});
  return [String(r.status), r.headers.get("location"), ...r.headers.getSetCookie()];
}`)
	got, err := p.Suggest(t.Context(), srv.URL)
	if want := "302|https://elsewhere.example/?code=3|p_uin=1; Path=/|p_skey=2; Path=/; HttpOnly"; err != nil || strings.Join(got, "|") != want {
		t.Fatal(got, err)
	}
}

// A file goes to the plugin whole, and only its name is kept.
func TestSettingFile(t *testing.T) {
	p := loadTest(t, `{"id":"x","settings":[{"key":"script","type":"file","accept":[".js"]}]}`, `
let got = [];
export function setSetting({key, value, file}) {
  if (file && file.content.includes("bad")) throw new Error("not a source");
  got = [key, value, file ? file.name + "=" + file.content : "none"];
}
export const suggest = () => got;`)
	file := func(name, content string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if err := p.SetFile("script", file("源.js", "\ufefflet a = 1")); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.Suggest(t.Context(), "1"); strings.Join(got, "|") != "script|源.js|源.js=let a = 1" {
		t.Error(got)
	}
	for path, want := range map[string]string{
		file("b.js", "bad"):                                      "not a source",
		file("c.js", "\xff\xfe\x00"):                             ErrFileNotText.Error(),
		file("d.js", strings.Repeat("a", maxSettingFile+1)):      ErrFileTooBig.Error(),
		filepath.Join(filepath.Dir(file("e.js", "")), "none.js"): "none.js",
	} {
		if err := p.SetFile("script", path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %s", filepath.Base(path), err, want)
		}
	}
	if p.Setting("script") != "源.js" {
		t.Errorf("a file refused replaced the last: %q", p.Setting("script"))
	}
	if err := p.SetSetting("script", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.Suggest(t.Context(), "2"); strings.Join(got, "|") != "script||none" || p.Setting("script") != "" {
		t.Error("taken out:", got)
	}
	// With nothing to take it, the listener isn't told it went in.
	if err := loadTest(t, `{"id":"y"}`, "export const account = () => null;").SetFile("script", file("a.js", "1")); err == nil {
		t.Error("no setSetting took the file")
	}
}

// host.emit needs nothing beside its topic, as accountChanged says all.
func TestEmitTopicAlone(t *testing.T) {
	dir, data := write(t, `{"id":"x","cloudy":{"services":["emit"]}}`, `export function home() { host.emit("accountChanged"); return {}; }`)
	topics := make(chan string, 1)
	p, err := Load(dir, data, Host{Emit: func(_, topic string, _ json.RawMessage) { topics <- topic }})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.Home(t.Context()); err != nil {
		t.Fatal(err)
	}
	if topic := take(t, topics); topic != "accountChanged" {
		t.Error(topic)
	}
}

// An action says what came of it, and one that takes long holds up no write.
func TestAction(t *testing.T) {
	p := loadTest(t, `{"id":"x"}`, `
let release;
export function action({key}) {
  switch (key) {
  case "text": return "32 ms";
  case "nothing": return;
  case "object": return {a: 1};
  case "wait": return new Promise((r) => { release = r; });
  }
  throw new Error("offline");
}
export function like() { release("done"); }`)
	for key, want := range map[string]string{"text": "32 ms", "nothing": "", "object": ""} {
		if said, err := p.Act(t.Context(), key); err != nil || said != want {
			t.Errorf("%s: %q, %v", key, said, err)
		}
	}
	if _, err := p.Act(t.Context(), "other"); err == nil || err.Error() != "offline" {
		t.Error(err)
	}
	done := make(chan string, 1)
	go func() { said, _ := p.Act(t.Context(), "wait"); done <- said }()
	soon, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for p.Like(soon, "1", true) != nil { // until the action has begun
		if soon.Err() != nil {
			t.Fatal("the action holds up a like")
		}
		time.Sleep(time.Millisecond)
	}
	if said := take(t, done); said != "done" {
		t.Error(said)
	}
}
