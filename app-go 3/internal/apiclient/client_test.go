package apiclient

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"app-go/internal/api"
	"app-go/internal/auth"
	"app-go/internal/models"
	"app-go/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func TestAPIClientFlujoCompletoConCodigoYClientes(t *testing.T) {
	t.Setenv("SIGRIC_CLAVE_ADMIN", "AdminClavePrueba1")
	t.Setenv("SIGRIC_CLAVE_USUARIO", "OperadorPrueba1")

	authSvc := auth.Nuevo(bcrypt.MinCost, nil)
	authSvc.SembrarDesdeEntorno()

	srvAPI := &api.API{
		Repo:       store.NuevaMemoria(),
		Auth:       authSvc,
		UploadsDir: t.TempDir(),
	}
	ts := httptest.NewServer(srvAPI.Rutas())
	defer ts.Close()

	cAdmin, _ := Nuevo(ts.URL, "", 3*time.Second)
	if err := cAdmin.Login("admin", "AdminClavePrueba1"); err != nil {
		t.Fatalf("login admin falló: %v", err)
	}

	// Admin genera código de registro
	cod, err := cAdmin.GenerarCodigoRegistro()
	if err != nil || cod.Codigo == "" {
		t.Fatalf("generar código falló: %+v err=%v", cod, err)
	}

	// Usuario sin código no puede registrarse (403)
	cUsr, _ := Nuevo(ts.URL, "", 3*time.Second)
	var errAPI *ErrAPI
	if err := cUsr.Registro("repartidor1", "ClaveSegura-9", ""); !errors.As(err, &errAPI) || errAPI.Estado != 403 {
		t.Fatalf("registro sin código debía dar 403, obtenido %v", err)
	}

	// Usuario se registra con el código del admin e inicia sesión
	if err := cUsr.Registro("repartidor1", "ClaveSegura-9", cod.Codigo); err != nil {
		t.Fatalf("registro con código falló: %v", err)
	}
	if err := cUsr.Login("repartidor1", "ClaveSegura-9"); err != nil {
		t.Fatalf("login repartidor falló: %v", err)
	}

	// Repartidor sube foto real con nombre "Dominos 123"
	rutaPNG := filepath.Join(t.TempDir(), "camara.png")
	f, _ := os.Create(rutaPNG)
	canvas := image.NewRGBA(image.Rect(0, 0, 1200, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 1200; x++ {
			canvas.SetRGBA(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 90, A: 255})
		}
	}
	_ = png.Encode(f, canvas)
	_ = f.Close()

	subida, err := cUsr.SubirFoto(rutaPNG, "DOM-123", "Dominos 123")
	if err != nil {
		t.Fatalf("subir foto falló: %v", err)
	}
	if subida.EstadoEntrega != models.EstadoEntregado {
		t.Fatalf("estado esperado entregado, obtenido %s", subida.EstadoEntrega)
	}

	// Repartidor NO puede editar ni eliminar (403) ni ver usuarios (403)
	if _, err := cUsr.Renombrar(subida.ObtenerID(), "otra.png"); !errors.As(err, &errAPI) || errAPI.Estado != 403 {
		t.Errorf("esperado 403 renombrando como usuario, obtenido %v", err)
	}
	if err := cUsr.Eliminar(subida.ObtenerID()); !errors.As(err, &errAPI) || errAPI.Estado != 403 {
		t.Errorf("esperado 403 eliminando como usuario, obtenido %v", err)
	}
	if _, err := cUsr.ListarUsuarios(); !errors.As(err, &errAPI) || errAPI.Estado != 403 {
		t.Errorf("esperado 403 listando usuarios como usuario, obtenido %v", err)
	}

	// Admin elimina a repartidor1; sus registros se conservan
	if err := cAdmin.EliminarUsuario("repartidor1"); err != nil {
		t.Fatalf("admin eliminar usuario falló: %v", err)
	}
	if _, err := cUsr.Listar(); !errors.As(err, &errAPI) || errAPI.Estado != 401 {
		t.Errorf("usuario eliminado debía recibir 401, obtenido %v", err)
	}

	// Cliente anónimo consulta "Dominos 123" y ve el paquete y quién lo entregó
	cCliente, _ := Nuevo(ts.URL, "", 3*time.Second)
	consulta, err := cCliente.ConsultarEntregaCliente("Dominos 123")
	if err != nil {
		t.Fatalf("consulta cliente falló: %v", err)
	}
	if consulta.EntregadoPor != "repartidor1" || consulta.EstadoEntrega != models.EstadoEntregado || !consulta.TieneFoto {
		t.Errorf("consulta cliente inesperada: %+v", consulta)
	}
}

func TestAPIClientErrorConexionYURLInvalida(t *testing.T) {
	if _, err := Nuevo("ftp://servidor", "", time.Second); err == nil {
		t.Error("se esperaba error por esquema inválido")
	}
	c, err := Nuevo("http://127.0.0.1:1", "", 200*time.Millisecond)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if err := c.Login("admin", "12345678"); !errors.Is(err, ErrConexion) {
		t.Errorf("se esperaba ErrConexion, obtenido %v", err)
	}
}
