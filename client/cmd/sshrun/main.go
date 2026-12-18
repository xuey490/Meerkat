// sshrun：开发期一次性 SSH/SCP 部署小工具（仅内网调试用）。
//
// 凭据一律通过参数或环境变量传入，不在源码里写死：
//
//	SSHRUN_HOST / SSHRUN_USER / SSHRUN_PASS / SSHRUN_PORT
//
//	go run ./cmd/sshrun -host 10.0.0.5 -user root -pass "$PASS" -cmd "uname -a"
//	go run ./cmd/sshrun -host 10.0.0.5 -user root -put ./bin/agent -remote /tmp/agent
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"

	"golang.org/x/crypto/ssh"
)

func dial(user, pass, host string, port int) (*ssh.Client, error) {
	cfg := &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.Password(pass)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 8e9}
	return ssh.Dial("tcp", net.JoinHostPort(host, fmt.Sprint(port)), cfg)
}

func run(c *ssh.Client, cmd string) {
	s, err := c.NewSession()
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	s.Stdout = os.Stdout
	s.Stderr = os.Stderr
	if err := s.Run(cmd); err != nil {
		fmt.Println("[exit]", err)
	}
}

func put(c *ssh.Client, local, remote string) {
	f, err := os.Open(local)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	s, err := c.NewSession()
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	s.Stdout = os.Stdout
	s.Stderr = os.Stderr
	w, err := s.StdinPipe()
	if err != nil {
		log.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Run("cat > " + remote + " && md5sum " + remote) }()
	if _, err := io.Copy(w, f); err != nil {
		log.Fatal(err)
	}
	_ = w.Close()
	if err := <-done; err != nil {
		log.Fatal("upload:", err)
	}
	fmt.Println("[OK] uploaded", remote)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	host := flag.String("host", envOr("SSHRUN_HOST", ""), "目标主机（默认取 SSHRUN_HOST）")
	user := flag.String("user", envOr("SSHRUN_USER", ""), "SSH 用户名（默认取 SSHRUN_USER）")
	pass := flag.String("pass", envOr("SSHRUN_PASS", ""), "SSH 密码（默认取 SSHRUN_PASS）")
	port := flag.Int("port", 22, "SSH 端口")
	putFlag := flag.String("put", "", "上传本地文件到 -remote")
	remote := flag.String("remote", "", "-put 的远端路径")
	cmd := flag.String("cmd", "", "要执行的远端命令")
	flag.Parse()

	if *host == "" || *user == "" || *pass == "" {
		flag.Usage()
		log.Fatal("缺少连接参数：请用 -host/-user/-pass 或环境变量 SSHRUN_HOST/SSHRUN_USER/SSHRUN_PASS 提供")
	}
	c, err := dial(*user, *pass, *host, *port)
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()
	if *putFlag != "" {
		if *remote == "" {
			log.Fatal("-put 需要同时指定 -remote")
		}
		put(c, *putFlag, *remote)
		return
	}
	if *cmd == "" {
		flag.Usage()
		log.Fatal("需要 -cmd 或 -put")
	}
	run(c, *cmd)
}
