package firewall

import (
	"fmt"

	"os-backend/internal/sshclient"
)

type sshNftProvider struct {
	client *sshclient.Client
}

func newSSHNftProvider(rawHost string) (*sshNftProvider, error) {
	cfg, err := sshclient.FromEnv(rawHost)
	if err != nil {
		return nil, err
	}
	client := sshclient.New(cfg)
	if _, err := client.Connect(); err != nil {
		return nil, fmt.Errorf("连接远程 Linux (%s) 失败: %w", cfg.Host, err)
	}
	return &sshNftProvider{client: client}, nil
}

func (p *sshNftProvider) Name() string { return "ssh-nftables" }
func (p *sshNftProvider) Host() string { return p.client.Host() }

func (p *sshNftProvider) Apply(rules []FirewallRule, inputPolicy, outputPolicy string) error {
	script := buildNftScript(rules, inputPolicy, outputPolicy)
	_, err := p.client.Run("nft -f -", script)
	return err
}

func (p *sshNftProvider) Ports(rules []FirewallRule) ([]ListeningPort, error) {
	out, err := p.client.Run("ss -ltnp", "")
	if err != nil {
		return nil, err
	}
	ports := parseSSListens(out)
	for i := range ports {
		ports[i].Exposed = isExposedPort(ports[i], rules)
	}
	return ports, nil
}

func (p *sshNftProvider) Close() error {
	return p.client.Close()
}
