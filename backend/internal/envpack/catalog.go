package envpack

import "sort"

type Package struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Category       string            `json:"category"`
	Version        string            `json:"version"`
	Description    string            `json:"description"`
	SizeMB         int               `json:"sizeMB"`
	DependsOn      []string          `json:"dependsOn"`
	ConflictsWith  []string          `json:"conflictsWith"`
	Ports          []int             `json:"ports"`
	Sensitive      bool              `json:"sensitive"`
	Commands       []string          `json:"commands"`
	VersionOutput  string            `json:"versionOutput"`
	InstallDir     string            `json:"installDir"`
	ConfigPath     string            `json:"configPath"`
	LogPath        string            `json:"logPath"`
	DataPath       string            `json:"dataPath"`
	ServiceName    string            `json:"serviceName"`
	Env            map[string]string `json:"env"`
	AptPackages    []string          `json:"aptPackages"`
	Scripts        []string          `json:"scripts"`
	ConfigTemplate string            `json:"configTemplate"`
}

var (
	coreBundle = []string{"openjdk-21", "nodejs-22", "mysql-8.4", "nginx"}

	catalog = []Package{
		{
			ID: "openjdk-21", Name: "OpenJDK 21", Category: "runtime", Version: "21 LTS",
			Description: "Java 21 长期支持版开发工具包（JDK），支持 Spring Boot 等主流框架。",
			SizeMB: 320, Commands: []string{"java", "javac", "jar", "jps"},
			VersionOutput: "openjdk 21.0.5 2024-10-15 LTS\nOpenJDK Runtime Environment (build 21.0.5+11-LTS)\nOpenJDK 64-Bit Server VM (build 21.0.5+11-LTS, mixed mode)",
			InstallDir: "/usr/lib/jvm/java-21-openjdk-amd64", ConfigPath: "/etc/profile.d/jdk.sh",
			LogPath: "/var/log/openjdk-21.log", ServiceName: "",
			Env: map[string]string{"JAVA_HOME": "/usr/lib/jvm/java-21-openjdk-amd64"},
			AptPackages: []string{"openjdk-21-jdk-headless"},
			Scripts: []string{"update-alternatives --set java /usr/lib/jvm/java-21-openjdk-amd64/bin/java"},
			ConfigTemplate: "export JAVA_HOME=/usr/lib/jvm/java-21-openjdk-amd64\nexport PATH=\"$JAVA_HOME/bin:$PATH\"\n",
		},
		{
			ID: "openjdk-17", Name: "OpenJDK 17", Category: "runtime", Version: "17 LTS",
			Description: "Java 17 长期支持版，兼容旧版企业应用，可与 JDK 21 并存。",
			SizeMB: 290, Commands: []string{"java", "javac", "jar", "jps"},
			VersionOutput: "openjdk 17.0.13 2024-10-15 LTS\nOpenJDK Runtime Environment (build 17.0.13+11-LTS)\nOpenJDK 64-Bit Server VM (build 17.0.13+11-LTS, mixed mode)",
			InstallDir: "/usr/lib/jvm/java-17-openjdk-amd64", ConfigPath: "/etc/profile.d/jdk17.sh",
			LogPath: "/var/log/openjdk-17.log", ServiceName: "",
			Env: map[string]string{"JAVA_HOME_17": "/usr/lib/jvm/java-17-openjdk-amd64"},
			AptPackages: []string{"openjdk-17-jdk-headless"},
			ConfigTemplate: "export JAVA_HOME_17=/usr/lib/jvm/java-17-openjdk-amd64\n",
		},
		{
			ID: "nodejs-22", Name: "Node.js 22", Category: "runtime", Version: "22 LTS",
			Description: "Node.js 22 LTS 与 npm，适用于前端构建、Vite 开发及 Node 服务端。",
			SizeMB: 110, Commands: []string{"node", "npm", "npx"},
			VersionOutput: "v22.11.0",
			InstallDir: "/usr/local/lib/nodejs", ConfigPath: "/etc/profile.d/nodejs.sh",
			LogPath: "/var/log/nodejs-22.log", ServiceName: "",
			Env: map[string]string{"NODE_ENV": "development"},
			AptPackages: []string{"nodejs", "npm"},
			Scripts: []string{"curl -fsSL https://deb.nodesource.com/setup_22.x | sudo -E bash -", "apt-get install -y nodejs"},
			ConfigTemplate: "export NODE_PATH=/usr/local/lib/node_modules\nexport NODE_ENV=development\n",
		},
		{
			ID: "mysql-8.4", Name: "MySQL 8.4", Category: "database", Version: "8.4 LTS",
			Description: "MySQL 8.4 LTS 关系型数据库，默认仅监听 127.0.0.1，端口 3306 属敏感端口。",
			SizeMB: 620, Ports: []int{3306}, Sensitive: true,
			ConflictsWith: []string{"mariadb-10.11"},
			Commands: []string{"mysql", "mysqldump"},
			VersionOutput: "mysql  Ver 8.4.3 for Linux on x86_64 (MySQL Community Server - GPL)",
			InstallDir: "/usr/sbin/mysqld", ConfigPath: "/etc/mysql/mysql.conf.d/mysqld.cnf",
			LogPath: "/var/log/mysql/error.log", DataPath: "/var/lib/mysql", ServiceName: "mysql",
			Env: map[string]string{"MYSQL_UNIX_PORT": "/var/run/mysqld/mysqld.sock"},
			AptPackages: []string{"mysql-server"},
			Scripts: []string{"systemctl enable --now mysql"},
			ConfigTemplate: "[mysqld]\nbind-address = 127.0.0.1\nport = 3306\nsocket = /var/run/mysqld/mysqld.sock\ndatadir = /var/lib/mysql\ncharacter-set-server = utf8mb4\n",
		},
		{
			ID: "nginx", Name: "Nginx", Category: "web", Version: "stable",
			Description: "高性能 HTTP 与反向代理服务器，默认监听 80/443，配置目录 /etc/nginx/conf.d。",
			SizeMB: 45, Ports: []int{80, 443},
			ConflictsWith: []string{"apache2"},
			Commands: []string{"nginx"},
			VersionOutput: "nginx version: nginx/1.26.2",
			InstallDir: "/usr/sbin/nginx", ConfigPath: "/etc/nginx/conf.d/default.conf",
			LogPath: "/var/log/nginx-access.log", ServiceName: "nginx",
			AptPackages: []string{"nginx"},
			Scripts: []string{"systemctl enable --now nginx"},
			ConfigTemplate: "server {\n    listen 80;\n    server_name localhost;\n\n    location /api/ {\n        proxy_pass http://127.0.0.1:3000;\n        proxy_set_header Host $host;\n        proxy_set_header X-Real-IP $remote_addr;\n    }\n\n    location / {\n        root /opt/apps/web/dist;\n        try_files $uri $uri/ /index.html;\n    }\n}\n",
		},
		{
			ID: "redis-7", Name: "Redis 7", Category: "database", Version: "7.2",
			Description: "内存键值数据库与缓存服务，默认仅监听 127.0.0.1:6379（敏感端口）。",
			SizeMB: 35, Ports: []int{6379}, Sensitive: true,
			Commands: []string{"redis-cli"},
			VersionOutput: "Redis server v=7.2.5 sha=00000000:0 malloc=jemalloc-5.3.0 bits=64",
			InstallDir: "/usr/bin/redis-server", ConfigPath: "/etc/redis/redis.conf",
			LogPath: "/var/log/redis/redis-server.log", DataPath: "/var/lib/redis", ServiceName: "redis-server",
			AptPackages: []string{"redis-server"},
			Scripts: []string{"systemctl enable --now redis-server"},
			ConfigTemplate: "bind 127.0.0.1 -::1\nport 6379\nprotected-mode yes\ndir /var/lib/redis\nappendonly yes\n",
		},
		{
			ID: "postgresql-16", Name: "PostgreSQL 16", Category: "database", Version: "16",
			Description: "对象关系型数据库，默认仅监听 127.0.0.1:5432（敏感端口）。",
			SizeMB: 480, Ports: []int{5432}, Sensitive: true,
			Commands: []string{"psql"},
			VersionOutput: "psql (PostgreSQL) 16.4 (Ubuntu 16.4-1.pgdg24.04+1)",
			InstallDir: "/usr/lib/postgresql/16/bin", ConfigPath: "/etc/postgresql/16/main/postgresql.conf",
			LogPath: "/var/log/postgresql/postgresql-16-main.log", DataPath: "/var/lib/postgresql/16/main", ServiceName: "postgresql",
			AptPackages: []string{"postgresql-16"},
			Scripts: []string{"systemctl enable --now postgresql"},
			ConfigTemplate: "listen_addresses = '127.0.0.1'\nport = 5432\nmax_connections = 100\n",
		},
		{
			ID: "python-3.12", Name: "Python 3.12", Category: "runtime", Version: "3.12",
			Description: "Python 3.12 与 pip3，适用于脚本、数据分析及后端服务。",
			SizeMB: 85, Commands: []string{"python3", "pip3"},
			VersionOutput: "Python 3.12.3",
			InstallDir: "/usr/bin/python3", ConfigPath: "/etc/profile.d/python.sh",
			LogPath: "/var/log/python-3.12.log",
			AptPackages: []string{"python3", "python3-pip", "python3-venv"},
			ConfigTemplate: "export PYTHONUNBUFFERED=1\n",
		},
		{
			ID: "git", Name: "Git", Category: "tool", Version: "2.45",
			Description: "分布式版本控制工具，含 git 命令行与基础凭证助手。",
			SizeMB: 30, Commands: []string{"git"},
			VersionOutput: "git version 2.45.2",
			InstallDir: "/usr/bin/git", ConfigPath: "/etc/gitconfig",
			LogPath: "/var/log/git.log",
			AptPackages: []string{"git"},
			ConfigTemplate: "[core]\n\tautocrlf = input\n\tquotepath = false\n",
		},
		{
			ID: "maven", Name: "Maven", Category: "tool", Version: "3.9",
			Description: "Apache Maven 项目构建与依赖管理工具，需先安装 JDK。",
			SizeMB: 20, DependsOn: []string{"openjdk-21", "openjdk-17"},
			Commands: []string{"mvn"},
			VersionOutput: "Apache Maven 3.9.6",
			InstallDir: "/usr/share/maven", ConfigPath: "/etc/maven/settings.xml",
			LogPath: "/var/log/maven.log",
			AptPackages: []string{"maven"},
			ConfigTemplate: "<settings>\n  <localRepository>/home/dev/.m2/repository</localRepository>\n</settings>\n",
		},
		{
			ID: "docker", Name: "Docker Engine", Category: "tool", Version: "27",
			Description: "容器运行时与 docker CLI，便于本地构建和运行容器化服务。",
			SizeMB: 210, Commands: []string{"docker"},
			VersionOutput: "Docker version 27.3.1, build ce12230",
			InstallDir: "/usr/bin/docker", ConfigPath: "/etc/docker/daemon.json",
			LogPath: "/var/log/docker.log", DataPath: "/var/lib/docker", ServiceName: "docker",
			AptPackages: []string{"docker.io"},
			Scripts: []string{"systemctl enable --now docker"},
			ConfigTemplate: "{\n  \"log-driver\": \"json-file\",\n  \"log-opts\": {\"max-size\": \"10m\", \"max-file\": \"3\"}\n}\n",
		},
		{
			ID: "mariadb-10.11", Name: "MariaDB 10.11", Category: "database", Version: "10.11 LTS",
			Description: "MySQL 兼容分支，默认仅监听 127.0.0.1:3306，与 MySQL 互斥。",
			SizeMB: 520, Ports: []int{3306}, Sensitive: true,
			ConflictsWith: []string{"mysql-8.4"},
			Commands: []string{"mysql", "mysqldump"},
			VersionOutput: "mysql  Ver 15.1 Distrib 10.11.6-MariaDB, for debian-linux-gnu (x86_64)",
			InstallDir: "/usr/sbin/mariadbd", ConfigPath: "/etc/mysql/mariadb.conf.d/50-server.cnf",
			LogPath: "/var/log/mysql/error.log", DataPath: "/var/lib/mysql", ServiceName: "mariadb",
			AptPackages: []string{"mariadb-server"},
			Scripts: []string{"systemctl enable --now mariadb"},
			ConfigTemplate: "[mysqld]\nbind-address = 127.0.0.1\nport = 3306\ndatadir = /var/lib/mysql\n",
		},
		{
			ID: "apache2", Name: "Apache2", Category: "web", Version: "2.4",
			Description: "Apache HTTP Server，默认监听 80，与 Nginx 互斥。",
			SizeMB: 40, Ports: []int{80},
			ConflictsWith: []string{"nginx"},
			Commands: []string{"apache2ctl"},
			VersionOutput: "Server version: Apache/2.4.58 (Ubuntu)",
			InstallDir: "/usr/sbin/apache2", ConfigPath: "/etc/apache2/sites-available/000-default.conf",
			LogPath: "/var/log/apache2/access.log", ServiceName: "apache2",
			AptPackages: []string{"apache2"},
			Scripts: []string{"systemctl enable --now apache2"},
			ConfigTemplate: "<VirtualHost *:80>\n    DocumentRoot /var/www/html\n</VirtualHost>\n",
		},
	}
)

func Catalog() []Package {
	out := make([]Package, len(catalog))
	copy(out, catalog)
	for i := range out {
		p := &out[i]
		if p.DependsOn == nil {
			p.DependsOn = []string{}
		}
		if p.ConflictsWith == nil {
			p.ConflictsWith = []string{}
		}
		if p.Ports == nil {
			p.Ports = []int{}
		}
		if p.Commands == nil {
			p.Commands = []string{}
		}
		if p.Env == nil {
			p.Env = map[string]string{}
		}
		if p.AptPackages == nil {
			p.AptPackages = []string{}
		}
		if p.Scripts == nil {
			p.Scripts = []string{}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func CoreBundle() []string {
	return append([]string{}, coreBundle...)
}

func Get(id string) (Package, bool) {
	for _, p := range catalog {
		if p.ID == id {
			return p, true
		}
	}
	return Package{}, false
}
