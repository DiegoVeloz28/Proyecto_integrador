// Package api expone la API REST y el panel web de SIGRIC con autenticación,
// registro protegido por código del administrador, apartado de clientes,
// autorización por rol (RBAC), optimización de imágenes JPG/PNG para web y auditoría.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"app-go/internal/auth"
	"app-go/internal/imgconv"
	"app-go/internal/models"
	"app-go/internal/store"
	"app-go/internal/web"
)

const maxBodyBytes = 1 << 20 // 1 MB para peticiones JSON

type ctxKeyIdentidad struct{}

// Autenticador desacopla la API de la implementación concreta de autenticación.
type Autenticador interface {
	Registrar(usuario, clave, codigoRegistro string) error
	Login(usuario, clave string) (*auth.RespLogin, error)
	Verificar(token string) (*auth.Identidad, error)
	ListarUsuarios() []auth.InfoUsuario
	EliminarUsuario(nombre string) error
	GenerarCodigoRegistro(creadoPor string) (*auth.CodigoRegistro, error)
	ListarCodigosRegistro() []auth.CodigoRegistro
	RevocarCodigoRegistro(codigo string) error
}

// ConsultaClienteResp expone únicamente la información que un cliente necesita
// para confirmar su entrega (nombre de la foto, paquete, estado, fecha, quién la dejó y la foto).
type ConsultaClienteResp struct {
	Nombre        string `json:"nombre"`
	CodigoPaquete string `json:"codigo_paquete"`
	EstadoEntrega string `json:"estado_entrega"`
	FechaEntrega  string `json:"fecha_entrega"`
	EntregadoPor  string `json:"entregado_por"`
	TieneFoto     bool   `json:"tiene_foto"`
	URLFoto       string `json:"url_foto,omitempty"`
}

// API coordina el repositorio, la autenticación y el almacenamiento web de imágenes.
type API struct {
	Repo       store.Repositorio
	Auth       Autenticador
	UploadsDir string
	Log        *log.Logger
}

// Rutas construye el enrutador HTTP de SIGRIC (Go 1.22+).
func (a *API) Rutas() http.Handler {
	mux := http.NewServeMux()

	// Panel web y estado
	mux.HandleFunc("GET /{$}", a.handleWeb)
	mux.HandleFunc("GET /health", a.handleHealth)

	// Autenticación (el registro exige código de autorización emitido por un admin)
	mux.HandleFunc("POST /registro", a.handleRegistro)
	mux.HandleFunc("POST /login", a.handleLogin)

	// Apartado de Clientes: consulta pública puntual por nombre exacto de foto (o código de paquete)
	mux.HandleFunc("GET /clientes/consulta", a.handleConsultaCliente)
	mux.HandleFunc("GET /clientes/foto", a.handleFotoCliente)

	// Evidencias de entrega: lectura y carga permitidas para cualquier usuario autenticado (usuario o admin)
	mux.Handle("GET /imagenes", a.requerirAuth(http.HandlerFunc(a.handleListar)))
	mux.Handle("GET /imagenes/{id}", a.requerirAuth(http.HandlerFunc(a.handleObtener)))
	mux.Handle("GET /web/imagenes/{archivo}", a.requerirAuth(http.HandlerFunc(a.handleServirImagenWeb)))
	mux.Handle("POST /imagenes", a.requerirAuth(http.HandlerFunc(a.handleCrear)))
	mux.Handle("POST /imagenes/subir", a.requerirAuth(http.HandlerFunc(a.handleSubir)))

	// Modificación y eliminación de entregas: exclusivas del rol admin
	mux.Handle("PUT /imagenes/{id}", a.requerirAuth(a.requerirRol("admin", http.HandlerFunc(a.handleRenombrar))))
	mux.Handle("DELETE /imagenes/{id}", a.requerirAuth(a.requerirRol("admin", http.HandlerFunc(a.handleEliminar))))

	// Gestión de usuarios y códigos de registro: exclusiva del rol admin
	mux.Handle("GET /usuarios", a.requerirAuth(a.requerirRol("admin", http.HandlerFunc(a.handleListarUsuarios))))
	mux.Handle("DELETE /usuarios/{usuario}", a.requerirAuth(a.requerirRol("admin", http.HandlerFunc(a.handleEliminarUsuario))))
	mux.Handle("POST /codigos-registro", a.requerirAuth(a.requerirRol("admin", http.HandlerFunc(a.handleGenerarCodigoRegistro))))
	mux.Handle("GET /codigos-registro", a.requerirAuth(a.requerirRol("admin", http.HandlerFunc(a.handleListarCodigosRegistro))))
	mux.Handle("DELETE /codigos-registro/{codigo}", a.requerirAuth(a.requerirRol("admin", http.HandlerFunc(a.handleRevocarCodigoRegistro))))

	return conCabecerasSeguridad(mux)
}

func conCabecerasSeguridad(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (a *API) requerirAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			escribirJSON(w, http.StatusUnauthorized, map[string]string{"error": "token ausente"})
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		if token == "" {
			escribirJSON(w, http.StatusUnauthorized, map[string]string{"error": "token ausente"})
			return
		}

		id, err := a.Auth.Verificar(token)
		if err != nil {
			escribirJSON(w, http.StatusUnauthorized, map[string]string{"error": "token inválido o expirado"})
			return
		}

		ctx := context.WithValue(r.Context(), ctxKeyIdentidad{}, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *API) requerirRol(rolRequerido string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := identidadDesdeContexto(r.Context())
		if id == nil || id.Rol != rolRequerido {
			usuario, rol := "desconocido", "ninguno"
			if id != nil {
				usuario, rol = id.Usuario, id.Rol
			}
			a.logf("ACCESO_DENEGADO usuario=%s rol=%s metodo=%s ruta=%s", usuario, rol, r.Method, r.URL.Path)
			escribirJSON(w, http.StatusForbidden, map[string]string{"error": "sin permiso para esta operación"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func identidadDesdeContexto(ctx context.Context) *auth.Identidad {
	id, _ := ctx.Value(ctxKeyIdentidad{}).(*auth.Identidad)
	return id
}

func (a *API) handleWeb(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(web.IndexHTML)
}

func (a *API) handleHealth(w http.ResponseWriter, _ *http.Request) {
	escribirJSON(w, http.StatusOK, map[string]string{"estado": "ok"})
}

type registroReq struct {
	Usuario        string `json:"usuario"`
	Clave          string `json:"clave"`
	CodigoRegistro string `json:"codigo_registro"`
}

type loginReq struct {
	Usuario string `json:"usuario"`
	Clave   string `json:"clave"`
}

func (a *API) handleRegistro(w http.ResponseWriter, r *http.Request) {
	var req registroReq
	if err := leerJSON(w, r, &req); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	if err := a.Auth.Registrar(req.Usuario, req.Clave, req.CodigoRegistro); err != nil {
		a.escribirErrorAuth(w, err)
		return
	}
	a.logf("USUARIO_REGISTRADO usuario=%s", req.Usuario)
	escribirJSON(w, http.StatusCreated, map[string]string{"mensaje": "usuario registrado"})
}

func (a *API) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := leerJSON(w, r, &req); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	resp, err := a.Auth.Login(req.Usuario, req.Clave)
	if err != nil {
		a.escribirErrorAuth(w, err)
		return
	}
	a.logf("SESION_INICIADA usuario=%s rol=%s", req.Usuario, resp.Rol)
	escribirJSON(w, http.StatusOK, resp)
}

// handleConsultaCliente permite a un cliente consultar su paquete usando el nombre
// de la foto (ej. "Dominos 123") y ver el paquete entregado y quién lo dejó.
func (a *API) handleConsultaCliente(w http.ResponseWriter, r *http.Request) {
	consulta := strings.TrimSpace(r.URL.Query().Get("nombre"))
	if consulta == "" {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "indique el nombre de la foto (ej. Dominos 123)"})
		return
	}
	img, err := a.Repo.BuscarParaCliente(consulta)
	if err != nil {
		if errors.Is(err, store.ErrNoEncontrado) {
			escribirJSON(w, http.StatusNotFound, map[string]string{"error": "no se encontró ninguna entrega con ese nombre"})
			return
		}
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error consultando entrega"})
		return
	}

	entregadoPor := img.SubidoPor
	if entregadoPor == "" {
		entregadoPor = "personal autorizado"
	}
	resp := ConsultaClienteResp{
		Nombre:        img.Nombre,
		CodigoPaquete: img.CodigoPaquete,
		EstadoEntrega: img.EstadoEntrega,
		FechaEntrega:  img.FechaEntrega,
		EntregadoPor:  entregadoPor,
		TieneFoto:     img.Meta.ArchivoWeb != "",
	}
	if img.Meta.ArchivoWeb != "" {
		resp.URLFoto = "/clientes/foto?nombre=" + url.QueryEscape(img.Nombre)
	}
	a.logf("CONSULTA_CLIENTE nombre=%q paquete=%s", consulta, img.CodigoPaquete)
	escribirJSON(w, http.StatusOK, resp)
}

// handleFotoCliente sirve únicamente la foto optimizada de la entrega consultada por nombre exacto.
func (a *API) handleFotoCliente(w http.ResponseWriter, r *http.Request) {
	consulta := strings.TrimSpace(r.URL.Query().Get("nombre"))
	if consulta == "" {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "indique el nombre de la foto"})
		return
	}
	img, err := a.Repo.BuscarParaCliente(consulta)
	if err != nil || img.Meta.ArchivoWeb == "" {
		escribirJSON(w, http.StatusNotFound, map[string]string{"error": "foto de entrega no disponible"})
		return
	}
	archivo := filepath.Base(img.Meta.ArchivoWeb)
	ruta := filepath.Join(a.dirUploads(), archivo)
	datos, err := os.ReadFile(ruta)
	if err != nil {
		escribirJSON(w, http.StatusNotFound, map[string]string{"error": "foto de entrega no encontrada"})
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(datos)
}

func (a *API) handleListar(w http.ResponseWriter, _ *http.Request) {
	lista := a.Repo.Listar()
	if lista == nil {
		lista = make([]models.Imagen, 0)
	}
	escribirJSON(w, http.StatusOK, lista)
}

func (a *API) handleObtener(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	img, err := a.Repo.Obtener(id)
	if err != nil {
		if errors.Is(err, store.ErrNoEncontrado) {
			escribirJSON(w, http.StatusNotFound, map[string]string{"error": "imagen no encontrada"})
			return
		}
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error consultando imagen"})
		return
	}
	escribirJSON(w, http.StatusOK, img)
}

type crearImagenReq struct {
	Nombre        string  `json:"nombre"`
	Formato       string  `json:"formato"`
	PesoMB        float64 `json:"peso_mb"`
	CodigoPaquete string  `json:"codigo_paquete"`
}

func (a *API) handleCrear(w http.ResponseWriter, r *http.Request) {
	var req crearImagenReq
	if err := leerJSON(w, r, &req); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	nuevoID, err := generarID()
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo generar ID"})
		return
	}
	img, err := models.NuevaImagen(nuevoID, req.Nombre, req.Formato, req.PesoMB)
	if err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := img.AsignarPaquete(req.CodigoPaquete); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	actor := identidadDesdeContexto(r.Context())
	if actor != nil {
		img.SubidoPor = actor.Usuario
	}
	if err := a.Repo.Crear(*img); err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo guardar la imagen"})
		return
	}
	a.logf("ENTREGA_REGISTRADA id=%s paquete=%s nombre=%s actor=%s", img.ObtenerID(), img.CodigoPaquete, img.Nombre, img.SubidoPor)
	escribirJSON(w, http.StatusCreated, img)
}

// handleSubir recibe una foto real JPG o PNG por multipart/form-data, la optimiza para web,
// la guarda en UploadsDir y registra el paquete como "entregado".
// Acepta opcionalmente el campo de formulario "nombre" (ej. "Dominos 123") para identificar la foto.
func (a *API) handleSubir(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, imgconv.TamanoMaximoEntrada+1024*1024)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "formulario multipart inválido o archivo demasiado grande"})
		return
	}

	archivo, cabecera, err := r.FormFile("imagen")
	if err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "debe adjuntar el archivo en el campo 'imagen'"})
		return
	}
	defer archivo.Close()

	res, err := imgconv.OptimizarParaWeb(archivo, imgconv.AnchoMaximoWeb, imgconv.CalidadJPEGWeb)
	if err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	nombreFinal := strings.TrimSpace(r.FormValue("nombre"))
	if nombreFinal == "" {
		nombreFinal = filepath.Base(cabecera.Filename)
	} else if ext := strings.ToLower(filepath.Ext(nombreFinal)); ext != ".jpg" && ext != ".jpeg" && ext != ".png" {
		nombreFinal = nombreFinal + "." + res.FormatoOriginal
	}
	if _, err := models.ValidarNombre(nombreFinal); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	nuevoID, err := generarID()
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo generar ID"})
		return
	}

	uploadsDir := a.dirUploads()
	if err := os.MkdirAll(uploadsDir, 0o700); err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo preparar carpeta de imágenes web"})
		return
	}

	archivoWeb := nuevoID + "." + res.FormatoSalida
	rutaDestino := filepath.Join(uploadsDir, archivoWeb)
	if err := os.WriteFile(rutaDestino, res.Datos, 0o600); err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo guardar la imagen optimizada"})
		return
	}

	pesoMB := float64(res.TamanoOptimizado) / (1024.0 * 1024.0)
	if pesoMB <= 0 {
		pesoMB = 0.001
	}
	img, err := models.NuevaImagen(nuevoID, nombreFinal, res.FormatoOriginal, pesoMB)
	if err != nil {
		_ = os.Remove(rutaDestino)
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := img.AsignarPaquete(r.FormValue("codigo_paquete")); err != nil {
		_ = os.Remove(rutaDestino)
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	img.AplicarOptimizacionWeb(archivoWeb, "/web/imagenes/"+archivoWeb, res.Resolucion(), res.TamanoOriginal, res.TamanoOptimizado)

	actor := identidadDesdeContexto(r.Context())
	if actor != nil {
		img.SubidoPor = actor.Usuario
	}
	if err := a.Repo.Crear(*img); err != nil {
		_ = os.Remove(rutaDestino)
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo guardar el registro de entrega"})
		return
	}

	a.logf("ENTREGA_FOTO_SUBIDA id=%s nombre=%q paquete=%s orig=%dB web=%dB ahorro=%.1f%% actor=%s",
		img.ObtenerID(), img.Nombre, img.CodigoPaquete, res.TamanoOriginal, res.TamanoOptimizado, img.Meta.AhorroPorcentaje, img.SubidoPor)
	escribirJSON(w, http.StatusCreated, img)
}

func (a *API) handleServirImagenWeb(w http.ResponseWriter, r *http.Request) {
	archivo := r.PathValue("archivo")
	if archivo == "" || filepath.Base(archivo) != archivo || strings.Contains(archivo, "..") {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "nombre de archivo inválido"})
		return
	}
	ruta := filepath.Join(a.dirUploads(), archivo)
	datos, err := os.ReadFile(ruta)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			escribirJSON(w, http.StatusNotFound, map[string]string{"error": "imagen web no encontrada"})
			return
		}
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo leer la imagen web"})
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(datos)
}

type renombrarReq struct {
	Nombre string `json:"nombre"`
}

func (a *API) handleRenombrar(w http.ResponseWriter, r *http.Request) {
	idImg := r.PathValue("id")
	var req renombrarReq
	if err := leerJSON(w, r, &req); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	img, err := a.Repo.Obtener(idImg)
	if err != nil {
		if errors.Is(err, store.ErrNoEncontrado) {
			escribirJSON(w, http.StatusNotFound, map[string]string{"error": "imagen no encontrada"})
			return
		}
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error consultando imagen"})
		return
	}
	if err := img.Renombrar(req.Nombre); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := a.Repo.Actualizar(*img); err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo actualizar la imagen"})
		return
	}
	actor := identidadDesdeContexto(r.Context())
	a.logf("IMAGEN_RENOMBRADA id=%s nuevo_nombre=%s actor=%s", img.ObtenerID(), img.Nombre, actor.Usuario)
	escribirJSON(w, http.StatusOK, img)
}

func (a *API) handleEliminar(w http.ResponseWriter, r *http.Request) {
	idImg := r.PathValue("id")
	img, err := a.Repo.Obtener(idImg)
	if err != nil {
		if errors.Is(err, store.ErrNoEncontrado) {
			escribirJSON(w, http.StatusNotFound, map[string]string{"error": "imagen no encontrada"})
			return
		}
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error consultando imagen"})
		return
	}
	if err := a.Repo.Eliminar(idImg); err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo eliminar la imagen"})
		return
	}
	if img.Meta.ArchivoWeb != "" {
		_ = os.Remove(filepath.Join(a.dirUploads(), filepath.Base(img.Meta.ArchivoWeb)))
	}
	actor := identidadDesdeContexto(r.Context())
	a.logf("IMAGEN_ELIMINADA id=%s actor=%s", idImg, actor.Usuario)
	escribirJSON(w, http.StatusOK, map[string]string{"mensaje": "imagen eliminada", "id": idImg})
}

func (a *API) handleListarUsuarios(w http.ResponseWriter, _ *http.Request) {
	lista := a.Auth.ListarUsuarios()
	if lista == nil {
		lista = make([]auth.InfoUsuario, 0)
	}
	escribirJSON(w, http.StatusOK, lista)
}

// handleEliminarUsuario elimina una cuenta de usuario sin borrar los registros
// ni las fotos de entrega que ese usuario haya subido previamente.
func (a *API) handleEliminarUsuario(w http.ResponseWriter, r *http.Request) {
	objetivo := strings.TrimSpace(r.PathValue("usuario"))
	if objetivo == "" {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "debe indicar el usuario a eliminar"})
		return
	}
	actor := identidadDesdeContexto(r.Context())
	if actor != nil && actor.Usuario == objetivo {
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": "no puedes eliminar tu propia cuenta activa"})
		return
	}
	if err := a.Auth.EliminarUsuario(objetivo); err != nil {
		a.escribirErrorAuth(w, err)
		return
	}
	a.logf("USUARIO_ELIMINADO_POR_ADMIN objetivo=%s actor=%s registros_conservados=true", objetivo, actor.Usuario)
	escribirJSON(w, http.StatusOK, map[string]string{
		"mensaje": "usuario eliminado (sus registros de entrega se conservan)",
		"usuario": objetivo,
	})
}

func (a *API) handleGenerarCodigoRegistro(w http.ResponseWriter, r *http.Request) {
	actor := identidadDesdeContexto(r.Context())
	cod, err := a.Auth.GenerarCodigoRegistro(actor.Usuario)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "no se pudo generar el código de registro"})
		return
	}
	escribirJSON(w, http.StatusCreated, cod)
}

func (a *API) handleListarCodigosRegistro(w http.ResponseWriter, _ *http.Request) {
	lista := a.Auth.ListarCodigosRegistro()
	if lista == nil {
		lista = make([]auth.CodigoRegistro, 0)
	}
	escribirJSON(w, http.StatusOK, lista)
}

func (a *API) handleRevocarCodigoRegistro(w http.ResponseWriter, r *http.Request) {
	codigo := r.PathValue("codigo")
	if err := a.Auth.RevocarCodigoRegistro(codigo); err != nil {
		a.escribirErrorAuth(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]string{"mensaje": "código revocado", "codigo": codigo})
}

func (a *API) dirUploads() string {
	if a.UploadsDir != "" {
		return a.UploadsDir
	}
	return "uploads"
}

func (a *API) escribirErrorAuth(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrUsuarioInvalido), errors.Is(err, auth.ErrClaveInvalida):
		escribirJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, auth.ErrCodigoRegistroInvalido):
		escribirJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
	case errors.Is(err, auth.ErrUsuarioDuplicado):
		escribirJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, auth.ErrUsuarioNoEncontrado), errors.Is(err, auth.ErrCodigoNoEncontrado):
		escribirJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, auth.ErrCredenciales), errors.Is(err, auth.ErrTokenInvalido):
		escribirJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
	case errors.Is(err, auth.ErrCuentaBloqueada):
		escribirJSON(w, http.StatusTooManyRequests, map[string]string{"error": err.Error()})
	default:
		escribirJSON(w, http.StatusInternalServerError, map[string]string{"error": "error interno de autenticación"})
	}
}

func generarID() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "img-" + hex.EncodeToString(buf), nil
}

func leerJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	return json.NewDecoder(r.Body).Decode(dst)
}

func escribirJSON(w http.ResponseWriter, estado int, datos any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(estado)
	_ = json.NewEncoder(w).Encode(datos)
}

func (a *API) logf(formato string, args ...any) {
	if a.Log != nil {
		a.Log.Printf("[API] "+formato, args...)
	}
}
