// Servidor SIGRIC (100 % Go): API REST de evidencias de entrega, autenticación
// con bcrypt, optimizador web de imágenes JPG/PNG y panel web integrado.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"app-go/internal/api"
	"app-go/internal/auth"
	"app-go/internal/store"
)

func env(clave, defecto string) string {
	if v := os.Getenv(clave); v != "" {
		return v
	}
	return defecto
}

func main() {
	addr := flag.String("addr", env("SIGRIC_ADDR", ":8080"), "IP y puerto de escucha (ej. 0.0.0.0:8080)")
	datos := flag.String("datos", env("SIGRIC_DATOS", ""), "archivo JSON para persistir entregas (vacío = solo memoria)")
	uploads := flag.String("uploads", env("SIGRIC_UPLOADS", "uploads"), "carpeta donde se guardan las fotos optimizadas para web")
	cert := flag.String("cert", env("SIGRIC_CERT", ""), "certificado TLS (activa HTTPS junto con -key)")
	key := flag.String("key", env("SIGRIC_KEY", ""), "clave privada TLS")
	flag.Parse()

	logger := log.New(os.Stdout, "", log.LstdFlags)

	var repo store.Repositorio = store.NuevaMemoria()
	if *datos != "" {
		r, err := store.NuevoArchivo(*datos)
		if err != nil {
			logger.Fatalf("no se pudo abrir el archivo de datos: %v", err)
		}
		repo = r
		logger.Printf("persistencia en archivo: %s", *datos)
	}

	costo := auth.CostoBcryptPorDefecto
	if rawCosto := os.Getenv("SIGRIC_BCRYPT_COSTO"); rawCosto != "" {
		if n, err := strconv.Atoi(rawCosto); err == nil {
			costo = n
		}
	}
	authSvc := auth.Nuevo(costo, logger)
	authSvc.SembrarDesdeEntorno()

	a := &api.API{
		Repo:       repo,
		Auth:       authSvc,
		UploadsDir: *uploads,
		Log:        logger,
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           a.Rutas(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	logger.Printf("autenticación Go activa (bcrypt costo=%d) | carpeta web: %s", authSvc.Costo(), *uploads)
	if *cert != "" && *key != "" {
		logger.Printf("servidor HTTPS escuchando en %s (abra %s en el navegador)", *addr, urlLocal(*addr, true))
		logger.Fatal(srv.ListenAndServeTLS(*cert, *key))
	}
	logger.Printf("servidor HTTP escuchando en %s (abra %s en el navegador)", *addr, urlLocal(*addr, false))
	logger.Fatal(srv.ListenAndServe())
}

func urlLocal(addr string, https bool) string {
	esquema := "http://"
	if https {
		esquema = "https://"
	}
	if len(addr) > 0 && addr[0] == ':' {
		return esquema + "localhost" + addr
	}
	return esquema + addr
}
