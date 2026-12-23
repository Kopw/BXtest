package conf

// MihomoConfig configures the embedded mihomo core (one per BXtest process).
type MihomoConfig struct {
	// ConfigPath is a regular mihomo YAML (dns, proxies, rules, sniffer). Node listeners
	// are created by BXtest from the panel, so the file should not open any ports.
	ConfigPath string `json:"ConfigPath"`
	// HomeDir holds mihomo's runtime files (cache, geodata if a rule needs it). mihomo only
	// reads files under it (or SAFE_PATHS), so it must contain the node certificates.
	HomeDir string `json:"HomeDir"`
}

func NewMihomoConfig() *MihomoConfig {
	return &MihomoConfig{
		ConfigPath: "/etc/BXtest/mihomo.yaml",
		HomeDir:    "/etc/BXtest",
	}
}

// MihomoOptions are per-node listener settings that the panel does not send.
type MihomoOptions struct {
	Hysteria2 Hysteria2Tuning `json:"Hysteria2"`
}

// Hysteria2Tuning maps to mihomo's hysteria2 listener options.
type Hysteria2Tuning struct {
	// BBRProfile is "standard", "conservative" or "aggressive" ("" = standard).
	BBRProfile string `json:"BBRProfile"`
	CWND       int    `json:"CWND"`
	UdpMTU     int    `json:"UdpMTU"`
	// Masquerade is a file:// or http(s):// URL served to non-Hysteria2 HTTP/3 clients.
	Masquerade                     string `json:"Masquerade"`
	InitialStreamReceiveWindow     uint64 `json:"InitialStreamReceiveWindow"`
	MaxStreamReceiveWindow         uint64 `json:"MaxStreamReceiveWindow"`
	InitialConnectionReceiveWindow uint64 `json:"InitialConnectionReceiveWindow"`
	MaxConnectionReceiveWindow     uint64 `json:"MaxConnectionReceiveWindow"`
	DisablePathMTUDiscovery        bool   `json:"DisablePathMTUDiscovery"`
}

func NewMihomoOptions() *MihomoOptions {
	// Large QUIC windows, as the nodes used with the official Hysteria2 server.
	return &MihomoOptions{Hysteria2: Hysteria2Tuning{
		InitialStreamReceiveWindow:     16 << 20,
		MaxStreamReceiveWindow:         32 << 20,
		InitialConnectionReceiveWindow: 32 << 20,
		MaxConnectionReceiveWindow:     64 << 20,
	}}
}
