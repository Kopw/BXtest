// Package mihomo serves BXtest nodes with an embedded mihomo core.
//
// The mihomo YAML (MihomoConfig.ConfigPath) provides DNS, outbounds, rules and sniffing,
// exactly as for a mihomo client; it opens no ports. Every panel node becomes a mihomo
// AnyTLS or Hysteria2 listener named after the node tag, so rules can route per node
// with IN-NAME. Users are swapped into the running listener, and a tunnel server hook
// admits each connection (device/IP limits, panel rules) and counts traffic per user.
package mihomo

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/common/counter"
	"github.com/InazumaV/V2bX/conf"
	vCore "github.com/InazumaV/V2bX/core"
	"github.com/metacubex/mihomo/adapter/inbound"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/executor"
	LC "github.com/metacubex/mihomo/listener/config"
	"github.com/metacubex/mihomo/listener/anytls"
	"github.com/metacubex/mihomo/listener/sing_hysteria2"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

func init() {
	vCore.RegisterCore("mihomo", New)
}

type userListener interface {
	UpdateUsers(users map[string]string)
	Close() error
}

type node struct {
	listener userListener
	users    map[string]string // uuid -> password (the uuid)
}

type Mihomo struct {
	cfg *conf.MihomoConfig

	mu        sync.RWMutex
	nodes     map[string]*node
	uids      map[string]int // uuid -> panel user id
	reportMin map[string]int64

	counters sync.Map // tag -> *counter.TrafficCounter
}

func New(c *conf.CoreConfig) (vCore.Core, error) {
	cfg := c.MihomoConfig
	if cfg == nil {
		cfg = conf.NewMihomoConfig()
	}
	return &Mihomo{
		cfg:       cfg,
		nodes:     map[string]*node{},
		uids:      map[string]int{},
		reportMin: map[string]int64{},
	}, nil
}

func (m *Mihomo) Type() string { return "mihomo" }

func (m *Mihomo) Protocols() []string { return []string{"anytls", "hysteria2"} }

func (m *Mihomo) Start() error {
	if err := os.MkdirAll(m.cfg.HomeDir, 0o700); err != nil {
		return fmt.Errorf("create mihomo home dir: %w", err)
	}
	C.SetHomeDir(m.cfg.HomeDir)
	b, err := os.ReadFile(m.cfg.ConfigPath)
	if err != nil {
		return fmt.Errorf("read mihomo config: %w", err)
	}
	mc, err := executor.ParseWithBytes(b)
	if err != nil {
		return fmt.Errorf("parse mihomo config: %w", err)
	}
	executor.ApplyConfig(mc, true)
	tunnel.SetServerHook(m)
	return nil
}

func (m *Mihomo) Close() error {
	tunnel.SetServerHook(nil)
	m.mu.Lock()
	defer m.mu.Unlock()
	var errs []error
	for tag, n := range m.nodes {
		if err := n.listener.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close %s: %w", tag, err))
		}
		closeConnections(func(md *C.Metadata) bool { return md.InName == tag })
		delete(m.nodes, tag)
	}
	return errors.Join(errs...)
}

func (m *Mihomo) AddNode(tag string, info *panel.NodeInfo, config *conf.Options) error {
	opts := config.MihomoOptions
	if opts == nil {
		opts = conf.NewMihomoOptions()
	}
	addr := net.JoinHostPort(listenHost(config.ListenIP), strconv.Itoa(info.Common.ServerPort))
	certFile, keyFile := "", ""
	if info.Security == panel.Tls && config.CertConfig != nil && config.CertConfig.CertMode != "none" && config.CertConfig.CertMode != "" {
		certFile, keyFile = config.CertConfig.CertFile, config.CertConfig.KeyFile
	}
	additions := []inbound.Addition{inbound.WithInName(tag), inbound.WithSpecialRules("")}
	lc := inbound.NewListenConfig()

	var l userListener
	switch info.Type {
	case "anytls":
		if certFile == "" {
			return errors.New("anytls node needs a TLS certificate")
		}
		al, err := anytls.New(LC.AnyTLSServer{
			Enable:        true,
			Listen:        addr,
			Users:         map[string]string{},
			Certificate:   certFile,
			PrivateKey:    keyFile,
			PaddingScheme: strings.Join(info.AnyTls.PaddingScheme, "\n"),
		}, lc, tunnel.Tunnel, additions...)
		if err != nil {
			return fmt.Errorf("listen anytls %s: %w", addr, err)
		}
		l = al
	case "hysteria2":
		h, t := info.Hysteria2, opts.Hysteria2
		obfs, obfsPassword := h.ObfsType, h.ObfsPassword
		if obfs != "" && obfsPassword == "" { // panel shorthand: obfs holds the salamander password
			obfs, obfsPassword = "salamander", h.ObfsType
		}
		bbrProfile := t.BBRProfile
		if h.BBRProfile != "" {
			bbrProfile = h.BBRProfile
		}
		hl, err := sing_hysteria2.New(LC.Hysteria2Server{
			Enable:                         true,
			Listen:                         addr,
			Users:                          map[string]string{},
			Obfs:                           obfs,
			ObfsPassword:                   obfsPassword,
			Certificate:                    certFile,
			PrivateKey:                     keyFile,
			Up:                             mbps(h.UpMbps),
			Down:                           mbps(h.DownMbps),
			IgnoreClientBandwidth:          h.Ignore_Client_Bandwidth,
			Masquerade:                     t.Masquerade,
			CWND:                           t.CWND,
			BBRProfile:                     bbrProfile,
			UdpMTU:                         t.UdpMTU,
			InitialStreamReceiveWindow:     t.InitialStreamReceiveWindow,
			MaxStreamReceiveWindow:         t.MaxStreamReceiveWindow,
			InitialConnectionReceiveWindow: t.InitialConnectionReceiveWindow,
			MaxConnectionReceiveWindow:     t.MaxConnectionReceiveWindow,
			DisablePathMTUDiscovery:        t.DisablePathMTUDiscovery,
		}, lc, tunnel.Tunnel, additions...)
		if err != nil {
			return fmt.Errorf("listen hysteria2 %s: %w", addr, err)
		}
		l = hl
	default:
		return fmt.Errorf("node type %q is not supported by the mihomo core", info.Type)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.nodes[tag]; ok {
		_ = old.listener.Close()
	}
	m.nodes[tag] = &node{listener: l, users: map[string]string{}}
	m.reportMin[tag] = config.ReportMinTraffic * 1024
	m.counters.LoadOrStore(tag, counter.NewTrafficCounter())
	return nil
}

func (m *Mihomo) DelNode(tag string) error {
	m.mu.Lock()
	n, ok := m.nodes[tag]
	delete(m.nodes, tag)
	delete(m.reportMin, tag)
	m.mu.Unlock()
	if !ok {
		return errors.New("the node not found")
	}
	err := n.listener.Close()
	closeConnections(func(md *C.Metadata) bool { return md.InName == tag })
	m.counters.Delete(tag)
	return err
}

func (m *Mihomo) AddUsers(p *vCore.AddUsersParams) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[p.Tag]
	if !ok {
		return 0, errors.New("the node not found")
	}
	for _, u := range p.Users {
		n.users[u.Uuid] = u.Uuid
		m.uids[u.Uuid] = u.Id
	}
	n.listener.UpdateUsers(cloneUsers(n.users))
	return len(p.Users), nil
}

func (m *Mihomo) DelUsers(users []panel.UserInfo, tag string, _ *panel.NodeInfo) error {
	m.mu.Lock()
	n, ok := m.nodes[tag]
	if !ok {
		m.mu.Unlock()
		return errors.New("the node not found")
	}
	gone := make(map[string]bool, len(users))
	for _, u := range users {
		delete(n.users, u.Uuid)
		gone[u.Uuid] = true
	}
	n.listener.UpdateUsers(cloneUsers(n.users))
	m.mu.Unlock()

	if v, ok := m.counters.Load(tag); ok {
		c := v.(*counter.TrafficCounter)
		for uuid := range gone {
			c.Delete(uuid)
		}
	}
	// Removed users must not keep their established sessions.
	closeConnections(func(md *C.Metadata) bool { return md.InName == tag && gone[md.InUser] })
	return nil
}

func (m *Mihomo) GetUserTrafficSlice(tag string, reset bool) ([]panel.UserTraffic, error) {
	v, ok := m.counters.Load(tag)
	if !ok {
		return nil, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	min := m.reportMin[tag]
	var out []panel.UserTraffic
	v.(*counter.TrafficCounter).Counters.Range(func(key, value any) bool {
		uuid := key.(string)
		t := value.(*counter.TrafficStorage)
		up, down := t.UpCounter.Load(), t.DownCounter.Load()
		if up+down <= min {
			return true
		}
		if reset {
			// Swap so bytes counted between the loads and the reset are not lost.
			up, down = t.UpCounter.Swap(0), t.DownCounter.Swap(0)
		}
		if uid := m.uids[uuid]; uid != 0 {
			out = append(out, panel.UserTraffic{UID: uid, Upload: up, Download: down})
		}
		return true
	})
	return out, nil
}

func (m *Mihomo) storage(tag, user string) *counter.TrafficStorage {
	v, ok := m.counters.Load(tag)
	if !ok {
		v, _ = m.counters.LoadOrStore(tag, counter.NewTrafficCounter())
	}
	return v.(*counter.TrafficCounter).GetCounter(user)
}

func (m *Mihomo) hasNode(tag string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.nodes[tag]
	return ok
}

// closeConnections closes every tracked TCP connection and UDP session that matches.
func closeConnections(match func(*C.Metadata) bool) {
	statistic.DefaultManager.Range(func(t statistic.Tracker) bool {
		if md := t.Info().Metadata; md != nil && match(md) {
			_ = t.Close()
		}
		return true
	})
}

func cloneUsers(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func listenHost(ip string) string {
	if ip == "" || ip == "::" || ip == "0.0.0.0" {
		return "" // all addresses, IPv4 and IPv6
	}
	return ip
}

func mbps(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n) + " Mbps"
}
