// Paquete api: manejadores HTTP del servidor (rutas, autorización por rol y respuestas JSON).
package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"app-go/internal/authclient"
	"app-go/internal/models"
	"app-go/internal/store"
)

const (
	RolAdmin   = "admin"
	RolUsuario = "usuario"
)

// Autenticador abstrae el servicio de autenticación (FastAPI en producción, un doble en las pruebas).
type Autenticador interface {
	Registrar(usuario, clave string) error
	Login(usuario, clave string) (string, error)
	Verificar(token string) (authclient.Sesion, error)
}

type API struct {
	Repo store.Repositorio
	Auth Autenticador
	Log  *log.Logger
}

func (a *API) Rutas() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /salud", func(w http.ResponseWriter, r *http.Request) {
		responder(w, http.StatusOK, map[string]string{"estado": "ok"})
	})
	mux.HandleFunc("POST /registro", a.registro)
	mux.HandleFunc("POST /login", a.login)
	mux.HandleFunc("GET /imagenes", a.requiere(RolAdmin, RolUsuario)(a.listar))
	mux.HandleFunc("POST /imagenes", a.requiere(RolAdmin)(a.crear))
	mux.HandleFunc("GET /imagenes/{id}", a.requiere(RolAdmin, RolUsuario)(a.obtener))
	mux.HandleFunc("PUT /imagenes/{id}", a.requiere(RolAdmin)(a.actualizar))
	mux.HandleFunc("DELETE /imagenes/{id}", a.requiere(RolAdmin)(a.eliminar))
	return cabecerasSeguras(mux)
}

func cabecerasSeguras(sig http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		sig.ServeHTTP(w, r)
	})
}

func (a *API) auditar(formato string, args ...any) {
	if a.Log != nil {
		a.Log.Printf("[AUDITORIA] "+formato, args...)
	}
}

func responder(w http.ResponseWriter, estado int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(estado)
	json.NewEncoder(w).Encode(v)
}

func fallar(w http.ResponseWriter, estado int, msg string) {
	responder(w, estado, map[string]string{"error": msg})
}

func leerJSON(w http.ResponseWriter, r *http.Request, destino any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(destino); err != nil {
		fallar(w, http.StatusBadRequest, "solicitud incorrecta: el cuerpo debe ser JSON válido con los campos esperados")
		return false
	}
	return true
}

// errorAuth traduce los errores del servicio de autenticación a respuestas HTTP controladas.
func (a *API) errorAuth(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, authclient.ErrCredenciales), errors.Is(err, authclient.ErrNoAutenticado):
		fallar(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, authclient.ErrBloqueado):
		fallar(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, authclient.ErrExiste):
		fallar(w, http.StatusConflict, err.Error())
	case errors.Is(err, authclient.ErrDatosInvalidos):
		fallar(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, authclient.ErrServicioNoDisponible):
		a.auditar("AUTH_NO_DISPONIBLE detalle=%v", err)
		fallar(w, http.StatusServiceUnavailable, authclient.ErrServicioNoDisponible.Error())
	default:
		a.auditar("ERROR_INTERNO detalle=%v", err)
		fallar(w, http.StatusInternalServerError, "error interno")
	}
}

// requiere: middleware de AUTENTICACIÓN (401) y AUTORIZACIÓN por rol (403).
func (a *API) requiere(roles ...string) func(http.HandlerFunc) http.HandlerFunc {
	return func(sig http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cab := r.Header.Get("Authorization")
			if !strings.HasPrefix(cab, "Bearer ") || len(cab) == len("Bearer ") {
				a.auditar("ACCESO_NO_AUTENTICADO ruta=%s", r.URL.Path)
				fallar(w, http.StatusUnauthorized, "no autenticado: falta el token de sesión")
				return
			}
			ses, err := a.Auth.Verificar(strings.TrimPrefix(cab, "Bearer "))
			if err != nil {
				if errors.Is(err, authclient.ErrNoAutenticado) {
					a.auditar("ACCESO_NO_AUTENTICADO ruta=%s", r.URL.Path)
				}
				a.errorAuth(w, err)
				return
			}
			permitido := false
			for _, rol := range roles {
				if ses.Rol == rol {
					permitido = true
				}
			}
			if !permitido {
				a.auditar("ACCESO_DENEGADO usuario=%s rol=%s metodo=%s ruta=%s", ses.Usuario, ses.Rol, r.Method, r.URL.Path)
				fallar(w, http.StatusForbidden, "prohibido: su rol no tiene permiso para esta operación")
				return
			}
			a.auditar("ACCESO_PERMITIDO usuario=%s rol=%s metodo=%s ruta=%s", ses.Usuario, ses.Rol, r.Method, r.URL.Path)
			sig(w, r)
		}
	}
}

type credencialesIn struct {
	Usuario string `json:"usuario"`
	Clave   string `json:"clave"`
}

func (a *API) registro(w http.ResponseWriter, r *http.Request) {
	var in credencialesIn
	if !leerJSON(w, r, &in) {
		return
	}
	if err := a.Auth.Registrar(in.Usuario, in.Clave); err != nil {
		a.errorAuth(w, err)
		return
	}
	a.auditar("REGISTRO_OK usuario=%s", in.Usuario)
	responder(w, http.StatusCreated, map[string]string{"mensaje": "usuario registrado correctamente"})
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in credencialesIn
	if !leerJSON(w, r, &in) {
		return
	}
	token, err := a.Auth.Login(in.Usuario, in.Clave)
	if err != nil {
		a.auditar("LOGIN_RECHAZADO usuario=%s", in.Usuario)
		a.errorAuth(w, err)
		return
	}
	a.auditar("LOGIN_OK usuario=%s", in.Usuario)
	responder(w, http.StatusOK, map[string]string{"token": token})
}

func (a *API) listar(w http.ResponseWriter, r *http.Request) {
	responder(w, http.StatusOK, a.Repo.Listar())
}

type crearIn struct {
	Nombre  string  `json:"nombre"`
	Formato string  `json:"formato"`
	PesoMB  float64 `json:"peso_mb"`
}

func (a *API) crear(w http.ResponseWriter, r *http.Request) {
	var in crearIn
	if !leerJSON(w, r, &in) {
		return
	}
	img, err := models.NuevaImagen(in.Nombre, in.Formato, in.PesoMB)
	if err != nil {
		fallar(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.Repo.Crear(img); err != nil {
		a.auditar("ERROR_ALMACENAMIENTO detalle=%v", err)
		fallar(w, http.StatusInternalServerError, "no se pudo guardar la imagen")
		return
	}
	w.Header().Set("Location", "/imagenes/"+img.ObtenerID())
	responder(w, http.StatusCreated, img)
}

func (a *API) obtener(w http.ResponseWriter, r *http.Request) {
	img, err := a.Repo.Obtener(r.PathValue("id"))
	if errors.Is(err, store.ErrNoEncontrado) {
		fallar(w, http.StatusNotFound, "imagen no encontrada")
		return
	}
	if err != nil {
		fallar(w, http.StatusInternalServerError, "error interno")
		return
	}
	responder(w, http.StatusOK, img)
}

type actualizarIn struct {
	Nombre string `json:"nombre"`
}

func (a *API) actualizar(w http.ResponseWriter, r *http.Request) {
	var in actualizarIn
	if !leerJSON(w, r, &in) {
		return
	}
	img, err := a.Repo.Obtener(r.PathValue("id"))
	if errors.Is(err, store.ErrNoEncontrado) {
		fallar(w, http.StatusNotFound, "imagen no encontrada")
		return
	}
	if err != nil {
		fallar(w, http.StatusInternalServerError, "error interno")
		return
	}
	if err := img.CambiarNombre(in.Nombre); err != nil {
		fallar(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.Repo.Actualizar(img); err != nil {
		a.auditar("ERROR_ALMACENAMIENTO detalle=%v", err)
		fallar(w, http.StatusInternalServerError, "no se pudo guardar el cambio")
		return
	}
	responder(w, http.StatusOK, img)
}

func (a *API) eliminar(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := a.Repo.Eliminar(id)
	if errors.Is(err, store.ErrNoEncontrado) {
		fallar(w, http.StatusNotFound, "imagen no encontrada")
		return
	}
	if err != nil {
		a.auditar("ERROR_ALMACENAMIENTO detalle=%v", err)
		fallar(w, http.StatusInternalServerError, "no se pudo eliminar la imagen")
		return
	}
	responder(w, http.StatusOK, map[string]string{"mensaje": "imagen eliminada", "id": id})
}
