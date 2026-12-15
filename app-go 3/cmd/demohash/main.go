// Evidencia de protección de contraseñas con bcrypt en Go.
// Ejecutar: go run ./cmd/demohash
package main

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"

	"app-go/internal/auth"
)

func main() {
	clave := os.Getenv("SIGRIC_CLAVE_ADMIN")
	if len(clave) < 8 || len(clave) > 72 {
		fmt.Fprintln(os.Stderr, "Defina SIGRIC_CLAVE_ADMIN (entre 8 y 72 caracteres)")
		os.Exit(1)
	}

	costo := auth.CostoBcryptPorDefecto
	if raw := os.Getenv("SIGRIC_BCRYPT_COSTO"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			costo = n
		}
	}

	a, err := auth.HashearClave(clave, costo)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error generando hash A:", err)
		os.Exit(1)
	}
	b, err := auth.HashearClave(clave, costo)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error generando hash B:", err)
		os.Exit(1)
	}

	hashA := string(a)
	hashB := string(b)

	fmt.Println("=== Protección de contraseñas: bcrypt (Go) ===")
	fmt.Println("Hash almacenado usuarioA:", hashA)
	fmt.Println("Hash almacenado usuarioB:", hashB)
	fmt.Printf("Algoritmo y costo (prefijo): %s -> bcrypt, costo %d\n", hashA[:7], costo)
	fmt.Printf("Longitud del hash: %d caracteres\n", len(a))
	fmt.Printf("¿El hash contiene la clave en claro?: %v\n", strings.Contains(hashA, clave))
	fmt.Printf("¿Misma clave, hashes distintos (sal aleatoria)?: %v\n", !bytes.Equal(a, b))
	fmt.Printf("¿Verificación con clave correcta?: %v\n", auth.VerificarClave(clave, a))
	fmt.Printf("¿Verificación con clave incorrecta?: %v\n", auth.VerificarClave("clave-incorrecta", a))
}
