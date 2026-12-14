// Servidor SIGRIC: API REST de imágenes corporativas protegida por el servicio FastAPI.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"app-go/internal/api"
	"app-go/internal/authclient"
	"app-go/internal/store"
)

// env devuelve la variable de entorno o un valor por defecto.
func env(clave, defecto string) string {
	if v := os.Getenv(clave); v != "" {
		return v
	}
	return defecto
}

func main() {
	addr := flag.String("addr", env("SIGRIC_ADDR", ":8080"), "IP y puerto de escucha (ej. 0.0.0.0:8080)")
	authURL := flag.String("auth-url", env("SIGRIC_AUTH_URL", "http://127.0.0.1:8001"), "URL del servicio de autenticación FastAPI")
	datos := flag.String("datos", env("SIGRIC_DATOS", ""), "archivo JSON para persistir imágenes (vacío = solo memoria)")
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

	a := &api.API{
		Repo: repo,
		Auth: authclient.Nuevo(*authURL, 3*time.Second),
		Log:  logger,
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           a.Rutas(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	logger.Printf("servicio de autenticación: %s", *authURL)
	if *cert != "" && *key != "" {
		logger.Printf("servidor HTTPS escuchando en %s", *addr)
		logger.Fatal(srv.ListenAndServeTLS(*cert, *key))
	}
	logger.Printf("servidor HTTP escuchando en %s (sin TLS: use -cert y -key para HTTPS)", *addr)
	logger.Fatal(srv.ListenAndServe())
}
