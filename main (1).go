// gencert genera un certificado TLS autofirmado para pruebas locales (cert.pem y key.pem).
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
	"time"
)

func main() {
	dir := flag.String("dir", "certs", "carpeta de salida")
	flag.Parse()
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	clave, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	serie, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	plantilla := x509.Certificate{
		SerialNumber: serie,
		Subject:      pkix.Name{CommonName: "sigric-local"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, &plantilla, &plantilla, &clave.PublicKey, clave)
	if err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	kb, _ := x509.MarshalECPrivateKey(clave)
	os.WriteFile(*dir+"/cert.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
	os.WriteFile(*dir+"/key.pem", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	fmt.Println("Certificado generado en", *dir, "(cert.pem y key.pem). No suba key.pem al repositorio.")
}
