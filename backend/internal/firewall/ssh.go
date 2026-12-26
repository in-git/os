package firewall

import (
	"os-backend/internal/common"
	"os-backend/internal/auth"
)


import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type sshNftProvider struct {
	host       string
	port       string
	user       string
	keyPath    string
	password   string
	knownHosts string
	insecure   bool
	timeout    time.Duration

	mu     sync.Mutex
	client *ssh.Client
}

func parseSSHHost(raw string) (string, string) {
	host := strings.TrimSpace(raw)
	if strings.Contains(host, "@") {
		parts := strings.SplitN(host, "@", 2)
		return parts[1], parts[0]
	}
	return host, ""
}

func newSSHNftProvider(rawHost string) (*sshNftProvider, error) {
	host, userFromHost := parseSSHHost(rawHost)
	port := envOrDefault("OS_SSH_PORT", "22")
	user := envOrDefault("OS_SSH_USER", userFromHost)
	if user == "" {
		user = "root"
	}
	keyPath := strings.TrimSpace(os.Getenv("OS_SSH_KEY"))
	if keyPath == "" {
		home, _ := os.UserHomeDir()
		for _, name := range []string{"id_ed25519", "id_rsa"} {
			candidate := filepath.Join(home, ".ssh", name)
			if _, err := os.Stat(candidate); err == nil {
				keyPath = candidate
				break
			}
		}
	}
	p := &sshNftProvider{
		host:       host,
		port:       port,
		user:       user,
		keyPath:    keyPath,
		password:   os.Getenv("OS_SSH_PASSWORD"),
		knownHosts: strings.TrimSpace(os.Getenv("OS_SSH_KNOWN_HOSTS")),
		insecure:   os.Getenv("OS_SSH_INSECURE") == "1",
		timeout:    20 * time.Second,
	}
	if _, err := p.connect(); err != nil {
		return nil, fmt.Errorf("连接远程 Linux (%s) 失败: %w", p.host, err)
	}
	return p, nil
}

func (p *sshNftProvider) Name() string { return "ssh-nftables" }
func (p *sshNftProvider) Host() string { return p.host + ":" + p.port }

func (p *sshNftProvider) clientConfig() (*ssh.ClientConfig, error) {
	var auth []ssh.AuthMethod
	if p.keyPath != "" {
		data, err := os.ReadFile(p.keyPath)
		if err != nil {
			return nil, fmt.Errorf("读取 SSH 私钥失败: %w", err)
		}
		signer, err := ssh.ParsePrivateKey(data)
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if p.password != "" {
		auth = append(auth, ssh.Password(p.password))
	}
	if len(auth) == 0 {
		return nil, fmt.Errorf("未配置 SSH 私钥或密码")
	}
	var hostKey ssh.HostKeyCallback
	if p.knownHosts != "" {
		cb, err := knownhosts.New(p.knownHosts)
		if err != nil {
			return nil, fmt.Errorf("加载 known_hosts 失败: %w", err)
		}
		hostKey = cb
	} else if p.insecure {
		log.Printf("WARNING: OS_SSH_INSECURE=1，已跳过远程主机密钥校验")
		hostKey = ssh.InsecureIgnoreHostKey()
	} else {
		return nil, fmt.Errorf("请配置 OS_SSH_KNOWN_HOSTS 或显式设置 OS_SSH_INSECURE=1")
	}
	return &ssh.ClientConfig{User: p.user, Auth: auth, HostKeyCallback: hostKey, Timeout: p.timeout}, nil
}

func (p *sshNftProvider) connect() (*ssh.Client, error) {
	if p.client != nil {
		return p.client, nil
	}
	cfg, err := p.clientConfig()
	if err != nil {
		return nil, err
	}
	client, err := ssh.Dial("tcp", p.host+":"+p.port, cfg)
	if err != nil {
		return nil, err
	}
	p.client = client
	return client, nil
}

func (p *sshNftProvider) run(cmd, stdin string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	client, err := p.connect()
	if err != nil {
		return "", err
	}
	session, err := client.NewSession()
	if err != nil {
		p.client = nil
		return "", err
	}
	defer session.Close()
	session.Stdin = strings.NewReader(stdin)
	out, err := session.CombinedOutput(cmd)
	if err != nil {
		if strings.Contains(err.Error(), "EOF") || strings.Contains(err.Error(), "closed") {
			p.client = nil
		}
		return "", fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return string(out), nil
}

func (p *sshNftProvider) Apply(rules []FirewallRule, inputPolicy, outputPolicy string) error {
	script := buildNftScript(rules, inputPolicy, outputPolicy)
	_, err := p.run("nft -f -", script)
	return err
}

func (p *sshNftProvider) Ports(rules []FirewallRule) ([]ListeningPort, error) {
	out, err := p.run("ss -ltnp", "")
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
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil {
		err := p.client.Close()
		p.client = nil
		return err
	}
	return nil
}
