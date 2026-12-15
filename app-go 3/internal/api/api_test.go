package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"app-go/internal/auth"
	"app-go/internal/models"
	"app-go/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func configurarEntorno(t *testing.T) http.Handler {
	t.Helper()
	t.Setenv("SIGRIC_CLAVE_ADMIN", "ClaveAdminTest1")
	t.Setenv("SIGRIC_CLAVE_USUARIO", "ClaveUsuarioTest1")

	authSvc := auth.Nuevo(bcrypt.MinCost, nil)
	authSvc.SembrarDesdeEntorno()

	srv := &API{
		Repo:       store.NuevaMemoria(),
		Auth:       authSvc,
		UploadsDir: t.TempDir(),
	}
	return srv.Rutas()
}

func reqAPI(h http.Handler, metodo, ruta, token, cuerpo string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo))
	if cuerpo != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func obtenerToken(t *testing.T, h http.Handler, usuario, clave string) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{"usuario": usuario, "clave": clave})
	rec := reqAPI(h, http.MethodPost, "/login", "", string(raw))
	if rec.Code != http.StatusOK {
		t.Fatalf("login falló para %s: %d %s", usuario, rec.Code, rec.Body.String())
	}
	var resp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return resp.Token
}

func generarCodigoAdmin(t *testing.T, h http.Handler, tokAdmin string) string {
	t.Helper()
	rec := reqAPI(h, http.MethodPost, "/codigos-registro", tokAdmin, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("generar código de registro falló: %d %s", rec.Code, rec.Body.String())
	}
	var resp auth.CodigoRegistro
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return resp.Codigo
}

func TestFlujoSeguridadCodigoRegistroYCRUD(t *testing.T) {
	h := configurarEntorno(t)

	if r := reqAPI(h, http.MethodGet, "/", "", ""); r.Code != http.StatusOK {
		t.Errorf("esperado 200 en panel web /, obtenido %d", r.Code)
	}

	tokAdmin := obtenerToken(t, h, "admin", "ClaveAdminTest1")
	tokOp := obtenerToken(t, h, "operador", "ClaveUsuarioTest1")

	// Sin token -> 401
	if r := reqAPI(h, http.MethodGet, "/imagenes", "", ""); r.Code != http.StatusUnauthorized {
		t.Errorf("esperado 401 sin token, obtenido %d", r.Code)
	}

	// Operador no puede generar códigos de registro -> 403
	if r := reqAPI(h, http.MethodPost, "/codigos-registro", tokOp, ""); r.Code != http.StatusForbidden {
		t.Errorf("esperado 403 operador generando código, obtenido %d", r.Code)
	}

	// Registro sin código del admin -> 403
	if r := reqAPI(h, http.MethodPost, "/registro", "", `{"usuario":"intruso","clave":"ClaveSegura-9"}`); r.Code != http.StatusForbidden {
		t.Errorf("registro sin código esperado 403, obtenido %d", r.Code)
	}

	// Admin genera código -> clave débil falla 400 sin gastar el código -> registro válido 201 -> reúso 403
	cod := generarCodigoAdmin(t, h, tokAdmin)
	if r := reqAPI(h, http.MethodPost, "/registro", "", `{"usuario":"nuevo2","clave":"corta","codigo_registro":"`+cod+`"}`); r.Code != http.StatusBadRequest {
		t.Errorf("esperado 400 clave corta, obtenido %d", r.Code)
	}
	if r := reqAPI(h, http.MethodPost, "/registro", "", `{"usuario":"nuevo1","clave":"ClaveSegura-9","codigo_registro":"`+cod+`"}`); r.Code != http.StatusCreated {
		t.Fatalf("esperado 201 registro con código válido, obtenido %d: %s", r.Code, r.Body.String())
	}
	if r := reqAPI(h, http.MethodPost, "/registro", "", `{"usuario":"colado","clave":"ClaveSegura-9","codigo_registro":"`+cod+`"}`); r.Code != http.StatusForbidden {
		t.Errorf("reusar código ya utilizado esperado 403, obtenido %d", r.Code)
	}

	// Operador lista y crea entrega -> 200 / 201
	if r := reqAPI(h, http.MethodGet, "/imagenes", tokOp, ""); r.Code != http.StatusOK {
		t.Errorf("esperado 200 al listar, obtenido %d", r.Code)
	}
	if r := reqAPI(h, http.MethodPost, "/imagenes", tokOp, `{"nombre":"a.jpg","formato":"jpg","peso_mb":1,"codigo_paquete":"PKG-OP"}`); r.Code != http.StatusCreated {
		t.Errorf("esperado 201 operador creando entrega, obtenido %d", r.Code)
	}

	// Admin crea entrega -> 201
	r := reqAPI(h, http.MethodPost, "/imagenes", tokAdmin, `{"nombre":"entrega.jpg","formato":"jpg","peso_mb":2.5,"codigo_paquete":"PKG-55"}`)
	if r.Code != http.StatusCreated {
		t.Fatalf("esperado 201 admin creando, obtenido %d", r.Code)
	}
	var creada models.Imagen
	_ = json.Unmarshal(r.Body.Bytes(), &creada)
	id := creada.ObtenerID()

	// Validaciones 400
	if r := reqAPI(h, http.MethodPost, "/imagenes", tokAdmin, `{"nombre":"doc.pdf","formato":"pdf","peso_mb":1}`); r.Code != http.StatusBadRequest {
		t.Errorf("esperado 400 para pdf, obtenido %d", r.Code)
	}
	if r := reqAPI(h, http.MethodPost, "/imagenes", tokAdmin, `{"nombre":"x.png","formato":"png","peso_mb":-3}`); r.Code != http.StatusBadRequest {
		t.Errorf("esperado 400 para peso negativo, obtenido %d", r.Code)
	}
	if r := reqAPI(h, http.MethodPost, "/imagenes", tokAdmin, `{nombre:`); r.Code != http.StatusBadRequest {
		t.Errorf("esperado 400 para JSON malformado, obtenido %d", r.Code)
	}

	// Renombrar y eliminar: operador 403, admin 200
	if r := reqAPI(h, http.MethodPut, "/imagenes/"+id, tokOp, `{"nombre":"hack.jpg"}`); r.Code != http.StatusForbidden {
		t.Errorf("esperado 403 operador renombrando, obtenido %d", r.Code)
	}
	if r := reqAPI(h, http.MethodPut, "/imagenes/"+id, tokAdmin, `{"nombre":"renombrada.jpg"}`); r.Code != http.StatusOK {
		t.Errorf("esperado 200 admin renombrando, obtenido %d", r.Code)
	}
	if r := reqAPI(h, http.MethodDelete, "/imagenes/"+id, tokOp, ""); r.Code != http.StatusForbidden {
		t.Errorf("esperado 403 operador eliminando, obtenido %d", r.Code)
	}
	if r := reqAPI(h, http.MethodDelete, "/imagenes/"+id, tokAdmin, ""); r.Code != http.StatusOK {
		t.Errorf("esperado 200 admin eliminando, obtenido %d", r.Code)
	}
	if r := reqAPI(h, http.MethodGet, "/imagenes/"+id, tokAdmin, ""); r.Code != http.StatusNotFound {
		t.Errorf("esperado 404 tras eliminar, obtenido %d", r.Code)
	}
}

func TestApartadoClientesYEliminacionUsuarioConservaRegistro(t *testing.T) {
	h := configurarEntorno(t)
	tokAdmin := obtenerToken(t, h, "admin", "ClaveAdminTest1")

	// 1. Admin emite código y repartidor se registra e inicia sesión
	cod := generarCodigoAdmin(t, h, tokAdmin)
	if r := reqAPI(h, http.MethodPost, "/registro", "", `{"usuario":"repartidor_carlos","clave":"ClaveCarlos1","codigo_registro":"`+cod+`"}`); r.Code != http.StatusCreated {
		t.Fatalf("registro repartidor falló: %d %s", r.Code, r.Body.String())
	}
	tokRep := obtenerToken(t, h, "repartidor_carlos", "ClaveCarlos1")

	// 2. Repartidor sube foto real nombrada "Dominos 123"
	canvas := image.NewRGBA(image.Rect(0, 0, 1400, 700))
	for y := 0; y < 700; y++ {
		for x := 0; x < 1400; x++ {
			canvas.SetRGBA(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 180, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, canvas)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("nombre", "Dominos 123")
	_ = mw.WriteField("codigo_paquete", "DOM-123")
	part, _ := mw.CreateFormFile("imagen", "IMG_CAMARA_999.png")
	_, _ = part.Write(pngBuf.Bytes())
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/imagenes/subir", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tokRep)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("subida esperada 201, obtenida %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Admin elimina al repartidor (ya no pertenece a la empresa) -> su token queda inválido
	if r := reqAPI(h, http.MethodDelete, "/usuarios/repartidor_carlos", tokAdmin, ""); r.Code != http.StatusOK {
		t.Fatalf("eliminación de usuario falló: %d %s", r.Code, r.Body.String())
	}
	if r := reqAPI(h, http.MethodGet, "/imagenes", tokRep, ""); r.Code != http.StatusUnauthorized {
		t.Errorf("usuario eliminado debía recibir 401, obtenido %d", r.Code)
	}

	// 4. Cliente (SIN iniciar sesión) consulta "Dominos 123" en el apartado de clientes
	rCli := reqAPI(h, http.MethodGet, "/clientes/consulta?nombre="+url.QueryEscape("Dominos 123"), "", "")
	if rCli.Code != http.StatusOK {
		t.Fatalf("consulta cliente esperada 200, obtenida %d: %s", rCli.Code, rCli.Body.String())
	}
	var respCli ConsultaClienteResp
	_ = json.Unmarshal(rCli.Body.Bytes(), &respCli)
	if respCli.EstadoEntrega != models.EstadoEntregado || respCli.EntregadoPor != "repartidor_carlos" || !respCli.TieneFoto || respCli.URLFoto == "" {
		t.Errorf("respuesta cliente inesperada: %+v", respCli)
	}

	// 5. El cliente puede abrir la foto optimizada de esa entrega puntual
	rFoto := reqAPI(h, http.MethodGet, respCli.URLFoto, "", "")
	if rFoto.Code != http.StatusOK || rFoto.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("foto cliente esperada 200 image/jpeg, obtenida %d %s", rFoto.Code, rFoto.Header().Get("Content-Type"))
	}

	// 6. Búsqueda parcial o inexistente en clientes -> 404 (no filtra otros paquetes)
	if r := reqAPI(h, http.MethodGet, "/clientes/consulta?nombre=Dominos", "", ""); r.Code != http.StatusNotFound {
		t.Errorf("búsqueda parcial esperada 404, obtenida %d", r.Code)
	}
}
