package collector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"testing"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
)

// fakeAuthInfo 是非 TLS 的 AuthInfo 桩实现。
type fakeAuthInfo struct{}

func (fakeAuthInfo) AuthType() string { return "fake" }

// TestPeerCertCommonName 验证从 gRPC 上下文提取对端证书 CN：
// 有已验证链时返回叶子证书 CN；无凭证 / 非 TLS 凭证 / 空链时 fail closed。
func TestPeerCertCommonName(t *testing.T) {
	leaf := &x509.Certificate{Subject: pkix.Name{CommonName: "agent-1"}}
	tlsInfo := credentials.TLSInfo{State: tls.ConnectionState{
		VerifiedChains: [][]*x509.Certificate{{leaf}},
	}}

	authContext := func(authInfo credentials.AuthInfo) context.Context {
		return peer.NewContext(context.Background(), &peer.Peer{AuthInfo: authInfo})
	}
	if cn, found := peerCertCommonName(authContext(tlsInfo)); !found || cn != "agent-1" {
		t.Fatalf("cn = %q, found = %v; want agent-1/true", cn, found)
	}
	if _, found := peerCertCommonName(context.Background()); found {
		t.Fatal("无凭证上下文应返回 found=false")
	}
	if _, found := peerCertCommonName(authContext(fakeAuthInfo{})); found {
		t.Fatal("非 TLS 凭证应返回 found=false")
	}
	if _, found := peerCertCommonName(authContext(credentials.TLSInfo{})); found {
		t.Fatal("空已验证链应返回 found=false")
	}
}
