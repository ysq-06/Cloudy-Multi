package plugin

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/MoeForge/moejs/webapi"
)

// The network permission names hosts, and {setting:key} for those a setting
// of the plugin's names, which nobody knows before the listener types them:
// their own server, or where a script they brought goes. Only the listener
// writes settings, so a plugin can't let itself anywhere.

// SettingOf is the key of a {setting:key} among the hosts of a permission.
func SettingOf(host string) (key string, ok bool) {
	key, ok = strings.CutPrefix(host, "{setting:")
	if !ok {
		return "", false
	}
	key, ok = strings.CutSuffix(key, "}")
	return key, ok && key != "" && !strings.ContainsAny(key, "{}")
}

// checkNetwork reports what's wrong with m's network permission, if
// anything, as it loads.
func checkNetwork(m *Manifest) error {
	for _, h := range m.Permissions.Network {
		if !strings.ContainsAny(h, "{}") {
			continue
		}
		key, ok := SettingOf(h)
		if !ok {
			return fmt.Errorf("network: %q is neither a host nor {setting:key}", h)
		}
		i := slices.IndexFunc(m.Settings, func(st Setting) bool { return st.Key == key })
		if i < 0 || m.Settings[i].Type != "" && m.Settings[i].Type != "text" {
			return fmt.Errorf("network: %s needs a text setting %q", h, key)
		}
	}
	return nil
}

// serverHosts are the hosts a setting names: one server or several, with
// commas, spaces or lines between them. A * isn't one: what's typed names
// hosts, and never all of them.
func serverHosts(value string) []string {
	var hosts []string
	for _, s := range strings.FieldsFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",;，；、", r)
	}) {
		if h := serverHost(s); h != "" && !strings.Contains(h, "*") {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// network is the network permission as the settings are now. The caller
// holds p.mu.
func (p *Plugin) network() Permissions {
	var hosts []string
	for _, h := range p.manifest.Permissions.Network {
		if key, ok := SettingOf(h); ok {
			hosts = append(hosts, serverHosts(p.settings[key])...)
			continue
		}
		hosts = append(hosts, h)
	}
	return Permissions{Network: hosts}
}

// allow approves a request to the hosts the network permission reaches as
// it goes out, and to more.
func (p *Plugin) allow(more ...string) func(*http.Request) error {
	return func(req *http.Request) error {
		p.mu.Lock()
		hosts := p.network().Network
		p.mu.Unlock()
		return webapi.AllowHosts(append(hosts, more...)...)(req)
	}
}
