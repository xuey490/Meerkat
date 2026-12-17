package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"flag"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	out := flag.String("out", `certs`, "certificate output directory (relative to the current directory; run from client/)")
	dnsList := flag.String("dns", "localhost,monitor.company.example", "comma-separated DNS SANs for the server cert")
	ipList := flag.String("ip", "127.0.0.1,::1", "comma-separated IP SANs for the server cert")
	agentID := flag.String("agent-id", "", "CommonName for the client cert, set it to this host's agent_id for per-host certificates (required when the server enables tls.enforce_agent_identity; default keeps monitor-agent)")
	caPath := flag.String("ca", "", "path to an existing ca.pem: reuse it instead of creating a new CA; with -ca-key only the client leaf is written (per-agent issuance against the deployed CA)")
	caKeyPath := flag.String("ca-key", "", "path to the existing ca-key.pem matching -ca (PKCS8 \"PRIVATE KEY\" or EC)")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o700); err != nil {
		panic(err)
	}
	now := time.Now().UTC()

	// 复用现有 CA：每机签发场景（服务端已部署该 CA，client 证书必须同链）。
	// 此时只产出 client 叶子证书，不改写 CA 文件。
	if *caPath != "" || *caKeyPath != "" {
		if *caPath == "" || *caKeyPath == "" {
			panic("-ca and -ca-key must be used together")
		}
		caCert, caKey := loadExistingCA(*caPath, *caKeyPath)
		createLeaf(*out, "client", caCert, caCert.Raw, caKey, true, nil, nil, now, *agentID)
		fmt.Printf("reused CA from %s\n", *caPath)
		fmt.Printf("  client CN=%s -> %s (client.pem / client-key.pem)\n", clientCommonName(*agentID), *out)
		return
	}

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	caTemplate := &x509.Certificate{
		SerialNumber:          randomSerial(),
		Subject:               pkix.Name{CommonName: "Monitor Local Test CA", Organization: []string{"Monitor Local Test"}},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(5, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            1,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	must(err)
	writeCert(filepath.Join(*out, "ca.pem"), caDER)
	writeKey(filepath.Join(*out, "ca-key.pem"), caKey)

	createLeaf(*out, "server", caTemplate, caDER, caKey, false, splitCSV(*dnsList), parseIPs(*ipList), now, "")
	createLeaf(*out, "client", caTemplate, caDER, caKey, true, nil, nil, now, *agentID)

	fmt.Printf("generated certificates in %s\n", *out)
	fmt.Printf("  server SAN DNS=%s IP=%s\n", *dnsList, *ipList)
	fmt.Printf("  client CN=%s\n", clientCommonName(*agentID))
}

// loadExistingCA 读取既有 CA 证书与私钥（私钥支持 PKCS8 "PRIVATE KEY" 与 EC "EC PRIVATE KEY"）。
func loadExistingCA(caPemPath, caKeyPemPath string) (*x509.Certificate, *ecdsa.PrivateKey) {
	caPEMBytes, err := os.ReadFile(caPemPath)
	must(err)
	block, _ := pem.Decode(caPEMBytes)
	if block == nil || block.Type != "CERTIFICATE" {
		panic("cannot parse CA certificate PEM: " + caPemPath)
	}
	caCert, err := x509.ParseCertificate(block.Bytes)
	must(err)
	keyPEMBytes, err := os.ReadFile(caKeyPemPath)
	must(err)
	keyBlock, _ := pem.Decode(keyPEMBytes)
	if keyBlock == nil {
		panic("cannot parse CA key PEM: " + caKeyPemPath)
	}
	var key any
	if k8, err8 := x509.ParsePKCS8PrivateKey(keyBlock.Bytes); err8 == nil {
		key = k8
	} else if ec, errEC := x509.ParseECPrivateKey(keyBlock.Bytes); errEC == nil {
		key = ec
	} else {
		panic("CA key is neither PKCS8 nor EC private key: " + caKeyPemPath)
	}
	ecKey, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		panic("CA key is not ECDSA (certgen only signs with ECDSA CAs)")
	}
	if !caCert.IsCA {
		panic("certificate in " + caPemPath + " is not a CA (IsCA=false)")
	}
	return caCert, ecKey
}

// clientCommonName 返回 client 证书的 CN：指定 -agent-id 时用它（每台机器独立
// 身份，供中心 tls.enforce_agent_identity 按证书绑定主机），否则保持默认
// monitor-agent（全网共用一张的旧用法）。
func clientCommonName(agentID string) string {
	if agentID != "" {
		return agentID
	}
	return "monitor-agent"
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseIPs(raw string) []net.IP {
	var out []net.IP
	for _, part := range splitCSV(raw) {
		ip := net.ParseIP(part)
		if ip == nil {
			panic("invalid IP SAN: " + part)
		}
		out = append(out, ip)
	}
	return out
}

func createLeaf(out, name string, ca *x509.Certificate, caDER []byte, caKey *ecdsa.PrivateKey, client bool, dns []string, ips []net.IP, now time.Time, agentID string) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	usage := []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	commonName := "Monitor Local Test Server"
	if client {
		usage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		commonName = clientCommonName(agentID)
	}
	template := &x509.Certificate{
		SerialNumber:          randomSerial(),
		Subject:               pkix.Name{CommonName: commonName, Organization: []string{"Monitor Local Test"}},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(1, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           usage,
		DNSNames:              dns,
		IPAddresses:           ips,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca, &key.PublicKey, caKey)
	must(err)
	writeCert(filepath.Join(out, name+".pem"), der)
	writeKey(filepath.Join(out, name+"-key.pem"), key)
}

func randomSerial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	must(err)
	return n
}

func writeCert(path string, der []byte) {
	writeFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
}

func writeKey(path string, key *ecdsa.PrivateKey) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	must(err)
	writeFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600)
}

func writeFile(path string, data []byte, mode os.FileMode) {
	if err := os.WriteFile(path, data, mode); err != nil {
		panic(err)
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
