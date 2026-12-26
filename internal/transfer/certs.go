package transfer

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Certificates: Jarvis creates its own local certificate authority the first
// time Wireless Transfer is used. The CA is name-constrained to private LAN IP
// ranges, so even if its key leaked it could not impersonate real websites.
// Installing the CA on the phone (optional) removes Chrome's warning page.

type certStore struct {
	dir    string
	caCert *x509.Certificate
	caKey  *ecdsa.PrivateKey
	caPEM  []byte
}

var privateRanges = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10"} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return out
}()

func loadOrCreateCA(dir, label string) (*certStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	cs := &certStore{dir: dir}
	crtPath, keyPath := filepath.Join(dir, "jarvis-ca.crt"), filepath.Join(dir, "jarvis-ca.key")
	if crt, err := os.ReadFile(crtPath); err == nil {
		if key, err := os.ReadFile(keyPath); err == nil {
			cb, _ := pem.Decode(crt)
			kb, _ := pem.Decode(key)
			if cb != nil && kb != nil {
				c, err1 := x509.ParseCertificate(cb.Bytes)
				k, err2 := x509.ParseECPrivateKey(kb.Bytes)
				if err1 == nil && err2 == nil && time.Now().Before(c.NotAfter.Add(-30*24*time.Hour)) {
					cs.caCert, cs.caKey, cs.caPEM = c, k, crt
					return cs, nil
				}
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tmpl := &x509.Certificate{
		SerialNumber:                serial,
		Subject:                     pkix.Name{CommonName: "Jarvis Local Transfer CA (" + label + ")", Organization: []string{"Jarvis (personal, this PC only)"}},
		NotBefore:                   time.Now().Add(-time.Hour),
		NotAfter:                    time.Now().AddDate(10, 0, 0),
		IsCA:                        true,
		BasicConstraintsValid:       true,
		MaxPathLenZero:              true,
		KeyUsage:                    x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         []string{"jarvis.invalid"},
		PermittedIPRanges:           privateRanges,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	c, _ := x509.ParseCertificate(der)
	kder, _ := x509.MarshalECPrivateKey(key)
	cs.caCert, cs.caKey = c, key
	cs.caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(crtPath, cs.caPEM, 0o644); err != nil {
		return nil, err
	}
	return cs, nil
}

// leaf issues a fresh server certificate for the given LAN IPs.
func (cs *certStore) leaf(ips []net.IP) (*tls.Certificate, error) {
	if len(ips) == 0 {
		return nil, errors.New("no network address")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	names := make([]string, 0, len(ips))
	for _, ip := range ips {
		names = append(names, ip.String())
	}
	sort.Strings(names)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Jarvis Wireless Transfer " + strings.Join(names, ", ")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(0, 0, 397),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, cs.caCert, &key.PublicKey, cs.caKey)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der, cs.caCert.Raw}, PrivateKey: key}, nil
}

// fingerprint returns the CA's SHA-256 fingerprint (for manual verification).
func (cs *certStore) fingerprint() string {
	sum := sha256.Sum256(cs.caCert.Raw)
	h := strings.ToUpper(hex.EncodeToString(sum[:]))
	var parts []string
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}

// derCA returns the CA in DER form (what Android expects for "CA certificate").
func (cs *certStore) derCA() []byte { return cs.caCert.Raw }

func isPrivate(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	for _, n := range privateRanges {
		if n.Contains(ip4) {
			return true
		}
	}
	return false
}
