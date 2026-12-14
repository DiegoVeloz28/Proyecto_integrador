package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app-go/internal/authclient"
	"app-go/internal/store"
)

// authFalso es un doble de prueba del servicio FastAPI.
type authFalso struct{ caido bool }

func (f authFalso) Registrar(u, c string) error {
	if f.caido {
		return authclient.ErrServicioNoDisponible
	}
	if u == "existe" {
		return authclient.ErrExiste
	}
	if len(c) < 8 {
		return authclient.ErrDatosInvalidos
	}
	return nil
}
func (f authFalso) Login(u, c string) (string, error) {
	if f.caido {
		return "", authclient.ErrServicioNoDisponible
	}
	if c == "bloqueada" {
		return "", authclient.ErrBloqueado
	}
	if c != "clave-correcta" {
		return "", authclient.ErrCredenciales
	}
	return "tok-" + u, nil
}
func (f authFalso) Verificar(t string) (authclient.Sesion, error) {
	if f.caido {
		return authclient.Sesion{}, authclient.ErrServicioNoDisponible
	}
	switch t {
	case "tok-admin":
		return authclient.Sesion{Usuario: "admin", Rol: RolAdmin}, nil
	case "tok-operador":
		return authclient.Sesion{Usuario: "operador", Rol: RolUsuario}, nil
	}
	return authclient.Sesion{}, authclient.ErrNoAutenticado
}

func nuevoServidor(caido bool) *httptest.Server {
	a := &API{Repo: store.NuevaMemoria(), Auth: authFalso{caido: caido}}
	return httptest.NewServer(a.Rutas())
}

func peticion(t *testing.T, srv *httptest.Server, metodo, ruta, token, cuerpo string) (int, map[string]any, string) {
	t.Helper()
	req, _ := http.NewRequest(metodo, srv.URL+ruta, strings.NewReader(cuerpo))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	var crudo strings.Builder
	buf := make([]byte, 4096)
	for {
		n, e := resp.Body.Read(buf)
		crudo.Write(buf[:n])
		if e != nil {
			break
		}
	}
	json.Unmarshal([]byte(crudo.String()), &m)
	return resp.StatusCode, m, crudo.String()
}

const imgOK = `{"nombre":"foto.jpg","formato":"jpg","peso_mb":2.5}`

func TestAutenticacionYAutorizacion(t *testing.T) {
	srv := nuevoServidor(false)
	defer srv.Close()

	casos := []struct {
		nombre, metodo, ruta, token, cuerpo string
		esperado                            int
	}{
		{"listar sin token", "GET", "/imagenes", "", "", 401},
		{"listar con token falso", "GET", "/imagenes", "falso", "", 401},
		{"usuario puede listar", "GET", "/imagenes", "tok-operador", "", 200},
		{"usuario no puede crear", "POST", "/imagenes", "tok-operador", imgOK, 403},
		{"usuario no puede eliminar", "DELETE", "/imagenes/x", "tok-operador", "", 403},
		{"usuario no puede renombrar", "PUT", "/imagenes/x", "tok-operador", `{"nombre":"a.jpg"}`, 403},
		{"admin puede crear", "POST", "/imagenes", "tok-admin", imgOK, 201},
	}
	for _, c := range casos {
		estado, _, _ := peticion(t, srv, c.metodo, c.ruta, c.token, c.cuerpo)
		if estado != c.esperado {
			t.Errorf("%s: esperado %d, obtenido %d", c.nombre, c.esperado, estado)
		}
	}
}

func TestCRUDCompleto(t *testing.T) {
	srv := nuevoServidor(false)
	defer srv.Close()

	estado, img, _ := peticion(t, srv, "POST", "/imagenes", "tok-admin", imgOK)
	if estado != 201 {
		t.Fatalf("crear: %d", estado)
	}
	id := img["id"].(string)
	if id == "" {
		t.Fatal("la respuesta debe incluir el id")
	}
	if estado, _, _ := peticion(t, srv, "GET", "/imagenes/"+id, "tok-operador", ""); estado != 200 {
		t.Fatalf("obtener: %d", estado)
	}
	estado, act, _ := peticion(t, srv, "PUT", "/imagenes/"+id, "tok-admin", `{"nombre":"nueva.jpg"}`)
	if estado != 200 || act["nombre"] != "nueva.jpg" {
		t.Fatalf("renombrar: %d %v", estado, act)
	}
	if estado, _, _ := peticion(t, srv, "PUT", "/imagenes/"+id, "tok-admin", `{"nombre":"nueva.png"}`); estado != 400 {
		t.Fatalf("renombrar con otra extensión debe dar 400, dio %d", estado)
	}
	if estado, _, _ := peticion(t, srv, "DELETE", "/imagenes/"+id, "tok-admin", ""); estado != 200 {
		t.Fatalf("eliminar: %d", estado)
	}
	if estado, _, _ := peticion(t, srv, "GET", "/imagenes/"+id, "tok-admin", ""); estado != 404 {
		t.Fatalf("tras eliminar debe dar 404, dio %d", estado)
	}
}

func TestRecursosInexistentesYSolicitudesIncorrectas(t *testing.T) {
	srv := nuevoServidor(false)
	defer srv.Close()
	casos := []struct {
		nombre, metodo, ruta, cuerpo string
		esperado                     int
	}{
		{"obtener inexistente", "GET", "/imagenes/nada", "", 404},
		{"renombrar inexistente", "PUT", "/imagenes/nada", `{"nombre":"a.jpg"}`, 404},
		{"eliminar inexistente", "DELETE", "/imagenes/nada", "", 404},
		{"JSON malformado", "POST", "/imagenes", `{nombre:`, 400},
		{"campo desconocido", "POST", "/imagenes", `{"nombre":"a.jpg","formato":"jpg","peso_mb":1,"admin":true}`, 400},
		{"formato no permitido", "POST", "/imagenes", `{"nombre":"a.pdf","formato":"pdf","peso_mb":1}`, 400},
		{"peso negativo", "POST", "/imagenes", `{"nombre":"a.jpg","formato":"jpg","peso_mb":-3}`, 400},
		{"método no permitido", "PATCH", "/imagenes", "", 405},
	}
	for _, c := range casos {
		estado, _, _ := peticion(t, srv, c.metodo, c.ruta, "tok-admin", c.cuerpo)
		if estado != c.esperado {
			t.Errorf("%s: esperado %d, obtenido %d", c.nombre, c.esperado, estado)
		}
	}
}

func TestLoginYRegistro(t *testing.T) {
	srv := nuevoServidor(false)
	defer srv.Close()
	casos := []struct {
		nombre, ruta, cuerpo string
		esperado             int
	}{
		{"login válido", "/login", `{"usuario":"admin","clave":"clave-correcta"}`, 200},
		{"login inválido", "/login", `{"usuario":"admin","clave":"mala"}`, 401},
		{"login bloqueado", "/login", `{"usuario":"admin","clave":"bloqueada"}`, 429},
		{"registro válido", "/registro", `{"usuario":"nuevo","clave":"ClaveSegura-1"}`, 201},
		{"registro duplicado", "/registro", `{"usuario":"existe","clave":"ClaveSegura-1"}`, 409},
		{"registro clave débil", "/registro", `{"usuario":"nuevo","clave":"corta"}`, 400},
	}
	for _, c := range casos {
		if estado, _, _ := peticion(t, srv, "POST", c.ruta, "", c.cuerpo); estado != c.esperado {
			t.Errorf("%s: esperado %d, obtenido %d", c.nombre, c.esperado, estado)
		}
	}
}

func TestServicioAutenticacionNoDisponible(t *testing.T) {
	srv := nuevoServidor(true)
	defer srv.Close()
	if estado, _, _ := peticion(t, srv, "GET", "/imagenes", "tok-admin", ""); estado != 503 {
		t.Errorf("con FastAPI caído, listar debe dar 503, dio %d", estado)
	}
	if estado, _, _ := peticion(t, srv, "POST", "/login", "", `{"usuario":"a","clave":"b"}`); estado != 503 {
		t.Errorf("con FastAPI caído, login debe dar 503, dio %d", estado)
	}
}
