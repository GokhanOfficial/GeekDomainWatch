package checker

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

func covers(cert *x509.Certificate, host string) bool {
	names := cert.DNSNames
	if len(names) == 0 {
		for _, ext := range cert.Extensions {
			if ext.Id.String() == "2.5.29.17" {
				return false
			}
		}
		names = []string{cert.Subject.CommonName}
	}
	host = strings.ToLower(host)
	_, suffix, ok := strings.Cut(host, ".")
	for _, name := range names {
		name = strings.ToLower(strings.TrimSuffix(name, "."))
		if name == host || ok && name == "*."+suffix {
			return true
		}
	}
	return false
}

// inspectionSuites offers everything the library can negotiate, so that the
// certificates of outdated servers can be read too.
var inspectionSuites = func() []uint16 {
	var ids []uint16
	for _, s := range slices.Concat(tls.CipherSuites(), tls.InsecureCipherSuites()) {
		ids = append(ids, s.ID)
	}
	return ids
}()

func (c *Checker) SSL(ctx context.Context, h string, port int) Result {
	r := Result{Source: "tls", Code: "parse"}
	if port < 1 || port > 65535 {
		return r
	}
	sub, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	conn, e := c.dial(sub, "tcp", net.JoinHostPort(h, strconv.Itoa(port)))
	if e != nil {
		r.Code = classify(e, "network")
		return r
	}
	defer conn.Close()
	// Inspection must also return expired and self-signed certificates, and
	// those of legacy servers. Nothing is sent over this connection.
	client := tls.Client(conn, &tls.Config{ServerName: h, MinVersion: tls.VersionTLS10, CipherSuites: inspectionSuites, InsecureSkipVerify: true})
	if e = client.HandshakeContext(sub); e != nil {
		r.Code = classify(e, "tls")
		return r
	}
	certs := client.ConnectionState().PeerCertificates
	leaf := certs[0]
	inter := x509.NewCertPool()
	for _, cert := range certs[1:] {
		inter.AddCert(cert)
	}
	_, e = leaf.Verify(x509.VerifyOptions{Roots: c.roots, Intermediates: inter})
	r.Trusted = e == nil
	r.Covers = covers(leaf, h)
	r.Expiry = leaf.NotAfter.Unix()
	r.Issuer = leaf.Issuer.String()
	r.Code = ""
	return r
}
