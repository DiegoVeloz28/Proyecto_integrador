# Declaración de uso de Inteligencia Artificial

En cumplimiento con las políticas de transparencia académica de la asignatura, se detalla el apoyo
recibido mediante herramientas de inteligencia artificial generativa durante el desarrollo de SIGRIC:

## Alcance del uso
- **Migración completa a Go:** Consolidación del servicio de autenticación (originalmente prototipado
  en Python/FastAPI) dentro del paquete `internal/auth` en Go, conservando `bcrypt` (costo 12),
  tokens de 256 bits con expiración y bloqueo temporal ante fuerza bruta.
- **Optimizador de imágenes y visor web:** Implementación en Go puro del convertidor/compresor de
  imágenes JPG y PNG para reducir su peso en el servidor web (`internal/imgconv`) y de la interfaz
  web embebida (`internal/web`) para reflejar paquetes en estado `entregado`.
- **Pruebas y documentación:** Diseño de pruebas unitarias e integración (`go test ./...`) y
  actualización del `README.md` y scripts `pruebas.ps1` / `pruebas.sh`.

## Validación por parte del equipo
Todo el código fue revisado, compilado y verificado por los integrantes del equipo mediante
`go test -v ./...`, `go run ./cmd/demohash` y la batería de pruebas de extremo a extremo.
