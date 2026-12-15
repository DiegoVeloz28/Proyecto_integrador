# SIGRIC: gestión segura de evidencias de entrega e imágenes corporativas

Sistema cliente-servidor desarrollado **100 % en Go** para registrar, optimizar y verificar fotos
de evidencia de paquetes entregados. Proyecto Integrador (Go, Ciberseguridad, Tecnología y Sociedad, Redes).

## ¿Qué hace el sistema?
1. **Evidencia de entrega:** Cuando llega un paquete, se sube o registra la foto de respaldo (con un
   nombre identificable como `Dominos 123`) y el sistema refleja automáticamente el paquete con
   estado **`entregado`**, fecha y usuario que realizó la entrega.
2. **Convertidor y optimizador web (JPG y PNG):** Al subir una imagen real (`POST /imagenes/subir`),
   el servidor valida su contenido real (no solo la extensión), redimensiona fotos muy grandes a un
   máximo de `1280 px` de ancho, elimina metadatos EXIF y genera una versión optimizada ligera para
   servirla en la web ocupando mucho menos espacio.
3. **Registro controlado por código de administrador + roles en Go:** Nadie puede registrarse por su
   cuenta; un **`admin`** debe generar y compartir un **código de registro de un solo uso** (válido
   30 minutos). Las contraseñas se protegen con **bcrypt** (costo 12 y sal aleatoria), tokens de
   256 bits con expiración de 15 minutos y bloqueo temporal tras 5 fallos. Los usuarios registrados
   pueden iniciar sesión, **subir fotos de entrega y ver las entregas**; solo el rol **`admin`**
   puede editar/renombrar, eliminar evidencias, emitir/revocar códigos y **eliminar usuarios** que
   ya no pertenecen a la empresa (conservando sus registros históricos de entrega).
4. **Apartado de Clientes:** Sin necesidad de cuenta, un cliente puede buscar su entrega ingresando
   el nombre exacto de la foto (ej. `Dominos 123`) para ver únicamente su paquete entregado, la foto
   optimizada y quién lo dejó (sin poder enumerar ni ver entregas de terceros).

## Arquitectura (100 % Go, un solo servidor)

```text
 Navegador Web / Cliente Go  ──HTTP/HTTPS──▶  Servidor Go Unificado (cmd/server)
 (HTML/JS o cmd/client)         JSON /        ├── internal/auth     (bcrypt, tokens, bloqueo)
                                Multipart     ├── internal/imgconv  (JPG/PNG -> versión web ligera)
                                              ├── internal/api      (API REST, RBAC, visor web)
                                              └── internal/store    (Repositorio: memoria o JSON)
```

## Estructura del repositorio

```text
app-go/
├── .github/workflows/ci.yml  # Integración continua automática en GitHub (build + test)
├── go.mod, .gitignore, README.md, LICENSE, CREDITOS.md, USO_DE_IA.md, config.ejemplo.env
├── cmd/
│   ├── server/main.go      # Servidor principal (API REST + Auth + Optimizador + Visor Web)
│   ├── client/main.go      # Cliente interactivo de consola (CLI)
│   ├── gencert/main.go     # Generador de certificados TLS autofirmados (HTTPS)
│   └── demohash/main.go    # Evidencia práctica de bcrypt con sal aleatoria
├── internal/
│   ├── auth/               # Servicio de autenticación, bcrypt costo 12, sesiones y anti fuerza bruta
│   ├── models/             # Imagen, Metadata, composición, encapsulamiento, validaciones y entrega
│   ├── imgconv/            # Convertidor/optimizador en Go puro de JPG/PNG para servidor web
│   ├── store/              # Interfaz Repositorio + Memoria + Archivo JSON (composición)
│   ├── api/                # Endpoints REST, middleware auth/RBAC, subida multipart y auditoría
│   ├── web/                # Panel web embebido (index.html con //go:embed)
│   └── apiclient/          # Cliente HTTP/HTTPS reutilizable usado por cmd/client
└── pruebas.ps1, pruebas.sh # Batería de 23 pruebas de seguridad y funcionales de extremo a extremo
```

## Requisitos
- **Go 1.22 o superior** (sin Python, sin Node.js, sin compiladores C).

### Preparación inicial (una sola vez)
```powershell
go mod tidy
```

## Puesta en marcha

Defina antes las claves de **demostración** (mínimo 8 caracteres, no use claves reales ni las suba a GitHub).

**PowerShell:**
```powershell
$env:SIGRIC_CLAVE_ADMIN='defina-una-clave-1'
$env:SIGRIC_CLAVE_USUARIO='defina-otra-clave-2'
```
**Bash (Linux/macOS):**
```bash
export SIGRIC_CLAVE_ADMIN='defina-una-clave-1'
export SIGRIC_CLAVE_USUARIO='defina-otra-clave-2'
```

**Terminal 1: iniciar el servidor Go**
```powershell
go run ./cmd/server
```
Opciones útiles:
- `-addr 0.0.0.0:8080` (IP y puerto)
- `-datos datos.json` (persistir registros en archivo JSON)
- `-uploads uploads` (carpeta donde se guardan las fotos optimizadas para web)
- `-cert certs/cert.pem -key certs/key.pem` (activar HTTPS)

Una vez iniciado, puede abrir **`http://localhost:8080`** en el navegador o usar el cliente de consola:

**Terminal 2 (opcional): cliente de consola Go**
```powershell
go run ./cmd/client
```
Opción: `-server http://IP:PUERTO` para conectarse a otra máquina o sede.

### HTTPS opcional
```powershell
go run ./cmd/gencert              # crea certs/cert.pem y certs/key.pem (excluidos en .gitignore)
go run ./cmd/server -cert certs/cert.pem -key certs/key.pem
go run ./cmd/client -server https://localhost:8080 -ca certs/cert.pem
```

## API del servidor

| Método y ruta | Acceso | Descripción |
|---|---|---|
| `GET /` | público | Panel web para registro, login, subida de fotos y consulta de entregas |
| `GET /health` | público | Estado del servidor |
| `GET /clientes/consulta?nombre=...` | público (clientes) | Consulta puntual por nombre exacto de foto: paquete entregado y quién lo dejó |
| `GET /clientes/foto?nombre=...` | público (clientes) | Sirve la foto optimizada de esa entrega puntual |
| `POST /registro` | público | Crea un usuario nuevo con rol `usuario` |
| `POST /login` | público | Valida credenciales y devuelve un token de sesión |
| `GET /imagenes` | usuario o admin | Lista todas las entregas / imágenes registradas |
| `GET /imagenes/{id}` | usuario o admin | Consulta una entrega por ID (`404` si no existe) |
| `POST /imagenes` | usuario o admin | Registra una evidencia de entrega por JSON (marca `entregado`) |
| `POST /imagenes/subir` | usuario o admin | Sube una foto real `.jpg`/`.png`, la optimiza para web y marca el paquete `entregado` |
| `GET /web/imagenes/{archivo}` | usuario o admin | Sirve la imagen ya optimizada y comprimida para la web |
| `PUT /imagenes/{id}` | admin | Renombra una imagen registrada |
| `DELETE /imagenes/{id}` | admin | Elimina una imagen y su archivo optimizado |
| `GET /usuarios` | admin | Lista los usuarios registrados (sin contraseñas) |
| `DELETE /usuarios/{usuario}` | admin | Elimina una cuenta y revoca su sesión, conservando sus registros de entrega |
| `POST /codigos-registro` | admin | Genera un código de registro de un solo uso (válido 30 min) |
| `GET /codigos-registro` | admin | Lista los códigos de registro emitidos y su estado |
| `DELETE /codigos-registro/{codigo}` | admin | Revoca un código de registro activo |

Códigos HTTP: `200`/`201` éxito, `400` datos o imagen inválidos, `401` no autenticado, `403` sin permiso,
`404` no existe, `409` usuario duplicado, `429` cuenta bloqueada, `413` archivo demasiado grande.

## Pruebas

```powershell
# 1. Suite completa de pruebas unitarias e integración en Go
go test -v ./...

# 2. Evidencia de protección de contraseñas con bcrypt (requiere SIGRIC_CLAVE_ADMIN)
go run ./cmd/demohash

# 3. Batería de 23 pruebas de seguridad de extremo a extremo (con cmd/server corriendo)
powershell -ExecutionPolicy Bypass -File .\pruebas.ps1
```
En Linux/macOS:
```bash
chmod +x pruebas.sh
./pruebas.sh
```

## Subir a GitHub (pasos rápidos)
```bash
cd app-go
git init
git add .
git commit -m "Proyecto SIGRIC 100% en Go con entregas y optimizador de imágenes web"
git branch -M main
git remote add origin https://github.com/TU_USUARIO/TU_REPOSITORIO.git
git push -u origin main
```

## Seguridad implementada
- Contraseñas con **bcrypt** (costo 12, sal aleatoria por contraseña); nunca en texto plano.
- Mitigación contra enumeración de usuarios con verificación de hash ficticio en tiempo comparable.
- Secretos únicamente por variables de entorno; `.gitignore` excluye `.env`, `certs/`, `datos.json` y `uploads/`.
- Tokens criptográficos aleatorios de 256 bits (`crypto/rand`) con expiración de 15 minutos.
- Bloqueo temporal de 60 segundos tras 5 intentos fallidos de inicio de sesión.
- Autorización por roles (`admin` / `usuario`) y protección de descargas de imágenes optimizadas.
- Validación del contenido binario real de imágenes JPG/PNG (evita subir archivos falsos renombrados) y eliminación de metadatos EXIF al recomprimir.

## Licencia, créditos y uso de IA
Ver `LICENSE`, `CREDITOS.md` y `USO_DE_IA.md`.
