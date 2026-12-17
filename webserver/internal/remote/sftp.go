package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// SftpFileInfo 是 SFTP 文件列表项的视图。
type SftpFileInfo struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"modTime"`
	IsDir   bool   `json:"isDir"`
}

// SftpClient 封装一次 SSH + SFTP 连接（每次 API 调用独立建连、用完即关）。
type SftpClient struct {
	client *ssh.Client
	sftp   *sftp.Client
}

// DialSFTP 使用凭据建立 SSH 连接并初始化 SFTP 子系统。
//
// hostKey 是主机密钥校验回调（TOFU，见 hostpins.go）；调用方统一传
// Service.sshHostKeyCallback() 的返回值，保证 SFTP 与终端共用同一份指纹记录。
func DialSFTP(host string, port int, username, authType, secret, passphrase string, hostKey ssh.HostKeyCallback) (*SftpClient, error) {
	auth, err := sshAuth(authType, secret, passphrase)
	if err != nil {
		return nil, err
	}
	config := &ssh.ClientConfig{
		User:            username,
		Auth:            auth,
		HostKeyCallback: hostKey,
		Timeout:         10 * time.Second,
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return nil, fmt.Errorf("ssh dial %s: %w", addr, err)
	}
	sc, err := sftp.NewClient(client)
	if err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("sftp init: %w", err)
	}
	return &SftpClient{client: client, sftp: sc}, nil
}

// ListDir 列出远程目录内容。
func (c *SftpClient) ListDir(dir string) ([]SftpFileInfo, error) {
	entries, err := c.sftp.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	result := make([]SftpFileInfo, 0, len(entries))
	for _, e := range entries {
		result = append(result, SftpFileInfo{
			Name:    e.Name(),
			Path:    path.Join(dir, e.Name()),
			Size:    e.Size(),
			Mode:    e.Mode().String(),
			ModTime: e.ModTime().Format("2006-01-02 15:04:05"),
			IsDir:   e.IsDir(),
		})
	}
	return result, nil
}

// UploadFile 将本地数据流上传到远程路径。
func (c *SftpClient) UploadFile(remotePath string, reader io.Reader) error {
	f, err := c.sftp.Create(remotePath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, reader)
	return err
}

// DownloadFile 将远程文件写入到 writer。
func (c *SftpClient) DownloadFile(remotePath string, writer io.Writer) error {
	f, err := c.sftp.Open(remotePath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(writer, f)
	return err
}

// Close 关闭 SFTP 与 SSH 连接。
func (c *SftpClient) Close() {
	_ = c.sftp.Close()
	_ = c.client.Close()
}

// Rename 重命名远程文件或目录。
func (c *SftpClient) Rename(oldPath, newPath string) error {
	return c.sftp.Rename(oldPath, newPath)
}

// Remove 删除远程文件或空目录。
func (c *SftpClient) Remove(remotePath string) error {
	return c.sftp.Remove(remotePath)
}

// ReadFile 读取远程文件全部内容。
func (c *SftpClient) ReadFile(remotePath string) ([]byte, error) {
	f, err := c.sftp.Open(remotePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// WriteFile 将数据写入远程文件（覆盖写入）。
func (c *SftpClient) WriteFile(remotePath string, data []byte) error {
	f, err := c.sftp.Create(remotePath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

// maxAgentTransferBytes 是 Agent 通道单次文件上传/下载上限（与 Agent/Collector 侧 24MB 对齐）。
const maxAgentTransferBytes = 24 << 20

// SFTPListDir 为指定资产列出远程目录。
//
// 路由策略：存在启用的 SSH 配置时走 SFTP；否则走 Agent 本机 fs 通道。
func (s *Service) SFTPListDir(agentID, dir string) ([]SftpFileInfo, error) {
	if !s.HasEnabledSSHEndpoint(agentID) {
		if s.agentCtl == nil {
			return nil, errors.New("未配置 Collector 管理地址，且该主机未配置 SSH 连接")
		}
		result, err := s.agentCtl.FS(context.Background(), agentID, "list", dir, "", nil)
		if err != nil {
			return nil, err
		}
		if !result.Ok {
			return nil, errors.New(result.Error)
		}
		return result.Entries, nil
	}
	host, port, username, authType, secret, passphrase, err := s.SSHCredentials(agentID)
	if err != nil {
		return nil, err
	}
	client, err := DialSFTP(host, port, username, authType, secret, passphrase, s.sshHostKeyCallback())
	if err != nil {
		return nil, err
	}
	defer client.Close()
	return client.ListDir(dir)
}

// SFTPRename 为指定资产重命名远程文件或目录（SSH 优先，无配置降级 Agent）。
func (s *Service) SFTPRename(agentID, oldPath, newPath string) error {
	if !s.HasEnabledSSHEndpoint(agentID) {
		if s.agentCtl == nil {
			return errors.New("未配置 Collector 管理地址，且该主机未配置 SSH 连接")
		}
		result, err := s.agentCtl.FS(context.Background(), agentID, "rename", oldPath, newPath, nil)
		if err != nil {
			return err
		}
		if !result.Ok {
			return errors.New(result.Error)
		}
		return nil
	}
	host, port, username, authType, secret, passphrase, err := s.SSHCredentials(agentID)
	if err != nil {
		return err
	}
	client, err := DialSFTP(host, port, username, authType, secret, passphrase, s.sshHostKeyCallback())
	if err != nil {
		return err
	}
	defer client.Close()
	return client.Rename(oldPath, newPath)
}

// SFTPRemove 为指定资产删除远程文件或空目录（SSH 优先，无配置降级 Agent）。
func (s *Service) SFTPRemove(agentID, remotePath string) error {
	if !s.HasEnabledSSHEndpoint(agentID) {
		if s.agentCtl == nil {
			return errors.New("未配置 Collector 管理地址，且该主机未配置 SSH 连接")
		}
		result, err := s.agentCtl.FS(context.Background(), agentID, "remove", remotePath, "", nil)
		if err != nil {
			return err
		}
		if !result.Ok {
			return errors.New(result.Error)
		}
		return nil
	}
	host, port, username, authType, secret, passphrase, err := s.SSHCredentials(agentID)
	if err != nil {
		return err
	}
	client, err := DialSFTP(host, port, username, authType, secret, passphrase, s.sshHostKeyCallback())
	if err != nil {
		return err
	}
	defer client.Close()
	return client.Remove(remotePath)
}

// SFTPRead 为指定资产读取远程文件内容（SSH 优先，无配置降级 Agent）。
func (s *Service) SFTPRead(agentID, remotePath string) ([]byte, error) {
	if !s.HasEnabledSSHEndpoint(agentID) {
		if s.agentCtl == nil {
			return nil, errors.New("未配置 Collector 管理地址，且该主机未配置 SSH 连接")
		}
		result, err := s.agentCtl.FS(context.Background(), agentID, "read", remotePath, "", nil)
		if err != nil {
			return nil, err
		}
		if !result.Ok {
			return nil, errors.New(result.Error)
		}
		return result.Data, nil
	}
	host, port, username, authType, secret, passphrase, err := s.SSHCredentials(agentID)
	if err != nil {
		return nil, err
	}
	client, err := DialSFTP(host, port, username, authType, secret, passphrase, s.sshHostKeyCallback())
	if err != nil {
		return nil, err
	}
	defer client.Close()
	return client.ReadFile(remotePath)
}

// SFTPWrite 为指定资产将内容写入远程文件（SSH 优先，无配置降级 Agent）。
func (s *Service) SFTPWrite(agentID, remotePath string, data []byte) error {
	if !s.HasEnabledSSHEndpoint(agentID) {
		if s.agentCtl == nil {
			return errors.New("未配置 Collector 管理地址，且该主机未配置 SSH 连接")
		}
		if len(data) > maxAgentTransferBytes {
			return fmt.Errorf("文件过大（%d 字节），Agent 通道单次写入上限 %d 字节", len(data), maxAgentTransferBytes)
		}
		result, err := s.agentCtl.FS(context.Background(), agentID, "write", remotePath, "", data)
		if err != nil {
			return err
		}
		if !result.Ok {
			return errors.New(result.Error)
		}
		return nil
	}
	host, port, username, authType, secret, passphrase, err := s.SSHCredentials(agentID)
	if err != nil {
		return err
	}
	client, err := DialSFTP(host, port, username, authType, secret, passphrase, s.sshHostKeyCallback())
	if err != nil {
		return err
	}
	defer client.Close()
	return client.WriteFile(remotePath, data)
}

// SFTPUpload 将数据流上传到远程路径（SSH 优先，无配置降级 Agent）。
//
// 参数 Parameters:
//   - agentID (string): 资产主键。
//   - remotePath (string): 目标路径。
//   - reader (io.Reader): 本地文件数据流。
//
// 返回 Returns:
//   - err (error): 读取失败、超出 Agent 通道上限或写入失败时返回非 nil。
func (s *Service) SFTPUpload(agentID, remotePath string, reader io.Reader) error {
	if !s.HasEnabledSSHEndpoint(agentID) {
		if s.agentCtl == nil {
			return errors.New("未配置 Collector 管理地址，且该主机未配置 SSH 连接")
		}
		data, err := io.ReadAll(io.LimitReader(reader, maxAgentTransferBytes+1))
		if err != nil {
			return err
		}
		if len(data) > maxAgentTransferBytes {
			return fmt.Errorf("文件过大，Agent 通道单次上传上限 %d 字节", maxAgentTransferBytes)
		}
		return s.SFTPWrite(agentID, remotePath, data)
	}
	host, port, username, authType, secret, passphrase, err := s.SSHCredentials(agentID)
	if err != nil {
		return err
	}
	client, err := DialSFTP(host, port, username, authType, secret, passphrase, s.sshHostKeyCallback())
	if err != nil {
		return err
	}
	defer client.Close()
	return client.UploadFile(remotePath, reader)
}

// SFTPDownload 从远程路径下载数据到 writer（SSH 优先，无配置降级 Agent）。
//
// 参数 Parameters:
//   - agentID (string): 资产主键。
//   - remotePath (string): 目标路径。
//   - writer (io.Writer): 下载数据写入目标。
//
// 返回 Returns:
//   - err (error): 读取或写入失败时返回非 nil。
func (s *Service) SFTPDownload(agentID, remotePath string, writer io.Writer) error {
	if !s.HasEnabledSSHEndpoint(agentID) {
		data, err := s.SFTPRead(agentID, remotePath)
		if err != nil {
			return err
		}
		_, err = writer.Write(data)
		return err
	}
	host, port, username, authType, secret, passphrase, err := s.SSHCredentials(agentID)
	if err != nil {
		return err
	}
	client, err := DialSFTP(host, port, username, authType, secret, passphrase, s.sshHostKeyCallback())
	if err != nil {
		return err
	}
	defer client.Close()
	return client.DownloadFile(remotePath, writer)
}
