package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	keyProxy            = "proxy"
	keyProxyDirect      = "proxy_direct"
	keyProxyActive      = "proxy_active"
	keyProxyScheme      = "proxy_scheme"
	keyProxyHost        = "proxy_host"
	keyProxyPort        = "proxy_port"
	keyProxyLogin       = "proxy_login"
	keyProxyUser        = "proxy_user"
	keyProxyPassword    = "proxy_password"
	keyProxyEnable      = "proxy_enable"
	keyProxySavedLogin  = "proxy_saved_login"
	keyProxyTest        = "proxy_test"
	keyProxyPassed      = "proxy_passed"
	keyProxySave        = "proxy_save"
	keyProxyClear       = "proxy_clear"
	keyProxyAddress     = "proxy_address"
	keyProxyCredentials = "proxy_credentials"
	keyProxyInsecure    = "proxy_insecure"
	keyProxyConnect     = "proxy_connect"
	keyProxyAuth        = "proxy_auth"
	keyProxyTunnel      = "proxy_tunnel"
	keyProxyTLS         = "proxy_tls"
	keyProxyResponse    = "proxy_response"
	keyProxyOfficial    = "proxy_official"
	keyProxyRelay       = "proxy_relay"
	keyProxyExit        = "proxy_exit"
	keyProxyConfigure   = "proxy_configure"
	keyProxyDisabled    = "proxy_disabled"
	keyProxyUse         = "proxy_use"
	keyProxyHTTPHint    = "proxy_http_hint"
	keyProxyHTTPSHint   = "proxy_https_hint"
	keyProxySOCKSHint   = "proxy_socks_hint"
	keyProxyScope       = "proxy_scope"
	defaultProxyHost    = "127.0.0.1"
	defaultProxyPort    = "7890"
)

func (v *desktopShell) proxyActive() bool     { return v.proxy != nil && v.proxy.Get().Enabled }
func (v *desktopShell) refreshDisabled() bool { return v.busy.Get() || v.proxyActive() }
func (v *desktopShell) mappingDisabled() bool { return v.saving.Get() || v.proxyActive() }

func (v *desktopShell) proxyName() string {
	p := v.proxy.Get()
	if v.proxyUnavailable.Get() {
		return v.tr(keyProxyCredentials)()
	}
	if p.Endpoint.Host == emptyString {
		return v.tr(keyProxyDirect)()
	}
	key := keyProxyDisabled
	if p.Enabled {
		key = keyProxyExit
	}
	return fmt.Sprintf(v.tr(key)(), strings.ToUpper(string(p.Endpoint.Scheme)))
}

func (v *desktopShell) applyProxy(saved app.ProxySettings, unavailable bool) {
	wasActive := v.proxy.Peek().Enabled
	v.proxy.Set(saved)
	v.proxyUnavailable.Set(unavailable)
	v.mapping.Set(!saved.Enabled && v.prefs.Peek().Mapping)
	if wasActive || saved.Enabled {
		v.localIPs.Set(nil)
		v.localResults.Set(nil)
		v.observations.Set(nil)
		v.clearChecks(nil)
	}
}

func (v *desktopShell) proxySettings() {
	open := ui.NewSignal(false)
	busy := v.proxyBusy
	enabled, auth := v.proxyDraftEnabled, ui.NewSignal(false)
	protocol := ui.NewSignal(network.ProxyHTTP)
	host, port := ui.NewSignal(emptyString), ui.NewSignal(emptyString)
	user, password := ui.NewSignal(emptyString), ui.NewSignal(emptyString)
	endpoint := func() network.ProxyEndpoint {
		return network.ProxyEndpoint{
			Scheme: protocol.Get(),
			Host:   strings.ToLower(strings.TrimSpace(host.Get())),
			Port:   strings.TrimSpace(port.Get()),
		}
	}
	// Typed credentials belong to the same endpoint for both test and save.
	ui.Watch(endpoint, func(_, _ network.ProxyEndpoint) {
		user.Set(emptyString)
		password.Set(emptyString)
	})
	fillDefaults := func() {
		if strings.TrimSpace(host.Peek()) == emptyString {
			host.Set(defaultProxyHost)
		}
		if strings.TrimSpace(port.Peek()) == emptyString {
			port.Set(defaultProxyPort)
		}
	}
	restore := func() {
		p := v.proxy.Peek()
		enabled.Set(p.Enabled)
		auth.Set(p.Authenticate)
		scheme := p.Endpoint.Scheme
		if scheme == emptyString {
			scheme = network.ProxyHTTP
		}
		protocol.Set(scheme)
		host.Set(p.Endpoint.Host)
		port.Set(p.Endpoint.Port)
		fillDefaults()
		user.Set(emptyString)
		password.Set(emptyString)
	}
	run := func(test, clear bool, done func(string)) {
		settings := app.ProxySettings{Enabled: enabled.Peek(), Authenticate: auth.Peek(), Endpoint: endpoint()}
		var login network.ProxyLogin
		if clear {
			settings = app.ProxySettings{}
		} else if settings.Authenticate {
			login = network.ProxyLogin{Username: user.Peek(), Password: password.Peek()}
		}
		busy.Set(true)
		v.work(func() {
			var err error
			if test {
				err = v.app.TestProxy(v.ctx, settings, login)
			} else {
				err = v.app.SaveProxy(v.ctx, settings, login)
			}
			saved, unavailable := v.app.ProxySettings()
			v.post(func() {
				busy.Set(false)
				if !test && (err == nil || saved != v.proxy.Peek()) {
					v.applyProxy(saved, unavailable)
					restore()
					open.Set(false)
				}
				if err != nil {
					v.alert(errorText(v.language.Peek(), err, false))
				} else if test {
					done(keyProxyPassed)
				}
			})
		})
	}
	v.preferenceRow(keyProxy, v.proxyName, func() {
		ui.Button(func() string {
			if open.Get() {
				return v.tr(keyCancel)()
			}
			return v.tr(keyProxyConfigure)()
		}).Style(settingsAction).Disabled(busy).OnClick(func() {
			restore()
			open.Set(!open.Peek())
		})
	})
	disclosure(open.Get, s.Gap(dip0), func() {
		ui.Column().Style(s.Padding(dip0, dip16, dip14), s.Gap(dip10), s.Width(s.Fill)).Disabled(busy).Children(func() {
			ui.Text(v.tr(keyProxyUse)).Style(bodyStyle, s.Width(s.Fill))
			ui.Row().Style(s.Width(s.Fill), s.Gap(dip12), s.Align(s.Start)).Children(func() {
				ui.Column().Style(s.Gap(dip6)).Children(func() {
					ui.Text(v.tr(keyProxyScheme)).Style(labelStyle)
					choiceSelect(v, protocol, []network.ProxyScheme{network.ProxyHTTP, network.ProxyHTTPS, network.ProxySOCKS5}, keyProxyScheme, func(p network.ProxyScheme) string { return strings.ToUpper(string(p)) }).Style(s.Background(insetColor), s.Height(dip32), s.Width(dip110)).OnChange(fillDefaults)
				})
				ui.Column().Style(flexible, s.Gap(dip6)).Children(func() {
					ui.Text(v.tr(keyProxyHost)).Style(labelStyle)
					ui.TextInput(host).OnPaste(func(value string) bool {
						if !strings.Contains(value, network.ProxyDelimiter) {
							return false
						}
						ep, err := network.ParseProxy(value)
						if err != nil {
							v.alert(v.tr(keyProxyAddress)())
							return true
						}
						protocol.Set(ep.Scheme)
						host.Set(ep.Host)
						port.Set(ep.Port)
						return true
					}).Label(v.tr(keyProxyHost)).Placeholder(v.tr(keyProxyHost)).Style(searchStyle, s.Width(s.Fill))
				})
				ui.Column().Style(s.Width(dip88), s.Gap(dip6)).Children(func() {
					ui.Text(v.tr(keyProxyPort)).Style(labelStyle)
					ui.TextInput(port).Placeholder(v.tr(keyProxyPort)).Label(v.tr(keyProxyPort)).Style(searchStyle, s.Width(s.Fill))
				})
			})
			ui.Text(func() string {
				switch protocol.Get() {
				case network.ProxyHTTPS:
					return v.tr(keyProxyHTTPSHint)()
				case network.ProxySOCKS5:
					return v.tr(keyProxySOCKSHint)()
				default:
					return v.tr(keyProxyHTTPHint)()
				}
			}).Style(captionStyle, s.Width(s.Fill))
			line(func() {
				toggle := func(on *ui.Signal[bool], key string) {
					ui.SwitchBase(on).Label(v.tr(key)).Style(s.Align(s.Center), s.Gap(dip6), s.Cursor(s.CursorPointer)).Children(func() {
						drawSwitch(ui.Box().IgnoreInput(true), on, pair(hex0E7951, hex18835E), pair(hexDFE2EC, hex51596E), white)
						ui.Text(v.tr(key)).Style(s.FontSize(fontSize13))
					})
				}
				toggle(enabled, keyProxyEnable)
				toggle(auth, keyProxyLogin)
			})
			disclosure(auth.Get, s.Gap(dip0), func() {
				line(func() {
					placeholder := func(key string) func() string {
						return func() string {
							p := v.proxy.Get()
							if key == keyProxyPassword && p.Authenticate && !v.proxyUnavailable.Get() && p.Endpoint == endpoint() && user.Get() == emptyString && password.Get() == emptyString {
								return v.tr(keyProxySavedLogin)()
							}
							return v.tr(key)()
						}
					}
					ui.TextInput(user).Placeholder(placeholder(keyProxyUser)).Label(v.tr(keyProxyUser)).Style(searchStyle, flexible)
					ui.TextInput(password).Password(true).Placeholder(placeholder(keyProxyPassword)).Label(v.tr(keyProxyPassword)).Style(searchStyle, flexible)
				})
			})
			ui.Text(v.tr(keyProxyScope)).Style(captionStyle, s.Width(s.Fill))
			line(func() {
				ui.Show(func() bool { return v.proxy.Get().Endpoint.Host != emptyString }, func() { v.ioButton(v.tr(keyProxyClear), func() { run(false, true, nil) }).Style(settingsAction) })
				space()
				v.feedbackButton(v.tr(keyProxyTest), func(done func(string)) { run(true, false, done) }).Style(settingsAction)
				v.ioButton(v.tr(keyProxySave), func() { run(false, false, nil) }).Style(primaryStyle, s.Height(dip32), s.FontSize(fontSize13))
			})
		})
	})
}
