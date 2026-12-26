package sshclient

import (
	"context"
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

type Config struct {
	Host       string
	Port       string
	User       string
	KeyPath    string
	Password   string
	KnownHosts string
	Insecure   bool
	Timeout    time.Duration
}

func FromEnv(rawHost string) (*Config, error) {
	host := strings.TrimSpace(rawHost)
	userFromHost := ""
	if strings.Contains(host, "@") {
		parts := strings.SplitN(host, "@", 2)
		userFromHost, host = parts[0], parts[1]
	}
	if host == "" {
		return nil, fmt.Errorf("未配置 SSH 主机")
	}
	port := strings.TrimSpace(os.Getenv("OS_SSH_PORT"))
	if port == "" {
		port = "22"
	}
	user := strings.TrimSpace(os.Getenv("OS_SSH_USER"))
	if user == "" {
		user = userFromHost
	}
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
	return &Config{
		Host:       host,
		Port:       port,
		User:       user,
		KeyPath:    keyPath,
		Password:   os.Getenv("OS_SSH_PASSWORD"),
		KnownHosts: strings.TrimSpace(os.Getenv("OS_SSH_KNOWN_HOSTS")),
		Insecure:   os.Getenv("OS_SSH_INSECURE") == "1",
		Timeout:    20 * time.Second,
	}, nil
}

type Client struct {
	cfg    *Config
	mu     sync.Mutex
	client *ssh.Client
}

func New(cfg *Config) *Client {
	return &Client{cfg: cfg}
}

func (c *Client) Host() string {
	return c.cfg.Host + ":" + c.cfg.Port
}

func (c *Client) User() string {
	return c.cfg.User
}

func (c *Client) authMethods() ([]ssh.AuthMethod, error) {
	var auth []ssh.AuthMethod
	if c.cfg.KeyPath != "" {
		data, err := os.ReadFile(c.cfg.KeyPath)
		if err != nil {
			return nil, fmt.Errorf("读取 SSH 私钥失败: %w", err)
		}
		signer, err := ssh.ParsePrivateKey(data)
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if c.cfg.Password != "" {
		auth = append(auth, ssh.Password(c.cfg.Password))
	}
	if len(auth) == 0 {
		return nil, fmt.Errorf("未配置 SSH 私钥或密码")
	}
	return auth, nil
}

func (c *Client) clientConfig() (*ssh.ClientConfig, error) {
	auth, err := c.authMethods()
	if err != nil {
		return nil, err
	}
	var hostKey ssh.HostKeyCallback
	if c.cfg.KnownHosts != "" {
		cb, err := knownhosts.New(c.cfg.KnownHosts)
		if err != nil {
			return nil, fmt.Errorf("加载 known_hosts 失败: %w", err)
		}
		hostKey = cb
	} else if c.cfg.Insecure {
		log.Printf("WARNING: OS_SSH_INSECURE=1，已跳过远程主机密钥校验")
		hostKey = ssh.InsecureIgnoreHostKey()
	} else {
		return nil, fmt.Errorf("请配置 OS_SSH_KNOWN_HOSTS 或显式设置 OS_SSH_INSECURE=1")
	}
	timeout := c.cfg.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &ssh.ClientConfig{User: c.cfg.User, Auth: auth, HostKeyCallback: hostKey, Timeout: timeout}, nil
}

func (c *Client) Connect() (*ssh.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		return c.client, nil
	}
	cfg, err := c.clientConfig()
	if err != nil {
		return nil, err
	}
	client, err := ssh.Dial("tcp", c.cfg.Host+":"+c.cfg.Port, cfg)
	if err != nil {
		return nil, err
	}
	c.client = client
	return client, nil
}

func (c *Client) Run(cmd, stdin string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	client, err := c.connectLocked()
	if err != nil {
		return "", err
	}
	session, err := client.NewSession()
	if err != nil {
		c.client = nil
		return "", err
	}
	defer session.Close()
	session.Stdin = strings.NewReader(stdin)
	out, err := session.CombinedOutput(cmd)
	if err != nil {
		if strings.Contains(err.Error(), "EOF") || strings.Contains(err.Error(), "closed") {
			c.client = nil
		}
		return "", fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return string(out), nil
}

func (c *Client) RunContext(ctx context.Context, cmd, stdin string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.mu.Lock()
	client, err := c.connectLocked()
	if err != nil {
		c.mu.Unlock()
		return "", err
	}
	session, err := client.NewSession()
	if err != nil {
		c.client = nil
		c.mu.Unlock()
		return "", err
	}
	c.mu.Unlock()
	defer session.Close()

	session.Stdin = strings.NewReader(stdin)
	type result struct {
		out []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, runErr := session.CombinedOutput(cmd)
		done <- result{out: out, err: runErr}
	}()
	select {
	case <-ctx.Done():
		_ = session.Close()
		return "", ctx.Err()
	case res := <-done:
		if res.err != nil {
			if strings.Contains(res.err.Error(), "EOF") || strings.Contains(res.err.Error(), "closed") {
				c.mu.Lock()
				c.client = nil
				c.mu.Unlock()
			}
			return "", fmt.Errorf("%s: %w", strings.TrimSpace(string(res.out)), res.err)
		}
		return string(res.out), nil
	}
}

func (c *Client) connectLocked() (*ssh.Client, error) {
	if c.client != nil {
		return c.client, nil
	}
	cfg, err := c.clientConfig()
	if err != nil {
		return nil, err
	}
	client, err := ssh.Dial("tcp", c.cfg.Host+":"+c.cfg.Port, cfg)
	if err != nil {
		return nil, err
	}
	c.client = client
	return client, nil
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		err := c.client.Close()
		c.client = nil
		return err
	}
	return nil
}
